package updates

import (
	"context"
	"sync"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

// CatchUp sends the system of the last update to every node that is behind
// and doing nothing, until ctx ends, as long as this node is the supplier
// that must: the builder when it is not updating, or else the first depot
// that no supplier before it is connected to. watch gives the status and a
// channel that is closed once it changes, and latest the systems of the last
// update. A node gets each system once per connection, so one whose switch
// failed is not sent it again and again.
func (u *Updater) CatchUp(ctx context.Context, watch func() (fleet.Status, <-chan struct{}), latest func() fleet.Systems) {
	var sending sync.WaitGroup
	defer sending.Wait()
	offered := map[fleet.NodeId]offer{}
	for {
		status, changed := watch()
		if u.mustSupply(status) {
			systems := latest()
			for _, node := range status {
				id, current := node.Node.Id(), offer{system: systems[node.Node.Name], connection: node.Since}
				if id == u.self.Id() || !node.Connected || node.Update != fleet.Outdated || node.Activity != fleet.Idle || current.system == "" || offered[id] == current {
					continue
				}
				offered[id] = current
				path := current.system
				sending.Go(func() {
					log.Info("A node is behind, so it gets the system of the last update", "node", node.Node.Name)
					if err := u.deliver(ctx, node.Node, path); err != nil {
						log.Error("Failed to send a node that is behind its system", "node", node.Node.Name, "err", err)
					}
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

// offer is a system sent to a node during one of its connections, which
// begins at the time the status tells it changed.
type offer struct {
	system     nix.StorePath
	connection time.Time
}

func (u *Updater) mustSupply(status fleet.Status) bool {
	if u.updating.Load() {
		return false
	}
	for _, supplier := range u.members.Suppliers() {
		if supplier.Id() == u.self.Id() {
			return true
		}
		if isConnected(status, supplier.Id()) {
			return false
		}
	}
	return false
}

func isConnected(status fleet.Status, id fleet.NodeId) bool {
	for _, node := range status {
		if node.Node.Id() == id {
			return node.Connected
		}
	}
	return false
}
