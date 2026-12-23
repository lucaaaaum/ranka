package main

import (
	"cmp"
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"charm.land/tone"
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
			_, err = lipgloss.Fprintln(cmd.OutOrStdout(), renderStatus(status, time.Now()))
			return err
		},
	}
	addConfigFlag(command, &configFile)
	return command
}

func renderStatus(status fleet.Status, now time.Time) string {
	muted := lipgloss.NewStyle().Foreground(tone.Squid)
	name := lipgloss.NewStyle().Bold(true).Foreground(tone.Charple)
	title := name.Render(string(status.Self.Name)) + muted.Render(" · "+rolesOf(status.Self))
	if len(status.Connections) == 0 {
		return page(title, muted.Render("There are no other nodes in the fleet"))
	}

	connected := 0
	nodes := table.New().
		Headers("NODE", "ROLE", "ADDRESS", "STATE", "FOR").
		Border(lipgloss.RoundedBorder()).
		BorderStyle(muted).
		BorderColumn(false).
		StyleFunc(func(row, column int) lipgloss.Style {
			cell := lipgloss.NewStyle().Padding(0, 1)
			switch {
			case row == table.HeaderRow:
				return cell.Inherit(muted).Bold(true)
			case column == 0:
				return cell.Bold(true)
			case column == 3:
				return cell.Foreground(stateColor(status.Connections[row].Connected))
			default:
				return cell
			}
		})
	for _, connection := range status.Connections {
		state := "○ disconnected"
		if connection.Connected {
			state = "● connected"
			connected++
		}
		node := connection.Node
		nodes.Row(string(node.Name), rolesOf(node), node.Address, state, formatDuration(now.Sub(connection.Since)))
	}
	summary := lipgloss.NewStyle().
		Foreground(stateColor(connected == len(status.Connections))).
		Render(summarize(connected, len(status.Connections)-connected))
	return page(title, summary, nodes.Render())
}

func rolesOf(node fleet.Node) string {
	var names []string
	for _, role := range node.Roles {
		names = append(names, string(role))
	}
	return cmp.Or(strings.Join(names, ", "), "peasant")
}

func summarize(connected, disconnected int) string {
	switch {
	case disconnected == 0:
		return "Connected to all nodes"
	case connected == 0:
		return "Not connected to any other node"
	case connected == 1:
		return fmt.Sprintf("Connected to 1 other node, %d disconnected", disconnected)
	default:
		return fmt.Sprintf("Connected to %d other nodes, %d disconnected", connected, disconnected)
	}
}

func page(lines ...string) string {
	return lipgloss.NewStyle().Margin(1, 2, 0).Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}

func stateColor(healthy bool) color.Color {
	if healthy {
		return tone.Guac
	}
	return tone.Cherry
}

// formatDuration keeps the two largest units, since the seconds of a
// connection that is days old are noise.
func formatDuration(duration time.Duration) string {
	seconds := int(duration.Seconds())
	minutes, hours, days := seconds/60, seconds/3600, seconds/86400
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours%24)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes%60)
	case minutes > 0:
		return fmt.Sprintf("%dm %ds", minutes, seconds%60)
	default:
		return fmt.Sprintf("%ds", max(seconds, 0))
	}
}
