package main

import (
	"errors"
	"runtime/debug"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		version string
		output  string
		fails   bool
	}{
		{name: "no command", args: nil, output: "Usage:", fails: true},
		{name: "help", args: []string{"help"}, output: "Usage:"},
		{name: "help flag", args: []string{"--help"}, output: "Usage:"},
		{name: "version set at build time", args: []string{"version"}, version: "v0.1.0", output: "v0.1.0\n"},
		{name: "version from the build info", args: []string{"version"}, output: "(devel)"},
		{name: "unknown command", args: []string{"conquer"}, fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			version = test.version
			t.Cleanup(func() { version = "" })
			var stdout strings.Builder

			err := run(test.args, &stdout)

			if (err != nil) != test.fails {
				t.Errorf("run(%q) = %v, want failure %v", test.args, err, test.fails)
			}
			if !strings.Contains(stdout.String(), test.output) {
				t.Errorf("run(%q) wrote %q, want it to contain %q", test.args, stdout.String(), test.output)
			}
		})
	}
}

func TestExitCode(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		code   int
		stderr string
	}{
		{name: "success", err: nil, code: 0, stderr: ""},
		{name: "failure", err: errors.New("unknown command"), code: 1, stderr: "ranka: unknown command\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stderr strings.Builder

			code := exitCode(test.err, &stderr)

			if code != test.code || stderr.String() != test.stderr {
				t.Errorf("exitCode(%v) = %d writing %q, want %d writing %q", test.err, code, stderr.String(), test.code, test.stderr)
			}
		})
	}
}

func TestBuildVersionWithoutBuildInfo(t *testing.T) {
	noBuildInfo := func() (*debug.BuildInfo, bool) { return nil, false }

	if got := buildVersion(noBuildInfo); got != "(devel)" {
		t.Errorf("buildVersion without build info = %q, want %q", got, "(devel)")
	}
}
