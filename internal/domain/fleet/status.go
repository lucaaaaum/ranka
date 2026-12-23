package fleet

import "time"

// Status is the fleet as one of its nodes sees it.
type Status struct {
	Self        Node
	Connections []Connection
}

// Connection is a node's relation with another one, connected or not.
type Connection struct {
	Node      Node
	Connected bool
	// Since is when Connected last changed, or when the node that tells it
	// started.
	Since time.Time
}
