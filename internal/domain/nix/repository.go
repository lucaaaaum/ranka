package nix

import (
	"context"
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
	// Fetch gets the repository as it is now, and gives the flake at the commit
	// it got, on this machine, so everything built from it comes from that
	// commit and Nix needs no credentials of its own to reach the repository.
	Fetch(ctx context.Context) (Flake, error)
	// PushLock commits the lock on top of what Fetch got and pushes it, unless
	// it is the one already there. It never overrides what others pushed in the
	// meantime. Once the repository has the lock, it removes lockFile, so what
	// is left there is always a lock the repository lacks.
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
