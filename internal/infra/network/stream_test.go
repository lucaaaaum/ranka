package network

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"testing"
	"time"

	"ranka/internal/domain/fleet"
)

func TestStreamsGoBothWays(t *testing.T) {
	ada, machado := newPair(t)
	adaNetwork, adaHeard, _ := ada.start(t, machado.Node)
	machadoNetwork, machadoHeard, _ := machado.start(t, ada.Node)
	adaHeard.expect(t, event{"joined", machado.Id(), ""})
	machadoHeard.expect(t, event{"joined", ada.Id(), ""})
	sent := make([]byte, 4*maxMessageSize)
	rand.Read(sent)

	for _, test := range []struct {
		name  string
		from  *Network
		to    machine
		heard events
		self  machine
	}{
		{"from the node that dials", adaNetwork, machado, machadoHeard, ada},
		{"from the node that waits", machadoNetwork, ada, adaHeard, machado},
	} {
		t.Run(test.name, func(t *testing.T) {
			stream, err := test.from.Open(t.Context(), test.to.Id())
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			test.heard.expect(t, event{"opened", test.self.Id(), ""})
			go stream.Write(sent)
			echoed := make([]byte, len(sent))
			if _, err := io.ReadFull(stream, echoed); err != nil || !bytes.Equal(echoed, sent) {
				t.Errorf("the stream did not bring back what went in: %v", err)
			}
		})
	}
}

func TestOpenRefuses(t *testing.T) {
	ada, machado := newPair(t)
	fromAda, _, _ := ada.start(t, machado.Node)
	machado.server.Close()

	if _, err := fromAda.Open(t.Context(), machado.Id()); err == nil {
		t.Error("Open gave no error with the node off")
	}
	if _, err := fromAda.Open(t.Context(), "capitu"); !errors.Is(err, fleet.ErrUnreachable) {
		t.Errorf("Open to a stranger = %v", err)
	}
}

func TestOpenWaitsForTheOtherNodeToDial(t *testing.T) {
	ada, machado := newPair(t)
	network, heard, _ := machado.start(t, ada.Node)
	if _, err := network.Open(t.Context(), ada.Id()); !errors.Is(err, fleet.ErrUnreachable) {
		t.Errorf("Open to a node that is not connected = %v", err)
	}

	mustGreet(t, ada, machado)
	heard.expect(t, event{"joined", ada.Id(), ""})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := network.Open(ctx, ada.Id()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Open to a node that never dials = %v", err)
	}
}

func TestStreamNobodyAskedForEndsWithTheNetwork(t *testing.T) {
	ada, machado := newPair(t)
	_, _, stop := machado.start(t, ada.Node)
	connection, err := connect(t, ada, machado, protocolRequested)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(testHeartbeat)
	stop()
	if _, _, err := connection.read(); err == nil {
		t.Error("the stream stayed open")
	}
}
