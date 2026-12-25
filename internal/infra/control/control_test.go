package control

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

var known = fleet.Status{
	{Node: fleet.Node{Name: "ada", Roles: []fleet.Role{fleet.Builder}}, Connected: true, Since: time.Unix(1, 0).UTC(), Update: fleet.Outdated, Activity: fleet.Switching, Peers: []nix.Host{}},
	{Node: fleet.Node{Name: "machado", Address: "machado:7265"}, Since: time.Unix(2, 0).UTC(), Update: fleet.Unknown},
}

func serve(t *testing.T, path string, update func() error) {
	t.Helper()
	server, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	var serving sync.WaitGroup
	ctx, cancel := context.WithCancel(t.Context())
	serving.Go(func() {
		Serve(ctx, server, update, func() error { return errors.New("published") }, func() fleet.Status { return known })
	})
	t.Cleanup(func() { cancel(); serving.Wait() })
}

func TestRequestUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run", "socket")
	results := []error{nil, errors.New("busy")}
	serve(t, path, func() error {
		result := results[0]
		results = results[1:]
		return result
	})

	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the socket is %v, %v, want it closed to other users", info.Mode(), err)
	}
	if err := RequestUpdate(t.Context(), path); err != nil {
		t.Errorf("RequestUpdate = %v", err)
	}
	if err := RequestUpdate(t.Context(), path); err == nil || err.Error() != "busy" {
		t.Errorf("RequestUpdate = %v, want the node's reason", err)
	}
	if err := RequestPublish(t.Context(), path); err == nil || err.Error() != "published" {
		t.Errorf("RequestPublish = %v, want what publishing gave", err)
	}
}

func TestRequestStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "socket")
	if _, err := RequestStatus(t.Context(), path); err == nil {
		t.Error("RequestStatus without a node gave no error")
	}
	serve(t, path, nil)

	if status, err := RequestStatus(t.Context(), path); err != nil || !reflect.DeepEqual(status, known) {
		t.Errorf("RequestStatus = %+v, %v, want %+v", status, err, known)
	}
}

func TestRequestStatusFromAStrangeNode(t *testing.T) {
	for _, reply := range []string{"", "unknown order\n"} {
		path := filepath.Join(t.TempDir(), "socket")
		server, err := Listen(path)
		if err != nil {
			t.Fatal(err)
		}
		defer server.Close()
		go func() {
			if conn, err := server.Accept(); err == nil {
				readLine(conn)
				fmt.Fprint(conn, reply)
				conn.Close()
			}
		}()
		if _, err := RequestStatus(t.Context(), path); err == nil {
			t.Errorf("RequestStatus answered with %q gave no error", reply)
		}
	}
}

func TestServeSurvivesStrangeOrders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "socket")
	serve(t, path, func() error { return nil })

	silent, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	silent.Close()
	strange, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer strange.Close()
	fmt.Fprintln(strange, "conquer")
	if reply, err := readLine(strange); err != nil || !strings.Contains(reply, "conquer") {
		t.Errorf("the node answered %q, %v", reply, err)
	}
	if err := RequestUpdate(t.Context(), path); err != nil {
		t.Errorf("RequestUpdate = %v", err)
	}
}

func TestRequestUpdateWaitsForTheNodeToStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "socket")
	result := make(chan error)
	go func() { result <- RequestUpdate(t.Context(), path) }()
	time.Sleep(retryDelay)
	serve(t, path, func() error { return nil })

	if err := <-result; err != nil {
		t.Errorf("RequestUpdate = %v", err)
	}
}

func TestRequestUpdateWithoutANode(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := RequestUpdate(ctx, filepath.Join(t.TempDir(), "socket")); err == nil {
		t.Error("RequestUpdate gave no error")
	}
}

func TestRequestUpdateToANodeThatDies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "socket")
	server, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go func() {
		if conn, err := server.Accept(); err == nil {
			conn.Close()
		}
	}()
	if err := RequestUpdate(t.Context(), path); err == nil {
		t.Error("RequestUpdate gave no error")
	}
}

func TestServeStopsWithItsSocket(t *testing.T) {
	server, err := Listen(filepath.Join(t.TempDir(), "socket"))
	if err != nil {
		t.Fatal(err)
	}
	server.Close()
	Serve(t.Context(), server, nil, nil, nil)
}

func TestListen(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "stale")
	left, err := net.ListenUnix("unix", &net.UnixAddr{Name: stale})
	if err != nil {
		t.Fatal(err)
	}
	left.SetUnlinkOnClose(false)
	left.Close()
	server, err := Listen(stale)
	if err != nil {
		t.Fatalf("Listen over a stale socket = %v", err)
	}
	server.Close()

	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("Dom Casmurro"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, filepath.Join(file, "socket"), filepath.Join(dir, strings.Repeat("a", 200))} {
		if _, err := Listen(path); err == nil {
			t.Errorf("Listen(%s) gave no error", path)
		}
	}
	if content, _ := os.ReadFile(file); string(content) != "Dom Casmurro" {
		t.Error("Listen replaced a file")
	}
}
