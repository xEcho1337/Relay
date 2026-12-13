package relay

import "github.com/xEcho1337/relay/internal/network"

// ConnState is the protocol state of a connection.
type ConnState = network.ConnState

const (
	StateHandshake     = network.StateHandshake
	StateStatus        = network.StateStatus
	StateLogin         = network.StateLogin
	StateTransfer      = network.StateTransfer
	StateConfiguration = network.StateConfiguration
	StatePlay          = network.StatePlay
	StateClosed        = network.StateClosed
)
