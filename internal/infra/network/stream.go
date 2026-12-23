package network

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
)

// Open gives the stream a connection of its own, so what goes through it never
// delays the heartbeats. The node that keeps dialing the other dials here too,
// since the other way may be closed: when that is not this one, it asks.
func (n *Network) Open(ctx context.Context, to fleet.NodeId) (io.ReadWriteCloser, error) {
	link := n.links[to]
	if link == nil {
		return nil, fleet.ErrUnreachable
	}
	if n.self < to {
		return n.dialSecured(ctx, link, protocolOpen)
	}
	connection := link.current()
	if connection == nil {
		return nil, fleet.ErrUnreachable
	}
	if err := connection.write(kindStreamRequest, nil); err != nil {
		return nil, err
	}
	select {
	case conn := <-link.requested:
		return conn, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(streamTimeout):
		return nil, fmt.Errorf("the node did not open the stream: %w", fleet.ErrUnreachable)
	}
}

// answerRequest dials the stream the other node asked for.
func (n *Network) answerRequest(ctx context.Context, link *link, listener fleet.Listener) {
	conn, err := n.dialSecured(ctx, link, protocolRequested)
	if err != nil {
		log.Warn("Failed to open a stream", "node", link.node.Name, "err", err)
		return
	}
	hear(ctx, link, conn, listener)
}

func hear(ctx context.Context, link *link, conn net.Conn, listener fleet.Listener) {
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	listener.Opened(ctx, link.node.Id(), conn)
}

// deliver hands a stream to the Open that asked for it, if it still waits.
func deliver(ctx context.Context, link *link, conn *tls.Conn) {
	select {
	case link.requested <- conn:
	case <-ctx.Done():
		conn.Close()
	case <-time.After(streamTimeout):
		conn.Close()
	}
}
