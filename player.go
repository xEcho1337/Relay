package relay

import (
	"errors"
	"sort"

	"github.com/xEcho1337/fable/component"
)

// Bounds used for player validation.
const (
	MaxUsernameLen = 16
	MaxHostLen     = 253
	MaxReasonLen   = 256
)

// Player is a connected player. Players returned by FindPlayer and Players are
// bound to their live session, so Kick disconnects that specific connection
// and Forward switches it to another backend.
type Player struct {
	Username    string
	UUID        string
	Backend     string
	ClientIP    string
	ConnectedAt uint64

	kick    func(reason string) bool
	forward func(server *Server) bool
}

// Kick disconnects the player. reason is MiniMessage text. It reports whether
// the action was performed. Players not bound to a live connection return
// false.
func (p *Player) Kick(reason string) bool {
	if p == nil || p.kick == nil {
		return false
	}

	return p.kick(reason)
}

// Forward switches the player to another backend server. It reports whether
// the request was accepted. Players not bound to a live connection or a nil
// server return false.
func (p *Player) Forward(server *Server) bool {
	if p == nil || p.forward == nil || server == nil {
		return false
	}

	return p.forward(server)
}

// Validate checks the mandatory player fields.
func (p *Player) Validate() error {
	if p == nil {
		return errors.New("relay: nil player")
	}

	if len(p.Username) == 0 || len(p.Username) > MaxUsernameLen {
		return errors.New("relay: invalid username length")
	}

	if p.UUID == "" {
		return errors.New("relay: empty UUID")
	}

	return nil
}

// FindPlayer returns the connected player matching the given UUID or username,
// or nil when no player matches. The UUID is checked first.
func (p *Proxy) FindPlayer(identifier string) *Player {
	if p == nil || p.connections == nil || identifier == "" {
		return nil
	}

	c, ok := p.connections.FindByUUID(identifier)
	if !ok {
		c, ok = p.connections.FindByName(identifier)
	}
	if !ok {
		return nil
	}

	player := p.bindPlayer(c)
	return &player
}

// Connections returns a snapshot of the sessions tracked by the proxy, sorted
// by connection ID.
func (p *Proxy) Connections() []Connection {
	if p == nil || p.connections == nil {
		return nil
	}

	connections := p.connections.List()
	sort.Slice(connections, func(i, j int) bool {
		return connections[i].ID < connections[j].ID
	})
	return connections
}

// Players returns a snapshot of the connected players sorted by username.
func (p *Proxy) Players() []Player {
	if p == nil || p.connections == nil {
		return nil
	}

	connections := p.connections.List()
	players := make([]Player, 0, len(connections))
	for _, connection := range connections {
		if connection.HasPlayer {
			players = append(players, p.bindPlayer(connection))
		}
	}

	sort.Slice(players, func(i, j int) bool {
		return players[i].Username < players[j].Username
	})
	return players
}

// bindPlayer binds the player to the connection ID instead of its UUID. A
// stale handle therefore cannot kick a reconnected session that happens to
// reuse the same UUID.
func (p *Proxy) bindPlayer(connection Connection) Player {
	id := connection.ID
	connection.Player.kick = func(reason string) bool {
		return p.kickPlayer(id, reason)
	}
	connection.Player.forward = func(server *Server) bool {
		return p.forwardPlayer(id, server)
	}
	return connection.Player
}

func (p *Proxy) forwardPlayer(id uint64, server *Server) bool {
	if p == nil || p.connections == nil || id == 0 || server == nil {
		return false
	}

	return p.connections.Forward(id, server)
}

func (p *Proxy) kickPlayer(id uint64, reason string) bool {
	if p == nil || p.connections == nil || id == 0 || len(reason) > MaxReasonLen {
		return false
	}

	raw, err := component.Marshal(component.ParseMiniMessage(reason))
	if err != nil {
		return false
	}

	return p.connections.KickID(id, string(raw))
}
