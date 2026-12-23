package main

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"ranka/internal/domain/fleet"
	"ranka/internal/infra/config"
	"ranka/internal/infra/control"
)

func statusCommand() *cobra.Command {
	var configFile string
	command := &cobra.Command{
		Use:   "status",
		Short: "Show the fleet's nodes and which are connected to this machine's node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(configFile)
			if err != nil {
				return err
			}
			status, err := control.RequestStatus(cmd.Context(), cfg.Socket)
			if err != nil {
				return err
			}
			return printStatus(cmd.OutOrStdout(), status, time.Now())
		},
	}
	addConfigFlag(command, &configFile)
	return command
}

func printStatus(out io.Writer, status fleet.Status, now time.Time) error {
	connected := 0
	var rows strings.Builder
	for _, connection := range status.Connections {
		state := "disconnected"
		if connection.Connected {
			state = "connected"
			connected++
		}
		node := connection.Node
		fmt.Fprintf(&rows, "%s\t%s\t%s\t%s\t%s\n", node.Name, rolesOf(node), node.Address, state, now.Sub(connection.Since).Round(time.Second))
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "%s (%s) is connected to %d of the %d other nodes\n", status.Self.Name, rolesOf(status.Self), connected, len(status.Connections))
	if len(status.Connections) > 0 {
		fmt.Fprintf(table, "\nNODE\tROLE\tADDRESS\tSTATE\tFOR\n%s", rows.String())
	}
	return table.Flush()
}

func rolesOf(node fleet.Node) string {
	var names []string
	for _, role := range node.Roles {
		names = append(names, string(role))
	}
	return cmp.Or(strings.Join(names, ", "), "peasant")
}
