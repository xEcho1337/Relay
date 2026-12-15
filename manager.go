package relay

import (
	"io"
	"net"
	"sync"
	"time"

	"github.com/xEcho1337/relay/internal/network"
	"github.com/xEcho1337/relay/internal/network/packets"
)

// Connection is the metadata of one accepted session. It is also the single
// source of truth for the player attached to that session.
type Connection struct {
	ID          uint64
	RemoteAddr  string
	Protocol    int
	State       ConnState
	Player      Player
	HasPlayer   bool
	Backend     string
	ConnectedAt uint64
}

// liveConn is the network side of a tracked connection. The mutex serializes
// writes to conn so a Kick cannot interleave with relay traffic.
type liveConn struct {
	conn    net.Conn
	packets *network.PacketConn
	backend net.Conn
	forward func(*Server) bool
	mu      sync.Mutex
}

// connectionManager tracks sessions for one proxy. It is safe for concurrent
// use.
type connectionManager struct {
	mu     sync.RWMutex
	byID   map[uint64]Connection
	live   map[uint64]*liveConn
	nextID uint64
}

func newConnectionManager() *connectionManager {
	return &connectionManager{
		byID: make(map[uint64]Connection),
		live: make(map[uint64]*liveConn),
	}
}

func (m *connectionManager) Add(remoteAddr string) Connection {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.nextID++
	c := Connection{
		ID:          m.nextID,
		RemoteAddr:  remoteAddr,
		State:       StateHandshake,
		ConnectedAt: uint64(time.Now().UnixMilli()),
	}
	m.byID[c.ID] = c
	return c
}

func (m *connectionManager) Get(id uint64) (Connection, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	c, ok := m.byID[id]
	return c, ok
}

func (m *connectionManager) SetProtocol(id uint64, protocol int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	c, ok := m.byID[id]
	if !ok {
		return false
	}

	c.Protocol = protocol
	m.byID[id] = c
	return true
}

func (m *connectionManager) SetState(id uint64, s ConnState) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	c, ok := m.byID[id]
	if !ok {
		return false
	}

	c.State = s
	m.byID[id] = c
	return true
}

func (m *connectionManager) SetPlayer(id uint64, p Player) bool {
	if err := p.Validate(); err != nil {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	c, ok := m.byID[id]
	if !ok {
		return false
	}

	c.Player = p
	c.HasPlayer = true
	m.byID[id] = c
	return true
}

func (m *connectionManager) SetBackend(id uint64, backend string) bool {
	if backend == "" {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	c, ok := m.byID[id]
	if !ok {
		return false
	}

	c.Backend = backend
	m.byID[id] = c
	return true
}

func (m *connectionManager) Remove(id uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.live, id)
	if _, ok := m.byID[id]; !ok {
		return false
	}

	delete(m.byID, id)
	return true
}

// FindByUUID returns the newest connection owned by the player with the given
// UUID.
func (m *connectionManager) FindByUUID(uuid string) (Connection, bool) {
	if uuid == "" {
		return Connection{}, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	return findConnection(m.byID, func(c Connection) bool {
		return c.HasPlayer && c.Player.UUID == uuid
	})
}

// FindByName returns the newest connection owned by the player with the given
// username.
func (m *connectionManager) FindByName(username string) (Connection, bool) {
	if username == "" {
		return Connection{}, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	return findConnection(m.byID, func(c Connection) bool {
		return c.HasPlayer && c.Player.Username == username
	})
}

func findConnection(connections map[uint64]Connection, match func(Connection) bool) (Connection, bool) {
	var found Connection
	ok := false
	for _, c := range connections {
		if !match(c) {
			continue
		}
		if !ok || c.ID > found.ID {
			found = c
			ok = true
		}
	}
	return found, ok
}

// Players returns a snapshot of the players attached to tracked sessions.
func (m *connectionManager) Players() []Player {
	m.mu.RLock()
	defer m.mu.RUnlock()

	players := make([]Player, 0)
	for _, c := range m.byID {
		if c.HasPlayer {
			players = append(players, c.Player)
		}
	}
	return players
}

// Attach binds the network connection to a tracked session so it can be
// written to and kicked from another goroutine.
func (m *connectionManager) Attach(id uint64, conn net.Conn) bool {
	if conn == nil {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	tracked, ok := m.live[id]
	if !ok {
		if _, exists := m.byID[id]; !exists {
			return false
		}
		tracked = &liveConn{}
		m.live[id] = tracked
	}

	tracked.mu.Lock()
	tracked.conn = conn
	tracked.mu.Unlock()
	return true
}

// AttachPackets records the packet connection of a session so Kick can write
// compressed disconnect packets.
func (m *connectionManager) AttachPackets(id uint64, packets *network.PacketConn) bool {
	if packets == nil {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	tracked, ok := m.live[id]
	if !ok {
		if _, exists := m.byID[id]; !exists {
			return false
		}
		tracked = &liveConn{}
		m.live[id] = tracked
	}

	tracked.mu.Lock()
	tracked.packets = packets
	tracked.mu.Unlock()
	return true
}

// SetForwarder binds the server switch callback of a tracked session.
func (m *connectionManager) SetForwarder(id uint64, forward func(*Server) bool) bool {
	m.mu.RLock()
	live := m.live[id]
	m.mu.RUnlock()

	if live == nil {
		return false
	}

	live.mu.Lock()
	live.forward = forward
	live.mu.Unlock()
	return true
}

// Forward asks the tracked session with the given id to switch to server.
func (m *connectionManager) Forward(id uint64, server *Server) bool {
	if server == nil {
		return false
	}

	m.mu.RLock()
	live := m.live[id]
	m.mu.RUnlock()

	if live == nil {
		return false
	}

	live.mu.Lock()
	forward := live.forward
	live.mu.Unlock()
	if forward == nil {
		return false
	}
	return forward(server)
}

// AttachBackend records the backend socket of a session so Stop can close it
// together with the client connection.
func (m *connectionManager) AttachBackend(id uint64, backend net.Conn) bool {
	if backend == nil {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	tracked, ok := m.live[id]
	if !ok {
		return false
	}

	tracked.mu.Lock()
	tracked.backend = backend
	tracked.mu.Unlock()
	return true
}

// Writer returns a writer that serializes access to the tracked connection.
// The boolean is false when the session has no live connection.
func (m *connectionManager) Writer(id uint64) (io.Writer, bool) {
	m.mu.RLock()
	live := m.live[id]
	m.mu.RUnlock()

	if live == nil {
		return nil, false
	}
	return &lockedWriter{live: live}, true
}

type lockedWriter struct {
	live *liveConn
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.live.mu.Lock()
	defer w.live.mu.Unlock()

	if w.live.conn == nil {
		return 0, net.ErrClosed
	}
	return w.live.conn.Write(p)
}

// Kick disconnects the player with the given UUID. reason must be an encoded
// chat component. It reports whether a disconnect packet was written.
func (m *connectionManager) Kick(uuid, reason string) bool {
	c, ok := m.FindByUUID(uuid)
	if !ok {
		return false
	}
	return m.KickID(c.ID, reason)
}

// KickID disconnects the tracked connection with the given ID.
func (m *connectionManager) KickID(id uint64, reason string) bool {
	m.mu.RLock()
	c, ok := m.byID[id]
	live := m.live[id]
	m.mu.RUnlock()

	if !ok || live == nil || !c.State.GracefulDisconnect() {
		return false
	}

	live.mu.Lock()
	defer live.mu.Unlock()

	if live.conn == nil {
		return false
	}

	if live.packets != nil {
		payload, err := packets.DisconnectPayload(c.State, c.Protocol, reason)
		if err != nil {
			return false
		}
		if err := live.packets.WriteRaw(payload); err != nil {
			return false
		}
		_ = live.conn.Close()
		live.conn = nil
		live.packets = nil
		return true
	}

	written, err := packets.WriteDisconnect(live.conn, c.State, c.Protocol, reason)
	if err != nil || !written {
		return false
	}
	_ = live.conn.Close()
	live.conn = nil
	return true
}

// CloseAll closes every live connection and reports how many were closed. It
// is used by Proxy.Stop to tear down active sessions.
func (m *connectionManager) CloseAll() int {
	m.mu.Lock()
	live := make([]*liveConn, 0, len(m.live))
	for _, connection := range m.live {
		live = append(live, connection)
	}
	m.mu.Unlock()

	closed := 0
	for _, connection := range live {
		connection.mu.Lock()
		if connection.conn != nil {
			_ = connection.conn.Close()
			connection.conn = nil
			closed++
		}
		if connection.backend != nil {
			_ = connection.backend.Close()
			connection.backend = nil
		}
		connection.mu.Unlock()
	}
	return closed
}

func (m *connectionManager) List() []Connection {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Connection, 0, len(m.byID))
	for _, c := range m.byID {
		out = append(out, c)
	}
	return out
}

func (m *connectionManager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.byID)
}

func (m *connectionManager) CountInState(s ConnState) int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	n := 0
	for _, c := range m.byID {
		if c.State == s {
			n++
		}
	}
	return n
}
