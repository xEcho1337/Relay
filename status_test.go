package relay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/xEcho1337/relay/internal/network"
)

func writeStatusHandshake(t *testing.T, conn net.Conn) {
	t.Helper()
	var payload bytes.Buffer
	network.WriteVarInt(&payload, 0x00)
	network.WriteVarInt(&payload, 767)
	network.WriteString(&payload, "lobby.example")
	network.WriteUShort(&payload, 25565)
	network.WriteVarInt(&payload, int(Status))
	if err := network.WriteFrame(conn, payload.Bytes()); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
}

func TestStatusLocalResponseAndPing(t *testing.T) {
	proxy := New(Options{
		OnlineMode: false,
		Status: &ServerStatus{
			VersionName:        "Relay Test",
			Protocol:           767,
			Motd:               "<green>Hello</green>",
			MaxPlayers:         42,
			OnlinePlayers:      3,
			Sample:             []StatusPlayer{{Name: "Steve", UUID: "uuid-1"}},
			Favicon:            "data:image/png;base64,AAAA",
			EnforcesSecureChat: true,
		},
	})

	go func() {
		_ = proxy.Bind(0)
	}()
	defer proxy.Stop()

	port := waitForPort(t, proxy)
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	writeStatusHandshake(t, conn)
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	var request bytes.Buffer
	network.WriteVarInt(&request, 0x00)
	if err := network.WriteFrame(conn, request.Bytes()); err != nil {
		t.Fatal(err)
	}

	frame, _, err := network.ReadFrame(conn)
	if err != nil {
		t.Fatalf("read status response: %v", err)
	}
	id, err := frame.ReadVarInt()
	if err != nil || id != 0x00 {
		t.Fatalf("status id = %d, err = %v", id, err)
	}
	raw, err := frame.ReadString()
	if err != nil {
		t.Fatal(err)
	}

	var response struct {
		Version struct {
			Name     string `json:"name"`
			Protocol int    `json:"protocol"`
		} `json:"version"`
		Players struct {
			Max    int            `json:"max"`
			Online int            `json:"online"`
			Sample []StatusPlayer `json:"sample"`
		} `json:"players"`
		Description        map[string]any `json:"description"`
		Favicon            string         `json:"favicon"`
		EnforcesSecureChat bool           `json:"enforcesSecureChat"`
	}
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatalf("status json: %v (%s)", err, raw)
	}
	if response.Version.Name != "Relay Test" || response.Version.Protocol != 767 {
		t.Fatalf("version = %+v", response.Version)
	}
	if response.Players.Max != 42 || response.Players.Online != 3 || len(response.Players.Sample) != 1 {
		t.Fatalf("players = %+v", response.Players)
	}
	if !strings.Contains(raw, "Hello") {
		t.Fatalf("description missing motd: %s", raw)
	}
	if response.Favicon != "data:image/png;base64,AAAA" || !response.EnforcesSecureChat {
		t.Fatalf("response = %+v", response)
	}

	var ping bytes.Buffer
	network.WriteVarInt(&ping, 0x01)
	network.WriteLong(&ping, 123456789)
	if err := network.WriteFrame(conn, ping.Bytes()); err != nil {
		t.Fatal(err)
	}

	pong, _, err := network.ReadFrame(conn)
	if err != nil {
		t.Fatalf("read pong: %v", err)
	}
	pongID, err := pong.ReadVarInt()
	if err != nil || pongID != 0x01 {
		t.Fatalf("pong id = %d, err = %v", pongID, err)
	}
	timestamp, err := pong.ReadLong()
	if err != nil || timestamp != 123456789 {
		t.Fatalf("pong timestamp = %d, err = %v", timestamp, err)
	}
}

func TestStatusProviderOverridesOptions(t *testing.T) {
	proxy := New(Options{
		OnlineMode: false,
		Status: &ServerStatus{
			Motd:       "static",
			MaxPlayers: 1,
		},
	})
	proxy.SetStatusProvider(func(request StatusRequest) *ServerStatus {
		if request.Host != "dynamic.example" {
			t.Errorf("host = %q", request.Host)
		}
		return &ServerStatus{
			Motd:       "dynamic",
			MaxPlayers: 7,
		}
	})

	status := proxy.statusFor(StatusRequest{Host: "dynamic.example", Protocol: 767})
	if status == nil || status.MaxPlayers != 7 || status.Motd != "dynamic" {
		t.Fatalf("status = %+v", status)
	}
}
