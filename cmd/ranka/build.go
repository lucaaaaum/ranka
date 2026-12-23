package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"ranka/internal/application/systems"
	"ranka/internal/domain/nix"
)

func buildCommand(flakes nix.FlakeService) *cobra.Command {
	return &cobra.Command{
		Use:   "build [flake]",
		Short: "Build the system of every host of the flake, without sending or activating any",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			reference := "."
			if len(args) == 1 {
				reference = args[0]
			}
			flake, err := nix.ParseFlake(reference)
			if err != nil {
				return err
			}
			built, err := systems.Build(cmd.Context(), flakes, flake, "")
			if err != nil {
				return err
			}
			for _, system := range built {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", system.Host, system.Path); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
