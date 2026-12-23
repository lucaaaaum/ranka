package nix

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ranka/internal/domain/nix"
)

const systemProfile = "/nix/var/nix/profiles/system"

var (
	_ nix.FlakeService  = (*Service)(nil)
	_ nix.StoreService  = (*Service)(nil)
	_ nix.SystemService = (*Service)(nil)
)

// Service fulfills the domain's Nix contracts through the Nix CLI, the only
// interface to Nix that is there on every NixOS host.
type Service struct {
	command Command
}

func NewService(command Command) *Service {
	return &Service{command: command}
}

func (s *Service) UpdateLock(ctx context.Context, flake nix.Flake) error {
	_, err := s.nix(ctx, "flake", "update", "--flake", string(flake))
	return err
}

// nix enables the features ranka needs, which NixOS leaves off by default.
func (s *Service) nix(ctx context.Context, args ...string) ([]byte, error) {
	return s.command(ctx, "nix", append([]string{"--extra-experimental-features", "nix-command flakes"}, args...)...)
}

func (s *Service) Hosts(ctx context.Context, flake nix.Flake) ([]nix.Host, error) {
	output, err := s.nix(ctx, "eval", "--json", string(flake)+"#nixosConfigurations", "--apply", "builtins.attrNames")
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

func (s *Service) BuildSystem(ctx context.Context, flake nix.Flake, host nix.Host) (nix.StorePath, error) {
	system := fmt.Sprintf("%s#nixosConfigurations.%q.config.system.build.toplevel", flake, host)
	output, err := s.nix(ctx, "build", "--no-link", "--print-out-paths", system)
	if err != nil {
		return "", err
	}
	return nix.ParseStorePath(strings.TrimSpace(string(output)))
}

func (s *Service) Sign(ctx context.Context, path nix.StorePath, keyFile string) error {
	_, err := s.nix(ctx, "store", "sign", "--recursive", "--key-file", keyFile, string(path))
	return err
}

func (s *Service) Copy(ctx context.Context, path nix.StorePath, to nix.Host) error {
	_, err := s.nix(ctx, "copy", "--to", "ssh://"+string(to), string(path))
	return err
}

func (s *Service) Activate(ctx context.Context, system nix.StorePath) error {
	if _, err := s.command(ctx, "nix-env", "--profile", systemProfile, "--set", string(system)); err != nil {
		return err
	}
	_, err := s.command(ctx, string(system)+"/bin/switch-to-configuration", "switch")
	return err
}
