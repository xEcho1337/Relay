package packets

import (
	"bytes"
	"io"

	"github.com/xEcho1337/relay/internal/network"
)

var PlayDisconnectTable = []network.PacketRegistry{
	{MinProtocol: 4, PacketID: 0x40},
	{MinProtocol: 67, PacketID: 0x1A},
	{MinProtocol: 318, PacketID: 0x1B},
	{MinProtocol: 332, PacketID: 0x1A},
	{MinProtocol: 345, PacketID: 0x1B},
	{MinProtocol: 471, PacketID: 0x1A},
	{MinProtocol: 550, PacketID: 0x1B},
	{MinProtocol: 735, PacketID: 0x1A},
	{MinProtocol: 759, PacketID: 0x17},
	{MinProtocol: 760, PacketID: 0x19},
	{MinProtocol: 761, PacketID: 0x17},
	{MinProtocol: 762, PacketID: 0x1A},
	{MinProtocol: 764, PacketID: 0x1B},
	{MinProtocol: 766, PacketID: 0x1D},
	{MinProtocol: 770, PacketID: 0x1C},
	{MinProtocol: 773, PacketID: 0x20},
}

func configDisconnectID(proto int) (int, bool) {
	if proto < 764 || proto > network.MaxKnownProtocol {
		return 0, false
	}
	if proto < 766 {
		return 0x01, true
	}
	return 0x02, true
}

func writeChatDisconnect(w io.Writer, id int, reason string) error {
	var payload bytes.Buffer
	network.WriteVarInt(&payload, id)
	network.WriteString(&payload, reason)
	return network.WriteFrame(w, payload.Bytes())
}

func PlayDisconnectID(proto int) (id int, ok bool) {
	if proto < PlayDisconnectTable[0].MinProtocol || proto > network.MaxKnownProtocol {
		return 0, false
	}
	id = PlayDisconnectTable[0].PacketID

	for _, e := range PlayDisconnectTable[1:] {
		if proto < e.MinProtocol {
			break
		}
		id = e.PacketID
	}

	return id, true
}

func WriteLoginDisconnect(w io.Writer, reason string) error {
	return writeChatDisconnect(w, network.LoginDisconnectId, reason)
}

func WriteConfigDisconnect(w io.Writer, proto int, reason string) error {
	id, ok := configDisconnectID(proto)
	if !ok {
		return &network.UnknownProtocolError{}
	}
	return writeChatDisconnect(w, id, reason)
}

func WritePlayDisconnect(w io.Writer, proto int, reason string) error {
	id, ok := PlayDisconnectID(proto)
	if !ok {
		return &network.UnknownProtocolError{}
	}
	return writeChatDisconnect(w, id, reason)
}

func WriteDisconnect(w io.Writer, state network.ConnState, proto int, reason string) (bool, error) {
	switch state {
	case network.StateLogin, network.StateTransfer:
		return true, WriteLoginDisconnect(w, reason)
	case network.StateConfiguration:
		if err := WriteConfigDisconnect(w, proto, reason); err != nil {
			return false, err
		}
		return true, nil
	case network.StatePlay:
		if err := WritePlayDisconnect(w, proto, reason); err != nil {
			return false, err
		}
		return true, nil
	default:
		return false, nil
	}
}

// DisconnectPayload returns the uncompressed disconnect packet body (id and
// reason) for the given state, so it can be written through a PacketConn.
func DisconnectPayload(state network.ConnState, proto int, reason string) ([]byte, error) {
	var id int

	switch state {
	case network.StateLogin, network.StateTransfer:
		id = network.LoginDisconnectId
	case network.StateConfiguration:
		var ok bool
		id, ok = configDisconnectID(proto)
		if !ok {
			return nil, &network.UnknownProtocolError{}
		}
	case network.StatePlay:
		var ok bool
		id, ok = PlayDisconnectID(proto)
		if !ok {
			return nil, &network.UnknownProtocolError{}
		}
	default:
		return nil, io.ErrUnexpectedEOF
	}

	var payload bytes.Buffer
	network.WriteVarInt(&payload, id)
	network.WriteString(&payload, reason)
	return payload.Bytes(), nil
}
