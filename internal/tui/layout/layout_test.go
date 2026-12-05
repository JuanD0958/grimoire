package layout

import "testing"

func TestCompute(t *testing.T) {
	cases := []struct {
		w, h       int
		drawer     bool
		mode       Mode
		side, work int
		subtitle   bool
	}{
		{200, 50, false, Full, 80, 120, true},
		{120, 30, false, Full, 48, 72, true},
		{100, 30, false, Fixed, 34, 66, false},
		{90, 30, false, Fixed, 34, 56, false},
		{89, 30, false, Drawer, 0, 89, false},
		{70, 24, true, Drawer, 70, 0, false},
		{60, 20, false, Drawer, 0, 60, false},
		{59, 30, false, TooSmall, 0, 0, false},
		{100, 19, false, TooSmall, 0, 0, false},
	}
	for _, c := range cases {
		l := Compute(c.w, c.h, c.drawer)
		if l.Mode != c.mode || l.SidebarWidth != c.side || l.WorkspaceWidth != c.work || l.ShowSubtitle != c.subtitle {
			t.Errorf("Compute(%d,%d,%v) = %+v", c.w, c.h, c.drawer, l)
		}
		if l.Mode != TooSmall && l.SidebarWidth+l.WorkspaceWidth != c.w {
			t.Errorf("Compute(%d,%d) widths don't add up: %+v", c.w, c.h, l)
		}
		if l.Mode == Full && l.SidebarWidth < MinSidebarWidth {
			t.Errorf("sidebar below minimum: %+v", l)
		}
	}
}
