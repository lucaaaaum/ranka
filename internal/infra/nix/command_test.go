package nix

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCommand(t *testing.T) {
	var stderr strings.Builder
	command := NewCommand(&stderr)

	output, err := command(t.Context(), "sh", "-c", "echo built; echo progress >&2")

	if err != nil || string(output) != "built\n" || stderr.String() != "progress\n" {
		t.Errorf("command = %q, %v writing %q", output, err, stderr.String())
	}
	if _, err := command(t.Context(), "sh", "-c", "exit 3"); err == nil {
		t.Error("a program that fails gave no error")
	}
}

func TestCommandStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := writerFunc(func(p []byte) (int, error) {
		cancel()
		return len(p), nil
	})

	_, err := NewCommand(started)(ctx, "sh", "-c", "echo started >&2; exec sleep 60")

	if !errors.Is(err, context.Canceled) {
		t.Errorf("command = %v, want %v", err, context.Canceled)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
