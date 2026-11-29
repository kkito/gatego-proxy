package stream

import "net"

// bufferedConn replays bytes already read from the underlying connection.
type bufferedConn struct {
	net.Conn
	prefix []byte
}

// NewBufferedConn wraps conn so the first reads return prefix.
func NewBufferedConn(conn net.Conn, prefix []byte) net.Conn {
	return &bufferedConn{Conn: conn, prefix: append([]byte(nil), prefix...)}
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	if len(c.prefix) == 0 {
		return c.Conn.Read(p)
	}
	n := copy(p, c.prefix)
	c.prefix = c.prefix[n:]
	return n, nil
}
