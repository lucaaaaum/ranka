package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"ranka/internal/domain/fleet"
)

func TestStatusOfTheNode(t *testing.T) {
	path := startNode(t)
	var stdout strings.Builder
	if err := run(t.Context(), []string{"status", "--config", path}, &stdout, io.Discard, fakeNix); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "● this node") || strings.Contains(stdout.String(), "\x1b") {
		t.Errorf("status printed %q", stdout.String())
	}
}

func TestStatusForPrograms(t *testing.T) {
	path := startNode(t)
	var printed strings.Builder
	if err := run(t.Context(), []string{"status", "--json", "--config", path}, &printed, io.Discard, fakeNix); err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("unix", filepath.Join(filepath.Dir(path), "status"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	followed, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || followed != printed.String() || !strings.Contains(followed, `"name":"ada","self":true`) {
		t.Errorf("the socket gave %q, %v, and --json %q", followed, err, printed.String())
	}
}

// startNode runs a node until the test ends, and gives its configuration once
// it answers.
func startNode(t *testing.T) string {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key")
	path := writeConfig(t, key, keygen(t, key), "127.0.0.1:0")
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error)
	go func() { stopped <- run(ctx, []string{"node", "--config", path}, io.Discard, io.Discard, fakeNix) }()

	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Errorf("node = %v", err)
		}
	})
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		err := run(t.Context(), []string{"status", "--config", path}, io.Discard, io.Discard, fakeNix)
		if err == nil {
			return path
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
}

func TestStatusWithoutANode(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	for _, config := range []string{writeConfig(t, key, keygen(t, key), "127.0.0.1:0"), filepath.Join(t.TempDir(), "missing")} {
		if err := run(t.Context(), []string{"status", "--config", config}, io.Discard, io.Discard, fakeNix); err == nil {
			t.Errorf("status with %s gave no error", config)
		}
	}
}

func plain(t *testing.T, styled string) string {
	t.Helper()
	var out strings.Builder
	if _, err := lipgloss.Fprint(&out, styled); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestRenderStatus(t *testing.T) {
	now := time.Now()
	status := fleet.Status{
		{Node: fleet.Node{Name: "machado", Address: "machado:7265"}, Connected: true, Since: now.Add(-76 * time.Hour), Update: fleet.Updated},
		{Node: fleet.Node{Name: "ada", Address: "ada:7265", Roles: []fleet.Role{fleet.Builder}}, Connected: true, Since: now.Add(-2 * time.Hour), Update: fleet.Outdated, Activity: fleet.Switching},
		{Node: fleet.Node{Name: "grace", Address: "grace:7265"}, Since: now.Add(-5 * time.Second), Update: fleet.Outdated},
		{Node: fleet.Node{Name: "capitu", Address: "capitu:7265"}, Since: now, Update: fleet.Unknown},
	}
	want := []string{
		"",
		"  Connected to 1 other node, 2 disconnected",
		"  Updating now",
		"  ╭────────────────────────────────────────────────────────────────────╮",
		"  │ NODE     ROLE     ADDRESS       STATE           FOR    SYSTEM      │",
		"  ├────────────────────────────────────────────────────────────────────┤",
		"  │ machado  peasant  machado:7265  ● this node     3d 4h  ✓ updated   │",
		"  │ ada      builder  ada:7265      ● connected     2h 0m  ↻ switching │",
		"  │ grace    peasant  grace:7265    ○ disconnected  5s     ✗ outdated  │",
		"  │ capitu   peasant  capitu:7265   ○ disconnected  0s     ? unknown   │",
		"  ╰────────────────────────────────────────────────────────────────────╯",
	}
	var got []string
	for line := range strings.Lines(plain(t, renderStatus(status, now))) {
		got = append(got, strings.TrimRight(line, " \n"))
	}
	if !slices.Equal(got, want) {
		t.Errorf("rendered:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSummaries(t *testing.T) {
	up := fleet.NodeStatus{Connected: true, Update: fleet.Updated}
	off := fleet.NodeStatus{Update: fleet.Updated}
	old := fleet.NodeStatus{Connected: true, Update: fleet.Outdated}
	unknown := fleet.NodeStatus{Connected: true, Update: fleet.Unknown}
	busy := fleet.NodeStatus{Connected: true, Update: fleet.Outdated, Activity: fleet.Receiving}
	failed := fleet.NodeStatus{Connected: true, Update: fleet.Failed}
	tests := []struct {
		status      fleet.Status
		connections string
		systems     string
	}{
		{fleet.Status{up}, "There are no other nodes in the fleet", "All nodes are updated"},
		{fleet.Status{up, up}, "Connected to all nodes", "All nodes are updated"},
		{fleet.Status{up, off}, "Not connected to any other node", "All nodes are updated"},
		{fleet.Status{up, old, off, off}, "Connected to 1 other node, 2 disconnected", "1 node is outdated"},
		{fleet.Status{old, old, unknown, off}, "Connected to 2 other nodes, 1 disconnected", "2 nodes are outdated"},
		{fleet.Status{old, busy}, "Connected to all nodes", "Updating now"},
		{fleet.Status{old, failed}, "Connected to all nodes", "1 node failed to switch"},
		{fleet.Status{failed, failed}, "Connected to all nodes", "2 nodes failed to switch"},
		{fleet.Status{unknown, unknown}, "Connected to all nodes", "Nobody knows which nodes are updated until the next update"},
		{fleet.Status{up, unknown}, "Connected to all nodes", "Some nodes have not told which system they run"},
	}
	for _, test := range tests {
		if got := plain(t, summarizeConnections(test.status)); got != test.connections {
			t.Errorf("the connections of %v are %q, want %q", test.status, got, test.connections)
		}
		if got := plain(t, summarizeSystems(test.status)); got != test.systems {
			t.Errorf("the systems of %v are %q, want %q", test.status, got, test.systems)
		}
	}
}

func TestDescribeAFailedSwitch(t *testing.T) {
	if got, _ := describeSystem(fleet.NodeStatus{Update: fleet.Failed}); got != "✗ switch failed" {
		t.Errorf("a failed switch is described as %q", got)
	}
}

func TestFormatDuration(t *testing.T) {
	tests := map[time.Duration]string{
		-time.Second:                  "0s",
		59 * time.Second:              "59s",
		61 * time.Second:              "1m 1s",
		2*time.Hour + 5*time.Minute:   "2h 5m",
		76*time.Hour + 30*time.Minute: "3d 4h",
	}
	for duration, want := range tests {
		if got := formatDuration(duration); got != want {
			t.Errorf("formatDuration(%v) = %q, want %q", duration, got, want)
		}
	}
}
