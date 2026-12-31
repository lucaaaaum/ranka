package nix

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/nix"
)

const daemonSocket = "/nix/var/nix/daemon-socket/socket"

// Send makes the other machine's Nix daemon look like one of this machine, so
// Nix itself finds out what is missing there and sends nothing else.
func (s *Service) Send(ctx context.Context, path nix.StorePath, open func(context.Context) (io.ReadWriteCloser, error)) error {
	dir, err := os.MkdirTemp("", "ranka-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "socket")
	server, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}

	var forwarding sync.WaitGroup
	defer forwarding.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer server.Close()
	forwarding.Go(func() { s.forward(ctx, server, open) })

	// The connection already proves who sends the path, so it needs no
	// signature.
	_, err = s.nix(ctx, "copy", "--no-check-sigs", "--to", "unix://"+socket, string(path))
	return err
}

func (s *Service) forward(ctx context.Context, server net.Listener, open func(context.Context) (io.ReadWriteCloser, error)) {
	var streams sync.WaitGroup
	defer streams.Wait()
	for {
		conn, err := server.Accept()
		if err != nil {
			return
		}
		streams.Go(func() {
			defer conn.Close()
			stream, err := open(ctx)
			if err != nil {
				log.Error("Failed to reach the other machine's store", "err", err)
				return
			}
			if err := join(ctx, conn, stream, s.silence); err != nil {
				log.Debug("A transfer ended", "err", err)
			}
		})
	}
}

// join passes on what each side says until one of them is done, or neither
// says anything for as long as silence, and closes both.
func join(ctx context.Context, one, other io.ReadWriteCloser, silence time.Duration) error {
	closeBoth := func() { one.Close(); other.Close() }
	defer context.AfterFunc(ctx, closeBoth)()

	var copying sync.WaitGroup
	results := make(chan error, 2)
	heard := make(chan struct{}, 1)
	for _, pair := range [][2]io.ReadWriteCloser{{one, other}, {other, one}} {
		copying.Go(func() {
			_, err := io.Copy(pair[0], hearing{Reader: pair[1], heard: heard})
			results <- err
			closeBoth()
		})
	}
	done := make(chan struct{})
	defer close(done)
	go cutWhenSilent(heard, done, silence, closeBoth)
	copying.Wait()
	// Only the first result tells how it ended: the second is the closing.
	return <-results
}

func (s *Service) Receive(ctx context.Context, stream io.ReadWriteCloser) error {
	daemon, err := new(net.Dialer).DialContext(ctx, "unix", s.daemonSocket)
	if err != nil {
		return errors.Join(fmt.Errorf("failed to reach the Nix daemon: %w", err), stream.Close())
	}
	return join(ctx, daemon, stream, s.silence)
}

// hearing tells heard every time something is read.
type hearing struct {
	io.Reader
	heard chan<- struct{}
}

func (h hearing) Read(p []byte) (int, error) {
	n, err := h.Reader.Read(p)
	if n > 0 {
		select {
		case h.heard <- struct{}{}:
		default:
		}
	}
	return n, err
}

func cutWhenSilent(heard <-chan struct{}, done <-chan struct{}, silence time.Duration, cut func()) {
	timer := time.NewTimer(silence)
	defer timer.Stop()
	for {
		select {
		case <-done:
			return
		case <-heard:
			timer.Reset(silence)
		case <-timer.C:
			log.Warn("Cut a transfer that went silent", "silence", silence)
			cut()
			return
		}
	}
}
