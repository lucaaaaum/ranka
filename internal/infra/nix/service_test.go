package nix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ranka/internal/domain/nix"
)

const (
	system  = nix.StorePath("/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-nixos-system-ada")
	nixFlag = "nix --extra-experimental-features nix-command flakes "
)

// recorder answers every command with output, failing from the one numbered
// failAt on, and keeps the command lines it was given.
type recorder struct {
	output string
	failAt int
	lines  []string
}

func (r *recorder) command(_ context.Context, name string, args ...string) ([]byte, error) {
	r.lines = append(r.lines, strings.Join(append([]string{name}, args...), " "))
	if r.failAt > 0 && len(r.lines) >= r.failAt {
		return nil, errors.New("failed")
	}
	return []byte(r.output), nil
}

func TestActions(t *testing.T) {
	tests := []struct {
		name string
		act  func(context.Context, *Service) error
		want []string
	}{
		{"update lock", func(ctx context.Context, s *Service) error { return s.UpdateLock(ctx, "/fleet", "/lock") }, []string{nixFlag + "flake update --flake /fleet --output-lock-file /lock"}},
		{"sign", func(ctx context.Context, s *Service) error { return s.Sign(ctx, system, "/run/key") }, []string{nixFlag + "store sign --recursive --key-file /run/key " + string(system)}},
		{"activate", func(ctx context.Context, s *Service) error { return s.Activate(ctx, system) }, []string{
			"systemctl show --property=ActiveState --value ranka-switch.service",
			"nix-env --profile /nix/var/nix/profiles/system --set " + string(system),
			"systemd-run --unit ranka-switch --collect --quiet --wait --service-type exec " + string(system) + "/bin/switch-to-configuration switch",
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			working := &recorder{}
			if err := test.act(t.Context(), NewService(working.command)); err != nil || !slices.Equal(working.lines, test.want) {
				t.Errorf("ran %q, %v, want %q", working.lines, err, test.want)
			}
			for step := range test.want {
				failing := &recorder{failAt: step + 1}
				if err := test.act(t.Context(), NewService(failing.command)); err == nil || len(failing.lines) != step+1 {
					t.Errorf("with step %d failing, ran %q, %v", step+1, failing.lines, err)
				}
			}
		})
	}
}

func TestCurrent(t *testing.T) {
	service := NewService(nil)
	link := filepath.Join(t.TempDir(), "current-system")
	service.runningSystem = link
	if got, err := service.Current(); err == nil {
		t.Errorf("Current without a system = %q", got)
	}
	if err := os.Symlink(string(system), link); err != nil {
		t.Fatal(err)
	}
	if got, err := service.Current(); err != nil || got != system {
		t.Errorf("Current = %q, %v, want %q", got, err, system)
	}
}

func TestActivateAwaitsTheSwitchBefore(t *testing.T) {
	states := []string{"active\n", "deactivating\n", "inactive\n"}
	var lines []string
	command := func(_ context.Context, name string, args ...string) ([]byte, error) {
		lines = append(lines, name)
		if name != "systemctl" {
			return nil, nil
		}
		state := states[0]
		states = states[1:]
		return []byte(state), nil
	}
	service := NewService(command)
	service.pause = time.Millisecond
	if err := service.Activate(t.Context(), system); err != nil || !slices.Equal(lines, []string{"systemctl", "systemctl", "systemctl", "nix-env", "systemd-run"}) {
		t.Errorf("Activate = %v, ran %q", err, lines)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	busy := NewService(func(context.Context, string, ...string) ([]byte, error) { return []byte("active"), nil })
	if err := busy.Activate(ctx, system); !errors.Is(err, context.Canceled) {
		t.Errorf("Activate while a switch never ends = %v", err)
	}
}

func TestHosts(t *testing.T) {
	tests := []struct {
		name   string
		output string
		failAt int
		want   []nix.Host
		fails  bool
	}{
		{name: "hosts", output: `["ada","machado"]`, want: []nix.Host{"ada", "machado"}},
		{name: "nix fails", failAt: 1, fails: true},
		{name: "not json", output: "ada", fails: true},
		{name: "invalid host", output: `["-ada"]`, fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := &recorder{output: test.output, failAt: test.failAt}

			got, err := NewService(recorder.command).Hosts(t.Context(), ".", "")

			if (err != nil) != test.fails || !slices.Equal(got, test.want) {
				t.Errorf("Hosts = %v, %v, want %v, failure %v", got, err, test.want, test.fails)
			}
		})
	}
}

func TestBuildSystems(t *testing.T) {
	one := `{"drvPath":"/nix/store/x.drv","outputs":{"out":"` + string(system) + `"}}`
	tests := []struct {
		name   string
		output string
		failAt int
		want   []nix.StorePath
		fails  bool
	}{
		{name: "systems", output: "[" + one + "," + one + "]", want: []nix.StorePath{system, system}},
		{name: "nix fails", failAt: 1, fails: true},
		{name: "not json", output: "result", fails: true},
		{name: "a system missing", output: "[" + one + "]", fails: true},
		{name: "not a store path", output: `[{"outputs":{"out":"result"}},{"outputs":{"out":"result"}}]`, fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := &recorder{output: test.output, failAt: test.failAt}

			got, err := NewService(recorder.command).BuildSystems(t.Context(), ".", "", []nix.Host{"ada", "machado"})

			if (err != nil) != test.fails || !slices.Equal(got, test.want) {
				t.Errorf("BuildSystems = %q, %v, want %q, failure %v", got, err, test.want, test.fails)
			}
			const toplevel = ".config.system.build.toplevel"
			if want := nixFlag + `build --no-link --json .#nixosConfigurations."ada"` + toplevel + ` .#nixosConfigurations."machado"` + toplevel + " --no-update-lock-file"; recorder.lines[0] != want {
				t.Errorf("ran %q, want %q", recorder.lines[0], want)
			}
		})
	}
}

func TestAnotherLock(t *testing.T) {
	lockFile := filepath.Join(t.TempDir(), "flake.lock")
	if err := os.WriteFile(lockFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	built := `[{"outputs":{"out":"` + string(system) + `"}}]`
	for lock, want := range map[string]string{lockFile: " --no-update-lock-file --reference-lock-file " + lockFile, "/missing": " --no-update-lock-file"} {
		hosts, build := &recorder{output: "[]"}, &recorder{output: built}
		if _, err := NewService(hosts.command).Hosts(t.Context(), ".", lock); err != nil || !strings.HasSuffix(hosts.lines[0], want) {
			t.Errorf("Hosts ran %q, %v, want it to end with %q", hosts.lines, err, want)
		}
		if _, err := NewService(build.command).BuildSystems(t.Context(), ".", lock, []nix.Host{"ada"}); err != nil || !strings.HasSuffix(build.lines[0], want) {
			t.Errorf("BuildSystems ran %q, %v, want it to end with %q", build.lines, err, want)
		}
	}
}

func TestKeep(t *testing.T) {
	service := NewService(nil)
	service.gcRoots = filepath.Join(t.TempDir(), "gcroots", "ranka")
	other := nix.StorePath("/nix/store/" + strings.Repeat("b", 32) + "-nixos-system-ada")
	for _, path := range []nix.StorePath{system, other} {
		if err := service.Keep("ada", path); err != nil {
			t.Fatal(err)
		}
		if target, err := os.Readlink(filepath.Join(service.gcRoots, "ada")); err != nil || target != string(path) {
			t.Errorf("ada's root points to %q, %v, want %q", target, err, path)
		}
	}
	if err := os.Mkdir(filepath.Join(service.gcRoots, "machado.new"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(service.gcRoots, "machado.new", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := service.Keep("machado", system); err == nil {
		t.Error("Keep gave no error with a link it can't replace")
	}
	service.gcRoots = "/proc/self/ranka"
	if err := service.Keep("ada", system); err == nil {
		t.Error("Keep gave no error without a place for its roots")
	}
}
