package fleet

import (
	"time"

	"ranka/internal/domain/nix"
)

// Status is every node as one of them sees the fleet, itself first.
type Status []NodeStatus

type NodeStatus struct {
	Node Node
	// Connected is always true for the node that tells the status.
	Connected bool
	// Since is when Connected last changed, or when the node that tells it
	// started.
	Since    time.Time
	Update   UpdateState
	Activity Activity
	// Peers are the nodes this one is connected to, or nil when it is unknown.
	Peers []nix.Host
}

// UpdateState tells whether a node runs what the last update built for it.
type UpdateState string

const (
	Updated  UpdateState = "updated"
	Outdated UpdateState = "outdated"
	// Failed is a node that tried to switch to its system and could not.
	Failed  UpdateState = "failed"
	Unknown UpdateState = "unknown"
)

// Systems is what an update built for each host.
type Systems map[nix.Host]nix.StorePath

// StateOf takes the system the host runs, empty when nobody knows it, and the
// last one it failed to switch to, empty when none.
func (s Systems) StateOf(host nix.Host, running, failed nix.StorePath) UpdateState {
	switch latest := s[host]; {
	case latest == "" || running == "":
		return Unknown
	case latest == running:
		return Updated
	case latest == failed:
		return Failed
	default:
		return Outdated
	}
}

// SystemsRepository keeps the systems of the last update, since the builder
// itself may restart when it switches.
type SystemsRepository interface {
	// Load gives none before the first Save, which is not an error.
	Load() (Systems, error)
	Save(systems Systems) error
}
