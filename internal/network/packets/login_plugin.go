package packets

import (
	"bytes"
	"fmt"

	"github.com/xEcho1337/relay/internal/network"
)

// LoginPluginRequest is a login plugin request sent by a backend server.
type LoginPluginRequest struct {
	MessageID int
	Channel   string
	Data      []byte
}

// ParseLoginPluginRequest decodes a login plugin request payload.
func ParseLoginPluginRequest(payload []byte) (*LoginPluginRequest, error) {
	b := network.NewBufferFromBytes(payload)

	messageID, err := b.ReadVarInt()
	if err != nil {
		return nil, fmt.Errorf("message id: %w", err)
	}

	channel, err := b.ReadString()
	if err != nil {
		return nil, fmt.Errorf("channel: %w", err)
	}

	return &LoginPluginRequest{
		MessageID: messageID,
		Channel:   channel,
		Data:      b.ReadRest(),
	}, nil
}

// LoginPluginResponsePayload encodes the body of a login plugin response.
// The packet id is written separately by the caller.
func LoginPluginResponsePayload(messageID int, successful bool, data []byte) []byte {
	var payload bytes.Buffer
	network.WriteVarInt(&payload, messageID)
	network.WriteBool(&payload, successful)
	payload.Write(data)
	return payload.Bytes()
}

// ForwardedProperty is a game profile property sent to a backend.
type ForwardedProperty struct {
	Name      string
	Value     string
	Signature string
}

// VelocityForwardingData builds signed modern forwarding data. It returns the
// payload expected by Paper/Velocity backends: the HMAC-SHA256 signature
// followed by the forwarding version, address, UUID, username and properties.
func VelocityForwardingData(secret []byte, address, playerUUID, username string, properties []ForwardedProperty) ([]byte, error) {
	uuid, err := ParseUUID(playerUUID)
	if err != nil {
		return nil, err
	}

	var data bytes.Buffer
	network.WriteVarInt(&data, 1)
	network.WriteString(&data, address)
	data.Write(uuid[:])
	network.WriteString(&data, username)
	network.WriteVarInt(&data, len(properties))

	for _, property := range properties {
		network.WriteString(&data, property.Name)
		network.WriteString(&data, property.Value)
		if property.Signature == "" {
			network.WriteBool(&data, false)
			continue
		}
		network.WriteBool(&data, true)
		network.WriteString(&data, property.Signature)
	}

	signature := signHMAC(secret, data.Bytes())
	var response bytes.Buffer
	response.Write(signature)
	response.Write(data.Bytes())
	return response.Bytes(), nil
}
