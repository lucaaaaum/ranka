package nix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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

func TestBuildSystem(t *testing.T) {
	tests := []struct {
		name   string
		output string
		failAt int
		want   nix.StorePath
		fails  bool
	}{
		{name: "system", output: string(system) + "\n", want: system},
		{name: "nix fails", failAt: 1, fails: true},
		{name: "not a store path", output: "result", fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := &recorder{output: test.output, failAt: test.failAt}

			got, err := NewService(recorder.command).BuildSystem(t.Context(), ".", "", "ada")

			if (err != nil) != test.fails || got != test.want {
				t.Errorf("BuildSystem = %q, %v, want %q, failure %v", got, err, test.want, test.fails)
			}
			if want := nixFlag + `build --no-link --print-out-paths .#nixosConfigurations."ada".config.system.build.toplevel`; recorder.lines[0] != want {
				t.Errorf("ran %q, want %q", recorder.lines[0], want)
			}
		})
	}
}

func TestAnotherLock(t *testing.T) {
	const lock = " --reference-lock-file /lock --no-write-lock-file"
	hosts, build := &recorder{output: "[]"}, &recorder{output: string(system)}

	if _, err := NewService(hosts.command).Hosts(t.Context(), ".", "/lock"); err != nil || !strings.HasSuffix(hosts.lines[0], lock) {
		t.Errorf("Hosts ran %q, %v", hosts.lines, err)
	}
	if _, err := NewService(build.command).BuildSystem(t.Context(), ".", "/lock", "ada"); err != nil || !strings.HasSuffix(build.lines[0], lock) {
		t.Errorf("BuildSystem ran %q, %v", build.lines, err)
	}
}
