package nix

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// echoing makes the service answer whatever it hears, in place of the Nix
// daemon.
func echoing(service *Service) {
	service.receiver, service.receiverUser = []string{"cat"}, ""
}

// talkingNix says something to the store it is told to copy to, and gives
// what it hears back.
func talkingNix(heard *string, line *string) Command {
	return func(_ context.Context, _ string, args ...string) ([]byte, error) {
		*line = strings.Join(args, " ")
		for _, arg := range args {
			socket, found := strings.CutPrefix(arg, "unix://")
			if !found {
				continue
			}
			conn, err := net.Dial("unix", socket)
			if err != nil {
				return nil, err
			}
			defer conn.Close()
			if _, err := conn.Write([]byte("casmurro")); err != nil {
				return nil, err
			}
			answer := make([]byte, len("casmurro"))
			_, err = io.ReadFull(conn, answer)
			*heard = string(answer)
			return nil, err
		}
		return nil, errors.New("no store to copy to")
	}
}

func TestSendReachesTheOtherDaemon(t *testing.T) {
	receiver := NewService(nil)
	echoing(receiver)
	received := make(chan error, 1)
	open := func(ctx context.Context) (io.ReadWriteCloser, error) {
		near, far := net.Pipe()
		go func() { received <- receiver.Receive(ctx, far) }()
		return near, nil
	}
	var heard, line string

	if err := NewService(talkingNix(&heard, &line)).Send(t.Context(), system, open); err != nil {
		t.Fatal(err)
	}

	if heard != "casmurro" {
		t.Errorf("heard %q from the other daemon", heard)
	}
	if !strings.Contains(line, "copy --to unix://") || !strings.HasSuffix(line, string(system)) {
		t.Errorf("ran nix %q", line)
	}
	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Error("Receive went on after the transfer")
	}
}

func TestSendFails(t *testing.T) {
	var heard, line string
	unreachable := func(context.Context) (io.ReadWriteCloser, error) { return nil, errors.New("unreachable") }
	if err := NewService(talkingNix(&heard, &line)).Send(t.Context(), system, unreachable); err == nil {
		t.Error("Send gave no error with the other machine unreachable")
	}

	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	if err := NewService(nil).Send(t.Context(), system, nil); err == nil {
		t.Error("Send gave no error without a place for its socket")
	}
	deep := filepath.Join(t.TempDir(), strings.Repeat("a", 200))
	if err := os.Mkdir(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", deep)
	if err := NewService(nil).Send(t.Context(), system, nil); err == nil {
		t.Error("Send gave no error with a socket path too long")
	}
}

func TestReceiveEnds(t *testing.T) {
	service := NewService(nil)
	service.receiver = []string{filepath.Join(t.TempDir(), "missing")}
	near, far := net.Pipe()
	if err := service.Receive(t.Context(), far); err == nil {
		t.Error("Receive gave no error without a daemon")
	}
	if _, err := near.Write([]byte("hello")); err == nil {
		t.Error("Receive left the stream open")
	}

	echoing(service)
	_, far = net.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); service.Receive(ctx, far) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Receive went on after its context")
	}
}

func TestReceiveCutsASilentTransfer(t *testing.T) {
	service := NewService(nil)
	echoing(service)
	service.silence = 50 * time.Millisecond
	near, far := net.Pipe()
	defer near.Close()
	done := make(chan error, 1)
	go func() { done <- service.Receive(t.Context(), far) }()
	if _, err := near.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := near.Read(make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Receive went on through the silence")
	}
}

func TestReceiveAsAnotherUser(t *testing.T) {
	if credential, err := credentialOf("root"); err != nil || credential.Uid != 0 || credential.Gid != 0 {
		t.Errorf("credentialOf(root) = %+v, %v", credential, err)
	}
	service := NewService(nil)
	service.receiverUser = "nobody-ranka-knows"
	near, far := net.Pipe()
	defer near.Close()
	if err := service.Receive(t.Context(), far); err == nil {
		t.Error("Receive gave no error as a user that does not exist")
	}
}
