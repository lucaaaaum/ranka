package main

import (
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

var connected = fleet.Status{
	{Node: fleet.Node{Name: "ada", Address: "ada:7265", Roles: []fleet.Role{fleet.Builder}}, Peers: []nix.Host{"machado", "grace"}},
	{Node: fleet.Node{Name: "machado", Address: "machado:7265"}, Peers: []nix.Host{"ada"}},
	{Node: fleet.Node{Name: "grace", Address: "grace:7265"}, Peers: []nix.Host{}},
	{Node: fleet.Node{Name: "capitu", Address: "capitu:7265"}},
}

func linesOf(t *testing.T, styled string) []string {
	t.Helper()
	var lines []string
	for line := range strings.Lines(plain(t, styled)) {
		lines = append(lines, strings.TrimRight(line, " \n"))
	}
	return lines
}

func TestRenderNodes(t *testing.T) {
	want := []string{
		"",
		"  ╭─────────────────────────────────────────────╮",
		"  │ NODE     CONNECTED TO  NOT CONNECTED TO     │",
		"  ├─────────────────────────────────────────────┤",
		"  │ ada      2 nodes       capitu               │",
		"  │ machado  1 node        grace, capitu        │",
		"  │ grace    no nodes      ada, machado, capitu │",
		"  │ capitu   unknown                            │",
		"  ╰─────────────────────────────────────────────╯",
	}
	if got := linesOf(t, renderNodes(connected)); !slices.Equal(got, want) {
		t.Errorf("rendered:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRenderPeers(t *testing.T) {
	tests := map[nix.Host][]string{
		"ada": {
			"",
			"  ada is connected to 2 nodes",
			"  ╭────────────────────────────────╮",
			"  │ NODE     ROLE     ADDRESS      │",
			"  ├────────────────────────────────┤",
			"  │ machado  peasant  machado:7265 │",
			"  │ grace    peasant  grace:7265   │",
			"  ╰────────────────────────────────╯",
		},
		"grace":  {"", "  grace is connected to no nodes"},
		"capitu": {"", "  capitu has not told ada which nodes it is connected to"},
	}
	for name, want := range tests {
		rendered, err := renderPeers(connected, name)
		if got := linesOf(t, rendered); err != nil || !slices.Equal(got, want) {
			t.Errorf("rendered %v:\n%s\nwant:\n%s", err, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	if _, err := renderPeers(connected, "conquistador"); err == nil {
		t.Error("rendered a node that is not in the fleet")
	}
}

func TestNodesCommand(t *testing.T) {
	path := startNode(t)
	tests := []struct {
		args   []string
		stdout string
		fails  bool
	}{
		{args: []string{"nodes", "list"}, stdout: "NOT CONNECTED TO"},
		{args: []string{"nodes", "ada", "list"}, stdout: "ada is connected to no nodes"},
		{args: []string{"nodes"}, stdout: "list"},
		{args: []string{"nodes", "ada"}, fails: true},
		{args: []string{"nodes", "ada", "conquer"}, fails: true},
		{args: []string{"nodes", "machado", "list"}, fails: true},
	}
	for _, test := range tests {
		var stdout strings.Builder
		err := run(t.Context(), append(test.args, "--config", path), &stdout, io.Discard, fakeNix)
		if (err != nil) != test.fails || !strings.Contains(stdout.String(), test.stdout) {
			t.Errorf("%q = %v, printed %q", test.args, err, stdout.String())
		}
	}

	key := filepath.Join(t.TempDir(), "key")
	for _, config := range []string{filepath.Join(t.TempDir(), "missing"), writeConfig(t, key, keygen(t, key), "127.0.0.1:0")} {
		if err := run(t.Context(), []string{"nodes", "list", "--config", config}, io.Discard, io.Discard, fakeNix); err == nil {
			t.Errorf("nodes list with %s gave no error", config)
		}
	}
}
