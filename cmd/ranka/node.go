package main

import (
	"errors"
	"fmt"
	"net"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"ranka/internal/application/nodes"
	"ranka/internal/infra/config"
	"ranka/internal/infra/keys"
	"ranka/internal/infra/network"
)

func nodeCommand() *cobra.Command {
	var configFile string
	command := &cobra.Command{
		Use:   "node",
		Short: "Run this machine's node, which keeps in touch with the rest of the fleet",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(configFile)
			if err != nil {
				return err
			}
			key, err := keys.Load(cfg.KeyFile)
			if err != nil {
				return err
			}
			if !cfg.Self.PublicKey.Equal(key.Public()) {
				return errors.New("the key in key_file is not the one the fleet declares for this node")
			}
			server, err := net.Listen("tcp", cfg.Listen)
			if err != nil {
				return err
			}
			connections, err := network.New(server, key, cfg.Fleet.Except(cfg.Self.Id()), cfg.HeartbeatInterval)
			if err != nil {
				return errors.Join(err, server.Close())
			}
			log.Info("Started the node", "node", cfg.Self.Name, "addr", server.Addr())
			if err := nodes.Run(cmd.Context(), connections, cfg.Fleet); err != nil {
				return fmt.Errorf("the node stopped: %w", err)
			}
			log.Info("Stopped the node")
			return nil
		},
	}
	command.Flags().StringVar(&configFile, "config", "/etc/ranka/ranka.toml", "file that describes the fleet and this node")
	return command
}
