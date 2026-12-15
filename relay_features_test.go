package relay

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/xEcho1337/relay/internal/network"
	"github.com/xEcho1337/relay/internal/network/packets"
)

func startProxy(t *testing.T, options Options) (*Proxy, uint16) {
	t.Helper()
	proxy := New(options)
	go func() {
		_ = proxy.Bind(0)
	}()
	t.Cleanup(func() {
		_ = proxy.Stop()
	})
	return proxy, waitForPort(t, proxy)
}

func dialClient(t *testing.T, port uint16) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	t.Cleanup(func() {
		conn.Close()
	})
	return conn
}

func rawHandshakePayload(protocol int, address string, nextState int) []byte {
	var payload bytes.Buffer
	network.WriteVarInt(&payload, 0x00)
	network.WriteVarInt(&payload, protocol)
	network.WriteString(&payload, address)
	network.WriteUShort(&payload, 25565)
	network.WriteVarInt(&payload, nextState)
	return payload.Bytes()
}

func writeRawPacket(t *testing.T, conn net.Conn, id int, data []byte) {
	t.Helper()
	var payload bytes.Buffer
	network.WriteVarInt(&payload, id)
	payload.Write(data)
	if err := network.WriteFrame(conn, payload.Bytes()); err != nil {
		t.Fatalf("write packet %#x: %v", id, err)
	}
}

func readRawPacket(t *testing.T, conn net.Conn) (int, []byte) {
	t.Helper()
	id, data, err := readFrameID(conn)
	if err != nil {
		t.Fatalf("read packet: %v", err)
	}
	return id, data
}

func readFrameID(conn net.Conn) (int, []byte, error) {
	frame, _, err := network.ReadFrame(conn)
	if err != nil {
		return 0, nil, err
	}
	id, err := frame.ReadVarInt()
	if err != nil {
		return 0, nil, err
	}
	return id, frame.ReadRest(), nil
}

func loginSuccess47Data(username string) []byte {
	var data bytes.Buffer
	network.WriteString(&data, offlineUUID(username))
	network.WriteString(&data, username)
	return data.Bytes()
}

func joinGame47Data(entityID int32, dimension int8) []byte {
	var data bytes.Buffer
	var idBytes [4]byte
	binary.BigEndian.PutUint32(idBytes[:], uint32(entityID))
	data.Write(idBytes[:])
	data.WriteByte(0)
	data.WriteByte(byte(dimension))
	data.WriteByte(0)
	data.WriteByte(20)
	network.WriteString(&data, "default")
	network.WriteBool(&data, false)
	return data.Bytes()
}

func loginSuccess764Data(username string) []byte {
	uuid, _ := packets.ParseUUID(offlineUUID(username))
	var data bytes.Buffer
	data.Write(uuid[:])
	network.WriteString(&data, username)
	network.WriteVarInt(&data, 0)
	return data.Bytes()
}

func acceptBackend(t *testing.T) (net.Listener, chan net.Conn) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("backend listen: %v", err)
	}
	t.Cleanup(func() {
		listener.Close()
	})
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		accepted <- conn
	}()
	return listener, accepted
}

func backendPort(listener net.Listener) uint16 {
	return uint16(listener.Addr().(*net.TCPAddr).Port)
}

func waitForPlayer(t *testing.T, proxy *Proxy, username string) *Player {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if player := proxy.FindPlayer(username); player != nil {
			return player
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("player %q never appeared", username)
	return nil
}

func TestVelocityForwardingPluginResponse(t *testing.T) {
	backend, accepted := acceptBackend(t)
	secret := "velocity-secret"
	verified := make(chan error, 1)

	go func() {
		conn, ok := <-accepted
		if !ok {
			verified <- fmt.Errorf("no backend connection")
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

		if _, err := packets.ReadHandshake(conn); err != nil {
			verified <- fmt.Errorf("handshake: %w", err)
			return
		}
		if _, err := packets.ReadLoginStart(conn); err != nil {
			verified <- fmt.Errorf("login start: %w", err)
			return
		}

		var request bytes.Buffer
		network.WriteVarInt(&request, loginPluginRequestID)
		network.WriteVarInt(&request, 7)
		network.WriteString(&request, "velocity:player_info")
		request.WriteByte(4)
		if err := network.WriteFrame(conn, request.Bytes()); err != nil {
			verified <- err
			return
		}

		frame, _, err := network.ReadFrame(conn)
		if err != nil {
			verified <- fmt.Errorf("plugin response read: %w", err)
			return
		}
		id, err := frame.ReadVarInt()
		if err != nil || id != loginPluginResponseID {
			verified <- fmt.Errorf("response id = %d, err = %v", id, err)
			return
		}
		messageID, err := frame.ReadVarInt()
		if err != nil || messageID != 7 {
			verified <- fmt.Errorf("message id = %d, err = %v", messageID, err)
			return
		}
		success, err := frame.ReadBool()
		if err != nil || !success {
			verified <- fmt.Errorf("response success = %v, err = %v", success, err)
			return
		}
		forwarded := frame.ReadRest()
		if len(forwarded) < 32 {
			verified <- fmt.Errorf("forwarding data too short")
			return
		}
		signature, data := forwarded[:32], forwarded[32:]
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(data)
		if !hmac.Equal(signature, mac.Sum(nil)) {
			verified <- fmt.Errorf("invalid signature")
			return
		}

		buf := network.NewBufferFromBytes(data)
		version, err := buf.ReadVarInt()
		if err != nil || version != 1 {
			verified <- fmt.Errorf("version = %d, err = %v", version, err)
			return
		}
		address, err := buf.ReadString()
		if err != nil || address != "127.0.0.1" {
			verified <- fmt.Errorf("address = %q, err = %v", address, err)
			return
		}
		uuidBytes := buf.ReadRest()
		if len(uuidBytes) < 16 {
			verified <- fmt.Errorf("short forwarding data")
			return
		}
		var expectedUUID [16]byte
		expectedUUID, _ = packets.ParseUUID(offlineUUID("Alex"))
		if !bytes.Equal(uuidBytes[:16], expectedUUID[:]) {
			verified <- fmt.Errorf("uuid mismatch")
			return
		}
		rest := network.NewBufferFromBytes(uuidBytes[16:])
		username, err := rest.ReadString()
		if err != nil || username != "Alex" {
			verified <- fmt.Errorf("username = %q, err = %v", username, err)
			return
		}
		properties, err := rest.ReadVarInt()
		if err != nil || properties != 0 {
			verified <- fmt.Errorf("properties = %d, err = %v", properties, err)
			return
		}
		verified <- nil
	}()

	proxy, port := startProxy(t, Options{OnlineMode: false})
	server := NewBackendServer("velocity", "127.0.0.1", backendPort(backend), ForwardingVelocity)
	server.ForwardingSecret = secret
	proxy.RegisterServer(server)

	client := dialClient(t, port)
	if err := network.WriteFrame(client, rawHandshakePayload(767, "lobby", int(Login))); err != nil {
		t.Fatal(err)
	}
	if err := network.WriteFrame(client, packets.LoginStartPayload("Alex", offlineUUID("Alex"), 767)); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-verified:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("velocity forwarding request not received")
	}
}

func TestForwardPlayerLegacy(t *testing.T) {
	first, firstAccepted := acceptBackend(t)
	second, secondAccepted := acceptBackend(t)

	firstErr := make(chan error, 1)
	go func() {
		conn, ok := <-firstAccepted
		if !ok {
			firstErr <- fmt.Errorf("no first connection")
			return
		}
		defer conn.Close()
		if _, err := packets.ReadHandshake(conn); err != nil {
			firstErr <- err
			return
		}
		if _, err := packets.ReadLoginStart(conn); err != nil {
			firstErr <- err
			return
		}
		if err := writeFrameRaw(conn, 0x02, loginSuccess47Data("Steve")); err != nil {
			firstErr <- err
			return
		}
		if err := writeFrameRaw(conn, 0x01, joinGame47Data(100, 0)); err != nil {
			firstErr <- err
			return
		}
		buf := make([]byte, 1)
		_, _ = conn.Read(buf)
		firstErr <- nil
	}()

	secondHandshake := make(chan *packets.Handshake, 1)
	secondLogin := make(chan string, 1)
	secondReceived := make(chan int, 1)
	go func() {
		conn, ok := <-secondAccepted
		if !ok {
			return
		}
		defer conn.Close()
		hs, err := packets.ReadHandshake(conn)
		if err != nil {
			return
		}
		secondHandshake <- hs
		login, err := packets.ReadLoginStart(conn)
		if err != nil {
			return
		}
		secondLogin <- login.Username
		if err := writeFrameRaw(conn, 0x02, loginSuccess47Data("Steve")); err != nil {
			return
		}
		if err := writeFrameRaw(conn, 0x01, joinGame47Data(200, 0)); err != nil {
			return
		}
		if err := writeFrameRaw(conn, 0x02, []byte{0x00, 0x05, 'h', 'e', 'l', 'l', 'o'}); err != nil {
			return
		}
		// Wait for a packet relayed from the client.
		frame, _, err := network.ReadFrame(conn)
		if err != nil {
			return
		}
		id, _ := frame.ReadVarInt()
		secondReceived <- id
	}()

	proxy, port := startProxy(t, Options{OnlineMode: false})
	server1 := NewBackendServer("lobby", "127.0.0.1", backendPort(first), ForwardingNone)
	server2 := NewBackendServer("bedwars", "127.0.0.1", backendPort(second), ForwardingBungeeCord)
	proxy.RegisterServer(server1)
	proxy.RegisterServer(server2)

	client := dialClient(t, port)
	if err := network.WriteFrame(client, rawHandshakePayload(47, "lobby", int(Login))); err != nil {
		t.Fatal(err)
	}
	writeLoginStart(t, client, "Steve")

	if id, _ := readRawPacket(t, client); id != 0x02 {
		t.Fatalf("first packet id = %#x, want login success", id)
	}
	if id, _ := readRawPacket(t, client); id != 0x01 {
		t.Fatalf("second packet id = %#x, want join game", id)
	}

	player := waitForPlayer(t, proxy, "Steve")
	if !player.Forward(server2) {
		t.Fatal("Forward returned false")
	}

	if id, _ := readRawPacket(t, client); id != 0x01 {
		t.Fatalf("switch packet id = %#x, want join game", id)
	}

	hs := <-secondHandshake
	wantAddress := "lobby\x00127.0.0.1\x00" + offlineUUID("Steve")
	if hs.Address != wantAddress {
		t.Fatalf("second backend handshake address = %q, want %q", hs.Address, wantAddress)
	}
	if username := <-secondLogin; username != "Steve" {
		t.Fatalf("second backend username = %q", username)
	}

	if id, data := readRawPacket(t, client); id != 0x02 || !bytes.Contains(data, []byte("hello")) {
		t.Fatalf("relayed backend packet = %#x %q", id, data)
	}

	writeRawPacket(t, client, 0x03, []byte{0x01, 0x02})
	select {
	case id := <-secondReceived:
		if id != 0x03 {
			t.Fatalf("second backend received id = %#x, want 0x03", id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second backend did not receive client packet")
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		current := proxy.FindPlayer("Steve")
		if current != nil && current.Backend == server2.Address() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("player backend not updated: %+v", current)
		}
		time.Sleep(10 * time.Millisecond)
	}

	select {
	case err := <-firstErr:
		if err != nil {
			t.Fatal(err)
		}
	default:
	}
}

func writeFrameRaw(conn net.Conn, id int, data []byte) error {
	var payload bytes.Buffer
	network.WriteVarInt(&payload, id)
	payload.Write(data)
	return network.WriteFrame(conn, payload.Bytes())
}

func TestForwardPlayerModern(t *testing.T) {
	first, firstAccepted := acceptBackend(t)
	second, secondAccepted := acceptBackend(t)

	go func() {
		conn, ok := <-firstAccepted
		if !ok {
			return
		}
		defer conn.Close()
		if _, err := packets.ReadHandshake(conn); err != nil {
			return
		}
		if _, err := packets.ReadLoginStart(conn); err != nil {
			return
		}
		_ = writeFrameRaw(conn, loginSuccessID, loginSuccess764Data("Steve"))
		if id, _, err := readFrameID(conn); err != nil || id != loginAckID {
			return
		}
		_ = writeFrameRaw(conn, 0x00, []byte{0xAA})
		_ = writeFrameRaw(conn, configFinishID764, nil)
		if id, _, err := readFrameID(conn); err != nil || id != configFinishID764 {
			return
		}
		_ = writeFrameRaw(conn, 0x29, []byte{0xDE, 0xAD})
		_, _ = conn.Read(make([]byte, 1))
	}()

	secondPlay := make(chan []byte, 1)

	go func() {
		conn, ok := <-secondAccepted
		if !ok {
			return
		}
		defer conn.Close()
		if _, err := packets.ReadHandshake(conn); err != nil {
			return
		}
		if _, err := packets.ReadLoginStart(conn); err != nil {
			return
		}
		_ = writeFrameRaw(conn, loginSuccessID, loginSuccess764Data("Steve"))
		if id, _, err := readFrameID(conn); err != nil || id != loginAckID {
			return
		}
		_ = writeFrameRaw(conn, 0x00, []byte{0xBB})
		_ = writeFrameRaw(conn, configFinishID764, nil)
		if id, _, err := readFrameID(conn); err != nil || id != configFinishID764 {
			return
		}
		_ = writeFrameRaw(conn, 0x29, []byte{0xBE, 0xEF})
		_ = writeFrameRaw(conn, 0x00, []byte("after"))
		if frame, _, err := network.ReadFrame(conn); err == nil {
			id, _ := frame.ReadVarInt()
			secondPlay <- append([]byte{byte(id)}, frame.ReadRest()...)
		}
	}()

	proxy, port := startProxy(t, Options{OnlineMode: false})
	server1 := NewBackendServer("lobby", "127.0.0.1", backendPort(first), ForwardingNone)
	server2 := NewBackendServer("bedwars", "127.0.0.1", backendPort(second), ForwardingBungeeCord)
	proxy.RegisterServer(server1)
	proxy.RegisterServer(server2)

	client := dialClient(t, port)
	if err := network.WriteFrame(client, rawHandshakePayload(configStartProtocol, "lobby", int(Login))); err != nil {
		t.Fatal(err)
	}
	if err := network.WriteFrame(client, packets.LoginStartPayload("Steve", offlineUUID("Steve"), configStartProtocol)); err != nil {
		t.Fatal(err)
	}

	if id, _ := readRawPacket(t, client); id != loginSuccessID {
		t.Fatalf("login success id = %#x", id)
	}
	writeRawPacket(t, client, loginAckID, nil)

	if id, _ := readRawPacket(t, client); id != 0x00 {
		t.Fatalf("config packet id = %#x", id)
	}
	if id, _ := readRawPacket(t, client); id != configFinishID764 {
		t.Fatalf("finish config id = %#x", id)
	}
	writeRawPacket(t, client, configFinishID764, nil)

	if id, data := readRawPacket(t, client); id != 0x29 || !bytes.Equal(data, []byte{0xDE, 0xAD}) {
		t.Fatalf("play login = %#x %x", id, data)
	}

	player := waitForPlayer(t, proxy, "Steve")
	if !player.Forward(server2) {
		t.Fatal("Forward returned false")
	}

	if id, _ := readRawPacket(t, client); id != 0x65 {
		t.Fatalf("start configuration id = %#x", id)
	}
	writeRawPacket(t, client, 0x0B, nil)

	gotFinish := false
	for !gotFinish {
		id, _ := readRawPacket(t, client)
		if id == 0x00 {
			continue
		}
		if id != configFinishID764 {
			t.Fatalf("unexpected switch config packet id = %#x", id)
		}
		gotFinish = true
	}
	writeRawPacket(t, client, configFinishID764, nil)

	if id, data := readRawPacket(t, client); id != 0x29 || !bytes.Equal(data, []byte{0xBE, 0xEF}) {
		t.Fatalf("second play login = %#x %x", id, data)
	}
	if id, data := readRawPacket(t, client); id != 0x00 || !bytes.Equal(data, []byte("after")) {
		t.Fatalf("relayed play packet = %#x %q", id, data)
	}

	writeRawPacket(t, client, 0x00, []byte("move"))
	select {
	case got := <-secondPlay:
		if len(got) == 0 || got[0] != 0x00 || !bytes.Equal(got[1:], []byte("move")) {
			t.Fatalf("second backend got %x", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second backend did not receive client packet")
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		current := proxy.FindPlayer("Steve")
		if current != nil && current.Backend == server2.Address() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("player backend not updated: %+v", current)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const (
	configFinishID764 = 0x02
)

func TestForwardPlayerTranscodesCompression(t *testing.T) {
	first, firstAccepted := acceptBackend(t)
	second, secondAccepted := acceptBackend(t)

	go func() {
		conn, ok := <-firstAccepted
		if !ok {
			return
		}
		defer conn.Close()
		if _, err := packets.ReadHandshake(conn); err != nil {
			return
		}
		if _, err := packets.ReadLoginStart(conn); err != nil {
			return
		}
		var compression bytes.Buffer
		network.WriteVarInt(&compression, loginCompressionID)
		network.WriteVarInt(&compression, 32)
		_ = network.WriteFrame(conn, compression.Bytes())

		writer := network.NewPacketConn(conn, 47)
		writer.SetCompression(32)
		_ = writer.WritePacket(loginSuccessID, loginSuccess47Data("Steve"))
		_ = writer.WritePacket(0x01, joinGame47Data(1, 0))

		for {
			if _, err := writer.ReadPacket(); err != nil {
				return
			}
		}
	}()

	secondGot := make(chan struct{}, 1)

	go func() {
		conn, ok := <-secondAccepted
		if !ok {
			return
		}
		defer conn.Close()
		if _, err := packets.ReadHandshake(conn); err != nil {
			return
		}
		if _, err := packets.ReadLoginStart(conn); err != nil {
			return
		}
		_ = writeFrameRaw(conn, loginSuccessID, loginSuccess47Data("Steve"))
		_ = writeFrameRaw(conn, 0x01, joinGame47Data(2, 0))
		_ = writeFrameRaw(conn, 0x03, []byte{0x09})

		reader := network.NewPacketConn(conn, 47)
		packet, err := reader.ReadPacket()
		if err != nil || packet.ID != 0x02 || !bytes.Contains(packet.Data, []byte("hi")) {
			return
		}
		secondGot <- struct{}{}
		for {
			if _, err := reader.ReadPacket(); err != nil {
				return
			}
		}
	}()

	proxy, port := startProxy(t, Options{OnlineMode: false})
	server1 := NewBackendServer("lobby", "127.0.0.1", backendPort(first), ForwardingNone)
	server2 := NewBackendServer("bedwars", "127.0.0.1", backendPort(second), ForwardingBungeeCord)
	proxy.RegisterServer(server1)
	proxy.RegisterServer(server2)

	client := dialClient(t, port)
	if err := network.WriteFrame(client, rawHandshakePayload(47, "lobby", int(Login))); err != nil {
		t.Fatal(err)
	}
	writeLoginStart(t, client, "Steve")

	clientPackets := network.NewPacketConn(client, 47)
	packet, err := clientPackets.ReadPacket()
	if err != nil || packet.ID != loginCompressionID {
		t.Fatalf("set compression = %+v, err = %v", packet, err)
	}
	buf := network.NewBufferFromBytes(packet.Data)
	threshold, err := buf.ReadVarInt()
	if err != nil {
		t.Fatal(err)
	}
	clientPackets.SetCompression(threshold)

	if packet, err = clientPackets.ReadPacket(); err != nil || packet.ID != loginSuccessID {
		t.Fatalf("login success = %+v, err = %v", packet, err)
	}
	if packet, err = clientPackets.ReadPacket(); err != nil || packet.ID != 0x01 {
		t.Fatalf("join game = %+v, err = %v", packet, err)
	}

	player := waitForPlayer(t, proxy, "Steve")
	if !player.Forward(server2) {
		t.Fatal("Forward returned false")
	}

	if packet, err = clientPackets.ReadPacket(); err != nil || packet.ID != 0x01 {
		t.Fatalf("switched join game = %+v, err = %v", packet, err)
	}
	if packet, err = clientPackets.ReadPacket(); err != nil || packet.ID != 0x03 || len(packet.Data) != 1 {
		t.Fatalf("switched backend packet = %+v, err = %v", packet, err)
	}

	if err := clientPackets.WritePacket(0x02, []byte("hi")); err != nil {
		t.Fatal(err)
	}

	select {
	case <-secondGot:
	case <-time.After(3 * time.Second):
		t.Fatal("second backend did not receive transcoded client packet")
	}
}

func TestCompressionAndKick(t *testing.T) {
	backend, accepted := acceptBackend(t)
	backendPackets := make(chan struct{}, 1)

	go func() {
		conn, ok := <-accepted
		if !ok {
			return
		}
		defer conn.Close()
		if _, err := packets.ReadHandshake(conn); err != nil {
			return
		}
		if _, err := packets.ReadLoginStart(conn); err != nil {
			return
		}
		var compression bytes.Buffer
		network.WriteVarInt(&compression, loginCompressionID)
		network.WriteVarInt(&compression, 32)
		_ = network.WriteFrame(conn, compression.Bytes())

		writer := network.NewPacketConn(conn, 47)
		writer.SetCompression(32)
		_ = writer.WritePacket(loginSuccessID, loginSuccess47Data("Steve"))
		_ = writer.WritePacket(0x01, joinGame47Data(1, 0))
		_ = writer.WritePacket(0x02, []byte{0x00, 0x05, 'h', 'e', 'l', 'l', 'o'})

		notified := false
		for {
			packet, err := writer.ReadPacket()
			if err != nil {
				return
			}
			if !notified && packet.ID == 0x03 && bytes.Equal(packet.Data, []byte("move")) {
				notified = true
				backendPackets <- struct{}{}
			}
		}
	}()

	proxy, port := startProxy(t, Options{OnlineMode: false})
	server := NewBackendServer("lobby", "127.0.0.1", backendPort(backend), ForwardingNone)
	proxy.RegisterServer(server)

	client := dialClient(t, port)
	if err := network.WriteFrame(client, rawHandshakePayload(47, "lobby", int(Login))); err != nil {
		t.Fatal(err)
	}
	writeLoginStart(t, client, "Steve")

	clientPackets := network.NewPacketConn(client, 47)
	packet, err := clientPackets.ReadPacket()
	if err != nil {
		t.Fatalf("read set compression: %v", err)
	}
	if packet.ID != loginCompressionID {
		t.Fatalf("first packet = %#x, want set compression", packet.ID)
	}
	buf := network.NewBufferFromBytes(packet.Data)
	value, err := buf.ReadVarInt()
	if err != nil || value != 32 {
		t.Fatalf("threshold = %d, err = %v", value, err)
	}
	clientPackets.SetCompression(32)

	if packet, err = clientPackets.ReadPacket(); err != nil || packet.ID != loginSuccessID {
		t.Fatalf("login success = %+v, err = %v", packet, err)
	}
	if packet, err = clientPackets.ReadPacket(); err != nil || packet.ID != 0x01 {
		t.Fatalf("join game = %+v, err = %v", packet, err)
	}
	if packet, err = clientPackets.ReadPacket(); err != nil || packet.ID != 0x02 || !bytes.Contains(packet.Data, []byte("hello")) {
		t.Fatalf("chat = %+v, err = %v", packet, err)
	}

	if err := clientPackets.WritePacket(0x03, []byte("move")); err != nil {
		t.Fatal(err)
	}

	select {
	case <-backendPackets:
	case <-time.After(3 * time.Second):
		t.Fatal("backend did not receive compressed client packet")
	}

	player := waitForPlayer(t, proxy, "Steve")
	if !player.Kick("bye") {
		t.Fatal("Kick returned false")
	}

	packet, err = clientPackets.ReadPacket()
	if err != nil {
		t.Fatalf("read kick: %v", err)
	}
	if packet.ID != 0x40 || !bytes.Contains(packet.Data, []byte("bye")) {
		t.Fatalf("kick packet = %#x %q", packet.ID, packet.Data)
	}
}
