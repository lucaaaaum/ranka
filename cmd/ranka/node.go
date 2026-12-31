package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"ranka/internal/application/nodes"
	"ranka/internal/application/updates"
	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
	"ranka/internal/infra/config"
	"ranka/internal/infra/control"
	"ranka/internal/infra/git"
	"ranka/internal/infra/keys"
	"ranka/internal/infra/network"
	infranix "ranka/internal/infra/nix"
	"ranka/internal/infra/state"
)

func nodeCommand(flakes nix.FlakeService, store nix.StoreService, system nix.SystemService, command infranix.Command) *cobra.Command {
	var configFile string
	node := &cobra.Command{
		Use:   "node",
		Short: "Run this machine's node, which takes part in the fleet's updates",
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
			if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
				return errors.Join(err, server.Close())
			}
			orders, err := control.Listen(cfg.Socket)
			if err != nil {
				return errors.Join(err, server.Close())
			}
			readers, err := control.ListenToReaders(cfg.StatusSocket, cfg.StatusGroup)
			if err != nil {
				return errors.Join(err, orders.Close(), server.Close())
			}
			source := git.NewFlakeRepository(command, cfg.Repository, filepath.Join(cfg.StateDir, "repository"))
			presence := nodes.NewPresence(cfg.Self, cfg.Fleet, system, state.SystemsFile(filepath.Join(cfg.StateDir, "systems.json")))
			signingKey := filepath.Join(cfg.StateDir, "signing.key")
			if slices.Contains(cfg.Self.Roles, fleet.Builder) {
				if err := keys.WriteSigningKey(signingKey, cfg.Self.SigningKeyName(), key); err != nil {
					return errors.Join(err, readers.Close(), orders.Close(), server.Close())
				}
			}
			updater := updates.New(cfg.Self, cfg.Fleet, filepath.Join(cfg.StateDir, "flake.lock"), signingKey, source, cfg.PushLock, connections, flakes, store, system, presence)

			var tasks sync.WaitGroup
			defer tasks.Wait()
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			tasks.Go(func() { updater.Run(ctx) })
			tasks.Go(func() { updater.CatchUp(ctx, presence.Watch, presence.Latest) })
			tasks.Go(func() { control.Serve(ctx, orders, updater.Update, updater.Publish, presence.Status) })
			tasks.Go(func() { control.ServeState(ctx, readers, presence.Watch) })
			log.Info("Started the node", "node", cfg.Self.Name, "addr", server.Addr())
			if err := presence.Run(ctx, connections, updater.Receive, updater.Serve); err != nil {
				return fmt.Errorf("the node stopped: %w", err)
			}
			log.Info("Stopped the node")
			return nil
		},
	}
	addConfigFlag(node, &configFile)
	return node
}

func addConfigFlag(command *cobra.Command, configFile *string) {
	command.PersistentFlags().StringVar(configFile, "config", "/etc/ranka/ranka.toml", "file that describes the fleet and this node")
}
