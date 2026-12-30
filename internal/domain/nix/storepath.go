package nix

import (
	"context"
	"fmt"
	"io"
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
	// Send adds the path to another machine's store, which must Receive every
	// stream open gives. Only what is missing there is sent.
	Send(ctx context.Context, path StorePath, open func(context.Context) (io.ReadWriteCloser, error)) error
	// Receive gives whoever is on the other side of the stream full control of
	// this machine's store, until the stream ends.
	Receive(ctx context.Context, stream io.ReadWriteCloser) error
	// Keep holds on to the path as host's system, in place of the one it held
	// before, so collecting garbage never removes it.
	Keep(host Host, path StorePath) error
}

// SystemService changes the system the local machine runs.
type SystemService interface {
	// Activate also makes the system the one the machine boots into.
	Activate(ctx context.Context, system StorePath) error
	// Current gives the system the machine runs, whoever switched to it.
	Current() (StorePath, error)
}
