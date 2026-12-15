package relay

import (
	"errors"
	"net"
	"strings"

	"github.com/xEcho1337/fable/component"
	"github.com/xEcho1337/relay/internal/network/packets"
)

var (
	errUnknownSwitchProtocol = errors.New("relay: protocol does not support server switching")
	errBackendDisconnected   = errors.New("relay: backend disconnected")
)

func forwardedAddress(address, ip, playerUUID string) string {
	return stripForwardingPayload(address) + "\x00" + ip + "\x00" + playerUUID
}

func stripForwardingPayload(address string) string {
	if before, _, ok := strings.Cut(address, "\x00"); ok {
		return before
	}
	return address
}

func writeMiniDisconnect(client net.Conn, mini string) error {
	raw, err := component.Marshal(component.ParseMiniMessage(mini))
	if err != nil {
		return err
	}
	return packets.WriteLoginDisconnect(client, string(raw))
}

func miniMessageJSON(mini string) string {
	raw, err := component.Marshal(component.ParseMiniMessage(mini))
	if err != nil {
		return `{"text":""}`
	}
	return string(raw)
}
