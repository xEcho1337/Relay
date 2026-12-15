package relay

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
)

// ForwardingMode selects how player data is forwarded to a backend.
type ForwardingMode uint8

const (
	// ForwardingNone sends no player data to the backend.
	ForwardingNone ForwardingMode = iota
	// ForwardingBungeeCord uses legacy BungeeCord handshake forwarding.
	ForwardingBungeeCord
	// ForwardingVelocity uses signed Velocity modern forwarding.
	ForwardingVelocity
)

// Server describes a backend Minecraft server reachable by the proxy.
type Server struct {
	Name             string
	Host             string
	Port             uint16
	Forwarding       ForwardingMode
	ForwardingSecret string
}

// NewBackendServer creates a backend server. Host must not include the port.
func NewBackendServer(name, host string, port uint16, forwarding ForwardingMode) *Server {
	return &Server{Name: name, Host: host, Port: port, Forwarding: forwarding}
}

// Address returns the dialable "host:port" address of the backend.
func (s *Server) Address() string {
	if s == nil {
		return ""
	}

	if _, _, err := net.SplitHostPort(s.Host); err == nil {
		return s.Host
	}

	return net.JoinHostPort(s.Host, strconv.Itoa(int(s.Port)))
}

// String returns a human-readable server description.
func (s *Server) String() string {
	if s == nil {
		return "<nil>"
	}

	return fmt.Sprintf("%s (%s)", s.Name, s.Address())
}

// ServerManager keeps the backends registered with a proxy, in registration
// order. It is safe for concurrent use.
type ServerManager struct {
	mu      sync.RWMutex
	servers []*Server
	policy  func(address string) *Server
}

// newServerManager creates an empty backend registry.
func newServerManager() *ServerManager {
	return &ServerManager{}
}

// Register adds a backend or replaces the existing one with the same name. A
// new backend is appended, so registration order is preserved.
func (m *ServerManager) Register(server *Server) {
	if m == nil || server == nil {
		return
	}

	name := normalize(server.Name)
	if name == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for i, existing := range m.servers {
		if normalize(existing.Name) == name {
			m.servers[i] = server
			return
		}
	}
	m.servers = append(m.servers, server)
}

// Unregister removes a backend by name.
func (m *ServerManager) Unregister(server *Server) {
	if m == nil || server == nil {
		return
	}

	name := normalize(server.Name)
	if name == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for i, existing := range m.servers {
		if normalize(existing.Name) == name {
			m.servers = append(m.servers[:i], m.servers[i+1:]...)
			return
		}
	}
}

// Search looks up a backend by name. It returns nil when no backend matches.
func (m *ServerManager) Search(name string) *Server {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	name = normalize(name)
	for _, server := range m.servers {
		if normalize(server.Name) == name {
			return server
		}
	}
	return nil
}

// List returns a snapshot of the registered backends in registration order.
func (m *ServerManager) List() []*Server {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*Server, len(m.servers))
	copy(out, m.servers)
	return out
}

// Count returns the number of registered backends.
func (m *ServerManager) Count() int {
	if m == nil {
		return 0
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.servers)
}

// SetPolicy replaces the backend selection policy. The policy receives the
// address sent in the client handshake and returns the backend to use, or nil
// to reject the connection. A nil policy restores the default, which selects
// the first registered backend.
func (m *ServerManager) SetPolicy(policy func(address string) *Server) {
	if m == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.policy = policy
}

// Resolve selects the backend for the address sent in the client handshake.
// Without a policy it returns the first registered backend.
func (m *ServerManager) Resolve(address string) (*Server, error) {
	if m == nil {
		return nil, fmt.Errorf("no backend server was specified")
	}

	m.mu.RLock()
	policy := m.policy
	var fallback *Server
	if len(m.servers) > 0 {
		fallback = m.servers[0]
	}
	m.mu.RUnlock()

	// The policy runs without the lock held so it may query the manager.
	if policy != nil {
		if server := policy(address); server != nil {
			return server, nil
		}
		return nil, fmt.Errorf("no backend server was selected for %q", address)
	}

	if fallback == nil {
		return nil, fmt.Errorf("no backend server was specified for %q", address)
	}
	return fallback, nil
}

// normalize strips the forwarding payload and normalizes a host name. Clients
// may append NUL-delimited BungeeCord fields to the handshake address.
func normalize(value string) string {
	if i := strings.IndexByte(value, 0); i >= 0 {
		value = value[:i]
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(value), "."))
}
