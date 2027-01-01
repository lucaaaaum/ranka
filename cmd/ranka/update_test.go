package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestOrdersThroughTheNode(t *testing.T) {
	for _, order := range []string{"update", "publish"} {
		t.Run(order, func(t *testing.T) { orderThroughTheNode(t, order) })
	}
}

func orderThroughTheNode(t *testing.T, order string) {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key")
	path := writeConfig(t, key, keygen(t, key), "127.0.0.1:0")
	switched := make(chan string, 1)
	recordSwitch := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		last := args[len(args)-1]
		switch {
		case name == "systemd-run":
			switched <- strings.Join(args, " ")
		case name == "git" && args[0] == "clone":
			if err := errors.Join(os.MkdirAll(last, 0o700), os.WriteFile(filepath.Join(last, "flake.nix"), nil, 0o600)); err != nil {
				return nil, err
			}
		case slices.Contains(args, "--output-lock-file"):
			if err := os.WriteFile(last, nil, 0o600); err != nil {
				return nil, err
			}
		}
		return fakeNix(ctx, name, args...)
	}
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error)
	go func() { stopped <- run(ctx, []string{"node", "--config", path}, io.Discard, io.Discard, recordSwitch) }()

	var stdout strings.Builder
	if err := run(t.Context(), []string{order, "--config", path}, &stdout, io.Discard, fakeNix); err != nil {
		t.Fatal(err)
	}
	if got := <-switched; !strings.Contains(got, adaSystem) {
		t.Errorf("the node switched with %q", got)
	}
	if stdout.Len() == 0 {
		t.Errorf("%s did not tell what it did", order)
	}
	cancel()
	if err := <-stopped; err != nil {
		t.Errorf("node = %v", err)
	}
}

func TestOrdersWithoutANode(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	path := writeConfig(t, key, keygen(t, key), "127.0.0.1:0")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, config := range []string{path, filepath.Join(t.TempDir(), "missing")} {
		for _, order := range []string{"update", "publish"} {
			if err := run(ctx, []string{order, "--config", config}, io.Discard, io.Discard, fakeNix); err == nil {
				t.Errorf("%s with %s gave no error", order, config)
			}
		}
	}
}
