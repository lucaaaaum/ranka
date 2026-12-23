package fleet

import "fmt"

// Role is something a node does for the fleet, besides receiving updates.
type Role string

// Builder builds every system and sends each node its own.
const Builder Role = "builder"

func ParseRole(name string) (Role, error) {
	if role := Role(name); role == Builder {
		return role, nil
	}
	return "", fmt.Errorf("unknown role %q", name)
}
