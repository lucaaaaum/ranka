package nodes

import (
	"context"
	"os"
	"strings"
	"testing"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
)

type fakeNetwork struct {
	fleet.Network
	node fleet.NodeId
}

func (n fakeNetwork) Run(_ context.Context, listener fleet.Listener) error {
	listener.Joined(n.node)
	listener.Received(n.node, []byte("hello"))
	listener.Left(n.node)
	return nil
}

func TestRunLogsNodesByName(t *testing.T) {
	var logs strings.Builder
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ada := fleet.Node{Name: "ada"}

	if err := Run(t.Context(), fakeNetwork{node: ada.Id()}, fleet.Fleet{ada}); err != nil {
		t.Fatal(err)
	}

	if got := strings.Count(logs.String(), "node=ada"); got != 3 {
		t.Errorf("logged ada %d times, want 3:\n%s", got, logs.String())
	}
}
