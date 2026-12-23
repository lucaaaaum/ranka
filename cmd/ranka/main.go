package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

const usage = `ranka keeps a fleet of NixOS hosts on the same flake.lock.

Usage:
  ranka <command>

Commands:
  version   print the version of ranka
  help      print this message
`

func main() {
	os.Exit(exitCode(run(os.Args[1:], os.Stdout), os.Stderr))
}

// exitCode reports err, if any, and gives the status the process exits with.
func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "ranka:", err)
	return 1
}

// run carries out the command args name and writes its output to stdout.
func run(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return errors.New("missing command")
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, buildVersion(debug.ReadBuildInfo))
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
	default:
		return fmt.Errorf("unknown command %q, see ranka help", args[0])
	}
	return nil
}
