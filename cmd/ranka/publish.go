package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"ranka/internal/infra/config"
	"ranka/internal/infra/control"
)

func publishCommand() *cobra.Command {
	var configFile string
	command := &cobra.Command{
		Use:   "publish",
		Short: "Send the whole fleet the flake as it is in its repository, without updating its lock",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(configFile)
			if err != nil {
				return err
			}
			if err := control.RequestPublish(cmd.Context(), cfg.Socket); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "Ordered the publication; the logs of the builder's node tell how it goes")
			return err
		},
	}
	addConfigFlag(command, &configFile)
	return command
}
