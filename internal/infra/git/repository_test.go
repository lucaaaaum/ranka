package git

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

// recorder stands for Git, failing at the command that contains failAt.
type recorder struct {
	status string
	failAt string
	lines  []string
}

func (r *recorder) command(_ context.Context, name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	r.lines = append(r.lines, line)
	if r.failAt != "" && strings.Contains(line, r.failAt) {
		return nil, errors.New("failed")
	}
	if strings.Contains(line, " status ") {
		return []byte(r.status), nil
	}
	if strings.Contains(line, " rev-parse ") {
		return []byte("abc\n"), nil
	}
	return nil, nil
}

func TestFetch(t *testing.T) {
	clone := filepath.Join(t.TempDir(), "clone")
	if err := os.MkdirAll(filepath.Join(clone, "leftover"), 0o700); err != nil {
		t.Fatal(err)
	}
	for branch, flag := range map[string]string{"": "", "main": " --branch=main"} {
		git := &recorder{}
		flake, err := NewFlakeRepository(git.command, nix.Repository{URL: "url", Branch: branch}, clone).Fetch(t.Context())
		if want := nix.Flake("git+file://" + clone + "?rev=abc&shallow=1"); err != nil || flake != want {
			t.Fatalf("Fetch = %q, %v, want %q", flake, err, want)
		}
		if want := []string{"git clone --quiet --depth=1" + flag + " -- url " + clone, "git -C " + clone + " rev-parse HEAD"}; !slices.Equal(git.lines, want) {
			t.Errorf("ran %q, want %q", git.lines, want)
		}
	}
	if _, err := os.Stat(clone); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Fetch kept what was in the clone: %v", err)
	}
	for _, failAt := range []string{" clone ", " rev-parse "} {
		if _, err := NewFlakeRepository((&recorder{failAt: failAt}).command, nix.Repository{}, clone).Fetch(t.Context()); err == nil {
			t.Errorf("Fetch gave no error with%sfailing", failAt)
		}
	}
	if _, err := NewFlakeRepository((&recorder{}).command, nix.Repository{}, "/proc/self").Fetch(t.Context()); err == nil {
		t.Error("Fetch gave no error with a clone it can't empty")
	}
	flake, err := NewFlakeRepository((&recorder{}).command, nix.Repository{Dir: "nixos"}, clone).Fetch(t.Context())
	if want := nix.Flake("git+file://" + clone + "?dir=nixos&rev=abc&shallow=1"); err != nil || flake != want {
		t.Errorf("Fetch with a directory = %q, %v, want %q", flake, err, want)
	}
}

func TestPushLock(t *testing.T) {
	dir := t.TempDir()
	lockFile := filepath.Join(dir, "lock")
	if err := os.MkdirAll(filepath.Join(dir, "clone", "nixos"), 0o700); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		git      recorder
		lockFile string
		dir      string
		last     string
		fails    bool
		// kept is whether the lock stays, since the repository lacks it.
		kept bool
	}{
		{name: "a new lock", git: recorder{status: "M"}, lockFile: lockFile, dir: "nixos", last: "push --quiet origin HEAD"},
		{name: "the same lock", lockFile: lockFile, dir: "nixos", last: "status --porcelain -- nixos/flake.lock"},
		{name: "no lock", lockFile: "/missing", dir: "nixos", fails: true},
		{name: "no flake there", lockFile: lockFile, dir: "missing", fails: true, kept: true},
		{name: "add fails", git: recorder{failAt: " add "}, lockFile: lockFile, dir: "nixos", last: "add -- nixos/flake.lock", fails: true, kept: true},
		{name: "status fails", git: recorder{failAt: " status "}, lockFile: lockFile, dir: "nixos", last: "status --porcelain -- nixos/flake.lock", fails: true, kept: true},
		{name: "commit fails", git: recorder{status: "M", failAt: " commit "}, lockFile: lockFile, dir: "nixos", last: "commit --quiet --message Update flake.lock", fails: true, kept: true},
		{name: "push fails", git: recorder{status: "M", failAt: " push "}, lockFile: lockFile, dir: "nixos", last: "push --quiet origin HEAD", fails: true, kept: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(lockFile, []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}

			err := NewFlakeRepository(test.git.command, nix.Repository{Dir: test.dir}, filepath.Join(dir, "clone")).PushLock(t.Context(), test.lockFile)

			if (err != nil) != test.fails {
				t.Errorf("PushLock = %v, want failure %v", err, test.fails)
			}
			if _, err := os.Stat(lockFile); (err == nil) != test.kept && test.lockFile == lockFile {
				t.Errorf("the lock was kept: %v, want %v", err == nil, test.kept)
			}
			if last := strings.Join(test.git.lines[max(0, len(test.git.lines)-1):], ""); !strings.HasSuffix(last, test.last) {
				t.Errorf("ended with %q, want %q", last, test.last)
			}
		})
	}
	if content, err := os.ReadFile(filepath.Join(dir, "clone", "nixos", "flake.lock")); string(content) != "new" {
		t.Errorf("the lock in the clone is %q, %v", content, err)
	}
}
