package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/user"
	"strconv"
	"sync"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

// ListenToReaders opens the socket through which other programs of this
// machine follow the state of the fleet. Besides root, only group reaches it,
// or nobody when group is empty.
func ListenToReaders(path, group string) (net.Listener, error) {
	server, err := listen(path, 0o755)
	if err != nil || group == "" {
		return server, err
	}
	if err := openTo(path, group); err != nil {
		return nil, errors.Join(err, server.Close())
	}
	return server, nil
}

func openTo(path, group string) error {
	found, err := user.LookupGroup(group)
	if err != nil {
		return err
	}
	id, err := strconv.Atoi(found.Gid)
	if err != nil {
		return err
	}
	if err := os.Chown(path, -1, id); err != nil {
		return err
	}
	// Connecting to a socket takes the permission to write to it.
	return os.Chmod(path, 0o660)
}

// ServeState sends every program that connects the state of the fleet, as a
// line of JSON, at once and whenever it changes, until ctx ends. It takes no
// orders. watch gives the state and a channel that is closed once it changes.
func ServeState(ctx context.Context, server net.Listener, watch func() (fleet.Status, <-chan struct{})) {
	var readers sync.WaitGroup
	defer readers.Wait()
	accept(ctx, server, func(conn net.Conn) {
		readers.Go(func() {
			if err := follow(ctx, conn, watch); err != nil {
				log.Debug("A program stopped following the state", "err", err)
			}
		})
	})
}

func follow(ctx context.Context, conn net.Conn, watch func() (fleet.Status, <-chan struct{})) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	defer conn.Close()
	go func() {
		defer cancel()
		_, _ = io.Copy(io.Discard, conn)
	}()

	var last []byte
	for {
		status, changed := watch()
		if state := EncodeState(status); !bytes.Equal(state, last) {
			if err := conn.SetWriteDeadline(time.Now().Add(answerTimeout)); err != nil {
				return err
			}
			if _, err := conn.Write(state); err != nil {
				return err
			}
			last = state
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
	}
}

// state is what other programs read, so its keys must stay as they are.
type state struct {
	Nodes []nodeState `json:"nodes"`
}

type nodeState struct {
	Name      nix.Host          `json:"name"`
	Self      bool              `json:"self"`
	Roles     []fleet.Role      `json:"roles"`
	Address   string            `json:"address"`
	Connected bool              `json:"connected"`
	Since     time.Time         `json:"since"`
	System    fleet.UpdateState `json:"system"`
	// Failed tells an outdated node that tried to switch and could not.
	Failed bool `json:"failed"`
	// Activity is null when the node is doing nothing for an update.
	Activity *fleet.Activity `json:"activity"`
	// Peers is null when it is unknown.
	Peers []nix.Host `json:"peers"`
}

// systemOf keeps the values programs already know, since a node that failed
// to switch is outdated too.
func systemOf(update fleet.UpdateState) fleet.UpdateState {
	if update == fleet.Failed {
		return fleet.Outdated
	}
	return update
}

// EncodeState gives the state as a line of JSON.
func EncodeState(status fleet.Status) []byte {
	encoded := state{Nodes: []nodeState{}}
	for i, node := range status {
		var activity *fleet.Activity
		if node.Activity != fleet.Idle {
			activity = &node.Activity
		}
		encoded.Nodes = append(encoded.Nodes, nodeState{
			Name:      node.Node.Name,
			Self:      i == 0,
			Roles:     append([]fleet.Role{}, node.Node.Roles...),
			Address:   node.Node.Address,
			Connected: node.Connected,
			Since:     node.Since.UTC().Truncate(time.Second),
			System:    systemOf(node.Update),
			Failed:    node.Update == fleet.Failed,
			Activity:  activity,
			Peers:     node.Peers,
		})
	}
	line, err := json.Marshal(encoded)
	if err != nil {
		panic(err)
	}
	return append(line, '\n')
}
