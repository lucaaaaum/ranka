package main

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"ranka/internal/domain/fleet"
)

func TestStatusOfTheNode(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	path := writeConfig(t, key, keygen(t, key), "127.0.0.1:0")
	if err := run(t.Context(), []string{"status", "--config", path}, io.Discard, io.Discard, fakeNix); err == nil {
		t.Error("status without a node gave no error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error)
	go func() { stopped <- run(ctx, []string{"node", "--config", path}, io.Discard, io.Discard, fakeNix) }()

	var stdout strings.Builder
	deadline := time.Now().Add(10 * time.Second)
	for {
		err := run(t.Context(), []string{"status", "--config", path}, &stdout, io.Discard, fakeNix)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(stdout.String(), "ada · ") || strings.Contains(stdout.String(), "\x1b") {
		t.Errorf("status printed %q", stdout.String())
	}
	cancel()
	if err := <-stopped; err != nil {
		t.Errorf("node = %v", err)
	}
}

func TestStatusWithoutAConfiguration(t *testing.T) {
	if err := run(t.Context(), []string{"status", "--config", filepath.Join(t.TempDir(), "missing")}, io.Discard, io.Discard, fakeNix); err == nil {
		t.Error("status gave no error")
	}
}

func TestRenderStatus(t *testing.T) {
	now := time.Now()
	ada := fleet.Node{Name: "ada", Address: "ada:7265", Roles: []fleet.Role{fleet.Builder}}
	machado := fleet.Node{Name: "machado", Address: "machado:7265"}
	grace := fleet.Node{Name: "grace", Address: "grace:7265"}
	tests := []struct {
		name   string
		status fleet.Status
		want   []string
	}{
		{
			name: "some connected",
			status: fleet.Status{Self: machado, Connections: []fleet.Connection{
				{Node: ada, Connected: true, Since: now.Add(-2 * time.Hour)},
				{Node: grace, Since: now.Add(-5 * time.Second)},
			}},
			want: []string{
				"",
				"  machado · peasant",
				"  Connected to 1 other node, 1 disconnected",
				"  ╭───────────────────────────────────────────────────╮",
				"  │ NODE   ROLE     ADDRESS     STATE           FOR   │",
				"  ├───────────────────────────────────────────────────┤",
				"  │ ada    builder  ada:7265    ● connected     2h 0m │",
				"  │ grace  peasant  grace:7265  ○ disconnected  5s    │",
				"  ╰───────────────────────────────────────────────────╯",
			},
		},
		{
			name:   "alone",
			status: fleet.Status{Self: ada},
			want:   []string{"", "  ada · builder", "  There are no other nodes in the fleet"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var plain strings.Builder
			if _, err := lipgloss.Fprintln(&plain, renderStatus(test.status, now)); err != nil {
				t.Fatal(err)
			}
			var got []string
			for line := range strings.Lines(plain.String()) {
				got = append(got, strings.TrimRight(line, " \n"))
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("rendered:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(test.want, "\n"))
			}
		})
	}
}

func TestSummarize(t *testing.T) {
	tests := []struct {
		connected, disconnected int
		want                    string
	}{
		{1, 0, "Connected to all nodes"},
		{0, 1, "Not connected to any other node"},
		{1, 2, "Connected to 1 other node, 2 disconnected"},
		{2, 1, "Connected to 2 other nodes, 1 disconnected"},
	}
	for _, test := range tests {
		if got := summarize(test.connected, test.disconnected); got != test.want {
			t.Errorf("summarize(%d, %d) = %q, want %q", test.connected, test.disconnected, got, test.want)
		}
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
