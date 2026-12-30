package main

import (
	"cmp"
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/tone"
	"github.com/spf13/cobra"

	"ranka/internal/domain/fleet"
	"ranka/internal/infra/config"
	"ranka/internal/infra/control"
)

func statusCommand() *cobra.Command {
	var configFile string
	var asJSON bool
	command := &cobra.Command{
		Use:   "status",
		Short: "Show the fleet's nodes, which are connected to this one and which are updated",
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
			if asJSON {
				_, err = cmd.OutOrStdout().Write(control.EncodeState(status))
				return err
			}
			_, err = lipgloss.Fprintln(cmd.OutOrStdout(), renderStatus(status, time.Now()))
			return err
		},
	}
	command.Flags().BoolVar(&asJSON, "json", false, "print the state as a line of JSON")
	addConfigFlag(command, &configFile)
	return command
}

func renderStatus(status fleet.Status, now time.Time) string {
	nodes := newTable([]string{"NODE", "ROLE", "ADDRESS", "STATE", "FOR", "SYSTEM"}, func(row, column int) lipgloss.Style {
		style := lipgloss.NewStyle()
		switch {
		case column == 0 && row == 0:
			return style.Foreground(tone.Charple)
		case column == 3:
			return style.Foreground(connectionColor(status[row].Connected))
		case column == 5:
			_, color := describeSystem(status[row])
			return style.Foreground(color)
		default:
			return style
		}
	})
	for i, node := range status {
		system, _ := describeSystem(node)
		nodes.Row(string(node.Node.Name), rolesOf(node.Node), node.Node.Address, describeConnection(node, i == 0), formatDuration(now.Sub(node.Since)), system)
	}
	return page(summarizeConnections(status), summarizeSystems(status), nodes.Render())
}

func connectionColor(connected bool) color.Color {
	if connected {
		return tone.Guac
	}
	return tone.Cherry
}

func describeSystem(node fleet.NodeStatus) (string, color.Color) {
	switch {
	case node.Activity != fleet.Idle:
		return "↻ " + string(node.Activity), tone.Malibu
	case node.Update == fleet.Updated:
		return "✓ updated", tone.Guac
	case node.Update == fleet.Outdated:
		return "✗ outdated", tone.Tang
	case node.Update == fleet.Failed:
		return "✗ switch failed", tone.Cherry
	default:
		return "? unknown", tone.Squid
	}
}

func rolesOf(node fleet.Node) string {
	var names []string
	for _, role := range node.Roles {
		names = append(names, string(role))
	}
	return cmp.Or(strings.Join(names, ", "), "peasant")
}

func describeConnection(node fleet.NodeStatus, isSelf bool) string {
	switch {
	case isSelf:
		return "● this node"
	case node.Connected:
		return "● connected"
	default:
		return "○ disconnected"
	}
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

func summarizeConnections(status fleet.Status) string {
	connected, disconnected := 0, 0
	for _, node := range status[1:] {
		if node.Connected {
			connected++
		} else {
			disconnected++
		}
	}
	summary := ""
	switch {
	case len(status) == 1:
		summary = "There are no other nodes in the fleet"
	case disconnected == 0:
		summary = "Connected to all nodes"
	case connected == 0:
		summary = "Not connected to any other node"
	case connected == 1:
		summary = fmt.Sprintf("Connected to 1 other node, %d disconnected", disconnected)
	default:
		summary = fmt.Sprintf("Connected to %d other nodes, %d disconnected", connected, disconnected)
	}
	return lipgloss.NewStyle().Foreground(connectionColor(disconnected == 0)).Render(summary)
}

// summarizeSystems puts first what asks for the most attention.
func summarizeSystems(status fleet.Status) string {
	updating, failed, outdated, unknown := 0, 0, 0, 0
	for _, node := range status {
		switch {
		case node.Activity != fleet.Idle:
			updating++
		case node.Update == fleet.Failed:
			failed++
		case node.Update == fleet.Outdated:
			outdated++
		case node.Update == fleet.Unknown:
			unknown++
		}
	}
	summary, color := "All nodes are updated", color.Color(tone.Guac)
	switch {
	case updating > 0:
		summary, color = "Updating now", tone.Malibu
	case failed == 1:
		summary, color = "1 node failed to switch", tone.Cherry
	case failed > 1:
		summary, color = fmt.Sprintf("%d nodes failed to switch", failed), tone.Cherry
	case outdated == 1:
		summary, color = "1 node is outdated", tone.Tang
	case outdated > 1:
		summary, color = fmt.Sprintf("%d nodes are outdated", outdated), tone.Tang
	case unknown == len(status):
		summary, color = "Nobody knows which nodes are updated until the next update", tone.Squid
	case unknown > 0:
		summary, color = "Some nodes have not told which system they run", tone.Squid
	}
	return lipgloss.NewStyle().Foreground(color).Render(summary)
}
