package network

import (
	"bytes"
	"net"
	"testing"
)

func TestPacketConnRoundTripWithoutCompression(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()

	writer := NewPacketConn(left, 767)
	reader := NewPacketConn(right, 767)

	done := make(chan error, 1)
	go func() {
		done <- writer.WritePacket(0x10, []byte{1, 2, 3})
	}()

	packet, err := reader.ReadPacket()
	if err != nil {
		t.Fatalf("ReadPacket: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("WritePacket: %v", err)
	}
	if packet.ID != 0x10 || !bytes.Equal(packet.Data, []byte{1, 2, 3}) {
		t.Fatalf("packet = %+v", packet)
	}
}

func TestPacketConnRoundTripWithCompression(t *testing.T) {
	for _, threshold := range []int{0, 16, 256} {
		left, right := net.Pipe()
		writer := NewPacketConn(left, 767)
		reader := NewPacketConn(right, 767)
		writer.SetCompression(threshold)
		reader.SetCompression(threshold)

		payload := bytes.Repeat([]byte("compressible-"), 64)
		done := make(chan error, 1)
		go func() {
			done <- writer.WritePacket(0x02, payload)
		}()

		packet, err := reader.ReadPacket()
		if err != nil {
			t.Fatalf("threshold %d ReadPacket: %v", threshold, err)
		}
		if err := <-done; err != nil {
			t.Fatalf("threshold %d WritePacket: %v", threshold, err)
		}
		if packet.ID != 0x02 || !bytes.Equal(packet.Data, payload) {
			t.Fatalf("threshold %d packet mismatch", threshold)
		}
		left.Close()
		right.Close()
	}
}

func TestPacketConnWireFrameFastPath(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()

	writer := NewPacketConn(left, 767)
	reader := NewPacketConn(right, 767)
	writer.SetCompression(16)
	reader.SetCompression(16)

	go func() {
		_ = writer.WritePacket(0x05, bytes.Repeat([]byte{0x42}, 32))
	}()

	buf := make([]byte, 0, 256)
	frame, err := reader.ReadWireFrame(buf)
	if err != nil {
		t.Fatalf("ReadWireFrame: %v", err)
	}
	packet, err := reader.DecodeWireFrame(frame)
	if err != nil {
		t.Fatalf("DecodeWireFrame: %v", err)
	}
	if packet.ID != 0x05 || len(packet.Data) != 32 {
		t.Fatalf("packet = %+v", packet)
	}
}
