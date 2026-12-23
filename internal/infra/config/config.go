package config

import (
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/BurntSushi/toml"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

const (
	DefaultListen            = ":7265"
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
}

type file struct {
	Node              string        `toml:"node"`
	KeyFile           string        `toml:"key_file"`
	Listen            string        `toml:"listen"`
	HeartbeatInterval time.Duration `toml:"heartbeat_interval"`
	Nodes             []nodeEntry   `toml:"nodes"`
}

type nodeEntry struct {
	Name      string `toml:"name"`
	Address   string `toml:"address"`
	PublicKey string `toml:"public_key"`
}

// Load reports everything wrong with the file at once, unknown keys included,
// so a typo never passes for a default.
func Load(path string) (Config, error) {
	content := file{Listen: DefaultListen, HeartbeatInterval: DefaultHeartbeatInterval}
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
	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration in %s:\n%w", path, err)
	}
	return Config{
		Self:              self,
		Fleet:             members,
		KeyFile:           content.KeyFile,
		Listen:            content.Listen,
		HeartbeatInterval: content.HeartbeatInterval,
	}, nil
}

func parseNode(entry nodeEntry) (fleet.Node, error) {
	name, nameErr := nix.ParseHost(entry.Name)
	key, keyErr := fleet.ParsePublicKey(entry.PublicKey)
	_, _, addressErr := net.SplitHostPort(entry.Address)
	if err := errors.Join(nameErr, keyErr, addressErr); err != nil {
		return fleet.Node{}, fmt.Errorf("node %q: %w", entry.Name, err)
	}
	return fleet.Node{Name: name, Address: entry.Address, PublicKey: key}, nil
}
