package fleet

import (
	"errors"
	"fmt"

	"ranka/internal/domain/nix"
)

// Fleet is every node, none sharing its name or key with another.
type Fleet []Node

func NewFleet(nodes []Node) (Fleet, error) {
	var errs []error
	names := map[nix.Host]bool{}
	ids := map[NodeId]bool{}
	for _, node := range nodes {
		if names[node.Name] {
			errs = append(errs, fmt.Errorf("more than one node is named %s", node.Name))
		}
		if ids[node.Id()] {
			errs = append(errs, fmt.Errorf("the key of %s belongs to another node too", node.Name))
		}
		names[node.Name] = true
		ids[node.Id()] = true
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
