package main

import (
	"fmt"
	"runtime/debug"

	"github.com/spf13/cobra"
)

// version is set at build time with -ldflags "-X main.version=<version>", as
// the Nix package does, since its builds carry no version control information.
var version string

// buildVersion falls back to the module version Go records, such as the tag of
// a go install, for builds that don't set one.
func buildVersion(readBuildInfo func() (*debug.BuildInfo, bool)) string {
	if version != "" {
		return version
	}
	if info, ok := readBuildInfo(); ok {
		return info.Main.Version
	}
	return "(devel)"
}

func versionCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version of ranka",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version)
			return err
		},
	}
}
