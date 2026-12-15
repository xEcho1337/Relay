package network

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
)

const maxUncompressedLength = 2 << 20

// Packet is one decoded Minecraft packet. Raw is the uncompressed payload used
// on the wire before compression, including the packet id.
type Packet struct {
	ID   int
	Data []byte
	Raw  []byte
}

// PacketConn reads and writes protocol packets on a connection, handling
// optional compression on top of whatever transport conn provides.
type PacketConn struct {
	conn        net.Conn
	reader      *bufio.Reader
	protocol    int
	compression atomic.Int32
	rmu         sync.Mutex
	wmu         sync.Mutex
	writeBuf    []byte
}

// NewPacketConn wraps conn with packet framing. Compression starts disabled.
func NewPacketConn(conn net.Conn, protocol int) *PacketConn {
	c := &PacketConn{
		conn:     conn,
		reader:   bufio.NewReaderSize(conn, 8192),
		protocol: protocol,
	}
	c.compression.Store(-1)
	return c
}

// SetCompression enables compression with the given threshold. A negative
// threshold disables it.
func (c *PacketConn) SetCompression(threshold int) {
	if threshold < 0 {
		threshold = -1
	}
	c.compression.Store(int32(threshold))
}

// Compression returns the current compression threshold, or -1 when disabled.
func (c *PacketConn) Compression() int {
	return int(c.compression.Load())
}

// Protocol returns the protocol version bound to the connection.
func (c *PacketConn) Protocol() int {
	return c.protocol
}

// Conn returns the underlying connection.
func (c *PacketConn) Conn() net.Conn {
	return c.conn
}

// ReadWireFrame reads the next raw framed packet into buf, including the
// length prefix. The returned slice aliases buf and is invalidated by the next
// read.
func (c *PacketConn) ReadWireFrame(buf []byte) ([]byte, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.readWireFrameLocked(buf)
}

func (c *PacketConn) readWireFrameLocked(buf []byte) ([]byte, error) {
	buf = buf[:0]

	length := 0
	shift := 0
	complete := false
	for i := 0; i < 5; i++ {
		b, err := c.reader.ReadByte()
		if err != nil {
			return nil, err
		}
		buf = append(buf, b)
		length |= int(b&0x7F) << shift
		shift += 7
		if b&0x80 == 0 {
			complete = true
			break
		}
	}
	if !complete {
		return nil, fmt.Errorf("varint too long")
	}
	if length < 0 || length > MaxPacketLength {
		return nil, fmt.Errorf("invalid packet length: %d", length)
	}

	start := len(buf)
	if cap(buf) < start+length {
		grown := make([]byte, start+length)
		copy(grown, buf)
		buf = grown
	} else {
		buf = buf[:start+length]
	}
	if _, err := io.ReadFull(c.reader, buf[start:]); err != nil {
		return nil, err
	}
	return buf, nil
}

// DecodeWireFrame decodes a raw framed packet using the current compression
// settings. The returned packet is a new allocation and does not alias frame.
func (c *PacketConn) DecodeWireFrame(frame []byte) (*Packet, error) {
	body, err := frameBody(frame)
	if err != nil {
		return nil, err
	}

	payload := body
	if c.Compression() >= 0 {
		payload, err = decompressBody(body)
		if err != nil {
			return nil, err
		}
	}

	if len(payload) == 0 {
		return nil, fmt.Errorf("empty packet")
	}

	b := NewBufferFromBytes(payload)
	id, err := b.ReadVarInt()
	if err != nil {
		return nil, fmt.Errorf("packet id: %w", err)
	}

	return &Packet{ID: id, Data: b.ReadRest(), Raw: payload}, nil
}

func frameBody(frame []byte) ([]byte, error) {
	length := 0
	shift := 0
	for i := 0; i < 5; i++ {
		if i >= len(frame) {
			return nil, io.ErrUnexpectedEOF
		}
		b := frame[i]
		length |= int(b&0x7F) << shift
		shift += 7
		if b&0x80 == 0 {
			body := frame[i+1:]
			if len(body) != length {
				return nil, fmt.Errorf("frame length %d, body %d", length, len(body))
			}
			return body, nil
		}
	}
	return nil, fmt.Errorf("varint too long")
}

func decompressBody(body []byte) ([]byte, error) {
	b := NewBufferFromBytes(body)
	dataLength, err := b.ReadVarInt()
	if err != nil {
		return nil, fmt.Errorf("data length: %w", err)
	}
	if dataLength < 0 || dataLength > maxUncompressedLength {
		return nil, fmt.Errorf("invalid uncompressed length: %d", dataLength)
	}

	rest := b.ReadRest()
	if dataLength == 0 {
		return rest, nil
	}

	reader, err := zlib.NewReader(bytes.NewReader(rest))
	if err != nil {
		return nil, fmt.Errorf("zlib: %w", err)
	}
	defer reader.Close()

	payload, err := io.ReadAll(io.LimitReader(reader, int64(maxUncompressedLength)+1))
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	if len(payload) != dataLength {
		return nil, fmt.Errorf("decompressed length %d, want %d", len(payload), dataLength)
	}
	return payload, nil
}

// ReadPacket reads and decompresses the next packet.
func (c *PacketConn) ReadPacket() (*Packet, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()

	frame, err := c.readWireFrameLocked(nil)
	if err != nil {
		return nil, err
	}

	body, err := frameBody(frame)
	if err != nil {
		return nil, err
	}

	payload := body
	if c.Compression() >= 0 {
		payload, err = decompressBody(body)
		if err != nil {
			return nil, err
		}
	}

	if len(payload) == 0 {
		return nil, fmt.Errorf("empty packet")
	}

	b := NewBufferFromBytes(payload)
	id, err := b.ReadVarInt()
	if err != nil {
		return nil, fmt.Errorf("packet id: %w", err)
	}

	return &Packet{ID: id, Data: b.ReadRest(), Raw: payload}, nil
}

// WritePacket writes a packet with the given id and payload.
func (c *PacketConn) WritePacket(id int, data []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()

	c.writeBuf = c.writeBuf[:0]
	WriteVarIntBytes(&c.writeBuf, id)
	c.writeBuf = append(c.writeBuf, data...)
	return c.writePayloadLocked(c.writeBuf)
}

// WriteRaw writes an uncompressed packet payload (id included).
func (c *PacketConn) WriteRaw(raw []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.writePayloadLocked(raw)
}

// WriteWireFrame writes an already framed packet as-is, without touching its
// compression.
func (c *PacketConn) WriteWireFrame(frame []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return writeAll(c.conn, frame)
}

func (c *PacketConn) writePayloadLocked(payload []byte) error {
	threshold := c.Compression()
	var bodyBuf bytes.Buffer

	if threshold >= 0 {
		if threshold == 0 || len(payload) >= threshold {
			var compressed bytes.Buffer
			writer := zlib.NewWriter(&compressed)
			if _, err := writer.Write(payload); err != nil {
				return err
			}
			if err := writer.Close(); err != nil {
				return err
			}
			WriteVarInt(&bodyBuf, len(payload))
			bodyBuf.Write(compressed.Bytes())
		} else {
			WriteVarInt(&bodyBuf, 0)
			bodyBuf.Write(payload)
		}
	} else {
		bodyBuf.Write(payload)
	}

	frame := make([]byte, 0, bodyBuf.Len()+5)
	var prefix [5]byte
	n := encodeVarInt(prefix[:], bodyBuf.Len())
	frame = append(frame, prefix[:n]...)
	frame = append(frame, bodyBuf.Bytes()...)
	return writeAll(c.conn, frame)
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func encodeVarInt(dst []byte, v int) int {
	i := 0
	for {
		b := byte(v & 0x7F)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		dst[i] = b
		i++
		if v == 0 {
			return i
		}
	}
}

// WriteVarIntBytes appends a VarInt to dst.
func WriteVarIntBytes(dst *[]byte, v int) {
	var tmp [5]byte
	n := encodeVarInt(tmp[:], v)
	*dst = append(*dst, tmp[:n]...)
}

// Close closes the underlying connection.
func (c *PacketConn) Close() error {
	return c.conn.Close()
}
