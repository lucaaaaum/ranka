package git

import (
	"context"
	"os"
	"path/filepath"

	"ranka/internal/domain/nix"
)

const (
	author  = "ranka"
	message = "Update flake.lock"
)

var _ nix.LockRepository = (*LockRepository)(nil)

// LockRepository fulfills the domain's contract through the Git CLI, which
// already knows how the machine authenticates.
type LockRepository struct {
	command    func(ctx context.Context, name string, args ...string) ([]byte, error)
	repository nix.Repository
	clone      string
}

// NewLockRepository takes over clone, a directory it empties at will.
func NewLockRepository(command func(ctx context.Context, name string, args ...string) ([]byte, error), repository nix.Repository, clone string) *LockRepository {
	return &LockRepository{command: command, repository: repository, clone: clone}
}

// Prepare clones again every time, so nothing left by an update that was cut
// short gets in the way.
func (r *LockRepository) Prepare(ctx context.Context) error {
	if err := os.RemoveAll(r.clone); err != nil {
		return err
	}
	args := []string{"clone", "--quiet", "--depth=1"}
	if r.repository.Branch != "" {
		args = append(args, "--branch="+r.repository.Branch)
	}
	_, err := r.command(ctx, "git", append(args, "--", r.repository.URL, r.clone)...)
	return err
}

func (r *LockRepository) Publish(ctx context.Context, lockFile string) error {
	lock, err := os.ReadFile(lockFile)
	if err != nil {
		return err
	}
	path := filepath.Join(r.repository.Dir, "flake.lock")
	if err := os.WriteFile(filepath.Join(r.clone, path), lock, 0o644); err != nil {
		return err
	}
	if _, err := r.git(ctx, "add", "--", path); err != nil {
		return err
	}
	changes, err := r.git(ctx, "status", "--porcelain", "--", path)
	if err != nil || len(changes) == 0 {
		return err
	}
	if _, err := r.git(ctx, "-c", "user.name="+author, "-c", "user.email="+author+"@localhost", "-c", "commit.gpgSign=false",
		"commit", "--quiet", "--message", message); err != nil {
		return err
	}
	_, err = r.git(ctx, "push", "--quiet", "origin", "HEAD")
	return err
}

func (r *LockRepository) git(ctx context.Context, args ...string) ([]byte, error) {
	return r.command(ctx, "git", append([]string{"-C", r.clone}, args...)...)
}
