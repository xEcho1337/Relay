package relay

import "github.com/xEcho1337/fable/component"

// HandshakeNextState is the intent declared by the client handshake.
type HandshakeNextState int

const (
	// Status requests the server list ping flow.
	Status HandshakeNextState = 1
	// Login starts a normal login.
	Login HandshakeNextState = 2
	// Transfer starts a transfer login (Minecraft 1.20.5+).
	Transfer HandshakeNextState = 3
)

// HandshakeEvent is emitted for every accepted connection before routing.
type HandshakeEvent struct {
	ConnectionID uint64
	Protocol     uint32
	Host         string
	Port         uint16
	NextState    HandshakeNextState
	ClientIP     string

	decision Decision
	reason   component.Component
	backend  *Server
}

// Deny rejects the handshake.
func (e *HandshakeEvent) Deny(reason component.Component) {
	e.decision = Deny
	e.reason = reason
}

// SetBackend routes the session to a specific backend.
func (e *HandshakeEvent) SetBackend(backend *Server) {
	e.decision = OverrideBackend
	e.backend = backend
}

// Backend returns the backend selected by the handler.
func (e *HandshakeEvent) Backend() *Server {
	return e.backend
}

// Outcome returns the decision and reason set by the handler.
func (e *HandshakeEvent) Outcome() (Decision, component.Component) {
	return e.decision, e.reason
}

// OnHandshake registers a handler for handshake events. The returned Handler
// can be used to unsubscribe.
func (e *Events) OnHandshake(handler func(*HandshakeEvent)) *Handler {
	if handler == nil {
		return e.Handshake.SubscribeMutating(nil)
	}

	return e.Handshake.SubscribeMutating(func(event *HandshakeEvent) (Decision, any) {
		handler(event)
		decision, reason := event.Outcome()
		if decision == OverrideBackend {
			return decision, event.Backend()
		}
		return decision, reasonString(reason)
	})
}
