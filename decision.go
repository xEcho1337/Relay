package relay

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
