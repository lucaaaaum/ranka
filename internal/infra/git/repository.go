package git

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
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

// KeepLock forgets the old origin first, so being cut short leaves a lock of
// unknown origin, which is never used, rather than one with the wrong origin.
func (r *FlakeRepository) KeepLock(updated, lockFile string) error {
	origin, err := r.origin()
	if err != nil {
		return err
	}
	if err := removeIfThere(originFile(lockFile)); err != nil {
		return err
	}
	if err := os.Rename(updated, lockFile); err != nil {
		return err
	}
	return os.WriteFile(originFile(lockFile), []byte(origin), 0o600)
}

// origin identifies the flake by the files that decide its inputs, since the
// clone is too shallow to compare commits, and a commit that leaves both alone
// does not make a lock stale.
func (r *FlakeRepository) origin() (string, error) {
	dir := filepath.Join(r.clone, r.repository.Dir)
	flake, err := os.ReadFile(filepath.Join(dir, "flake.nix"))
	if err != nil {
		return "", err
	}
	lock, err := os.ReadFile(filepath.Join(dir, "flake.lock"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return fmt.Sprintf("%x %x", sha256.Sum256(flake), sha256.Sum256(lock)), nil
}

func removeIfThere(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func originFile(lockFile string) string {
	return lockFile + ".origin"
}

func (r *FlakeRepository) KeptLock(lockFile string) (string, error) {
	if _, err := os.Stat(lockFile); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	current, err := r.origin()
	if err != nil {
		return "", err
	}
	kept, err := os.ReadFile(originFile(lockFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if string(kept) != current {
		return "", nix.ErrStaleLock
	}
	return lockFile, nil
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
	return errors.Join(os.Remove(lockFile), removeIfThere(originFile(lockFile)))
}
