package nix

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Repository is the Git repository a flake lives in.
type Repository struct {
	URL string
	// Branch is empty for the repository's default one.
	Branch string
	// Dir is where the flake is in the repository, and empty for its root.
	Dir string
}

// FlakeRepository is where the fleet's flake comes from and where its updated
// lock goes.
type FlakeRepository interface {
	// Fetch gets the repository as it is now, and tells its commit.
	Fetch(ctx context.Context) (commit string, err error)
	// PushLock commits the lock on top of what Fetch got and pushes it, unless
	// it is the one already there. It never overrides what others pushed in the
	// meantime.
	PushLock(ctx context.Context, lockFile string) error
}

// Repository finds none for a flake that is not in a Git repository, or that
// is pinned to a commit, which can't receive another lock. GitHub's are
// reached through SSH, since pushing needs credentials and a machine's are
// usually a key.
func (f Flake) Repository() (Repository, bool) {
	reference, err := url.Parse(string(f))
	if err != nil {
		return Repository{}, false
	}
	query := reference.Query()
	repository := Repository{Branch: query.Get("ref"), Dir: query.Get("dir")}
	if transport, isGit := strings.CutPrefix(reference.Scheme, "git+"); isGit {
		reference.Scheme, reference.RawQuery = transport, ""
		repository.URL = reference.String()
	} else if reference.Scheme == "github" {
		parts := strings.SplitN(reference.Opaque, "/", 3)
		if len(parts) < 2 {
			return Repository{}, false
		}
		if len(parts) == 3 {
			repository.Branch = parts[2]
		}
		repository.URL = "git@github.com:" + parts[0] + "/" + parts[1] + ".git"
	}
	if repository.URL == "" || query.Has("rev") || commitPattern.MatchString(repository.Branch) {
		return Repository{}, false
	}
	return repository, true
}

// At pins a flake that has a Repository to one of its commits, so everything
// built from it comes from the same one, whatever Nix has in its cache.
func (f Flake) At(commit string) (Flake, error) {
	if _, found := f.Repository(); !found {
		return "", fmt.Errorf("%s is not in a Git repository ranka can fetch", f)
	}
	reference, err := url.Parse(string(f))
	if err != nil {
		return "", err
	}
	query := reference.Query()
	if reference.Scheme == "github" {
		parts := strings.SplitN(reference.Opaque, "/", 3)
		reference.Opaque = parts[0] + "/" + parts[1] + "/" + commit
		// Nix takes either a branch or a commit from GitHub, never both.
		query.Del("ref")
	} else {
		query.Set("rev", commit)
	}
	reference.RawQuery = query.Encode()
	return Flake(reference.String()), nil
}
