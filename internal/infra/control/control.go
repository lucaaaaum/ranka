package control

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/log/v2"
)

const (
	orderUpdate = "update"
	accepted    = "accepted"
	// answerTimeout bounds an exchange, which never waits for the update.
	answerTimeout = 10 * time.Second
	retryDelay    = 100 * time.Millisecond
)

// Listen opens the socket through which this machine's administrator gives
// orders to its node. Only the user that runs the node can write to it.
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := removeStale(path); err != nil {
		return nil, err
	}
	server, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.Join(err, server.Close())
	}
	return server, nil
}

// removeStale makes room for the socket when a node that was killed left its
// own behind.
func removeStale(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode().Type() != fs.ModeSocket {
		return fmt.Errorf("%s exists and is not a socket", path)
	}
	return os.Remove(path)
}

// Serve calls update for every order until ctx ends, and closes server.
func Serve(ctx context.Context, server net.Listener, update func() error) {
	defer context.AfterFunc(ctx, func() { server.Close() })()
	defer server.Close()
	for {
		conn, err := server.Accept()
		if ctx.Err() != nil {
			if err == nil {
				conn.Close()
			}
			return
		}
		if err != nil {
			log.Error("Stopped taking orders on this machine", "err", err)
			return
		}
		if err := answer(conn, update); err != nil {
			log.Warn("Failed to answer an order", "err", err)
		}
	}
}

func answer(conn net.Conn, update func() error) error {
	defer conn.Close()
	order, err := readLine(conn)
	if err != nil {
		return err
	}
	reply := accepted
	if order != orderUpdate {
		reply = fmt.Sprintf("unknown order %q", order)
	} else if err := update(); err != nil {
		reply = err.Error()
	}
	_, err = fmt.Fprintln(conn, reply)
	return err
}

func readLine(conn net.Conn) (string, error) {
	if err := conn.SetDeadline(time.Now().Add(answerTimeout)); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSuffix(line, "\n"), err
}

// RequestUpdate orders an update from the node that listens on path, and
// waits for it to accept the order, not for the update.
func RequestUpdate(ctx context.Context, path string) error {
	conn, err := dial(ctx, path)
	if err != nil {
		return fmt.Errorf("failed to reach this machine's node, is it running? %w", err)
	}
	defer conn.Close()
	if _, err := fmt.Fprintln(conn, orderUpdate); err != nil {
		return err
	}
	reply, err := readLine(conn)
	if err != nil {
		return fmt.Errorf("the node did not answer: %w", err)
	}
	if reply != accepted {
		return errors.New(reply)
	}
	return nil
}

// dial gives a node that is still starting a moment to open its socket.
func dial(ctx context.Context, path string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	for {
		conn, err := new(net.Dialer).DialContext(ctx, "unix", path)
		if err == nil || errors.Is(err, fs.ErrPermission) {
			return conn, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(retryDelay):
		}
	}
}
