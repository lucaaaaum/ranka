package nodes

import (
	"context"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

// Run keeps the node in touch with the rest of the fleet until ctx ends.
func Run(ctx context.Context, network fleet.Network, members fleet.Fleet) error {
	names := presence{}
	for _, node := range members {
		names[node.Id()] = node.Name
	}
	return network.Run(ctx, names)
}

// presence logs the nodes that come and go, by name.
type presence map[fleet.NodeId]nix.Host

func (p presence) Joined(node fleet.NodeId) {
	log.Info("A node joined", "node", p[node])
}

func (p presence) Received(from fleet.NodeId, message []byte) {
	log.Warn("Ignored a message this version does not know", "node", p[from], "bytes", len(message))
}

func (p presence) Left(node fleet.NodeId) {
	log.Warn("A node left", "node", p[node])
}
