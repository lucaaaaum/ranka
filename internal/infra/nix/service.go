package nix

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"ranka/internal/domain/nix"
)

const (
	systemProfile = "/nix/var/nix/profiles/system"
	// runningSystem changes when a switch succeeds, while the profile already
	// changes before it.
	runningSystem = "/run/current-system"
)

var (
	_ nix.FlakeService  = (*Service)(nil)
	_ nix.StoreService  = (*Service)(nil)
	_ nix.SystemService = (*Service)(nil)
)

// Service fulfills the domain's Nix contracts through the Nix CLI, the only
// interface to Nix that is there on every NixOS host.
type Service struct {
	command       Command
	daemonSocket  string
	runningSystem string
}

func NewService(command Command) *Service {
	return &Service{command: command, daemonSocket: daemonSocket, runningSystem: runningSystem}
}

func (s *Service) UpdateLock(ctx context.Context, flake nix.Flake, lockFile string) error {
	_, err := s.nix(ctx, "flake", "update", "--flake", string(flake), "--output-lock-file", lockFile)
	return err
}

// nix enables the features ranka needs, which NixOS leaves off by default.
func (s *Service) nix(ctx context.Context, args ...string) ([]byte, error) {
	return s.command(ctx, "nix", append([]string{"--extra-experimental-features", "nix-command flakes"}, args...)...)
}

func (s *Service) Hosts(ctx context.Context, flake nix.Flake, lockFile string) ([]nix.Host, error) {
	output, err := s.nix(ctx, withLock(lockFile, "eval", "--json", string(flake)+"#nixosConfigurations", "--apply", "builtins.attrNames")...)
	if err != nil {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal(output, &names); err != nil {
		return nil, fmt.Errorf("failed to read the hosts nix gave: %w", err)
	}
	hosts := make([]nix.Host, 0, len(names))
	for _, name := range names {
		host, err := nix.ParseHost(name)
		if err != nil {
			return nil, err
		}
		hosts = append(hosts, host)
	}
	return hosts, nil
}

func withLock(lockFile string, args ...string) []string {
	if lockFile == "" {
		return args
	}
	return append(args, "--reference-lock-file", lockFile, "--no-write-lock-file")
}

func (s *Service) BuildSystem(ctx context.Context, flake nix.Flake, lockFile string, host nix.Host) (nix.StorePath, error) {
	system := fmt.Sprintf("%s#nixosConfigurations.%q.config.system.build.toplevel", flake, host)
	output, err := s.nix(ctx, withLock(lockFile, "build", "--no-link", "--print-out-paths", system)...)
	if err != nil {
		return "", err
	}
	return nix.ParseStorePath(strings.TrimSpace(string(output)))
}

func (s *Service) Sign(ctx context.Context, path nix.StorePath, keyFile string) error {
	_, err := s.nix(ctx, "store", "sign", "--recursive", "--key-file", keyFile, string(path))
	return err
}

func (s *Service) Activate(ctx context.Context, system nix.StorePath) error {
	if _, err := s.command(ctx, "nix-env", "--profile", systemProfile, "--set", string(system)); err != nil {
		return err
	}
	// Switching may restart the service ranka runs in, which would kill the
	// switch halfway if it ran there too.
	_, err := s.command(ctx, "systemd-run", "--unit", "ranka-switch", "--collect", "--quiet", "--wait", "--service-type", "exec",
		string(system)+"/bin/switch-to-configuration", "switch")
	return err
}

func (s *Service) Current() (nix.StorePath, error) {
	path, err := os.Readlink(s.runningSystem)
	if err != nil {
		return "", err
	}
	return nix.ParseStorePath(path)
}
