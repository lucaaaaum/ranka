package nodes

import (
	"context"
	"crypto/ed25519"
	"io"
	"os"
	"strings"
	"testing"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
)

type fakeNetwork struct {
	fleet.Network
	run func(ctx context.Context, listener fleet.Listener)
}

func (n fakeNetwork) Run(ctx context.Context, listener fleet.Listener) error {
	n.run(ctx, listener)
	return nil
}

func TestPresence(t *testing.T) {
	var logs strings.Builder
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ada := fleet.Node{Name: "ada", PublicKey: ed25519.PublicKey("a")}
	machado := fleet.Node{Name: "machado", PublicKey: ed25519.PublicKey("m")}
	grace := fleet.Node{Name: "grace", PublicKey: ed25519.PublicKey("g")}
	presence := NewPresence(machado, fleet.Fleet{ada, machado, grace})
	expect := func(moment string, adaConnected bool) fleet.Connection {
		t.Helper()
		status := presence.Status()
		if status.Self.Name != "machado" || len(status.Connections) != 2 || status.Connections[0].Node.Name != "ada" || status.Connections[1].Node.Name != "grace" {
			t.Fatalf("%s, Status = %+v", moment, status)
		}
		if status.Connections[0].Connected != adaConnected || status.Connections[1].Connected {
			t.Errorf("%s, Status = %+v, want ada connected: %v, and grace not", moment, status, adaConnected)
		}
		return status.Connections[0]
	}
	var received, opened string
	network := fakeNetwork{run: func(ctx context.Context, listener fleet.Listener) {
		started := expect("at the start", false)
		listener.Joined(ada.Id())
		joined := expect("once ada joined", true)
		listener.Received(ada.Id(), []byte("hello"))
		listener.Opened(ctx, ada.Id(), nil)
		listener.Left(ada.Id())
		left := expect("once ada left", false)
		if !joined.Since.After(started.Since) || !left.Since.After(joined.Since) {
			t.Errorf("ada changed at %v, %v and %v", started.Since, joined.Since, left.Since)
		}
	}}

	receive := func(from fleet.Node, message []byte) { received = string(from.Name) + ": " + string(message) }
	serve := func(_ context.Context, from fleet.Node, _ io.ReadWriteCloser) { opened = string(from.Name) }
	if err := presence.Run(t.Context(), network, receive, serve); err != nil {
		t.Fatal(err)
	}

	if got := strings.Count(logs.String(), "node=ada"); got != 2 {
		t.Errorf("logged ada %d times, want 2:\n%s", got, logs.String())
	}
	if received != "ada: hello" || opened != "ada" {
		t.Errorf("received %q and a stream from %q", received, opened)
	}
}
