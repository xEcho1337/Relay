package relay

import (
	"github.com/xEcho1337/fable/component"
)

// Events owns the event bus of a single proxy. It embeds *Bus so the
// individual topics are also reachable directly, for example Events.Login.
type Events struct {
	*Bus
}

// NewEvents creates an event registry backed by a fresh bus.
func NewEvents() *Events {
	return &Events{Bus: NewBus()}
}

// OnLogin registers a handler that may inspect and modify a login attempt. The
// returned Handler can be used to unsubscribe.
func (e *Events) OnLogin(handler func(*LoginEvent)) *Handler {
	if handler == nil {
		return e.Login.SubscribeMutating(nil)
	}

	return e.Login.SubscribeMutating(func(event *LoginEvent) (Decision, string) {
		handler(event)
		decision, reason := event.Outcome()
		if decision == OverrideBackend {
			return decision, event.Backend
		}
		return decision, reasonString(reason)
	})
}

// OnHandshake registers a handler for handshake events. The returned Handler
// can be used to unsubscribe.
func (e *Events) OnHandshake(handler func(*HandshakeEvent)) *Handler {
	if handler == nil {
		return e.Handshake.SubscribeMutating(nil)
	}

	return e.Handshake.SubscribeMutating(func(event *HandshakeEvent) (Decision, string) {
		handler(event)
		decision, reason := event.Outcome()
		if decision == OverrideBackend {
			return decision, event.Backend()
		}
		return decision, reasonString(reason)
	})
}

// OnDisconnect registers a handler for disconnect events. The returned Handler
// can be used to unsubscribe.
func (e *Events) OnDisconnect(handler func(*DisconnectEvent)) *Handler {
	if handler == nil {
		return e.Disconnect.SubscribeMutating(nil)
	}

	return e.Disconnect.SubscribeMutating(func(event *DisconnectEvent) (Decision, string) {
		handler(event)
		decision, reason := event.Outcome()
		return decision, reasonString(reason)
	})
}

func reasonString(reason component.Component) string {
	raw, err := component.Marshal(reason)
	if err != nil {
		return ""
	}
	switch string(raw) {
	case "", "{}", "null":
		return ""
	}
	return string(raw)
}
