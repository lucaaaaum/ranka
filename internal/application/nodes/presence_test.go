package nodes

import (
	"context"
	"io"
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

func (n fakeNetwork) Run(ctx context.Context, listener fleet.Listener) error {
	listener.Joined(n.node)
	listener.Received(n.node, []byte("hello"))
	listener.Opened(ctx, n.node, nil)
	listener.Left(n.node)
	return nil
}

func TestRunLogsNodesByName(t *testing.T) {
	var logs strings.Builder
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ada := fleet.Node{Name: "ada"}
	var received, opened string

	if err := Run(t.Context(), fakeNetwork{node: ada.Id()}, fleet.Fleet{ada}, func(from fleet.Node, message []byte) { received = string(from.Name) + ": " + string(message) }, func(_ context.Context, from fleet.Node, _ io.ReadWriteCloser) { opened = string(from.Name) }); err != nil {
		t.Fatal(err)
	}

	if got := strings.Count(logs.String(), "node=ada"); got != 2 {
		t.Errorf("logged ada %d times, want 2:\n%s", got, logs.String())
	}
	if received != "ada: hello" || opened != "ada" {
		t.Errorf("received %q and a stream from %q", received, opened)
	}
}
