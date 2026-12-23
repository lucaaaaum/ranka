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
	return nil, nil
}

func TestPrepare(t *testing.T) {
	clone := filepath.Join(t.TempDir(), "clone")
	if err := os.MkdirAll(filepath.Join(clone, "leftover"), 0o700); err != nil {
		t.Fatal(err)
	}
	for branch, flag := range map[string]string{"": "", "main": " --branch=main"} {
		git := &recorder{}
		if err := NewLockRepository(git.command, nix.Repository{URL: "url", Branch: branch}, clone).Prepare(t.Context()); err != nil {
			t.Fatal(err)
		}
		if want := "git clone --quiet --depth=1" + flag + " -- url " + clone; !slices.Equal(git.lines, []string{want}) {
			t.Errorf("ran %q, want %q", git.lines, want)
		}
	}
	if _, err := os.Stat(clone); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Prepare kept what was in the clone: %v", err)
	}
	if err := NewLockRepository((&recorder{}).command, nix.Repository{}, "/proc/self").Prepare(t.Context()); err == nil {
		t.Error("Prepare gave no error with a clone it can't empty")
	}
}

func TestPublish(t *testing.T) {
	dir := t.TempDir()
	lockFile := filepath.Join(dir, "lock")
	if err := errors.Join(os.WriteFile(lockFile, []byte("new"), 0o600), os.MkdirAll(filepath.Join(dir, "clone", "nixos"), 0o700)); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		git      recorder
		lockFile string
		dir      string
		last     string
		fails    bool
	}{
		{name: "a new lock", git: recorder{status: "M"}, lockFile: lockFile, dir: "nixos", last: "push --quiet origin HEAD"},
		{name: "the same lock", lockFile: lockFile, dir: "nixos", last: "status --porcelain -- nixos/flake.lock"},
		{name: "no lock", lockFile: "/missing", dir: "nixos", fails: true},
		{name: "no flake there", lockFile: lockFile, dir: "missing", fails: true},
		{name: "add fails", git: recorder{failAt: " add "}, lockFile: lockFile, dir: "nixos", last: "add -- nixos/flake.lock", fails: true},
		{name: "status fails", git: recorder{failAt: " status "}, lockFile: lockFile, dir: "nixos", last: "status --porcelain -- nixos/flake.lock", fails: true},
		{name: "commit fails", git: recorder{status: "M", failAt: " commit "}, lockFile: lockFile, dir: "nixos", last: "commit --quiet --message Update flake.lock", fails: true},
		{name: "push fails", git: recorder{status: "M", failAt: " push "}, lockFile: lockFile, dir: "nixos", last: "push --quiet origin HEAD", fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := NewLockRepository(test.git.command, nix.Repository{Dir: test.dir}, filepath.Join(dir, "clone")).Publish(t.Context(), test.lockFile)

			if (err != nil) != test.fails {
				t.Errorf("Publish = %v, want failure %v", err, test.fails)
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
