package fleet

import "fmt"

// Role is something a node does for the fleet, besides receiving updates.
type Role string

const (
	// Builder builds every system and sends each node its own.
	Builder Role = "builder"
	// Depot keeps the system of every node, so a node that was off while the
	// builder was on still gets its own when the builder is off.
	Depot Role = "depot"
)

func ParseRole(name string) (Role, error) {
	switch role := Role(name); role {
	case Builder, Depot:
		return role, nil
	}
	return "", fmt.Errorf("unknown role %q", name)
}
