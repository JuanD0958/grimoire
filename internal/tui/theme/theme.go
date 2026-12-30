// Package theme holds the Lip Gloss color tokens and shared styles from
// docs/product/tui-spec.md § Visual identity. Truecolor, degraded by Lip Gloss
// for ANSI-256 terminals.
package theme

import "charm.land/lipgloss/v2"

// Color tokens.
var (
	FG      = lipgloss.Color("#E6E6EF")
	Muted   = lipgloss.Color("#6B6B80")
	Accent  = lipgloss.Color("#A78BFA") // violet: selection, focus, logo
	Accent2 = lipgloss.Color("#60A5FA") // electric blue: links, info, active tab
	OK      = lipgloss.Color("#34D399")
	Warn    = lipgloss.Color("#FBBF24")
	Err     = lipgloss.Color("#F87171")

	// Row backgrounds of added and removed lines in the Changes file view.
	AddedBG   = lipgloss.Color("#10281D")
	RemovedBG = lipgloss.Color("#2D1418")
	// Background of the Changes tab's separator, the bar between the file list
	// and the file view (lighter than Selected, so the two stay apart).
	BandBG = lipgloss.Color("#272538")
)

// Glyphs.
const (
	Logo      = "✦"
	SelectBar = "▌"
	Branch    = "⎇"
	Health    = "●"
	Working   = "●"
	IdleGlyph = "○"
	Attention = "◆"
	Crashed   = "✕"
	Suspended = "◌"
	Unseen    = "•"
)

// Shared styles.
var (
	Text     = lipgloss.NewStyle().Foreground(FG)
	Dim      = lipgloss.NewStyle().Foreground(Muted)
	Title    = lipgloss.NewStyle().Foreground(Accent).Bold(true)
	Info     = lipgloss.NewStyle().Foreground(Accent2)
	Good     = lipgloss.NewStyle().Foreground(OK)
	Warning  = lipgloss.NewStyle().Foreground(Warn)
	Bad      = lipgloss.NewStyle().Foreground(Err)
	TabOn    = lipgloss.NewStyle().Foreground(Accent2).Bold(true).Underline(true)
	TabOff   = lipgloss.NewStyle().Foreground(Muted)
	ModeNAV  = lipgloss.NewStyle().Foreground(lipgloss.Color("#0B0B10")).Background(Accent2).Bold(true).Padding(0, 1)
	ModeTERM = lipgloss.NewStyle().Foreground(lipgloss.Color("#0B0B10")).Background(OK).Bold(true).Padding(0, 1)
	KeyHint  = lipgloss.NewStyle().Foreground(FG).Bold(true)
	Selected = lipgloss.NewStyle().Foreground(FG).Background(lipgloss.Color("#1E1B2E"))
)

// Pane returns a rounded-border box; focused panes get the accent border.
func Pane(focused bool) lipgloss.Style {
	c := Muted
	if focused {
		c = Accent
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(c)
}

// Modal is the style for overlay dialogs.
func Modal() lipgloss.Style {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Accent).Padding(1, 2)
}
