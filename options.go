package relay

import (
	"fmt"
	"time"

	"github.com/xEcho1337/relay/internal/auth"
)

const (
	// DefaultHandshakeTimeout bounds the handshake and login packets.
	DefaultHandshakeTimeout = 15 * time.Second
	// DefaultBackendTimeout bounds the dial to a backend server.
	DefaultBackendTimeout = 5 * time.Second
	// DefaultIdleTimeout closes a relayed connection that exchanges no data for
	// this long. Set IdleTimeout to a negative value to disable it.
	DefaultIdleTimeout = 2 * time.Minute
	// DefaultShutdownTimeout bounds how long Stop waits for active sessions.
	DefaultShutdownTimeout = 10 * time.Second
)

// Messages contains the MiniMessage texts sent to clients when a connection
// cannot be completed.
type Messages struct {
	NoServersConfigured        string
	ServerOffline              string
	UsernameVerificationFailed string
}

// DefaultMessages returns the default disconnect messages.
func DefaultMessages() Messages {
	return Messages{
		NoServersConfigured:        "<red>No backend servers have been configured.</red>",
		ServerOffline:              "<red>The backend server is offline.</red>",
		UsernameVerificationFailed: "<red>Failed to verify the username.</red>",
	}
}

// Options configures a Proxy at construction time. New copies the options, so
// the resulting proxy configuration never changes while it is running.
//
// Use DefaultOptions for secure defaults. When an Options value is passed
// explicitly, its boolean fields are used as-is: the zero value disables
// OnlineMode. Empty messages and zero durations are replaced with their
// defaults.
type Options struct {
	// OnlineMode enables Mojang authentication before forwarding players.
	OnlineMode bool
	// Status, when set, makes the proxy answer status and ping requests itself
	// instead of forwarding them to a backend.
	Status *ServerStatus
	// Messages contains the texts sent to clients when a connection fails.
	Messages Messages
	// HandshakeTimeout bounds the packets sent before a session is relayed.
	HandshakeTimeout time.Duration
	// BackendTimeout bounds the dial to a backend server.
	BackendTimeout time.Duration
	// IdleTimeout closes an idle relayed connection. A negative value disables
	// the timeout.
	IdleTimeout time.Duration
}

// DefaultOptions returns the configuration used by New when no options are
// supplied.
func DefaultOptions() Options {
	return Options{
		OnlineMode:       true,
		Messages:         DefaultMessages(),
		HandshakeTimeout: DefaultHandshakeTimeout,
		BackendTimeout:   DefaultBackendTimeout,
		IdleTimeout:      DefaultIdleTimeout,
	}
}

// normalized fills empty values with their defaults. Negative timeouts disable
// the corresponding limit where that is meaningful.
func (o Options) normalized() Options {
	defaults := DefaultOptions()

	if o.Messages.NoServersConfigured == "" {
		o.Messages.NoServersConfigured = defaults.Messages.NoServersConfigured
	}
	if o.Messages.ServerOffline == "" {
		o.Messages.ServerOffline = defaults.Messages.ServerOffline
	}
	if o.Messages.UsernameVerificationFailed == "" {
		o.Messages.UsernameVerificationFailed = defaults.Messages.UsernameVerificationFailed
	}
	if o.HandshakeTimeout <= 0 {
		o.HandshakeTimeout = defaults.HandshakeTimeout
	}
	if o.BackendTimeout <= 0 {
		o.BackendTimeout = defaults.BackendTimeout
	}
	if o.IdleTimeout == 0 {
		o.IdleTimeout = defaults.IdleTimeout
	}
	if o.IdleTimeout < 0 {
		o.IdleTimeout = 0
	}
	return o
}

// runtimeOptions is the immutable configuration handed to each accepted
// session. It binds the public Options to the state owned by one proxy.
type runtimeOptions struct {
	Options
	bus            *Bus
	resolveBackend func(host string) (*Server, error)
	auth           *auth.Provider
	status         func(StatusRequest) *ServerStatus
	playerCount    func() int
}

// newRuntimeOptions binds the public configuration to one proxy instance.
func newRuntimeOptions(config Options, bus *Bus, resolveBackend func(string) (*Server, error)) runtimeOptions {
	return runtimeOptions{
		Options:        config.normalized(),
		bus:            bus,
		resolveBackend: resolveBackend,
		auth:           auth.NewProvider(),
	}
}

func (o runtimeOptions) backendFor(host string) (*Server, error) {
	if o.resolveBackend == nil {
		return nil, fmt.Errorf("relay: no backend resolver configured")
	}
	return o.resolveBackend(host)
}
