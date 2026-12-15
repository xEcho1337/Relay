package relay

import "github.com/xEcho1337/fable/component"

// LoginEvent is emitted after authentication and before the backend is dialed.
// Handlers may edit its exported fields directly.
type LoginEvent struct {
	ConnectionID uint64
	Username     string
	UUID         string
	Backend      *Server

	decision Decision
	reason   component.Component
}

// Deny rejects the login attempt.
func (e *LoginEvent) Deny(reason component.Component) {
	e.decision = Deny
	e.reason = reason
}

// Outcome returns the decision and reason set by the handler.
func (e *LoginEvent) Outcome() (Decision, component.Component) {
	return e.decision, e.reason
}

// OnLogin registers a handler that may inspect and modify a login attempt. The
// returned Handler can be used to unsubscribe.
func (e *Events) OnLogin(handler func(*LoginEvent)) *Handler {
	if handler == nil {
		return e.Login.SubscribeMutating(nil)
	}

	return e.Login.SubscribeMutating(func(event *LoginEvent) (Decision, any) {
		handler(event)
		decision, reason := event.Outcome()
		return decision, reasonString(reason)
	})
}
