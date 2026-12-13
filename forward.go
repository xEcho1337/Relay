package relay

import (
	"net"
	"strings"

	"github.com/xEcho1337/fable/component"
	"github.com/xEcho1337/relay/internal/network/packets"
)

func forwardedAddress(address, ip, playerUUID string) string {
	if i := strings.IndexByte(address, 0); i >= 0 {
		address = address[:i]
	}
	return address + "\x00" + ip + "\x00" + playerUUID
}

func writeMiniDisconnect(client net.Conn, mini string) error {
	raw, err := component.Marshal(component.ParseMiniMessage(mini))
	if err != nil {
		return err
	}
	return packets.WriteLoginDisconnect(client, string(raw))
}
