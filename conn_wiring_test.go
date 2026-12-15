package relay

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/xEcho1337/relay/internal/network"
	"github.com/xEcho1337/relay/internal/network/packets"
)

func loopback(t *testing.T) (client, server net.Conn, cleanup func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		accepted <- c
	}()
	client, err = net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	select {
	case server = <-accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("accept timed out")
	}
	return client, server, func() {
		client.Close()
		server.Close()
		ln.Close()
	}
}

func writeLoginStart(t *testing.T, w io.Writer, username string) {
	t.Helper()
	var payload bytes.Buffer
	network.WriteVarInt(&payload, 0x00)
	network.WriteString(&payload, username)
	if err := network.WriteFrame(w, payload.Bytes()); err != nil {
		t.Fatalf("write login start: %v", err)
	}
}

func readPacket(t *testing.T, r io.Reader) (int, []byte) {
	t.Helper()
	b, raw, err := network.ReadFrame(r)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}
	id, err := b.ReadVarInt()
	if err != nil {
		t.Fatalf("read id: %v", err)
	}
	return id, raw
}

func wiringOptions(bus *Bus, resolve func(string) (*Server, error), config Options) runtimeOptions {
	config.OnlineMode = false
	return newRuntimeOptions(config, bus, resolve)
}

func serveOnce(t *testing.T, manager *connectionManager, srv net.Conn, opts runtimeOptions) chan struct{} {
	t.Helper()
	done := make(chan struct{})
	session := newSession(manager, srv, opts)
	go func() {
		defer close(done)
		session.run()
	}()
	return done
}

func TestHandshakeEmitStatus(t *testing.T) {
	bus := NewBus()
	var seen []HandshakeEvent
	bus.Handshake.Subscribe(func(e HandshakeEvent) (Decision, string) {
		seen = append(seen, e)
		return Allow, ""
	})
	var disconnects []DisconnectEvent
	bus.Disconnect.Subscribe(func(e DisconnectEvent) {
		disconnects = append(disconnects, e)
	})

	manager := newConnectionManager()
	client, srv, cleanup := loopback(t)
	defer cleanup()

	opts := wiringOptions(bus, func(string) (*Server, error) {
		return nil, fmt.Errorf("no backend")
	}, Options{})
	done := serveOnce(t, manager, srv, opts)

	if err := packets.WriteHandshake(client, &packets.Handshake{
		Protocol: 767, Address: "lobby", Port: 25565, NextState: 1,
	}); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	<-done

	if len(seen) != 1 {
		t.Fatalf("handshake events = %d, want 1", len(seen))
	}
	e := seen[0]
	if e.Host != "lobby" || e.Protocol != 767 || e.Port != 25565 || e.NextState != Status {
		t.Fatalf("handshake event = %+v, fields wrong", e)
	}
	if e.ClientIP != "127.0.0.1" || e.ConnectionID == 0 {
		t.Fatalf("handshake event = %+v, peer fields wrong", e)
	}
	if len(disconnects) != 0 {
		t.Fatalf("disconnect events = %d, want none (no username known)", len(disconnects))
	}
	if n := manager.Count(); n != 0 {
		t.Fatalf("tracked connections = %d, want 0", n)
	}
}

func TestLoginDeny(t *testing.T) {
	bus := NewBus()
	bus.Login.SubscribeMutating(func(e *LoginEvent) (Decision, any) {
		if e.Username != "Steve" || e.Backend == nil || e.Backend.Address() != "127.0.0.1:25566" {
			t.Errorf("login event = %+v, fields wrong", e)
		}
		return Deny, "go away"
	})
	var disconnects []DisconnectEvent
	bus.Disconnect.Subscribe(func(e DisconnectEvent) {
		disconnects = append(disconnects, e)
	})

	manager := newConnectionManager()
	client, srv, cleanup := loopback(t)
	defer cleanup()

	opts := wiringOptions(bus, func(string) (*Server, error) {
		return NewBackendServer("lobby", "127.0.0.1", 25566, ForwardingNone), nil
	}, Options{})
	done := serveOnce(t, manager, srv, opts)

	if err := packets.WriteHandshake(client, &packets.Handshake{
		Protocol: 767, Address: "lobby", Port: 25565, NextState: 2,
	}); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	writeLoginStart(t, client, "Steve")

	id, raw := readPacket(t, client)
	if id != 0x00 {
		t.Fatalf("kick id = %#x, want login disconnect 0x00", id)
	}
	if !strings.Contains(string(raw), "go away") {
		t.Fatalf("kick payload missing reason: %q", raw)
	}
	<-done

	if len(disconnects) != 1 {
		t.Fatalf("disconnect events = %d, want 1", len(disconnects))
	}
	d := disconnects[0]
	if d.Username != "Steve" || d.Reason != "go away" || d.UUID != offlineUUID("Steve") {
		t.Fatalf("disconnect event = %+v, fields wrong", d)
	}
	if n := manager.Count(); n != 0 {
		t.Fatalf("tracked connections = %d, want 0", n)
	}
}

func TestLoginOverrideBackend(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("backend listen: %v", err)
	}
	defer backend.Close()
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = io.Copy(io.Discard, c)
				c.Close()
			}()
		}
	}()

	override := NewBackendServer("override", "127.0.0.1", uint16(backend.Addr().(*net.TCPAddr).Port), ForwardingNone)

	bus := NewBus()
	bus.Login.SubscribeMutating(func(e *LoginEvent) (Decision, any) {
		e.Backend = override
		return OverrideBackend, e.Backend
	})

	manager := newConnectionManager()
	client, srv, cleanup := loopback(t)
	defer cleanup()

	opts := wiringOptions(bus, func(string) (*Server, error) {
		return NewBackendServer("unreachable", "127.0.0.1", 1, ForwardingNone), nil
	}, Options{})
	done := serveOnce(t, manager, srv, opts)

	if err := packets.WriteHandshake(client, &packets.Handshake{
		Protocol: 767, Address: "lobby", Port: 25565, NextState: 2,
	}); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	writeLoginStart(t, client, "Alex")

	deadline := time.Now().Add(3 * time.Second)
	for {
		relayed := false
		for _, c := range manager.List() {
			if c.Backend == backend.Addr().String() && c.State == StatePlay && c.HasPlayer {
				relayed = true
			}
		}
		if relayed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("override backend never recorded in play state")
		}
		time.Sleep(20 * time.Millisecond)
	}

	client.Close()
	<-done
	if n := manager.Count(); n != 0 {
		t.Fatalf("tracked connections = %d, want 0", n)
	}
}

func TestLoginForwardsBungeePayload(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("backend listen: %v", err)
	}
	defer backend.Close()

	type forwarded struct {
		address string
		err     error
	}
	result := make(chan forwarded, 1)
	go func() {
		c, err := backend.Accept()
		if err != nil {
			result <- forwarded{err: err}
			return
		}
		defer c.Close()
		hs, err := packets.ReadHandshake(c)
		if err != nil {
			result <- forwarded{err: err}
			return
		}
		result <- forwarded{address: hs.Address}
	}()

	bus := NewBus()
	manager := newConnectionManager()
	client, srv, cleanup := loopback(t)
	defer cleanup()

	opts := wiringOptions(bus, func(string) (*Server, error) {
		server := NewBackendServer("backend", "127.0.0.1", uint16(backend.Addr().(*net.TCPAddr).Port), ForwardingBungeeCord)
		return server, nil
	}, Options{})
	done := serveOnce(t, manager, srv, opts)

	if err := packets.WriteHandshake(client, &packets.Handshake{
		Protocol: 767, Address: "lobby\x00forged", Port: 25565, NextState: 2,
	}); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	writeLoginStart(t, client, "Alex")

	select {
	case got := <-result:
		if got.err != nil {
			t.Fatalf("backend handshake: %v", got.err)
		}
		want := "lobby\x00127.0.0.1\x00" + offlineUUID("Alex")
		if got.address != want {
			t.Fatalf("forwarded address = %q, want %q", got.address, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("backend did not receive the forwarded handshake")
	}

	client.Close()
	<-done
}
