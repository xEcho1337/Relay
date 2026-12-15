package relay

import "github.com/xEcho1337/fable/component"

// DisconnectEvent is emitted when a session that reached login ends.
type DisconnectEvent struct {
	ConnectionID uint64
	Username     string
	UUID         string
	Reason       string

	decision  Decision
	component component.Component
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

// OnDisconnect registers a handler for disconnect events. The returned Handler
// can be used to unsubscribe.
func (e *Events) OnDisconnect(handler func(*DisconnectEvent)) *Handler {
	if handler == nil {
		return e.Disconnect.SubscribeMutating(nil)
	}

	return e.Disconnect.SubscribeMutating(func(event *DisconnectEvent) (Decision, any) {
		handler(event)
		decision, reason := event.Outcome()
		return decision, reasonString(reason)
	})
}
