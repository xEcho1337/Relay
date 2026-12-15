package relay

import (
	"log/slog"
	"net"
	"time"

	"github.com/xEcho1337/relay/internal/network/packets"
)

// newSession registers the connection synchronously so Proxy.Stop always sees
// accepted sessions, even when their goroutine has not started yet.
func newSession(manager *connectionManager, client net.Conn, opts runtimeOptions) *session {
	session := &session{
		manager: manager,
		client:  client,
		opts:    opts,
	}
	session.entry = manager.Add(session.remoteAddr())
	manager.Attach(session.entry.ID, client)
	return session
}

// session owns the mutable state of one connection. Each phase either advances
// the state or returns false to abort the session.
type session struct {
	manager *connectionManager
	client  net.Conn
	opts    runtimeOptions

	entry           Connection
	handshake       *packets.Handshake
	login           *packets.LoginStart
	player          Player
	backend         string
	backendOverride string

	discUsername string
	discUUID     string
	discReason   string
}

func (s *session) run() {
	defer s.finish()

	if !s.readHandshake() {
		return
	}
	if !s.emitHandshake() {
		return
	}

	switch HandshakeNextState(s.handshake.NextState) {
	case Status:
		s.clearReadDeadline()
		s.forward()
	case Login, Transfer:
		if !s.readLogin() {
			return
		}
		if !s.authenticate() {
			return
		}
		if !s.emitLogin() {
			return
		}
		s.clearReadDeadline()
		s.forward()
	default:
		slog.Warn("relay: unknown handshake next state",
			"addr", s.remoteAddr(), "next", s.handshake.NextState)
	}
}

// finish emits the disconnect event and releases the tracked session.
func (s *session) finish() {
	if s.discUsername != "" && s.opts.bus != nil {
		event := DisconnectEvent{
			ConnectionID: s.entry.ID,
			Username:     s.discUsername,
			UUID:         s.discUUID,
			Reason:       s.discReason,
		}
		s.opts.bus.Disconnect.EmitMutating(&event)
	}

	_ = s.client.Close()
	s.manager.Remove(s.entry.ID)
}

func (s *session) readHandshake() bool {
	if !s.setReadDeadline(s.opts.HandshakeTimeout) {
		return false
	}

	handshake, err := packets.ReadHandshake(s.client)
	if err != nil {
		slog.Error("relay: handshake failed", "addr", s.remoteAddr(), "err", err)
		return false
	}

	s.handshake = handshake
	s.manager.SetProtocol(s.entry.ID, handshake.Protocol)
	s.manager.SetState(s.entry.ID, connStateFor(HandshakeNextState(handshake.NextState)))

	slog.Info("relay: handshake",
		"addr", s.remoteAddr(), "host", handshake.Address, "port", handshake.Port,
		"protocol", handshake.Protocol, "next", handshake.NextState)
	return true
}

func (s *session) emitHandshake() bool {
	if s.opts.bus == nil {
		return true
	}

	event := HandshakeEvent{
		ConnectionID: s.entry.ID,
		Protocol:     uint32(s.handshake.Protocol),
		Host:         s.handshake.Address,
		Port:         s.handshake.Port,
		NextState:    HandshakeNextState(s.handshake.NextState),
		ClientIP:     clientIP(s.client),
	}

	decision, payload := s.opts.bus.Handshake.EmitMutating(&event)
	switch decision {
	case Deny:
		s.deny(payload)
		return false
	case OverrideBackend:
		s.backendOverride = payload
	}
	return true
}

func (s *session) readLogin() bool {
	if !s.setReadDeadline(s.opts.HandshakeTimeout) {
		return false
	}

	login, err := packets.ReadLoginStart(s.client)
	if err != nil {
		slog.Error("relay: login start failed", "addr", s.remoteAddr(), "err", err)
		return false
	}

	s.login = login
	s.discUsername = login.Username
	slog.Info("relay: login start", "addr", s.remoteAddr(), "username", login.Username)
	return true
}

func (s *session) authenticate() bool {
	playerUUID := offlineUUID(s.login.Username)

	if s.opts.OnlineMode {
		encrypted, verifiedUUID, ok := s.authenticateOnline()
		if !ok {
			return false
		}
		s.client = encrypted
		// The relay and Kick must write through the encrypted connection.
		s.manager.Attach(s.entry.ID, s.client)
		playerUUID = verifiedUUID
	}

	s.player = Player{
		Username:    s.login.Username,
		UUID:        playerUUID,
		ClientIP:    clientIP(s.client),
		ConnectedAt: uint64(time.Now().UnixMilli()),
	}
	s.manager.SetPlayer(s.entry.ID, s.player)
	s.discUUID = playerUUID
	return true
}

func (s *session) emitLogin() bool {
	defaultBackend, err := s.
	defaultBackend, err := s.opts.backendFor(s.handshake.Address)
	if err != nil {
		slog.Error("relay: no backend for host", "host", s.handshake.Address, "err", err)
		_ = writeMiniDisconnect(s.client, s.opts.Messages.NoServersConfigured)
		return false
	}

	backend := defaultBackend
	if s.backendOverride != "" {
		backend = s.backendOverride
	}

	oldUsername := s.login.Username
	oldUUID := s.player.UUID
	event := LoginEvent{
		ConnectionID: s.entry.ID,
		Username:     oldUsername,
		UUID:         oldUUID,
		Backend:      backend,
	}

	if s.opts.bus != nil {
		decision, payload := s.opts.bus.Login.EmitMutating(&event)
		switch decision {
		case Deny:
			s.discReason = payload
			s.deny(payload)
			return false
		case OverrideBackend:
			if payload != "" {
				event.Backend = payload
			}
		}
	}

	// A handler may have renamed the player without providing a new UUID.
	if event.Username != oldUsername && event.ChangedFields()&LoginUUID == 0 && event.UUID == oldUUID {
		event.UUID = offlineUUID(event.Username)
	}
	if event.Backend == nil {
		event.Backend = backend
	}

	s.login.Username = event.Username
	s.login.Raw = packets.EncodeLoginStart(event.Username)
	s.player = Player{
		Username:    event.Username,
		UUID:        event.UUID,
		Backend:     event.Backend,
		ClientIP:    clientIP(s.client),
		ConnectedAt: uint64(time.Now().UnixMilli()),
	}
	if !s.manager.SetPlayer(s.entry.ID, s.player) {
		slog.Warn("relay: login handler produced an invalid player",
			"username", s.player.Username, "uuid", s.player.UUID)
		return false
	}
	s.discUsername = event.Username
	s.discUUID = event.UUID
	s.backend = event.Backend

	slog.Info("relay: login accepted", "username", event.Username, "backend", event.Backend)
	return true
}

func (s *session) forward() {
	backendAddr := s.backend
	if s.backendOverride != "" {
		backendAddr = s.backendOverride
	}
	if backendAddr == "" {
		resolved, err := s.opts.backendFor(s.handshake.Address)
		if err != nil {
			slog.Error("relay: no backend for host", "host", s.handshake.Address, "err", err)
			if s.login != nil {
				_ = writeMiniDisconnect(s.client, s.opts.Messages.NoServersConfigured)
			}
			return
		}
		backendAddr = resolved
	}

	s.manager.SetBackend(s.entry.ID, backendAddr)

	backend, err := net.DialTimeout("tcp", backendAddr, s.opts.BackendTimeout)
	if err != nil {
		slog.Error("relay: dial backend", "backend", backendAddr, "err", err)
		if s.login != nil {
			_ = writeMiniDisconnect(s.client, s.opts.Messages.ServerOffline)
		}
		return
	}
	defer backend.Close()

	if err := s.writeBackend(backend); err != nil {
		slog.Error("relay: forward backend", "backend", backendAddr, "err", err)
		return
	}

	if s.login != nil {
		s.manager.SetState(s.entry.ID, StatePlay)
	}

	if !s.manager.Attach(s.entry.ID, s.client) {
		slog.Error("relay: session is no longer tracked", "id", s.entry.ID)
		return
	}
	if !s.manager.AttachBackend(s.entry.ID, backend) {
		slog.Error("relay: backend is no longer tracked", "id", s.entry.ID)
		return
	}

	if err := relay(s.manager, s.entry.ID, s.client, backend, s.opts.IdleTimeout); err != nil {
		slog.Debug("relay: session ended", "backend", backendAddr, "err", err)
	}
}

// writeBackend sends the client handshake and, for login sessions, the login
// start packet to the backend.
func (s *session) writeBackend(backend net.Conn) error {
	handshake := s.handshake

	if s.opts.IPForwarding && s.login != nil {
		// Only the host portion belongs in the BungeeCord forwarding field.
		// The client controls handshake.Address and may otherwise inject
		// additional NUL-delimited fields into the backend handshake.
		forwarded := &packets.Handshake{
			Protocol:  handshake.Protocol,
			Address:   forwardedAddress(handshake.Address, clientIP(s.client), s.player.UUID),
			Port:      handshake.Port,
			NextState: handshake.NextState,
		}
		if err := packets.WriteHandshake(backend, forwarded); err != nil {
			return err
		}
	} else if _, err := backend.Write(handshake.Raw); err != nil {
		return err
	}

	if s.login != nil {
		if _, err := backend.Write(s.login.Raw); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) deny(reason string) {
	state := StateHandshake
	protocol := 0
	if s.handshake != nil {
		state = connStateFor(HandshakeNextState(s.handshake.NextState))
		protocol = s.handshake.Protocol
	}

	if _, err := packets.WriteDisconnect(s.client, state, protocol, reason); err != nil {
		slog.Debug("relay: deny failed", "addr", s.remoteAddr(), "err", err)
		return
	}
	slog.Info("relay: connection denied", "addr", s.remoteAddr(), "reason", reason)
}

func (s *session) setReadDeadline(timeout time.Duration) bool {
	if timeout <= 0 {
		return true
	}
	if err := s.client.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		slog.Error("relay: set read deadline", "addr", s.remoteAddr(), "err", err)
		return false
	}
	return true
}

func (s *session) clearReadDeadline() {
	_ = s.client.SetReadDeadline(time.Time{})
}

func (s *session) remoteAddr() string {
	if s.client == nil || s.client.RemoteAddr() == nil {
		return ""
	}
	return s.client.RemoteAddr().String()
}

func connStateFor(next HandshakeNextState) ConnState {
	switch next {
	case Status:
		return StateStatus
	case Login:
		return StateLogin
	case Transfer:
		return StateTransfer
	default:
		return StateHandshake
	}
}
