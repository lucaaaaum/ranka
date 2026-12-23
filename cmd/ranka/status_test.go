package main

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	if !strings.HasPrefix(stdout.String(), "ada (") {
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

func TestPrintStatus(t *testing.T) {
	now := time.Now()
	ada := fleet.Node{Name: "ada", Address: "ada:7265", Roles: []fleet.Role{fleet.Builder}}
	machado := fleet.Node{Name: "machado", Address: "machado:7265"}
	grace := fleet.Node{Name: "grace", Address: "grace:7265"}
	tests := []struct {
		name   string
		status fleet.Status
		want   string
	}{
		{
			name: "some connected",
			status: fleet.Status{Self: machado, Connections: []fleet.Connection{
				{Node: ada, Connected: true, Since: now.Add(-2 * time.Hour)},
				{Node: grace, Since: now.Add(-5 * time.Second)},
			}},
			want: `machado (peasant) is connected to 1 of the 2 other nodes

NODE   ROLE     ADDRESS     STATE         FOR
ada    builder  ada:7265    connected     2h0m0s
grace  peasant  grace:7265  disconnected  5s
`,
		},
		{
			name:   "alone",
			status: fleet.Status{Self: ada},
			want:   "ada (builder) is connected to 0 of the 0 other nodes\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var out strings.Builder
			if err := printStatus(&out, test.status, now); err != nil {
				t.Fatal(err)
			}
			if out.String() != test.want {
				t.Errorf("printed:\n%s\nwant:\n%s", out.String(), test.want)
			}
		})
	}
}
