package nix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ranka/internal/domain/nix"
)

const (
	// transferSilence is long enough for Nix to think between two paths, and
	// short enough that a node that hangs does not hold up the update for long.
	transferSilence = 5 * time.Minute
	switchPause     = time.Second
	switchUnit      = "ranka-switch"
	// gcRoots holds a link to every system ranka keeps, which Nix never
	// collects.
	gcRoots       = "/nix/var/nix/gcroots/ranka"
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
	runningSystem string
	// receiver is the program that serves what another machine sends, run as
	// receiverUser, or as ranka's own user when that is empty.
	receiver     []string
	receiverUser string
	// silence is how long a transfer may pass nothing before it is cut.
	silence time.Duration
	// pause is how long to wait before asking again whether a switch ended.
	pause   time.Duration
	gcRoots string
}

func NewService(command Command) *Service {
	return &Service{command: command, runningSystem: runningSystem, receiver: []string{"nix-daemon", "--stdio"}, receiverUser: "nobody", silence: transferSilence, pause: switchPause, gcRoots: gcRoots}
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

// withLock never lets Nix change the lock, so an input it misses is an error
// rather than one taken at its latest version.
func withLock(lockFile string, args ...string) []string {
	args = append(args, "--no-update-lock-file")
	if _, err := os.Stat(lockFile); lockFile == "" || errors.Is(err, fs.ErrNotExist) {
		return args
	}
	return append(args, "--reference-lock-file", lockFile)
}

func (s *Service) BuildSystems(ctx context.Context, flake nix.Flake, lockFile string, hosts []nix.Host) ([]nix.StorePath, error) {
	args := []string{"build", "--no-link", "--json"}
	for _, host := range hosts {
		args = append(args, fmt.Sprintf("%s#nixosConfigurations.%q.config.system.build.toplevel", flake, host))
	}
	output, err := s.nix(ctx, withLock(lockFile, args...)...)
	if err != nil {
		return nil, err
	}
	var built []struct {
		Outputs struct {
			Out string `json:"out"`
		} `json:"outputs"`
	}
	if err := json.Unmarshal(output, &built); err != nil {
		return nil, fmt.Errorf("failed to read what nix built: %w", err)
	}
	if len(built) != len(hosts) {
		return nil, fmt.Errorf("nix built %d systems for %d hosts", len(built), len(hosts))
	}
	paths := make([]nix.StorePath, 0, len(built))
	for _, system := range built {
		path, err := nix.ParseStorePath(system.Outputs.Out)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func (s *Service) Sign(ctx context.Context, path nix.StorePath, keyFile string) error {
	_, err := s.nix(ctx, "store", "sign", "--recursive", "--key-file", keyFile, string(path))
	return err
}

func (s *Service) Activate(ctx context.Context, system nix.StorePath) error {
	if err := s.awaitSwitch(ctx); err != nil {
		return err
	}
	if _, err := s.command(ctx, "nix-env", "--profile", systemProfile, "--set", string(system)); err != nil {
		return err
	}
	// Switching may restart the service ranka runs in, which would kill the
	// switch halfway if it ran there too.
	_, err := s.command(ctx, "systemd-run", "--unit", switchUnit, "--collect", "--quiet", "--wait", "--service-type", "exec",
		string(system)+"/bin/switch-to-configuration", "switch")
	return err
}

// Keep replaces the link at once, so a system is never left without one.
func (s *Service) Keep(host nix.Host, path nix.StorePath) error {
	if err := os.MkdirAll(s.gcRoots, 0o755); err != nil {
		return err
	}
	link := filepath.Join(s.gcRoots, string(host))
	temporary := link + ".new"
	if err := os.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Symlink(string(path), temporary); err != nil {
		return err
	}
	return os.Rename(temporary, link)
}

// awaitSwitch lets a switch that outlived the ranka that started it end first,
// since two switches must never run at once.
func (s *Service) awaitSwitch(ctx context.Context) error {
	for {
		state, err := s.command(ctx, "systemctl", "show", "--property=ActiveState", "--value", switchUnit+".service")
		if err != nil {
			return err
		}
		switch strings.TrimSpace(string(state)) {
		case "active", "activating", "deactivating", "reloading":
		default:
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.pause):
		}
	}
}

func (s *Service) Current() (nix.StorePath, error) {
	path, err := os.Readlink(s.runningSystem)
	if err != nil {
		return "", err
	}
	return nix.ParseStorePath(path)
}
