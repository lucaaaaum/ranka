package control

import (
	"bufio"
	"context"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"ranka/internal/domain/fleet"
)

const knownState = `{"nodes":[` +
	`{"name":"ada","self":true,"roles":["builder"],"address":"","connected":true,"since":"1970-01-01T00:00:01Z","system":"outdated","failed":false,"activity":"switching","peers":[]},` +
	`{"name":"machado","self":false,"roles":[],"address":"machado:7265","connected":false,"since":"1970-01-01T00:00:02Z","system":"unknown","failed":false,"activity":null,"peers":null}` +
	"]}\n"

// source stands for a node whose state changes.
type source struct {
	mutex   sync.Mutex
	status  fleet.Status
	changed chan struct{}
}

func (s *source) watch() (fleet.Status, <-chan struct{}) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.status, s.changed
}

func (s *source) change(status fleet.Status) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.status = status
	close(s.changed)
	s.changed = make(chan struct{})
}

func TestProgramsFollowTheState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run", "status")
	server, err := ListenToReaders(path, "")
	if err != nil {
		t.Fatal(err)
	}
	node := &source{status: known, changed: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan struct{})
	go func() { defer close(served); ServeState(ctx, server, node.watch) }()

	var readers []*bufio.Reader
	for range 2 {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(10 * time.Second))
		readers = append(readers, bufio.NewReader(conn))
	}
	gone, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	gone.Close()

	expect := func(want string) {
		t.Helper()
		for _, reader := range readers {
			if got, err := reader.ReadString('\n'); err != nil || got != want {
				t.Errorf("read %q, %v, want %q", got, err, want)
			}
		}
	}
	expect(knownState)
	node.change(known)
	node.change(nil)
	expect("{\"nodes\":[]}\n")

	cancel()
	<-served
	if _, err := readers[0].ReadString('\n'); err == nil {
		t.Error("the node stopped and left its readers waiting")
	}
}

func TestListenToReaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status")
	own, err := user.LookupGroupId(strconv.Itoa(os.Getgid()))
	if err != nil {
		t.Skip("this machine does not name the user's group")
	}
	for group, want := range map[string]os.FileMode{"": 0o600, own.Name: 0o660} {
		server, err := ListenToReaders(path, group)
		if err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("for group %q the socket is %v, %v, want %v", group, info.Mode(), err, want)
		}
		server.Close()
	}
	if _, err := ListenToReaders(path, "academia-brasileira-de-letras"); err == nil {
		t.Error("ListenToReaders accepted a group that does not exist")
	}
}
