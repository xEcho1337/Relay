// Package relay implements the embeddable Relay Minecraft proxy.
package relay

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// Proxy is a programmable Minecraft proxy.
type Proxy struct {
	// Events receives connection events. Handlers registered through OnLogin,
	// OnHandshake and OnDisconnect are added to this registry.
	*Events
	connections *connectionManager
	// Servers is the backend registry used to route incoming connections.
	Servers *ServerManager

	opts runtimeOptions

	statusMu       sync.RWMutex
	statusProvider StatusProvider

	mu       sync.Mutex
	listener net.Listener
	port     uint16
	done     chan struct{}
	wg       sync.WaitGroup
}

// New creates a proxy. Without arguments it uses DefaultOptions; when an
// Options value is supplied it is copied and normalized. Only the first value
// is used, so callers should either pass nothing or a single Options.
func New(options ...Options) *Proxy {
	config := DefaultOptions()
	if len(options) > 0 {
		config = options[0]
	}

	events := NewEvents()
	servers := newServerManager()

	proxy := &Proxy{
		Events:      events,
		connections: newConnectionManager(),
		Servers:     servers,
		opts:        newRuntimeOptions(config, events.Bus, servers.Resolve),
	}
	proxy.opts.status = proxy.statusFor
	proxy.opts.playerCount = func() int {
		return len(proxy.connections.Players())
	}
	return proxy
}

// Options returns a copy of the configuration used to create the proxy.
func (p *Proxy) Options() Options {
	if p == nil {
		return Options{}
	}
	return p.opts.Options
}

// SetBackendPolicy replaces how a backend is selected for an incoming
// connection. The policy receives the address sent in the client handshake and
// returns the backend to use, or nil to reject the connection. Passing nil
// restores the default, which selects the first registered server.
func (p *Proxy) SetBackendPolicy(policy func(address string) *Server) {
	if p == nil {
		return
	}
	p.Servers.SetPolicy(policy)
}

// RegisterServer adds a backend, replacing any server with the same name.
func (p *Proxy) RegisterServer(server *Server) {
	p.Servers.Register(server)
}

// UnregisterServer removes a backend by name.
func (p *Proxy) UnregisterServer(server *Server) {
	p.Servers.Unregister(server)
}

// SearchServer looks up a registered backend by name. It returns nil when the
// server is not registered.
func (p *Proxy) SearchServer(name string) *Server {
	return p.Servers.Search(name)
}

// Bind starts accepting client connections and blocks until Stop is called or
// the listener fails. A port of zero selects a free port, available through
// Port.
func (p *Proxy) Bind(port uint16) error {
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}

	p.mu.Lock()
	if p.listener != nil {
		p.mu.Unlock()
		_ = listener.Close()
		return errors.New("relay: proxy is already bound")
	}

	done := make(chan struct{})
	p.listener = listener
	p.port = boundPort(listener, port)
	p.done = done
	p.mu.Unlock()

	defer func() {
		_ = listener.Close()

		p.mu.Lock()
		if p.listener == listener {
			p.listener = nil
			p.port = 0
		}
		if p.done == done {
			p.done = nil
		}
		p.mu.Unlock()

		close(done)
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}

		// Register the session before starting its goroutine so Stop can
		// always close it, even if the goroutine has not run yet.
		session := newSession(p.connections, conn, p.opts)
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			session.run()
		}()
	}
}

// Stop closes the listener, disconnects active sessions and waits for their
// handlers to exit. It is safe to call more than once.
func (p *Proxy) Stop() error {
	if p == nil {
		return nil
	}

	p.mu.Lock()
	listener := p.listener
	done := p.done
	p.mu.Unlock()

	var closeErr error
	if listener != nil {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			closeErr = err
		}
	}

	// Wait for Bind to leave its accept loop before closing sessions, so no
	// new goroutine can be added after the wait starts.
	if done != nil {
		<-done
	}

	if p.connections != nil {
		p.connections.CloseAll()
	}

	finished := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(finished)
	}()

	timer := time.NewTimer(DefaultShutdownTimeout)
	defer timer.Stop()

	select {
	case <-finished:
		return closeErr
	case <-timer.C:
		return errors.Join(closeErr, fmt.Errorf("relay: shutdown timed out after %s", DefaultShutdownTimeout))
	}
}

// Port returns the port the proxy is currently bound to, or zero when it is
// not bound.
func (p *Proxy) Port() uint16 {
	if p == nil {
		return 0
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	return p.port
}

func boundPort(listener net.Listener, requested uint16) uint16 {
	if requested != 0 {
		return requested
	}
	if addr, ok := listener.Addr().(*net.TCPAddr); ok {
		return uint16(addr.Port)
	}
	return requested
}
