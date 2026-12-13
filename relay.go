package relay

import (
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// relay pipes traffic between the client and the backend until both directions
// finish. The client writes go through the manager writer so a concurrent Kick
// cannot interleave a disconnect packet with relayed data.
func relay(m *connectionManager, id uint64, client, backend net.Conn, idleTimeout time.Duration) error {
	if m == nil || client == nil || backend == nil {
		return errors.New("relay: invalid relay arguments")
	}

	writer, ok := m.Writer(id)
	if !ok {
		return fmt.Errorf("relay: connection %d has no live connection", id)
	}

	clientReader := withIdleTimeout(client, idleTimeout)
	backendReader := withIdleTimeout(backend, idleTimeout)

	errs := make(chan error, 2)

	copyDirection := func(dst io.Writer, src, peer net.Conn) {
		_, err := io.Copy(dst, src)
		closeWrite(peer)
		errs <- normalizeRelayError(err)
	}

	go copyDirection(backend, clientReader, backend)
	go copyDirection(writer, backendReader, client)

	first := <-errs
	if first != nil {
		// A hard error means the other direction will not make progress.
		_ = client.Close()
		_ = backend.Close()
	}
	second := <-errs

	return errors.Join(first, second)
}

// withIdleTimeout applies a read deadline before every read. Wrapping the read
// side only keeps the write path untouched.
func withIdleTimeout(conn net.Conn, timeout time.Duration) net.Conn {
	if timeout <= 0 {
		return conn
	}
	return &idleConn{Conn: conn, timeout: timeout}
}

type idleConn struct {
	net.Conn
	timeout time.Duration
}

func (c *idleConn) Read(p []byte) (int, error) {
	if err := c.Conn.SetReadDeadline(time.Now().Add(c.timeout)); err != nil {
		return 0, err
	}
	return c.Conn.Read(p)
}

// closeWrite half-closes the write side when the connection supports it, so
// the peer observes EOF without losing the opposite direction.
func closeWrite(conn net.Conn) {
	if conn == nil {
		return
	}
	if closer, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = closer.CloseWrite()
	}
}

// normalizeRelayError drops errors caused by an ordinary close of either end.
func normalizeRelayError(err error) error {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return nil
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("relay: connection idle: %w", err)
	}
	return err
}
