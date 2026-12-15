package relay

import (
	"sync"
)

// EventHandler receives an event and returns the resulting decision and payload.
type EventHandler[T any] func(T) (Decision, any)

// MutatingEventHandler receives a pointer so it can change the event fields.
type MutatingEventHandler[T any] func(*T) (Decision, any)

// handlerState is shared by copies of a Handler so copying the struct remains
// safe even though it owns a sync.Once.
type handlerState struct {
	once        sync.Once
	unsubscribe func()
}

// Handler represents a registered subscription. Call Unsubscribe to remove the
// handler from its topic.
type Handler struct {
	state *handlerState
}

// Unsubscribe removes the handler from its topic. It is safe to call multiple
// times and from any goroutine, including on a nil or copied Handler.
func (h *Handler) Unsubscribe() {
	if h == nil || h.state == nil {
		return
	}
	h.state.once.Do(func() {
		if h.state.unsubscribe != nil {
			h.state.unsubscribe()
		}
	})
}

func newHandler(unsubscribe func()) *Handler {
	if unsubscribe == nil {
		return &Handler{}
	}
	return &Handler{state: &handlerState{unsubscribe: unsubscribe}}
}

// handlerEntry stores either a normal or a mutating handler. Using one entry
// type preserves the registration order across both kinds.
type handlerEntry[T any] struct {
	id       uint64
	normal   EventHandler[T]
	mutating MutatingEventHandler[T]
}

// Topic stores subscribers for one event type and emits events safely.
type Topic[T any] struct {
	mu       sync.RWMutex
	nextID   uint64
	handlers []handlerEntry[T]
}

// SubscribeMutating adds a handler that may modify the event. The returned
// Handler can be used to unsubscribe.
func (t *Topic[T]) SubscribeMutating(handler MutatingEventHandler[T]) *Handler {
	if handler == nil {
		return newHandler(nil)
	}
	return t.add(handlerEntry[T]{mutating: handler})
}

// Subscribe adds a handler to the topic. Handlers may return a decision and
// payload; notification-only handlers are also accepted for events that do not
// use a decision. Nil and unsupported handlers are ignored. The returned
// Handler can be used to unsubscribe.
func (t *Topic[T]) Subscribe(handler any) *Handler {
	var eventHandler EventHandler[T]
	switch typedHandler := handler.(type) {
	case EventHandler[T]:
		eventHandler = typedHandler
	case func(T) (Decision, string):
		eventHandler = func(event T) (Decision, any) {
			decision, payload := typedHandler(event)
			return decision, payload
		}
	case func(T):
		eventHandler = func(event T) (Decision, any) {
			typedHandler(event)
			return Allow, nil
		}
	default:
		return newHandler(nil)
	}

	if eventHandler == nil {
		return newHandler(nil)
	}
	return t.add(handlerEntry[T]{normal: eventHandler})
}

func (t *Topic[T]) add(entry handlerEntry[T]) *Handler {
	t.mu.Lock()
	entry.id = t.nextID
	t.nextID++
	t.handlers = append(t.handlers, entry)
	t.mu.Unlock()

	id := entry.id
	return newHandler(func() {
		t.remove(id)
	})
}

func (t *Topic[T]) remove(id uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for i := range t.handlers {
		if t.handlers[i].id == id {
			t.handlers = append(t.handlers[:i], t.handlers[i+1:]...)
			return
		}
	}
}

// EmitMutating notifies handlers in registration order and returns the
// resulting decision. Deny stops delivery immediately; the last OverrideBackend
// result is retained.
func (t *Topic[T]) EmitMutating(event *T) (Decision, any) {
	return t.emit(event)
}

// Emit notifies handlers in registration order and returns the resulting
// decision. Mutating handlers receive a copy, so their changes are not visible
// to the caller. Deny stops delivery immediately; the last OverrideBackend
// result is retained.
func (t *Topic[T]) Emit(event T) (Decision, any) {
	return t.emit(&event)
}

func (t *Topic[T]) emit(event *T) (Decision, any) {
	t.mu.RLock()
	entries := make([]handlerEntry[T], len(t.handlers))
	copy(entries, t.handlers)
	t.mu.RUnlock()

	decision := Allow
	var payload any = ""

	for _, entry := range entries {
		var current Decision
		var reason any

		if entry.mutating != nil {
			current, reason = entry.mutating(event)
		} else if entry.normal != nil {
			current, reason = entry.normal(*event)
		} else {
			continue
		}

		switch current {
		case Deny:
			return Deny, reason
		case OverrideBackend:
			decision = OverrideBackend
			payload = reason
		case Allow:
			// An allow result leaves the accumulated decision unchanged.
		}
	}

	return decision, payload
}

type HandshakeHandler = EventHandler[HandshakeEvent]
type LoginHandler = EventHandler[LoginEvent]
type DisconnectHandler = EventHandler[DisconnectEvent]

// Bus exposes one generic topic for each supported event type.
type Bus struct {
	Handshake  Topic[HandshakeEvent]
	Login      Topic[LoginEvent]
	Disconnect Topic[DisconnectEvent]
}

// NewBus creates an empty event bus.
func NewBus() *Bus {
	return &Bus{}
}
