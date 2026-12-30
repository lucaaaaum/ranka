package git

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"ranka/internal/domain/nix"
)

const (
	author  = "ranka"
	message = "Update flake.lock"
)

var _ nix.FlakeRepository = (*FlakeRepository)(nil)

// FlakeRepository fulfills the domain's contract through the Git CLI, which
// already knows how the machine authenticates.
type FlakeRepository struct {
	command    func(ctx context.Context, name string, args ...string) ([]byte, error)
	repository nix.Repository
	clone      string
}

// NewFlakeRepository takes over clone, a directory it empties at will.
func NewFlakeRepository(command func(ctx context.Context, name string, args ...string) ([]byte, error), repository nix.Repository, clone string) *FlakeRepository {
	return &FlakeRepository{command: command, repository: repository, clone: clone}
}

// Fetch clones again every time, so nothing left by an update that was cut
// short gets in the way. The clone is shallow, which Nix must be told.
func (r *FlakeRepository) Fetch(ctx context.Context) (nix.Flake, error) {
	clone, err := filepath.Abs(r.clone)
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(clone); err != nil {
		return "", err
	}
	args := []string{"clone", "--quiet", "--depth=1"}
	if r.repository.Branch != "" {
		args = append(args, "--branch="+r.repository.Branch)
	}
	if _, err := r.command(ctx, "git", append(args, "--", r.repository.URL, clone)...); err != nil {
		return "", err
	}
	commit, err := r.git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	query := url.Values{"rev": {strings.TrimSpace(string(commit))}, "shallow": {"1"}}
	if r.repository.Dir != "" {
		query.Set("dir", r.repository.Dir)
	}
	return nix.ParseFlake(fmt.Sprintf("git+file://%s?%s", clone, query.Encode()))
}

func (r *FlakeRepository) git(ctx context.Context, args ...string) ([]byte, error) {
	return r.command(ctx, "git", append([]string{"-C", r.clone}, args...)...)
}

func (r *FlakeRepository) PushLock(ctx context.Context, lockFile string) error {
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
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		return r.handOver(lockFile)
	}
	if _, err := r.git(ctx, "-c", "user.name="+author, "-c", "user.email="+author+"@localhost", "-c", "commit.gpgSign=false",
		"commit", "--quiet", "--message", message); err != nil {
		return err
	}
	if _, err := r.git(ctx, "push", "--quiet", "origin", "HEAD"); err != nil {
		return err
	}
	return r.handOver(lockFile)
}

func (r *FlakeRepository) handOver(lockFile string) error {
	return os.Remove(lockFile)
}
