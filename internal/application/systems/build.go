package systems

import (
	"context"
	"errors"
	"fmt"

	"charm.land/log/v2"

	"ranka/internal/domain/nix"
)

// System is the system built for a host.
type System struct {
	Host nix.Host
	Path nix.StorePath
}

// Build builds the system of every host the flake declares, with the lock in
// lockFile, or the flake's own when it is empty. It gives none
// when one fails, so a fleet is never left on different locks.
func Build(ctx context.Context, flakes nix.FlakeService, flake nix.Flake, lockFile string) ([]System, error) {
	hosts, err := flakes.Hosts(ctx, flake, lockFile)
	if err != nil {
		return nil, fmt.Errorf("failed to list the hosts: %w", err)
	}
	if len(hosts) == 0 {
		return nil, errors.New("the flake declares no nixosConfigurations")
	}
	built := make([]System, 0, len(hosts))
	for _, host := range hosts {
		log.Info("Building the system...", "host", host)
		path, err := flakes.BuildSystem(ctx, flake, lockFile, host)
		if err != nil {
			return nil, fmt.Errorf("failed to build the system of %s: %w", host, err)
		}
		built = append(built, System{Host: host, Path: path})
	}
	return built, nil
}
