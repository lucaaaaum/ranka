package main

import (
	"context"
	"errors"
	"io"
	"runtime/debug"
	"strings"
	"testing"
)

const adaSystem = "/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-nixos-system-ada"

func fakeNix(_ context.Context, _ string, args ...string) ([]byte, error) {
	line := strings.Join(args, " ")
	switch {
	case strings.Contains(line, "/broken"):
		return nil, errors.New("nix failed")
	case strings.Contains(line, " eval "):
		return []byte(`["ada"]`), nil
	case strings.Contains(line, " build "):
		return []byte(`[{"outputs":{"out":"` + adaSystem + `"}}]`), nil
	default:
		return []byte(adaSystem + "\n"), nil
	}
}

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		version string
		stdout  string
		stderr  string
		fails   bool
	}{
		{name: "no command", args: []string{}, stdout: "build"},
		{name: "help", args: []string{"help"}, stdout: "version"},
		{name: "help flag", args: []string{"--help"}, stdout: "build"},
		{name: "version set at build time", args: []string{"version"}, version: "v0.1.0", stdout: "v0.1.0\n"},
		{name: "version flag", args: []string{"--version"}, version: "v0.1.0", stdout: "v0.1.0"},
		{name: "version from the build info", args: []string{"version"}, stdout: "(devel)"},
		{name: "unknown command", args: []string{"conquer"}, stderr: "conquer", fails: true},
		{name: "build", args: []string{"build"}, stdout: "ada\t" + adaSystem + "\n"},
		{name: "build another flake", args: []string{"build", "/fleet"}, stdout: "ada\t" + adaSystem + "\n"},
		{name: "build an invalid flake", args: []string{"build", ".#ada"}, stderr: "flake", fails: true},
		{name: "build fails", args: []string{"build", "/broken"}, stderr: "nix failed", fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			version = test.version
			t.Cleanup(func() { version = "" })
			var stdout, stderr strings.Builder

			err := run(t.Context(), test.args, &stdout, &stderr, fakeNix)

			if (err != nil) != test.fails {
				t.Errorf("run(%q) = %v, want failure %v", test.args, err, test.fails)
			}
			if !strings.Contains(stdout.String(), test.stdout) || !strings.Contains(stderr.String(), test.stderr) {
				t.Errorf("run(%q) wrote %q and %q, want them to contain %q and %q", test.args, stdout.String(), stderr.String(), test.stdout, test.stderr)
			}
		})
	}
}

func TestBuildReportsFailedOutput(t *testing.T) {
	closed, writer := io.Pipe()
	closed.Close()

	if err := run(t.Context(), []string{"build"}, writer, io.Discard, fakeNix); err == nil {
		t.Error("build gave no error with its output closed")
	}
}

func TestExitCode(t *testing.T) {
	if got := exitCode(nil); got != 0 {
		t.Errorf("exitCode(nil) = %d, want 0", got)
	}
	if got := exitCode(errors.New("unknown command")); got != 1 {
		t.Errorf("exitCode of an error = %d, want 1", got)
	}
}

func TestBuildVersionWithoutBuildInfo(t *testing.T) {
	noBuildInfo := func() (*debug.BuildInfo, bool) { return nil, false }

	if got := buildVersion(noBuildInfo); got != "(devel)" {
		t.Errorf("buildVersion without build info = %q, want %q", got, "(devel)")
	}
}
