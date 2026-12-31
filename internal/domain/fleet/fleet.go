package fleet

import (
	"errors"
	"fmt"
	"slices"

	"ranka/internal/domain/nix"
)

// Fleet is every node, none sharing its name or key with another, and at most
// one of them the builder.
type Fleet []Node

func NewFleet(nodes []Node) (Fleet, error) {
	var errs []error
	names := map[nix.Host]bool{}
	ids := map[NodeId]bool{}
	builders := 0
	for _, node := range nodes {
		if slices.Contains(node.Roles, Builder) {
			builders++
		}
		if names[node.Name] {
			errs = append(errs, fmt.Errorf("more than one node is named %s", node.Name))
		}
		if ids[node.Id()] {
			errs = append(errs, fmt.Errorf("the key of %s belongs to another node too", node.Name))
		}
		names[node.Name] = true
		ids[node.Id()] = true
	}
	if builders > 1 {
		errs = append(errs, errors.New("more than one node is a builder"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return nodes, nil
}

func (f Fleet) Named(name nix.Host) (Node, bool) {
	for _, node := range f {
		if node.Name == name {
			return node, true
		}
	}
	return Node{}, false
}

// Builder tells there is none when no node has the role.
func (f Fleet) Builder() (Node, bool) {
	for _, node := range f {
		if slices.Contains(node.Roles, Builder) {
			return node, true
		}
	}
	return Node{}, false
}

// Suppliers are the nodes that send systems: the builder first, then every
// depot, in the order the fleet declares them.
func (f Fleet) Suppliers() []Node {
	var suppliers []Node
	if builder, found := f.Builder(); found {
		suppliers = append(suppliers, builder)
	}
	for _, node := range f {
		if slices.Contains(node.Roles, Depot) && !slices.Contains(node.Roles, Builder) {
			suppliers = append(suppliers, node)
		}
	}
	return suppliers
}

// Supplies tells whether the node id identifies sends systems.
func (f Fleet) Supplies(id NodeId) bool {
	return slices.ContainsFunc(f.Suppliers(), func(node Node) bool { return node.Id() == id })
}

// Except gives the nodes other than the one id identifies.
func (f Fleet) Except(id NodeId) []Node {
	var others []Node
	for _, node := range f {
		if node.Id() != id {
			others = append(others, node)
		}
	}
	return others
}
