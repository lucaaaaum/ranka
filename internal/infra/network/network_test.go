package network

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"ranka/internal/domain/fleet"
)

const (
	testHeartbeat = 100 * time.Millisecond
	patience      = 10 * time.Second
)

type event struct {
	kind    string
	node    fleet.NodeId
	message string
}

type events chan event

func (e events) Joined(node fleet.NodeId) { e <- event{"joined", node, ""} }
func (e events) Left(node fleet.NodeId)   { e <- event{"left", node, ""} }
func (e events) Received(from fleet.NodeId, message []byte) {
	e <- event{"received", from, string(message)}
}

func (e events) Opened(_ context.Context, from fleet.NodeId, stream io.ReadWriteCloser) {
	e <- event{"opened", from, ""}
	io.Copy(stream, stream)
}

func (e events) expect(t *testing.T, want event) {
	t.Helper()
	select {
	case got := <-e:
		if got != want {
			t.Fatalf("heard %v, want %v", got, want)
		}
	case <-time.After(patience):
		t.Fatalf("heard nothing, want %v", want)
	}
}

type machine struct {
	fleet.Node
	key    ed25519.PrivateKey
	server net.Listener
}

// newPair gives two machines, the first being the one that dials.
func newPair(t *testing.T) (dialer, waiter machine) {
	t.Helper()
	dialer, waiter = newMachine(t), newMachine(t)
	if dialer.Id() > waiter.Id() {
		return waiter, dialer
	}
	return dialer, waiter
}

func newMachine(t *testing.T) machine {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	server := listen(t, "127.0.0.1:0")
	return machine{Node: fleet.Node{Address: server.Addr().String(), PublicKey: public}, key: private, server: server}
}

func listen(t *testing.T, address string) net.Listener {
	t.Helper()
	server, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	return server
}

func (m machine) start(t *testing.T, others ...fleet.Node) (network *Network, heard events, stop func()) {
	t.Helper()
	network, err := New(m.server, m.key, others, testHeartbeat)
	if err != nil {
		t.Fatal(err)
	}
	heard = make(events, 100)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- network.Run(ctx, heard) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run = %v, want nil", err)
			}
		case <-time.After(patience):
			t.Error("Run did not stop with its context")
		}
	}
	t.Cleanup(stop)
	return network, heard, stop
}

func TestNodesKeepInTouch(t *testing.T) {
	ada, machado := newPair(t)
	adaNetwork, adaHeard, _ := ada.start(t, machado.Node)
	machadoNetwork, machadoHeard, stopMachado := machado.start(t, ada.Node)
	adaHeard.expect(t, event{"joined", machado.Id(), ""})
	machadoHeard.expect(t, event{"joined", ada.Id(), ""})

	time.Sleep(2 * missedHeartbeats * testHeartbeat)

	for _, message := range []string{"update", ""} {
		if err := adaNetwork.Send(machado.Id(), []byte(message)); err != nil {
			t.Fatal(err)
		}
		machadoHeard.expect(t, event{"received", ada.Id(), message})
	}
	if err := machadoNetwork.Send(ada.Id(), []byte("done")); err != nil {
		t.Fatal(err)
	}
	adaHeard.expect(t, event{"received", machado.Id(), "done"})

	stopMachado()
	adaHeard.expect(t, event{"left", machado.Id(), ""})
	if err := adaNetwork.Send(machado.Id(), nil); !errors.Is(err, fleet.ErrUnreachable) {
		t.Errorf("Send to a node that left = %v, want %v", err, fleet.ErrUnreachable)
	}

	machado.server = listen(t, machado.Address)
	_, machadoHeard, _ = machado.start(t, ada.Node)
	adaHeard.expect(t, event{"joined", machado.Id(), ""})
	machadoHeard.expect(t, event{"joined", ada.Id(), ""})
}

func TestSendRefuses(t *testing.T) {
	ada, machado := newPair(t)
	network, heard, _ := ada.start(t, machado.Node)
	machado.start(t, ada.Node)
	heard.expect(t, event{"joined", machado.Id(), ""})

	if err := network.Send("capitu", nil); !errors.Is(err, fleet.ErrUnreachable) {
		t.Errorf("Send to a stranger = %v, want %v", err, fleet.ErrUnreachable)
	}
	if err := network.Send(machado.Id(), make([]byte, maxMessageSize+1)); err == nil {
		t.Error("Send took a message over the limit")
	}
	if err := network.Send(machado.Id(), []byte("still here")); err != nil {
		t.Errorf("Send after a message over the limit = %v", err)
	}
}

func TestStrangersNeverJoin(t *testing.T) {
	stranger, machado := newPair(t)
	expected := newMachine(t)
	_, strangerHeard, _ := stranger.start(t, machado.Node)
	_, machadoHeard, _ := machado.start(t, expected.Node)

	select {
	case got := <-strangerHeard:
		t.Errorf("the stranger heard %v", got)
	case got := <-machadoHeard:
		t.Errorf("the node heard %v from a stranger", got)
	case <-time.After(5 * testHeartbeat):
	}
}

func TestDialerRefusesAnotherKey(t *testing.T) {
	ada, machado := newPair(t)
	impostor := newMachine(t)
	_, heard, _ := ada.start(t, fleet.Node{Address: impostor.Address, PublicKey: machado.PublicKey})
	impostor.start(t, ada.Node)

	select {
	case got := <-heard:
		t.Errorf("heard %v from an impostor", got)
	case <-time.After(5 * testHeartbeat):
	}
}

// connect opens a connection by hand, to misbehave on it.
func connect(t *testing.T, from, to machine, protocols ...string) (*connection, error) {
	t.Helper()
	certificate, err := certificateOf(from.key)
	if err != nil {
		t.Fatal(err)
	}
	if len(protocols) == 0 {
		protocols = []string{protocol}
	}
	config := tlsConfig(certificate, func(fleet.NodeId) bool { return true }, protocols...)
	conn, err := tls.Dial("tcp", to.Address, config)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { conn.Close() })
	return &connection{conn: conn, timeout: patience}, nil
}

func mustGreet(t *testing.T, from, to machine) *connection {
	t.Helper()
	connection, err := connect(t, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if err := connection.greet(); err != nil {
		t.Fatal(err)
	}
	return connection
}

func TestSilentNodeLeaves(t *testing.T) {
	ada, machado := newPair(t)
	_, heard, _ := machado.start(t, ada.Node)

	mustGreet(t, ada, machado)

	heard.expect(t, event{"joined", ada.Id(), ""})
	heard.expect(t, event{"left", ada.Id(), ""})
}

func TestNewConnectionReplacesTheOldOne(t *testing.T) {
	ada, machado := newPair(t)
	_, heard, _ := machado.start(t, ada.Node)

	mustGreet(t, ada, machado)
	heard.expect(t, event{"joined", ada.Id(), ""})
	second := mustGreet(t, ada, machado)

	heard.expect(t, event{"left", ada.Id(), ""})
	heard.expect(t, event{"joined", ada.Id(), ""})
	if err := second.write(kindMessage, []byte("back")); err != nil {
		t.Fatal(err)
	}
	heard.expect(t, event{"received", ada.Id(), "back"})
}

func TestBrokenFrames(t *testing.T) {
	ada, machado := newPair(t)
	_, heard, _ := machado.start(t, ada.Node)

	early, err := connect(t, ada, machado)
	if err != nil {
		t.Fatal(err)
	}
	if err := early.write(kindMessage, []byte("too early")); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err := early.read(); err != nil {
			break
		}
	}

	huge := mustGreet(t, ada, machado)
	heard.expect(t, event{"joined", ada.Id(), ""})
	if _, err := huge.conn.Write([]byte{kindMessage, 0xff, 0xff, 0xff, 0xff}); err != nil {
		t.Fatal(err)
	}
	heard.expect(t, event{"left", ada.Id(), ""})
}

func TestAnotherProtocolIsRefused(t *testing.T) {
	ada, machado := newPair(t)
	machado.start(t, ada.Node)

	if _, err := connect(t, ada, machado, "ranka/0"); err == nil {
		t.Error("a node of another protocol connected")
	}
}

func TestRunFailsWhenItsServerCloses(t *testing.T) {
	ada, machado := newPair(t)
	network, err := New(ada.server, ada.key, []fleet.Node{machado.Node}, testHeartbeat)
	if err != nil {
		t.Fatal(err)
	}
	ada.server.Close()

	if err := network.Run(t.Context(), make(events, 10)); err == nil {
		t.Error("Run gave no error with its server closed")
	}
}
