package nix

import (
	"context"
	"fmt"
	"regexp"
)

var storePathPattern = regexp.MustCompile(`^/nix/store/[0-9a-df-np-sv-z]{32}-[0-9A-Za-z+._?=-]+$`)

// StorePath is a path at the top of the Nix store.
type StorePath string

// ParseStorePath accepts only paths at the top of the store, so a node never
// activates a system from anywhere else.
func ParseStorePath(path string) (StorePath, error) {
	if !storePathPattern.MatchString(path) {
		return "", fmt.Errorf("invalid store path %q", path)
	}
	return StorePath(path), nil
}

// StoreService acts on a store path along with everything it depends on.
type StoreService interface {
	// Sign signs with the private key in keyFile, so nodes that trust the key
	// accept the path.
	Sign(ctx context.Context, path StorePath, keyFile string) error
	Copy(ctx context.Context, path StorePath, to Host) error
}

// SystemService changes the system the local machine runs.
type SystemService interface {
	// Activate also makes the system the one the machine boots into.
	Activate(ctx context.Context, system StorePath) error
}
