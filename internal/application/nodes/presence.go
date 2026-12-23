package nodes

import (
	"context"
	"io"
	"slices"
	"sync"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
)

// Presence keeps a node in touch with the rest of the fleet, and knows which
// of the other nodes are connected to it.
type Presence struct {
	self  fleet.Node
	nodes map[fleet.NodeId]fleet.Node

	mutex       sync.Mutex
	connections []fleet.Connection
}

func NewPresence(self fleet.Node, members fleet.Fleet) *Presence {
	p := &Presence{self: self, nodes: map[fleet.NodeId]fleet.Node{}}
	now := time.Now()
	for _, node := range members.Except(self.Id()) {
		p.nodes[node.Id()] = node
		p.connections = append(p.connections, fleet.Connection{Node: node, Since: now})
	}
	return p
}

// Run keeps the node in touch until ctx ends, and hands receive the messages
// of the other nodes, and serve the streams they open. receive must return
// quickly, while serve may last as long as a stream.
func (p *Presence) Run(ctx context.Context, network fleet.Network, receive func(from fleet.Node, message []byte), serve func(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser)) error {
	return network.Run(ctx, listener{Presence: p, receive: receive, serve: serve})
}

// Status can be asked at any time, even while Run is not running.
func (p *Presence) Status() fleet.Status {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return fleet.Status{Self: p.self, Connections: slices.Clone(p.connections)}
}

// listener records and logs the nodes that come and go.
type listener struct {
	*Presence
	receive func(from fleet.Node, message []byte)
	serve   func(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser)
}

func (l listener) Joined(node fleet.NodeId) {
	l.record(node, true)
	log.Info("A node joined", "node", l.nodes[node].Name)
}

func (p *Presence) record(node fleet.NodeId, connected bool) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	for i := range p.connections {
		if p.connections[i].Node.Id() == node {
			p.connections[i].Connected = connected
			p.connections[i].Since = time.Now()
		}
	}
}

func (l listener) Received(from fleet.NodeId, message []byte) {
	l.receive(l.nodes[from], message)
}

func (l listener) Left(node fleet.NodeId) {
	l.record(node, false)
	log.Warn("A node left", "node", l.nodes[node].Name)
}

func (l listener) Opened(ctx context.Context, from fleet.NodeId, stream io.ReadWriteCloser) {
	l.serve(ctx, l.nodes[from], stream)
}
