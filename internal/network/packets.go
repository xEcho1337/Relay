package network

const LoginDisconnectId = 0x00
const MaxKnownProtocol = 777

type PacketRegistry struct {
	MinProtocol int
	PacketID    int
}

type UnknownProtocolError struct {
	Protocol int
}

type ConnState int

const (
	StateHandshake ConnState = iota
	StateStatus
	StateLogin
	// StateTransfer Handshake intent 3 (1.20.5+).
	StateTransfer
	StateConfiguration
	StatePlay
	StateClosed
)

func (e *UnknownProtocolError) Error() string {
	return "no known play disconnect packet"
}

func (s ConnState) String() string {
	switch s {
	case StateHandshake:
		return "handshake"
	case StateStatus:
		return "status"
	case StateLogin:
		return "login"
	case StateTransfer:
		return "transfer"
	case StateConfiguration:
		return "configuration"
	case StatePlay:
		return "play"
	case StateClosed:
		return "closed"
	default:
		return "unknown"
	}
}

func (s ConnState) GracefulDisconnect() bool {
	switch s {
	case StateLogin, StateTransfer, StateConfiguration, StatePlay:
		return true
	default:
		return false
	}
}
