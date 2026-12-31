package nix

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/nix"
)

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

	_, err = s.nix(ctx, "copy", "--to", "unix://"+socket, string(path))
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

// Receive hands the stream to a Nix daemon that runs as an unprivileged user,
// which passes it on to the machine's own daemon. That one never trusts such a
// user, so it adds only paths signed by a key in trusted-public-keys, whatever
// the sender asks: what a supplier sends must come from a builder.
func (s *Service) Receive(ctx context.Context, stream io.ReadWriteCloser) error {
	daemon, err := s.untrustedDaemon(ctx)
	if err != nil {
		return errors.Join(fmt.Errorf("failed to reach the Nix daemon: %w", err), stream.Close())
	}
	return errors.Join(join(ctx, daemon, stream, s.silence), daemon.wait())
}

func (s *Service) untrustedDaemon(ctx context.Context) (*process, error) {
	command := exec.CommandContext(ctx, s.receiver[0], s.receiver[1:]...)
	command.Stderr = os.Stderr
	if s.receiverUser != "" {
		credential, err := credentialOf(s.receiverUser)
		if err != nil {
			return nil, err
		}
		command.SysProcAttr = &syscall.SysProcAttr{Credential: credential}
		command.Env = append(os.Environ(), "HOME=/var/empty")
	}
	in, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	return &process{Reader: out, in: in, command: command}, nil
}

func credentialOf(name string) (*syscall.Credential, error) {
	found, err := user.Lookup(name)
	if err != nil {
		return nil, err
	}
	uid, uidErr := strconv.ParseUint(found.Uid, 10, 32)
	gid, gidErr := strconv.ParseUint(found.Gid, 10, 32)
	if err := errors.Join(uidErr, gidErr); err != nil {
		return nil, err
	}
	return &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{}}, nil
}

// process talks through a program's standard input and output.
type process struct {
	io.Reader
	in      io.WriteCloser
	command *exec.Cmd
}

func (p *process) Write(b []byte) (int, error) { return p.in.Write(b) }

// Close ends the program's input, which ends a daemon that serves it.
func (p *process) Close() error { return p.in.Close() }

// wait leaves out how the daemon exits once its input ends, which says nothing
// about what it was given.
func (p *process) wait() error {
	err := p.command.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil
	}
	return err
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
