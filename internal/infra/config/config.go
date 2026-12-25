package config

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/BurntSushi/toml"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

const (
	DefaultListen            = ":7265"
	DefaultStateDir          = "/var/lib/ranka"
	DefaultSocket            = "/run/ranka/ranka.sock"
	DefaultStatusSocket      = "/run/ranka-status.sock"
	DefaultHeartbeatInterval = 15 * time.Second
	minHeartbeatInterval     = time.Second
)

// Config is what a machine knows of the fleet and of its own place in it.
type Config struct {
	Self              fleet.Node
	Fleet             fleet.Fleet
	KeyFile           string
	Listen            string
	HeartbeatInterval time.Duration
	// Flake is what the builder builds the fleet from, and empty on the others
	// when they do not know it.
	Flake nix.Flake
	// Repository is where the builder fetches the flake and pushes its updated
	// lock.
	Repository nix.Repository
	// PushLock is whether the builder pushes the updated lock there.
	PushLock bool
	StateDir string
	Socket   string
	// StatusSocket is where other programs follow the state of the fleet, and
	// StatusGroup who may, besides root.
	StatusSocket string
	StatusGroup  string
}

type file struct {
	Node              string        `toml:"node"`
	KeyFile           string        `toml:"key_file"`
	Listen            string        `toml:"listen"`
	HeartbeatInterval time.Duration `toml:"heartbeat_interval"`
	Flake             string        `toml:"flake"`
	PushLock          bool          `toml:"push_lock"`
	Repository        string        `toml:"repository"`
	StateDir          string        `toml:"state_dir"`
	Socket            string        `toml:"socket"`
	StatusSocket      string        `toml:"status_socket"`
	StatusGroup       string        `toml:"status_group"`
	Nodes             []nodeEntry   `toml:"nodes"`
}

type nodeEntry struct {
	Name      string   `toml:"name"`
	Address   string   `toml:"address"`
	PublicKey string   `toml:"public_key"`
	Roles     []string `toml:"roles"`
}

// Load reports everything wrong with the file at once, unknown keys included,
// so a typo never passes for a default.
func Load(path string) (Config, error) {
	content := file{Listen: DefaultListen, HeartbeatInterval: DefaultHeartbeatInterval, PushLock: true, StateDir: DefaultStateDir, Socket: DefaultSocket, StatusSocket: DefaultStatusSocket}
	metadata, err := toml.DecodeFile(path, &content)
	if err != nil {
		return Config{}, fmt.Errorf("failed to read the configuration: %w", err)
	}

	var errs []error
	for _, key := range metadata.Undecoded() {
		errs = append(errs, fmt.Errorf("unknown key %s", key))
	}
	if content.KeyFile == "" {
		errs = append(errs, errors.New("key_file is missing"))
	}
	if content.HeartbeatInterval < minHeartbeatInterval {
		errs = append(errs, fmt.Errorf("heartbeat_interval must be at least %s", minHeartbeatInterval))
	}
	nodes := make([]fleet.Node, 0, len(content.Nodes))
	for _, entry := range content.Nodes {
		node, err := parseNode(entry)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		nodes = append(nodes, node)
	}
	members, err := fleet.NewFleet(nodes)
	if err != nil {
		errs = append(errs, err)
	}
	self, found := members.Named(nix.Host(content.Node))
	if len(errs) == 0 && !found {
		errs = append(errs, fmt.Errorf("node %q is not in nodes", content.Node))
	}
	var flake nix.Flake
	var repository nix.Repository
	if content.Flake != "" {
		if flake, err = nix.ParseFlake(content.Flake); err != nil {
			errs = append(errs, err)
		} else if repository, found = flake.Repository(); !found && slices.Contains(self.Roles, fleet.Builder) {
			errs = append(errs, fmt.Errorf("flake %q is not on a branch of a Git repository, such as github:owner/repo or git+ssh://host/repo", flake))
		}
	} else if slices.Contains(self.Roles, fleet.Builder) {
		errs = append(errs, errors.New("flake is missing, and this node is the builder"))
	}
	if content.Repository != "" {
		repository.URL = content.Repository
	}
	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration in %s:\n%w", path, err)
	}
	return Config{
		Self:              self,
		Fleet:             members,
		KeyFile:           content.KeyFile,
		Listen:            content.Listen,
		HeartbeatInterval: content.HeartbeatInterval,
		Flake:             flake,
		Repository:        repository,
		PushLock:          content.PushLock,
		StateDir:          content.StateDir,
		Socket:            content.Socket,
		StatusSocket:      content.StatusSocket,
		StatusGroup:       content.StatusGroup,
	}, nil
}

func parseNode(entry nodeEntry) (fleet.Node, error) {
	name, nameErr := nix.ParseHost(entry.Name)
	key, keyErr := fleet.ParsePublicKey(entry.PublicKey)
	_, _, addressErr := net.SplitHostPort(entry.Address)
	roles := make([]fleet.Role, 0, len(entry.Roles))
	var roleErrs []error
	for _, name := range entry.Roles {
		role, err := fleet.ParseRole(name)
		roles, roleErrs = append(roles, role), append(roleErrs, err)
	}
	if err := errors.Join(nameErr, keyErr, addressErr, errors.Join(roleErrs...)); err != nil {
		return fleet.Node{}, fmt.Errorf("node %q: %w", entry.Name, err)
	}
	return fleet.Node{Name: name, Address: entry.Address, PublicKey: key, Roles: roles}, nil
}
