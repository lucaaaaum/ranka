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

// LockRepository keeps the flake's lock in its repository.
type LockRepository interface {
	// Prepare gets the repository as it is now, so Publish never overrides
	// what others push in the meantime.
	Prepare(ctx context.Context) error
	// Publish commits and pushes the lock, unless it is the one already there.
	Publish(ctx context.Context, lockFile string) error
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
