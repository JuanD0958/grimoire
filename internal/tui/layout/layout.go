// Package layout computes the responsive split (tui-spec § Responsive behavior).
// Pure functions, no rendering.
package layout

// Mode is the layout mode for a terminal size.
type Mode int

// Layout modes.
const (
	Full     Mode = iota // ≥120 cols: 40/60 split, subtitle shown
	Fixed                // 90–119: sidebar fixed at 34 cols
	Drawer               // 60–89: sidebar is a drawer toggled with Tab
	TooSmall             // <60 cols or <20 rows
)

// Size limits.
const (
	MinWidth        = 60
	MinHeight       = 20
	FullWidth       = 120
	FixedWidth      = 90
	FixedSidebar    = 34
	MinSidebarWidth = 32
	chromeRows      = 2 // header + status bar
)

// Layout is the computed geometry.
type Layout struct {
	Width, Height  int
	Mode           Mode
	SidebarWidth   int // 0 when hidden
	WorkspaceWidth int // 0 when hidden (drawer open)
	BodyHeight     int
	ShowSubtitle   bool
}

// Compute returns the layout for a w×h terminal. drawerOpen only matters in
// Drawer mode, where the open drawer takes the full width.
func Compute(w, h int, drawerOpen bool) Layout {
	l := Layout{Width: w, Height: h, BodyHeight: max(h-chromeRows, 0)}
	switch {
	case w < MinWidth || h < MinHeight:
		l.Mode = TooSmall
	case w >= FullWidth:
		l.Mode = Full
		l.ShowSubtitle = true
		l.SidebarWidth = max(w*40/100, MinSidebarWidth)
		l.WorkspaceWidth = w - l.SidebarWidth
	case w >= FixedWidth:
		l.Mode = Fixed
		l.SidebarWidth = FixedSidebar
		l.WorkspaceWidth = w - l.SidebarWidth
	default:
		l.Mode = Drawer
		if drawerOpen {
			l.SidebarWidth = w
		} else {
			l.WorkspaceWidth = w
		}
	}
	return l
}
