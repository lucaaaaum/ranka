package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
)

const (
	orderUpdate  = "update"
	orderPublish = "publish"
	orderStatus  = "status"
	accepted     = "accepted"
	// answerTimeout bounds an exchange, which never waits for the update.
	answerTimeout = 10 * time.Second
	retryDelay    = 100 * time.Millisecond
)

// Listen opens the socket through which this machine's administrator gives
// orders to its node. Only the user that runs the node can write to it.
func Listen(path string) (net.Listener, error) {
	return listen(path, 0o700)
}

// listen gives a socket only this user can write to, and creates its
// directory with directoryMode when there is none.
func listen(path string, directoryMode os.FileMode) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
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

// Serve answers this machine's orders until ctx ends, and closes server.
func Serve(ctx context.Context, server net.Listener, update, publish func() error, status func() fleet.Status) {
	accept(ctx, server, func(conn net.Conn) {
		if err := answer(conn, update, publish, status); err != nil {
			log.Warn("Failed to answer an order", "err", err)
		}
	})
}

// accept hands over every connection until ctx ends, and closes server.
func accept(ctx context.Context, server net.Listener, handle func(net.Conn)) {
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
			log.Error("Stopped listening to this machine's programs", "socket", server.Addr(), "err", err)
			return
		}
		handle(conn)
	}
}

func answer(conn net.Conn, update, publish func() error, status func() fleet.Status) error {
	defer conn.Close()
	order, err := readLine(conn)
	if err != nil {
		return err
	}
	switch order {
	case orderUpdate:
		err = reply(conn, update())
	case orderPublish:
		err = reply(conn, publish())
	case orderStatus:
		err = json.NewEncoder(conn).Encode(status())
	default:
		_, err = fmt.Fprintf(conn, "unknown order %q\n", order)
	}
	return err
}

func readLine(conn net.Conn) (string, error) {
	if err := conn.SetDeadline(time.Now().Add(answerTimeout)); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSuffix(line, "\n"), err
}

func reply(conn net.Conn, refusal error) error {
	answer := accepted
	if refusal != nil {
		answer = refusal.Error()
	}
	_, err := fmt.Fprintln(conn, answer)
	return err
}

// RequestUpdate orders an update from the node that listens on path, and
// waits for it to accept the order, not for the update.
func RequestUpdate(ctx context.Context, path string) error {
	return request(ctx, path, orderUpdate)
}

func request(ctx context.Context, path, order string) error {
	conn, err := dialPatiently(ctx, path)
	if err != nil {
		return unreachable(err)
	}
	reply, err := exchange(conn, order)
	if err != nil {
		return err
	}
	if reply != accepted {
		return errors.New(reply)
	}
	return nil
}

// dialPatiently gives a node that is still starting a moment to open its
// socket.
func dialPatiently(ctx context.Context, path string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	for {
		conn, err := dial(ctx, path)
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

func dial(ctx context.Context, path string) (net.Conn, error) {
	return new(net.Dialer).DialContext(ctx, "unix", path)
}

func unreachable(err error) error {
	return fmt.Errorf("failed to reach this machine's node, is it running? %w", err)
}

func exchange(conn net.Conn, order string) (string, error) {
	defer conn.Close()
	if _, err := fmt.Fprintln(conn, order); err != nil {
		return "", err
	}
	reply, err := readLine(conn)
	if err != nil {
		return "", fmt.Errorf("the node did not answer: %w", err)
	}
	return reply, nil
}

// RequestPublish orders the node that listens on path to publish the flake,
// and waits for it to accept the order, not for the fleet to have it.
func RequestPublish(ctx context.Context, path string) error {
	return request(ctx, path, orderPublish)
}

// RequestStatus asks the node that listens on path how it sees the fleet. It
// fails at once when there is none, since that is an answer too.
func RequestStatus(ctx context.Context, path string) (fleet.Status, error) {
	conn, err := dial(ctx, path)
	if err != nil {
		return fleet.Status{}, unreachable(err)
	}
	reply, err := exchange(conn, orderStatus)
	if err != nil {
		return fleet.Status{}, err
	}
	var status fleet.Status
	if err := json.Unmarshal([]byte(reply), &status); err != nil {
		return fleet.Status{}, fmt.Errorf("the node gave a strange answer: %q", reply)
	}
	return status, nil
}
