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
