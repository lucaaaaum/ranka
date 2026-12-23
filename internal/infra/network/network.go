package network

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
)

const (
	handshakeTimeout  = 10 * time.Second
	minReconnectDelay = 100 * time.Millisecond
	maxReconnectDelay = 30 * time.Second
	acceptRetryDelay  = time.Second
	// streamTimeout leaves room for a node that dials slowly.
	streamTimeout = 2 * handshakeTimeout
	// missedHeartbeats is how many intervals of silence mean a lost node: one
	// late heartbeat is no reason to drop it.
	missedHeartbeats = 3
)

var _ fleet.Network = (*Network)(nil)

// Network keeps one connection open to each of the other nodes. Of every two
// nodes, the one with the lowest id dials and the other waits, so they never
// open two connections to each other.
type Network struct {
	server      net.Listener
	certificate tls.Certificate
	self        fleet.NodeId
	links       map[fleet.NodeId]*link
	heartbeat   time.Duration
	streams     sync.WaitGroup
}

// New takes over server, which Run closes.
func New(server net.Listener, key ed25519.PrivateKey, others []fleet.Node, heartbeat time.Duration) (*Network, error) {
	certificate, err := certificateOf(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create the node's certificate: %w", err)
	}
	links := map[fleet.NodeId]*link{}
	for _, node := range others {
		links[node.Id()] = &link{node: node, requested: make(chan net.Conn)}
	}
	return &Network{
		server:      server,
		certificate: certificate,
		self:        fleet.IdOf(key.Public().(ed25519.PublicKey)),
		links:       links,
		heartbeat:   heartbeat,
	}, nil
}

func (n *Network) Run(ctx context.Context, listener fleet.Listener) error {
	defer n.streams.Wait()
	var tasks sync.WaitGroup
	defer tasks.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	context.AfterFunc(ctx, func() { n.server.Close() })

	for id, link := range n.links {
		if n.self < id {
			tasks.Go(func() { n.keepDialing(ctx, link, listener) })
		}
	}
	for {
		conn, err := n.server.Accept()
		switch {
		case ctx.Err() != nil:
			if err == nil {
				conn.Close()
			}
			return nil
		case errors.Is(err, net.ErrClosed):
			return fmt.Errorf("stopped accepting connections: %w", err)
		case err != nil:
			log.Error("Failed to accept a connection", "err", err)
			wait(ctx, acceptRetryDelay)
		default:
			tasks.Go(func() { n.answer(ctx, conn, listener) })
		}
	}
}

func (n *Network) keepDialing(ctx context.Context, link *link, listener fleet.Listener) {
	delay := minReconnectDelay
	for {
		joined, err := n.dial(ctx, link, listener)
		if ctx.Err() != nil {
			return
		}
		if joined {
			delay = minReconnectDelay
		}
		log.Debug("Not connected to a node", "node", link.node.Name, "err", err, "retry_in", delay)
		wait(ctx, delay)
		delay = min(2*delay, maxReconnectDelay)
	}
}

// dial tells whether the node joined before the connection ended.
func (n *Network) dial(ctx context.Context, link *link, listener fleet.Listener) (bool, error) {
	conn, err := n.dialSecured(ctx, link, protocol)
	if err != nil {
		return false, err
	}
	return n.serve(ctx, link, conn, listener)
}

func (n *Network) dialSecured(ctx context.Context, link *link, protocol string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: handshakeTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", link.node.Address)
	if err != nil {
		return nil, err
	}
	secured := tls.Client(conn, tlsConfig(n.certificate, func(id fleet.NodeId) bool { return id == link.node.Id() }, protocol))
	if err := handshake(ctx, secured); err != nil {
		return nil, err
	}
	return secured, nil
}

// handshake closes the connection when it fails.
func handshake(ctx context.Context, conn *tls.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	if err := conn.HandshakeContext(ctx); err != nil {
		conn.Close()
		return fmt.Errorf("failed to agree on a secure connection: %w", err)
	}
	return nil
}

// serve hears the node until the connection ends. A new connection replaces
// the previous one, which a node that lost power leaves open on this side.
func (n *Network) serve(ctx context.Context, link *link, conn net.Conn, listener fleet.Listener) (bool, error) {
	connection := &connection{conn: conn, timeout: missedHeartbeats * n.heartbeat}
	defer connection.close()
	defer context.AfterFunc(ctx, connection.close)()

	link.replace(connection)
	link.turn.Lock()
	defer link.turn.Unlock()

	if err := connection.greet(); err != nil {
		return false, err
	}

	var beating sync.WaitGroup
	defer beating.Wait()
	beatCtx, stopBeating := context.WithCancel(ctx)
	defer stopBeating()
	beating.Go(func() { connection.beat(beatCtx, n.heartbeat) })

	id := link.node.Id()
	link.join(connection)
	listener.Joined(id)
	defer listener.Left(id)
	defer link.join(nil)
	for {
		kind, message, err := connection.read()
		if err != nil {
			return true, err
		}
		switch kind {
		case kindMessage:
			listener.Received(id, message)
		case kindStreamRequest:
			n.streams.Go(func() { n.answerRequest(ctx, link, listener) })
		}
	}
}

func wait(ctx context.Context, delay time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(delay):
	}
}

func (n *Network) answer(ctx context.Context, conn net.Conn, listener fleet.Listener) {
	secured := tls.Server(conn, tlsConfig(n.certificate, func(id fleet.NodeId) bool { return n.links[id] != nil }, protocol, protocolOpen, protocolRequested))
	if err := handshake(ctx, secured); err != nil {
		log.Warn("Refused a connection", "from", conn.RemoteAddr(), "err", err)
		return
	}
	state := secured.ConnectionState()
	link := n.links[peerId(state)]
	switch state.NegotiatedProtocol {
	case protocolOpen:
		hear(ctx, link, secured, listener)
	case protocolRequested:
		deliver(ctx, link, secured)
	default:
		_, err := n.serve(ctx, link, secured, listener)
		log.Debug("A connection ended", "node", link.node.Name, "err", err)
	}
}

func (n *Network) Send(to fleet.NodeId, message []byte) error {
	link := n.links[to]
	if link == nil {
		return fleet.ErrUnreachable
	}
	connection := link.current()
	if connection == nil {
		return fleet.ErrUnreachable
	}
	return connection.write(kindMessage, message)
}
