package main

import (
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"charm.land/tone"
)

// newTable styles each cell with what paint gives for it, besides the first
// column, which is always in bold.
func newTable(headers []string, paint func(row, column int) lipgloss.Style) *table.Table {
	muted := lipgloss.NewStyle().Foreground(tone.Squid)
	return table.New().
		Headers(headers...).
		Border(lipgloss.RoundedBorder()).
		BorderStyle(muted).
		BorderColumn(false).
		StyleFunc(func(row, column int) lipgloss.Style {
			if row == table.HeaderRow {
				return muted.Bold(true).Padding(0, 1)
			}
			return paint(row, column).Bold(column == 0).Padding(0, 1)
		})
}

func page(lines ...string) string {
	return lipgloss.NewStyle().Margin(1, 2, 0).Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}
