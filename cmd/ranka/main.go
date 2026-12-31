package main

import (
	"context"
	"io"
	"os"
	"runtime/debug"
	"syscall"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"

	"ranka/internal/infra/nix"
)

func main() {
	os.Exit(exitCode(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, nix.NewCommand(os.Stderr))))
}

// exitCode leaves the error out, since fang already reports it.
func exitCode(err error) int {
	if err != nil {
		return 1
	}
	return 0
}

// run carries out the command args name until it ends, ctx does, or the
// process receives SIGINT or SIGTERM.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, command nix.Command) error {
	version := buildVersion(debug.ReadBuildInfo)
	root := &cobra.Command{
		Use:   "ranka",
		Short: "Keep a fleet of NixOS hosts on the same flake.lock",
	}
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	service := nix.NewService(command)
	root.AddCommand(updateCommand(), publishCommand(), statusCommand(), nodesCommand(), buildCommand(service), nodeCommand(service, service, service, command), keygenCommand(), versionCommand(version))
	return fang.Execute(ctx, root, fang.WithVersion(version), fang.WithNotifySignal(os.Interrupt, syscall.SIGTERM))
}
