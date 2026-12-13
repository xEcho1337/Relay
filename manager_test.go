package relay

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

type fakeAddr struct{}

func (fakeAddr) Network() string { return "fake" }
func (fakeAddr) String() string  { return "fake" }

type fakeConn struct {
	bytes.Buffer
	closed bool
}

func (c *fakeConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (c *fakeConn) Close() error                     { c.closed = true; return nil }
func (c *fakeConn) LocalAddr() net.Addr              { return fakeAddr{} }
func (c *fakeConn) RemoteAddr() net.Addr             { return fakeAddr{} }
func (c *fakeConn) SetDeadline(time.Time) error      { return nil }
func (c *fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *fakeConn) SetWriteDeadline(time.Time) error { return nil }

func TestKickWritesDisconnect(t *testing.T) {
	manager := newConnectionManager()
	entry := manager.Add("127.0.0.1:1")
	manager.SetProtocol(entry.ID, 47)
	manager.SetState(entry.ID, StatePlay)
	if !manager.SetPlayer(entry.ID, Player{Username: "Steve", UUID: "uuid-1"}) {
		t.Fatal("SetPlayer = false")
	}

	conn := &fakeConn{}
	if !manager.Attach(entry.ID, conn) {
		t.Fatal("Attach = false")
	}

	if !manager.Kick("uuid-1", `{"text":"bye"}`) {
		t.Fatal("Kick = false, want true")
	}
	if !conn.closed {
		t.Fatal("connection was not closed")
	}
	if conn.Len() == 0 {
		t.Fatal("no disconnect packet was written")
	}

	if manager.Kick("uuid-1", `{"text":"again"}`) {
		t.Fatal("second Kick = true, want false")
	}
}

func TestKickRequiresPlayerAndGracefulState(t *testing.T) {
	manager := newConnectionManager()
	entry := manager.Add("127.0.0.1:1")
	conn := &fakeConn{}
	if !manager.Attach(entry.ID, conn) {
		t.Fatal("Attach = false")
	}

	if manager.Kick("uuid-1", `{"text":"bye"}`) {
		t.Fatal("Kick without player = true, want false")
	}

	if !manager.SetPlayer(entry.ID, Player{Username: "Steve", UUID: "uuid-1"}) {
		t.Fatal("SetPlayer = false")
	}
	if manager.Kick("uuid-1", `{"text":"bye"}`) {
		t.Fatal("Kick during handshake = true, want false")
	}
	if conn.closed {
		t.Fatal("connection was closed during handshake")
	}
}

func TestKickMissingConnection(t *testing.T) {
	manager := newConnectionManager()
	entry := manager.Add("127.0.0.1:1")
	manager.SetProtocol(entry.ID, 47)
	manager.SetState(entry.ID, StatePlay)
	manager.SetPlayer(entry.ID, Player{Username: "Steve", UUID: "uuid-1"})

	if manager.Kick("uuid-1", `{"text":"bye"}`) {
		t.Fatal("Kick without live connection = true, want false")
	}
}

func TestFindByNameAndUUID(t *testing.T) {
	manager := newConnectionManager()
	entry := manager.Add("127.0.0.1:1")
	manager.SetPlayer(entry.ID, Player{Username: "Steve", UUID: "uuid-1"})

	byName, ok := manager.FindByName("Steve")
	if !ok || byName.ID != entry.ID {
		t.Fatalf("FindByName = (%v, %v)", byName.ID, ok)
	}
	byUUID, ok := manager.FindByUUID("uuid-1")
	if !ok || byUUID.ID != entry.ID {
		t.Fatalf("FindByUUID = (%v, %v)", byUUID.ID, ok)
	}

	if _, ok := manager.FindByName("Alex"); ok {
		t.Fatal("FindByName for unknown player = true")
	}
	if _, ok := manager.FindByUUID("missing"); ok {
		t.Fatal("FindByUUID for unknown player = true")
	}
}
