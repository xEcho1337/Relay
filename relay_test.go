package relay

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/xEcho1337/relay/internal/network/packets"
)

func TestRelayForwardsBackendData(t *testing.T) {
	backendListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backendListener.Close()

	payload := []byte("backend-data")
	go func() {
		conn, err := backendListener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write(payload)
	}()

	backendPort := uint16(backendListener.Addr().(*net.TCPAddr).Port)
	proxy := New(Options{OnlineMode: false})
	proxy.RegisterServer(NewBackendServer("test", "127.0.0.1", backendPort, ForwardingNone))

	go func() {
		_ = proxy.Bind(0)
	}()
	defer proxy.Stop()

	port := waitForPort(t, proxy)
	client, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if err := packets.WriteHandshake(client, &packets.Handshake{
		Protocol:  47,
		Address:   "test",
		Port:      25565,
		NextState: int(Status),
	}); err != nil {
		t.Fatal(err)
	}

	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(client, got); err != nil {
		t.Fatalf("read backend data: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("relayed data = %q, want %q", got, payload)
	}
}

func TestRelayRejectsUnattachedConnection(t *testing.T) {
	manager := newConnectionManager()
	entry := manager.Add("127.0.0.1:1")

	client, backend := net.Pipe()
	defer client.Close()
	defer backend.Close()

	if err := relay(manager, entry.ID, client, backend, 0); err == nil {
		t.Fatal("relay without Attach = nil error, want error")
	}
}

func TestCloseAllClosesLiveConnections(t *testing.T) {
	manager := newConnectionManager()
	entry := manager.Add("127.0.0.1:1")

	conn := &fakeConn{}
	if !manager.Attach(entry.ID, conn) {
		t.Fatal("Attach = false")
	}

	if closed := manager.CloseAll(); closed != 1 {
		t.Fatalf("CloseAll() = %d, want 1", closed)
	}
	if !conn.closed {
		t.Fatal("live connection was not closed")
	}
	if closed := manager.CloseAll(); closed != 0 {
		t.Fatalf("second CloseAll() = %d, want 0", closed)
	}
}
