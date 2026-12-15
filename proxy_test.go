package relay

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/xEcho1337/fable/component"
)

func TestOnLoginCanModifyEvent(t *testing.T) {
	proxy := New()
	proxy.OnLogin(func(event *LoginEvent) {
		event.Username = "Steve"
	})

	event := LoginEvent{Username: "Alex"}
	decision, payload := proxy.Events.Login.EmitMutating(&event)
	if decision != Allow {
		t.Fatalf("decision = %v, want Allow", decision)
	}
	if payload != "" {
		t.Fatalf("payload = %q, want empty", payload)
	}
	if event.Username != "Steve" {
		t.Fatalf("Username = %q, want Steve", event.Username)
	}
}

func TestOnLoginCanDeny(t *testing.T) {
	proxy := New()
	proxy.OnLogin(func(event *LoginEvent) {
		event.Deny(component.Text("not allowed"))
	})

	event := LoginEvent{Username: "Alex"}
	decision, payload := proxy.Events.Login.EmitMutating(&event)
	if decision != Deny {
		t.Fatalf("decision = %v, want Deny", decision)
	}
	if payload != `{"text":"not allowed"}` {
		t.Fatalf("payload = %q", payload)
	}
}

func TestOnHandshakeCanOverrideBackend(t *testing.T) {
	proxy := New()
	server := NewBackendServer("lobby", "127.0.0.1", 25566, ForwardingNone)
	proxy.OnHandshake(func(event *HandshakeEvent) {
		event.SetBackend(server)
	})

	event := HandshakeEvent{Host: "example.org"}
	decision, payload := proxy.Events.Handshake.EmitMutating(&event)
	if decision != OverrideBackend {
		t.Fatalf("decision = %v, want OverrideBackend", decision)
	}
	if payload != server {
		t.Fatalf("payload = %v, want backend server", payload)
	}
}

func TestOnLoginCanChangeBackend(t *testing.T) {
	proxy := New()
	server := NewBackendServer("bedwars", "127.0.0.1", 25567, ForwardingNone)
	proxy.OnLogin(func(event *LoginEvent) {
		event.Backend = server
	})

	event := LoginEvent{Username: "Alex"}
	decision, _ := proxy.Events.Login.EmitMutating(&event)
	if decision != Allow {
		t.Fatalf("decision = %v, want Allow", decision)
	}
	if event.Backend != server {
		t.Fatalf("Backend = %v, want changed server", event.Backend)
	}
}

func TestOnLoginUnsubscribe(t *testing.T) {
	proxy := New()
	handler := proxy.OnLogin(func(event *LoginEvent) {
		event.Username = "Steve"
	})
	handler.Unsubscribe()

	event := LoginEvent{Username: "Alex"}
	proxy.Events.Login.EmitMutating(&event)
	if event.Username != "Alex" {
		t.Fatalf("Username = %q, want Alex", event.Username)
	}
}

func TestHandlersRunInRegistrationOrder(t *testing.T) {
	proxy := New()
	var calls []string

	proxy.Events.Login.Subscribe(func(event LoginEvent) {
		calls = append(calls, "normal")
	})
	proxy.OnLogin(func(event *LoginEvent) {
		calls = append(calls, "mutating")
	})
	proxy.Events.Login.Subscribe(func(event LoginEvent) {
		calls = append(calls, "normal-2")
	})

	event := LoginEvent{Username: "Alex"}
	proxy.Events.Login.EmitMutating(&event)

	want := []string{"normal", "mutating", "normal-2"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}

func TestProxiesHaveIsolatedState(t *testing.T) {
	first := New()
	second := New()

	if first.connections == second.connections {
		t.Fatal("proxies share the same connection manager")
	}
	if first.Servers == second.Servers {
		t.Fatal("proxies share the same server manager")
	}

	first.OnLogin(func(event *LoginEvent) {
		event.Username = "Steve"
	})

	event := LoginEvent{Username: "Alex"}
	second.Events.Login.EmitMutating(&event)
	if event.Username != "Alex" {
		t.Fatalf("second proxy ran first proxy's handler: Username = %q", event.Username)
	}

	first.connections.Add("127.0.0.1:1")
	if got := second.connections.Count(); got != 0 {
		t.Fatalf("second proxy connection count = %d, want 0", got)
	}
}

func TestNewUsesDefaultOptions(t *testing.T) {
	options := New().Options()

	if !options.OnlineMode {
		t.Fatal("OnlineMode = false, want true")
	}
	if options.Messages.NoServersConfigured == "" {
		t.Fatal("default messages are empty")
	}
	if options.HandshakeTimeout <= 0 || options.BackendTimeout <= 0 || options.IdleTimeout <= 0 {
		t.Fatalf("default timeouts = %+v", options)
	}
}

func TestNewAcceptsCustomOptions(t *testing.T) {
	proxy := New(Options{OnlineMode: false})
	options := proxy.Options()

	if options.OnlineMode {
		t.Fatal("OnlineMode = true, want false")
	}
	if options.Messages.NoServersConfigured == "" {
		t.Fatal("empty messages were not normalized")
	}
	if options.HandshakeTimeout <= 0 {
		t.Fatal("zero timeout was not normalized")
	}
}

func TestFindPlayerMissing(t *testing.T) {
	proxy := New()

	if proxy.FindPlayer("missing") != nil {
		t.Fatal("FindPlayer for unknown identifier returned a player")
	}
	if proxy.FindPlayer("") != nil {
		t.Fatal("FindPlayer with empty identifier returned a player")
	}
	if players := proxy.Players(); len(players) != 0 {
		t.Fatalf("Players() = %v, want empty", players)
	}
}

type kickAddr struct{}

func (kickAddr) Network() string { return "fake" }
func (kickAddr) String() string  { return "fake" }

type kickConn struct {
	bytes.Buffer
	closed bool
}

func (c *kickConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (c *kickConn) Close() error                     { c.closed = true; return nil }
func (c *kickConn) LocalAddr() net.Addr              { return kickAddr{} }
func (c *kickConn) RemoteAddr() net.Addr             { return kickAddr{} }
func (c *kickConn) SetDeadline(time.Time) error      { return nil }
func (c *kickConn) SetReadDeadline(time.Time) error  { return nil }
func (c *kickConn) SetWriteDeadline(time.Time) error { return nil }

func TestFindPlayerByNameAndUUID(t *testing.T) {
	proxy := New()
	entry := proxy.connections.Add("127.0.0.1:1")
	proxy.connections.SetProtocol(entry.ID, 47)
	proxy.connections.SetState(entry.ID, StatePlay)
	proxy.connections.SetPlayer(entry.ID, Player{Username: "Steve", UUID: "uuid-1"})

	conn := &kickConn{}
	if !proxy.connections.Attach(entry.ID, conn) {
		t.Fatal("Attach = false")
	}

	byName := proxy.FindPlayer("Steve")
	if byName == nil {
		t.Fatal("FindPlayer by name = nil")
	}
	if byName.UUID != "uuid-1" {
		t.Fatalf("UUID = %q, want uuid-1", byName.UUID)
	}

	byUUID := proxy.FindPlayer("uuid-1")
	if byUUID == nil {
		t.Fatal("FindPlayer by UUID = nil")
	}
	if byUUID.Username != "Steve" {
		t.Fatalf("Username = %q, want Steve", byUUID.Username)
	}

	players := proxy.Players()
	if len(players) != 1 || players[0].Username != "Steve" {
		t.Fatalf("Players() = %v", players)
	}

	connections := proxy.Connections()
	if len(connections) != 1 || connections[0].ID != entry.ID {
		t.Fatalf("Connections() = %v", connections)
	}

	if !byName.Kick("bye") {
		t.Fatal("Kick = false, want true")
	}
	if !conn.closed {
		t.Fatal("connection was not closed")
	}
	if conn.Len() == 0 {
		t.Fatal("no disconnect packet was written")
	}
}

func TestStalePlayerHandleCannotKickReconnect(t *testing.T) {
	proxy := New()
	uuid := "uuid-1"

	first := proxy.connections.Add("127.0.0.1:1")
	proxy.connections.SetProtocol(first.ID, 47)
	proxy.connections.SetState(first.ID, StatePlay)
	proxy.connections.SetPlayer(first.ID, Player{Username: "Steve", UUID: uuid})
	if !proxy.connections.Attach(first.ID, &kickConn{}) {
		t.Fatal("Attach first = false")
	}

	stale := proxy.FindPlayer(uuid)
	if stale == nil {
		t.Fatal("FindPlayer = nil")
	}
	proxy.connections.Remove(first.ID)

	second := proxy.connections.Add("127.0.0.1:2")
	proxy.connections.SetProtocol(second.ID, 47)
	proxy.connections.SetState(second.ID, StatePlay)
	proxy.connections.SetPlayer(second.ID, Player{Username: "Steve", UUID: uuid})
	fresh := &kickConn{}
	if !proxy.connections.Attach(second.ID, fresh) {
		t.Fatal("Attach second = false")
	}

	if stale.Kick("bye") {
		t.Fatal("stale handle kicked the reconnected session")
	}
	if fresh.closed {
		t.Fatal("reconnected session was closed by a stale handle")
	}

	if player := proxy.FindPlayer(uuid); player == nil || !player.Kick("bye") {
		t.Fatal("fresh handle did not kick the reconnected session")
	}
	if !fresh.closed {
		t.Fatal("reconnected session was not closed by the fresh handle")
	}
}

func TestStopIsGraceful(t *testing.T) {
	proxy := New()

	result := make(chan error, 1)
	go func() {
		result <- proxy.Bind(0)
	}()

	port := waitForPort(t, proxy)
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	if err := proxy.Stop(); err != nil {
		t.Fatalf("Stop() = %v", err)
	}

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("Bind() = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Bind did not return after Stop")
	}

	if port := proxy.Port(); port != 0 {
		t.Fatalf("Port() = %d after Stop, want 0", port)
	}

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("session connection is still open after Stop")
	}
}

func TestPlayerKickOnNil(t *testing.T) {
	var player *Player
	if player.Kick("bye") {
		t.Fatal("nil player Kick = true, want false")
	}
}

func waitForPort(t *testing.T, proxy *Proxy) uint16 {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if port := proxy.Port(); port != 0 {
			return port
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("proxy did not bind a port")
	return 0
}
