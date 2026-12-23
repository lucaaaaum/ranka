package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/tone"
	"github.com/spf13/cobra"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
	"ranka/internal/infra/config"
	"ranka/internal/infra/control"
)

func nodesCommand() *cobra.Command {
	var configFile string
	show := func(cmd *cobra.Command, render func(fleet.Status) (string, error)) error {
		cfg, err := config.Load(configFile)
		if err != nil {
			return err
		}
		status, err := control.RequestStatus(cmd.Context(), cfg.Socket)
		if err != nil {
			return err
		}
		rendered, err := render(status)
		if err != nil {
			return err
		}
		_, err = lipgloss.Fprintln(cmd.OutOrStdout(), rendered)
		return err
	}
	nodes := &cobra.Command{
		Use:     "nodes [<node> list]",
		Short:   "Show how the fleet's nodes are connected to each other",
		Example: "ranka nodes list\nranka nodes ada list",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 || len(args) == 2 && args[1] == "list" {
				return nil
			}
			return errors.New("expected ranka nodes list, or ranka nodes <node> list")
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			return show(cmd, func(status fleet.Status) (string, error) { return renderPeers(status, nix.Host(args[0])) })
		},
	}
	nodes.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List every node and how many nodes it is connected to",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return show(cmd, func(status fleet.Status) (string, error) { return renderNodes(status), nil })
		},
	})
	addConfigFlag(nodes, &configFile)
	return nodes
}

func renderPeers(status fleet.Status, name nix.Host) (string, error) {
	index := slices.IndexFunc(status, func(node fleet.NodeStatus) bool { return node.Node.Name == name })
	if index < 0 {
		return "", fmt.Errorf("the fleet has no node named %q", name)
	}
	peers := status[index].Peers
	title := lipgloss.NewStyle().Bold(true).Foreground(tone.Charple).Render(string(name))
	if peers == nil {
		return page(title + fmt.Sprintf(" has not told %s which nodes it is connected to", status[0].Node.Name)), nil
	}
	title += " is connected to " + countNodes(len(peers))
	if len(peers) == 0 {
		return page(title), nil
	}
	nodes := newTable([]string{"NODE", "ROLE", "ADDRESS"}, func(int, int) lipgloss.Style { return lipgloss.NewStyle() })
	for _, node := range status {
		if slices.Contains(peers, node.Node.Name) {
			nodes.Row(string(node.Node.Name), rolesOf(node.Node), node.Node.Address)
		}
	}
	return page(title, nodes.Render()), nil
}

func countNodes(count int) string {
	switch count {
	case 0:
		return "no nodes"
	case 1:
		return "1 node"
	default:
		return fmt.Sprintf("%d nodes", count)
	}
}

func renderNodes(status fleet.Status) string {
	nodes := newTable([]string{"NODE", "CONNECTED TO", "NOT CONNECTED TO"}, func(row, column int) lipgloss.Style {
		style := lipgloss.NewStyle()
		switch {
		case column == 0 && row == 0:
			return style.Foreground(tone.Charple)
		case column == 1 && status[row].Peers == nil:
			return style.Foreground(tone.Squid)
		case column == 1:
			return style.Foreground(connectionColor(len(missingPeers(status, row)) == 0))
		default:
			return style
		}
	})
	for i, node := range status {
		if node.Peers == nil {
			nodes.Row(string(node.Node.Name), "unknown", "")
			continue
		}
		nodes.Row(string(node.Node.Name), countNodes(len(node.Peers)), strings.Join(missingPeers(status, i), ", "))
	}
	return page(nodes.Render())
}

func missingPeers(status fleet.Status, index int) []string {
	var missing []string
	for i, node := range status {
		if i != index && !slices.Contains(status[index].Peers, node.Node.Name) {
			missing = append(missing, string(node.Node.Name))
		}
	}
	return missing
}
