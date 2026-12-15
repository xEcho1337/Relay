package packets

import (
	"bytes"
	"fmt"
	"io"

	"github.com/xEcho1337/relay/internal/network"
)

type LoginStart struct {
	Username string
	Raw      []byte
}

func ReadLoginStart(r io.Reader) (*LoginStart, error) {
	b, raw, err := network.ReadFrame(r)
	if err != nil {
		return nil, err
	}

	id, err := b.ReadVarInt()
	if err != nil {
		return nil, fmt.Errorf("packet id: %w", err)
	}

	if id != 0x00 {
		return nil, fmt.Errorf("first login packet is not login start (id=%d)", id)
	}

	name, err := b.ReadString()
	if err != nil {
		return nil, fmt.Errorf("username: %w", err)
	}

	if name == "" || len(name) > 16 {
		return nil, fmt.Errorf("invalid username %q", name)
	}

	return &LoginStart{Username: name, Raw: raw}, nil
}

func EncodeLoginStart(username string) []byte {
	payload := LoginStartPayload(username, "", 0)
	var packet bytes.Buffer
	network.WriteFrame(&packet, payload)
	return packet.Bytes()
}

// LoginStartPayload encodes the login start packet body for the given protocol.
// Modern protocols carry the player UUID; older ones only the username.
func LoginStartPayload(username, playerUUID string, protocol int) []byte {
	var payload bytes.Buffer
	network.WriteVarInt(&payload, 0)
	network.WriteString(&payload, username)

	switch {
	case protocol == 759:
		network.WriteBool(&payload, false)
	case protocol == 760:
		network.WriteBool(&payload, false)
		writeOptionalUUID(&payload, playerUUID)
	case protocol >= 761 && protocol < 764:
		writeOptionalUUID(&payload, playerUUID)
	case protocol >= 764:
		uuid, _ := ParseUUID(playerUUID)
		payload.Write(uuid[:])
	}

	return payload.Bytes()
}

func writeOptionalUUID(buf *bytes.Buffer, value string) {
	uuid, err := ParseUUID(value)
	if err != nil {
		network.WriteBool(buf, false)
		return
	}

	network.WriteBool(buf, true)
	buf.Write(uuid[:])
}

// ParseUUID converts a dashed or undashed UUID string into its 16 bytes.
func ParseUUID(value string) ([16]byte, error) {
	var out [16]byte

	cleaned := make([]byte, 0, 32)
	for i := 0; i < len(value); i++ {
		if value[i] != '-' {
			cleaned = append(cleaned, value[i])
		}
	}
	if len(cleaned) != 32 {
		return out, fmt.Errorf("invalid uuid %q", value)
	}

	decoded := make([]byte, 16)
	for i := range decoded {
		hi, ok := hexNibble(cleaned[i*2])
		if !ok {
			return out, fmt.Errorf("invalid uuid %q", value)
		}
		lo, ok := hexNibble(cleaned[i*2+1])
		if !ok {
			return out, fmt.Errorf("invalid uuid %q", value)
		}
		decoded[i] = hi<<4 | lo
	}
	copy(out[:], decoded)
	return out, nil
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
