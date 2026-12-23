package network

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	kindHeartbeat     byte = 1
	kindMessage       byte = 2
	kindStreamRequest byte = 3

	headerSize = 5
	// maxMessageSize bounds the memory a node can make another one use.
	maxMessageSize = 1 << 20
)

// connection carries frames: a byte with the kind, four with the size of the
// content, and the content.
type connection struct {
	conn    net.Conn
	timeout time.Duration
	writing sync.Mutex
}

// greet exchanges the first heartbeats. In TLS 1.3 the side that dials ends
// its handshake before the other accepts its certificate, so only hearing
// from the other side proves that it did.
func (c *connection) greet() error {
	if err := c.write(kindHeartbeat, nil); err != nil {
		return err
	}
	kind, _, err := c.read()
	if err != nil {
		return err
	}
	if kind != kindHeartbeat {
		return errors.New("the node sent a message before its first heartbeat")
	}
	return nil
}

func (c *connection) write(kind byte, content []byte) error {
	if len(content) > maxMessageSize {
		return fmt.Errorf("the message has %d bytes, more than the %d allowed", len(content), maxMessageSize)
	}
	frame := make([]byte, headerSize, headerSize+len(content))
	frame[0] = kind
	binary.BigEndian.PutUint32(frame[1:], uint32(len(content)))
	frame = append(frame, content...)

	c.writing.Lock()
	defer c.writing.Unlock()
	err := c.conn.SetWriteDeadline(time.Now().Add(c.timeout))
	if err == nil {
		_, err = c.conn.Write(frame)
	}
	if err != nil {
		// Part of the frame may be gone, and nothing after it would make sense.
		c.close()
		return fmt.Errorf("failed to write to the node: %w", err)
	}
	return nil
}

func (c *connection) close() {
	c.conn.Close()
}

func (c *connection) read() (byte, []byte, error) {
	if err := c.conn.SetReadDeadline(time.Now().Add(c.timeout)); err != nil {
		return 0, nil, err
	}
	var header [headerSize]byte
	if _, err := io.ReadFull(c.conn, header[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(header[1:])
	if size > maxMessageSize {
		return 0, nil, fmt.Errorf("the node announced %d bytes, more than the %d allowed", size, maxMessageSize)
	}
	content := make([]byte, size)
	if _, err := io.ReadFull(c.conn, content); err != nil {
		return 0, nil, err
	}
	return header[0], content, nil
}

func (c *connection) beat(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := c.write(kindHeartbeat, nil); err != nil {
				return
			}
		}
	}
}
