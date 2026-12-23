package nix

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"time"
)

// stopTimeout bounds how long a command gets to clean up once its context
// ends.
const stopTimeout = 10 * time.Second

// Command runs a program to its end and gives what it wrote to its standard
// output.
type Command func(ctx context.Context, name string, args ...string) ([]byte, error)

// NewCommand gives a Command that runs programs on this machine and shows
// their progress and errors on stderr as they come, since builds take long.
func NewCommand(stderr io.Writer) Command {
	return func(ctx context.Context, name string, args ...string) ([]byte, error) {
		command := exec.CommandContext(ctx, name, args...)
		command.Stderr = stderr
		command.Cancel = func() error { return command.Process.Signal(syscall.SIGTERM) }
		command.WaitDelay = stopTimeout
		output, err := command.Output()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s was stopped: %w", name, ctx.Err())
		}
		if err != nil {
			return nil, fmt.Errorf("%s failed: %w", name, err)
		}
		return output, nil
	}
}
