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
	backend  string
}

// LoginEvent is emitted after authentication and before the backend is dialed.
type LoginEvent struct {
	ConnectionID uint64
	Username     string
	UUID         string
	Backend      *Server

	decision Decision
	reason   component.Component
	changed  LoginField
}

// LoginField identifies the fields changed by a login handler.
type LoginField uint8

const (
	// LoginUsername marks a username change.
	LoginUsername LoginField = 1 << iota
	// LoginUUID marks a UUID change.
	LoginUUID
	// LoginBackend marks a backend change.
	LoginBackend
)

// SetUsername changes the player name and marks the field as changed.
func (e *LoginEvent) SetUsername(value string) {
	if e.Username != value {
		e.Username = value
		e.changed |= LoginUsername
	}
}

// SetUUID changes the player UUID and marks the field as changed.
func (e *LoginEvent) SetUUID(value string) {
	if e.UUID != value {
		e.UUID = value
		e.changed |= LoginUUID
	}
}

// SetBackend changes the target backend and marks the field as changed.
func (e *LoginEvent) SetBackend(value *Server) {
	if e.Backend != value {
		e.Backend = value
		e.changed |= LoginBackend
	}
}

// ChangedFields reports which fields a handler modified.
func (e *LoginEvent) ChangedFields() LoginField { return e.changed }

// DisconnectEvent is emitted when a session that reached login ends.
type DisconnectEvent struct {
	ConnectionID uint64
	Username     string
	UUID         string
	Reason       string

	decision  Decision
	component component.Component
}

// Deny rejects the login attempt.
func (e *LoginEvent) Deny(reason component.Component) {
	e.decision = Deny
	e.reason = reason
}

// OverrideBackend sends the player to a different backend.
func (e *LoginEvent) OverrideBackend(backend string) {
	e.decision = OverrideBackend
	e.Backend = backend
}

// Outcome returns the decision and reason set by the handler.
func (e *LoginEvent) Outcome() (Decision, component.Component) {
	return e.decision, e.reason
}

// Deny rejects the handshake.
func (e *HandshakeEvent) Deny(reason component.Component) {
	e.decision = Deny
	e.reason = reason
}

// SetBackend routes the session to a specific backend.
func (e *HandshakeEvent) SetBackend(backend string) {
	e.decision = OverrideBackend
	e.backend = backend
}

// Backend returns the backend selected by the handler.
func (e *HandshakeEvent) Backend() string {
	return e.backend
}

// Outcome returns the decision and reason set by the handler.
func (e *HandshakeEvent) Outcome() (Decision, component.Component) {
	return e.decision, e.reason
}

// Deny sets a reason for the disconnect event.
func (e *DisconnectEvent) Deny(reason component.Component) {
	e.decision = Deny
	e.component = reason
}

// Outcome returns the decision and reason set by the handler.
func (e *DisconnectEvent) Outcome() (Decision, component.Component) {
	return e.decision, e.component
}

// Decision is the result returned by an event handler.
type Decision int

const (
	// Allow continues the connection normally.
	Allow Decision = iota
	// OverrideBackend routes the connection to the payload backend.
	OverrideBackend
	// Deny stops the connection using the payload as reason.
	Deny
)
