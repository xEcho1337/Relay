package relay

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"

	"github.com/xEcho1337/fable/component"
	"github.com/xEcho1337/relay/internal/network"
	"github.com/xEcho1337/relay/internal/network/packets"
)

// StatusPlayer is one entry of the status player sample.
type StatusPlayer struct {
	Name string `json:"name"`
	UUID string `json:"id,omitempty"`
}

// ServerStatus is the server list response returned when status handling is enabled.
type ServerStatus struct {
	VersionName        string
	Protocol           int
	Motd               string
	MaxPlayers         int
	OnlinePlayers      int
	Sample             []StatusPlayer
	Favicon            string
	EnforcesSecureChat bool
}

// StatusRequest describes an incoming status request.
type StatusRequest struct {
	Host     string
	ClientIP string
	Protocol int
}

// StatusProvider returns the status to send for a request, or nil to forward
// the request to a backend.
type StatusProvider func(StatusRequest) *ServerStatus

type statusWireVersion struct {
	Name     string `json:"name"`
	Protocol int    `json:"protocol"`
}

type statusWirePlayers struct {
	Max    int            `json:"max"`
	Online int            `json:"online"`
	Sample []StatusPlayer `json:"sample,omitempty"`
}

type statusWire struct {
	Version            statusWireVersion `json:"version"`
	Players            statusWirePlayers `json:"players"`
	Description        json.RawMessage   `json:"description"`
	Favicon            string            `json:"favicon,omitempty"`
	EnforcesSecureChat bool              `json:"enforcesSecureChat,omitempty"`
}

// SetStatusProvider replaces how local status responses are built. Passing nil
// removes the runtime provider and falls back to Options.Status.
func (p *Proxy) SetStatusProvider(provider StatusProvider) {
	if p == nil {
		return
	}

	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	p.statusProvider = provider
}

func (p *Proxy) statusFor(request StatusRequest) *ServerStatus {
	if p == nil {
		return nil
	}

	p.statusMu.RLock()
	provider := p.statusProvider
	p.statusMu.RUnlock()

	if provider != nil {
		return provider(request)
	}

	return p.opts.Options.Status
}

func buildStatusJSON(status *ServerStatus, request StatusRequest, online int) []byte {
	versionName := status.VersionName
	if versionName == "" {
		versionName = "Relay"
	}

	protocol := status.Protocol
	if protocol == 0 {
		protocol = request.Protocol
	}

	if status.OnlinePlayers >= 0 {
		online = status.OnlinePlayers
	}

	description, err := component.Marshal(component.ParseMiniMessage(status.Motd))
	if err != nil {
		description, _ = component.Marshal(component.Text(status.Motd))
	}

	wire := statusWire{
		Version: statusWireVersion{Name: versionName, Protocol: protocol},
		Players: statusWirePlayers{
			Max:    status.MaxPlayers,
			Online: online,
			Sample: status.Sample,
		},
		Description:        description,
		Favicon:            status.Favicon,
		EnforcesSecureChat: status.EnforcesSecureChat,
	}

	encoded, err := json.Marshal(wire)
	if err != nil {
		return []byte(`{"description":{"text":"Relay"}}`)
	}
	return encoded
}

func (s *session) statusRequest() StatusRequest {
	return StatusRequest{
		Host:     s.handshake.Address,
		ClientIP: clientIP(s.client),
		Protocol: s.handshake.Protocol,
	}
}

func (s *session) currentStatus() *ServerStatus {
	if s.opts.status == nil {
		return nil
	}
	return s.opts.status(s.statusRequest())
}

func (s *session) serveStatus(status *ServerStatus) {
	if !s.setReadDeadline(s.opts.HandshakeTimeout) {
		return
	}

	request, _, err := network.ReadFrame(s.client)
	if err != nil {
		slog.Debug("relay: status request failed", "addr", s.remoteAddr(), "err", err)
		return
	}

	id, err := request.ReadVarInt()
	if err != nil || id != 0x00 {
		return
	}

	online := 0
	if s.opts.playerCount != nil {
		online = s.opts.playerCount()
	}

	response := buildStatusJSON(status, s.statusRequest(), online)

	var payload bytes.Buffer
	network.WriteVarInt(&payload, 0x00)
	network.WriteString(&payload, string(response))
	if err := network.WriteFrame(s.client, payload.Bytes()); err != nil {
		slog.Debug("relay: status response failed", "addr", s.remoteAddr(), "err", err)
		return
	}

	for {
		if !s.setReadDeadline(s.opts.HandshakeTimeout) {
			return
		}

		frame, _, err := network.ReadFrame(s.client)
		if err != nil {
			return
		}

		packetID, err := frame.ReadVarInt()
		if err != nil {
			return
		}
		if packetID != 0x01 {
			return
		}

		timestamp, err := frame.ReadLong()
		if err != nil {
			return
		}

		var pong bytes.Buffer
		network.WriteVarInt(&pong, 0x01)
		network.WriteLong(&pong, timestamp)
		if err := network.WriteFrame(s.client, pong.Bytes()); err != nil {
			return
		}
	}
}

func (s *session) forwardStatus() bool {
	backend, err := s.opts.backendFor(s.handshake.Address)
	if err != nil {
		slog.Error("relay: no backend for status", "host", s.handshake.Address, "err", err)
		return false
	}

	address := backend.Address()
	conn, err := net.DialTimeout("tcp", address, s.opts.BackendTimeout)
	if err != nil {
		slog.Error("relay: dial status backend", "backend", address, "err", err)
		return false
	}
	defer conn.Close()

	handshake := &packets.Handshake{
		Protocol:  s.handshake.Protocol,
		Address:   stripForwardingPayload(s.handshake.Address),
		Port:      s.handshake.Port,
		NextState: s.handshake.NextState,
	}
	if err := packets.WriteHandshake(conn, handshake); err != nil {
		slog.Error("relay: forward status handshake", "backend", address, "err", err)
		return false
	}

	s.clearReadDeadline()
	if err := relay(s.manager, s.entry.ID, s.client, conn, s.opts.IdleTimeout); err != nil {
		slog.Debug("relay: status session ended", "backend", address, "err", err)
	}
	return true
}
