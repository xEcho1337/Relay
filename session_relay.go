package relay

import (
	"log/slog"
	"net"
	"sync"
	"sync/atomic"

	"github.com/xEcho1337/relay/internal/network"
	"github.com/xEcho1337/relay/internal/network/packets"
)

type relayMode int32

const (
	modeNormal relayMode = iota
	modeSwitchLegacy
	modeSwitchModern
)

type relayEventKind int

const (
	relayEventClientError relayEventKind = iota
	relayEventBackendError
	relayEventSwitchDone
	relayEventReady
)

type relayEvent struct {
	kind relayEventKind
	gen  uint64
	err  error
}

type backendConn struct {
	gen     uint64
	raw     net.Conn
	packets *network.PacketConn
	server  *Server
}

func (b *backendConn) close() {
	if b == nil || b.raw == nil {
		return
	}
	_ = b.raw.Close()
}

type backendPhase int

const (
	phaseLogin backendPhase = iota
	phaseSwitchWaitPlay
	phaseForward
)

type relayHub struct {
	session       *session
	protocol      int
	clientPackets *network.PacketConn

	active    atomic.Pointer[backendConn]
	activeGen atomic.Uint64
	switchGen atomic.Uint64
	nextGen   atomic.Uint64
	mode      atomic.Int32
	ready     atomic.Bool

	events chan relayEvent
	done   chan struct{}

	mu                sync.Mutex
	switchBackend     *backendConn
	switchClientReady bool
	switchClientAck   chan struct{}
}

func (s *session) forward() {
	protocol := s.handshake.Protocol
	s.clientPackets = network.NewPacketConn(s.client, protocol)
	s.manager.AttachPackets(s.entry.ID, s.clientPackets)

	hub := &relayHub{
		session:       s,
		protocol:      protocol,
		clientPackets: s.clientPackets,
		events:        make(chan relayEvent, 16),
		done:          make(chan struct{}),
	}
	hub.mode.Store(int32(modeNormal))

	backend, err := s.dialBackend(s.backendServer, 2)
	if err != nil {
		slog.Error("relay: dial backend", "backend", s.backendServer, "err", err)
		s.disconnectClient(miniMessageJSON(s.opts.Messages.ServerOffline))
		return
	}
	backend.gen = hub.nextGen.Add(1)
	hub.active.Store(backend)
	hub.activeGen.Store(backend.gen)
	s.backendRaw = backend.raw
	s.backendPackets = backend.packets
	s.manager.AttachBackend(s.entry.ID, backend.raw)
	s.manager.SetBackend(s.entry.ID, s.backendServer.Address())
	s.manager.SetState(s.entry.ID, StatePlay)

	defer func() {
		close(hub.done)

		hub.mu.Lock()
		switching := hub.switchBackend
		hub.switchBackend = nil
		hub.mu.Unlock()

		if switching != nil {
			switching.close()
		}
		if active := hub.active.Swap(nil); active != nil {
			active.close()
		}
	}()

	go hub.runClient()
	go hub.runBackend(backend, false)

	var pending *Server

	for {
		select {
		case <-hub.done:
			return
		case event := <-hub.events:
			switch event.kind {
			case relayEventClientError:
				return
			case relayEventBackendError:
				if event.gen == hub.activeGen.Load() && hub.activeGen.Load() != 0 {
					return
				}
				if gen := hub.switchGen.Load(); gen != 0 && event.gen == gen {
					s.disconnectClient(miniMessageJSON(s.opts.Messages.ServerOffline))
					return
				}
			case relayEventSwitchDone, relayEventReady:
				if pending == nil || !hub.ready.Load() {
					continue
				}
				if hub.mode.Load() != int32(modeNormal) || hub.active.Load() == nil {
					continue
				}
				target := pending
				pending = nil
				if err := hub.beginSwitch(target); err != nil {
					slog.Error("relay: switch backend", "backend", target, "err", err)
					s.disconnectClient(miniMessageJSON(s.opts.Messages.ServerOffline))
					return
				}
			}
		case target := <-s.forwardCh:
			if target == nil {
				continue
			}
			if !hub.ready.Load() || hub.mode.Load() != int32(modeNormal) || hub.active.Load() == nil {
				pending = target
				continue
			}
			if err := hub.beginSwitch(target); err != nil {
				slog.Error("relay: switch backend", "backend", target, "err", err)
				s.disconnectClient(miniMessageJSON(s.opts.Messages.ServerOffline))
				return
			}
		}
	}
}

func (s *session) dialBackend(server *Server, nextState int) (*backendConn, error) {
	address := server.Address()
	raw, err := net.DialTimeout("tcp", address, s.opts.BackendTimeout)
	if err != nil {
		return nil, err
	}

	packetConn := network.NewPacketConn(raw, s.handshake.Protocol)

	handshakeAddress := stripForwardingPayload(s.handshake.Address)
	if server.Forwarding == ForwardingBungeeCord {
		handshakeAddress = forwardedAddress(s.handshake.Address, s.player.ClientIP, s.player.UUID)
	}

	handshake := &packets.Handshake{
		Protocol:  s.handshake.Protocol,
		Address:   handshakeAddress,
		Port:      s.handshake.Port,
		NextState: nextState,
	}
	if err := packets.WriteHandshake(raw, handshake); err != nil {
		_ = raw.Close()
		return nil, err
	}

	loginStart := packets.LoginStartPayload(s.player.Username, s.player.UUID, s.handshake.Protocol)
	if err := network.WriteFrame(raw, loginStart); err != nil {
		_ = raw.Close()
		return nil, err
	}

	return &backendConn{raw: raw, packets: packetConn, server: server}, nil
}

func (s *session) velocityResponse(server *Server, request *packets.LoginPluginRequest) ([]byte, error) {
	properties := make([]packets.ForwardedProperty, 0, len(s.properties))
	for _, property := range s.properties {
		properties = append(properties, packets.ForwardedProperty{
			Name:      property.Name,
			Value:     property.Value,
			Signature: property.Signature,
		})
	}

	data, err := packets.VelocityForwardingData(
		[]byte(server.ForwardingSecret),
		s.player.ClientIP,
		s.player.UUID,
		s.player.Username,
		properties,
	)
	if err != nil {
		return nil, err
	}
	return packets.LoginPluginResponsePayload(request.MessageID, true, data), nil
}

func (h *relayHub) emit(event relayEvent) {
	select {
	case h.events <- event:
	case <-h.done:
	}
}

func (h *relayHub) beginSwitch(target *Server) error {
	old := h.active.Swap(nil)
	if old != nil {
		h.activeGen.Store(0)
		old.close()
	}

	backend, err := h.session.dialBackend(target, 2)
	if err != nil {
		return err
	}
	backend.gen = h.nextGen.Add(1)

	ack := make(chan struct{})
	h.mu.Lock()
	h.switchBackend = backend
	h.switchClientReady = false
	h.switchClientAck = ack
	h.mu.Unlock()
	h.switchGen.Store(backend.gen)

	if h.protocol >= configStartProtocol {
		h.mode.Store(int32(modeSwitchModern))
	} else {
		h.mode.Store(int32(modeSwitchLegacy))
	}

	go h.runBackend(backend, true)

	if h.protocol >= configStartProtocol {
		id, ok := playStartConfigurationID(h.protocol)
		if !ok {
			backend.close()
			return errUnknownSwitchProtocol
		}
		if err := h.clientPackets.WritePacket(id, nil); err != nil {
			backend.close()
			return err
		}
	}

	return nil
}

func (h *relayHub) promote(backend *backendConn) {
	h.mu.Lock()
	h.switchBackend = nil
	h.switchClientReady = false
	h.switchClientAck = nil
	h.mu.Unlock()

	h.active.Store(backend)
	h.activeGen.Store(backend.gen)
	h.switchGen.Store(0)
	h.mode.Store(int32(modeNormal))

	s := h.session
	s.backendServer = backend.server
	s.backendRaw = backend.raw
	s.backendPackets = backend.packets
	s.manager.AttachBackend(s.entry.ID, backend.raw)
	s.manager.SetBackend(s.entry.ID, backend.server.Address())
	s.player.Backend = backend.server.Address()
	s.manager.SetPlayer(s.entry.ID, s.player)

	h.emit(relayEvent{kind: relayEventSwitchDone, gen: backend.gen})
}

func (h *relayHub) runClient() {
	buf := make([]byte, 0, 8192)

	for {
		frame, err := h.clientPackets.ReadWireFrame(buf)
		if err != nil {
			h.emit(relayEvent{kind: relayEventClientError, err: err})
			return
		}

		switch relayMode(h.mode.Load()) {
		case modeNormal:
			if active := h.active.Load(); active != nil {
				if err := h.writeClientFrameToBackend(active, frame); err != nil {
					h.emit(relayEvent{kind: relayEventClientError, err: err})
					return
				}
			}
		case modeSwitchLegacy:
			// The client stays in play; its packets are dropped during the switch.
		case modeSwitchModern:
			h.handleSwitchClientFrame(frame)
		}

		buf = frame[:0]
	}
}

func (h *relayHub) handleSwitchClientFrame(frame []byte) {
	h.mu.Lock()
	if h.switchBackend == nil || h.switchClientReady {
		h.mu.Unlock()
		return
	}
	ack := h.switchClientAck
	h.mu.Unlock()

	packet, err := h.clientPackets.DecodeWireFrame(frame)
	if err != nil {
		return
	}
	ackID, ok := playConfigAckID(h.protocol)
	if !ok || packet.ID != ackID {
		return
	}

	h.mu.Lock()
	if h.switchClientReady || h.switchBackend == nil {
		h.mu.Unlock()
		return
	}
	h.switchClientReady = true
	h.mu.Unlock()

	if ack != nil {
		close(ack)
	}
}

func (h *relayHub) runBackend(backend *backendConn, switching bool) {
	buf := make([]byte, 0, 8192)
	phase := phaseLogin

	for {
		frame, err := backend.packets.ReadWireFrame(buf)
		if err != nil {
			h.emit(relayEvent{kind: relayEventBackendError, gen: backend.gen, err: err})
			return
		}

		switch phase {
		case phaseLogin:
			packet, err := backend.packets.DecodeWireFrame(frame)
			if err != nil {
				h.emit(relayEvent{kind: relayEventBackendError, gen: backend.gen, err: err})
				return
			}

			switch {
			case packet.ID == loginCompressionID && h.protocol >= compressionMinProtocol:
				threshold, err := parseVarInt(packet.Data)
				if err != nil {
					h.emit(relayEvent{kind: relayEventBackendError, gen: backend.gen, err: err})
					return
				}
				if !switching {
					if err := h.writeBackendFrameToClient(backend, frame); err != nil {
						h.emit(relayEvent{kind: relayEventClientError, gen: backend.gen, err: err})
						return
					}
				}
				backend.packets.SetCompression(threshold)
				if !switching {
					h.clientPackets.SetCompression(threshold)
				}

			case packet.ID == loginPluginRequestID && h.protocol >= loginPluginMinProtocol:
				request, err := packets.ParseLoginPluginRequest(packet.Data)
				if err != nil {
					break
				}

				if request.Channel == "velocity:player_info" && backend.server.Forwarding == ForwardingVelocity {
					response, err := h.session.velocityResponse(backend.server, request)
					if err != nil {
						slog.Error("relay: velocity forwarding failed", "err", err)
						response = packets.LoginPluginResponsePayload(request.MessageID, false, nil)
					}
					if err := backend.packets.WritePacket(loginPluginResponseID, response); err != nil {
						h.emit(relayEvent{kind: relayEventBackendError, gen: backend.gen, err: err})
						return
					}
					break
				}

				if switching {
					response := packets.LoginPluginResponsePayload(request.MessageID, false, nil)
					if err := backend.packets.WritePacket(loginPluginResponseID, response); err != nil {
						h.emit(relayEvent{kind: relayEventBackendError, gen: backend.gen, err: err})
						return
					}
					break
				}

				if err := h.writeBackendFrameToClient(backend, frame); err != nil {
					h.emit(relayEvent{kind: relayEventClientError, gen: backend.gen, err: err})
					return
				}

			case packet.ID == loginSuccessID:
				if switching {
					if h.protocol >= configStartProtocol {
						if err := backend.packets.WritePacket(loginAckID, nil); err != nil {
							h.emit(relayEvent{kind: relayEventBackendError, gen: backend.gen, err: err})
							return
						}
						h.mu.Lock()
						ack := h.switchClientAck
						h.mu.Unlock()
						if ack != nil {
							select {
							case <-ack:
							case <-h.done:
								return
							}
						}
						h.promote(backend)
						phase = phaseForward
					} else {
						phase = phaseSwitchWaitPlay
					}
					break
				}

				if err := h.writeBackendFrameToClient(backend, frame); err != nil {
					h.emit(relayEvent{kind: relayEventClientError, gen: backend.gen, err: err})
					return
				}
				h.ready.Store(true)
				h.emit(relayEvent{kind: relayEventReady, gen: backend.gen})
				phase = phaseForward

			case packet.ID == loginDisconnectID:
				if !switching {
					_ = h.writeBackendFrameToClient(backend, frame)
				}
				h.emit(relayEvent{kind: relayEventBackendError, gen: backend.gen, err: errBackendDisconnected})
				return

			default:
				if !switching {
					if err := h.writeBackendFrameToClient(backend, frame); err != nil {
						h.emit(relayEvent{kind: relayEventClientError, gen: backend.gen, err: err})
						return
					}
				}
			}

		case phaseSwitchWaitPlay:
			if err := h.writeBackendFrameToClient(backend, frame); err != nil {
				h.emit(relayEvent{kind: relayEventClientError, gen: backend.gen, err: err})
				return
			}
			h.promote(backend)
			phase = phaseForward

		case phaseForward:
			if err := h.writeBackendFrameToClient(backend, frame); err != nil {
				h.emit(relayEvent{kind: relayEventClientError, gen: backend.gen, err: err})
				return
			}
		}

		buf = frame[:0]
	}
}

func (h *relayHub) writeClientFrameToBackend(backend *backendConn, frame []byte) error {
	if h.clientPackets.Compression() == backend.packets.Compression() {
		return backend.packets.WriteWireFrame(frame)
	}

	packet, err := h.clientPackets.DecodeWireFrame(frame)
	if err != nil {
		return err
	}
	return backend.packets.WriteRaw(packet.Raw)
}

func (h *relayHub) writeBackendFrameToClient(backend *backendConn, frame []byte) error {
	if backend.packets.Compression() == h.clientPackets.Compression() {
		return h.clientPackets.WriteWireFrame(frame)
	}

	packet, err := backend.packets.DecodeWireFrame(frame)
	if err != nil {
		return err
	}
	return h.clientPackets.WriteRaw(packet.Raw)
}

func parseVarInt(data []byte) (int, error) {
	return network.NewBufferFromBytes(data).ReadVarInt()
}
