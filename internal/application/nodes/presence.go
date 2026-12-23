package nodes

import (
	"context"
	"io"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
)

// Run keeps the node in touch with the rest of the fleet until ctx ends, and
// hands receive the messages of the other nodes, and serve the streams they
// open. receive must return quickly, while serve may last as long as a stream.
func Run(ctx context.Context, network fleet.Network, members fleet.Fleet, receive func(from fleet.Node, message []byte), serve func(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser)) error {
	nodes := map[fleet.NodeId]fleet.Node{}
	for _, node := range members {
		nodes[node.Id()] = node
	}
	return network.Run(ctx, presence{nodes: nodes, receive: receive, serve: serve})
}

// presence logs the nodes that come and go, by name.
type presence struct {
	nodes   map[fleet.NodeId]fleet.Node
	receive func(from fleet.Node, message []byte)
	serve   func(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser)
}

func (p presence) Joined(node fleet.NodeId) {
	log.Info("A node joined", "node", p.nodes[node].Name)
}

func (p presence) Received(from fleet.NodeId, message []byte) {
	p.receive(p.nodes[from], message)
}

func (p presence) Left(node fleet.NodeId) {
	log.Warn("A node left", "node", p.nodes[node].Name)
}

func (p presence) Opened(ctx context.Context, from fleet.NodeId, stream io.ReadWriteCloser) {
	p.serve(ctx, p.nodes[from], stream)
}
