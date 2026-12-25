package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"ranka/internal/infra/config"
	"ranka/internal/infra/control"
)

func updateCommand() *cobra.Command {
	var configFile string
	command := &cobra.Command{
		Use:   "update",
		Short: "Update the flake's lock and the whole fleet, through this machine's node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(configFile)
			if err != nil {
				return err
			}
			if err := control.RequestUpdate(cmd.Context(), cfg.Socket); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "Ordered the update; the logs of the builder's node tell how it goes")
			return err
		},
	}
	addConfigFlag(command, &configFile)
	return command
}
