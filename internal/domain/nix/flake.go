package nix

import (
	"context"
	"fmt"
	"strings"
)

// Flake is a reference to a flake, such as "." or "github:owner/repo".
type Flake string

// ParseFlake refuses what Nix would take for an option or for an output of
// the flake rather than the flake itself.
func ParseFlake(reference string) (Flake, error) {
	if reference == "" || strings.HasPrefix(reference, "-") || strings.Contains(reference, "#") {
		return "", fmt.Errorf("invalid flake reference %q", reference)
	}
	return Flake(reference), nil
}

// FlakeService answers for the fleet's flake: its lock and the systems it
// declares.
type FlakeService interface {
	UpdateLock(ctx context.Context, flake Flake) error
	// Hosts lists the hosts the flake declares in nixosConfigurations.
	Hosts(ctx context.Context, flake Flake) ([]Host, error)
	BuildSystem(ctx context.Context, flake Flake, host Host) (StorePath, error)
}
