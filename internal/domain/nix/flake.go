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
// declares. An empty lockFile, or one that does not exist, means the flake's
// own lock. Either way, a lock that misses an input of the flake is an error,
// so no input is ever taken at whatever version it has at the time.
type FlakeService interface {
	// UpdateLock writes to lockFile the flake's lock with the latest version of
	// every input. The flake itself stays as it is, since it may be remote or
	// belong to someone else.
	UpdateLock(ctx context.Context, flake Flake, lockFile string) error
	// Hosts lists the hosts the flake declares in nixosConfigurations.
	Hosts(ctx context.Context, flake Flake, lockFile string) ([]Host, error)
	// BuildSystems builds the system of every host at once, so Nix shares the
	// work among them, and gives each host's in the same order.
	BuildSystems(ctx context.Context, flake Flake, lockFile string, hosts []Host) ([]StorePath, error)
}
