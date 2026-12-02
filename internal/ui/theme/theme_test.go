package theme

import (
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/highlight"
)

func rgba(c color.Color) [4]uint32 {
	r, g, b, a := c.RGBA()
	return [4]uint32{r, g, b, a}
}

func TestEveryClassHasForeground(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := Default(dark)
		for c := highlight.Plain; c <= highlight.Error; c++ {
			st, ok := th.Syntax[c]
			if !ok {
				t.Errorf("dark=%v: no style for class %d", dark, c)
				continue
			}
			if _, none := st.GetForeground().(lipgloss.NoColor); none {
				t.Errorf("dark=%v: class %d has no foreground", dark, c)
			}
		}
	}
}

func TestCodeForegroundDiffersFromBackground(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := Default(dark)
		for c := highlight.Plain; c <= highlight.Error; c++ {
			for _, row := range []Row{RowPlain, RowAdded, RowRemoved} {
				for _, cursor := range []bool{false, true} {
					for _, selected := range []bool{false, true} {
						st := th.Code(c, row, cursor, selected)
						if _, none := st.GetBackground().(lipgloss.NoColor); none {
							continue
						}
						if rgba(st.GetForeground()) == rgba(st.GetBackground()) {
							t.Errorf("dark=%v class=%d row=%d cursor=%v selected=%v: same colour", dark, c, row, cursor, selected)
						}
					}
				}
			}
		}
	}
}

func TestBackgroundPriority(t *testing.T) {
	th := Default(true)
	if rgba(th.Background(RowPlain, true, true).GetBackground()) != rgba(th.Cursor.GetBackground()) {
		t.Error("cursor must win over selection and row")
	}
	if rgba(th.Background(RowAdded, false, true).GetBackground()) != rgba(th.Selection.GetBackground()) {
		t.Error("selection must win over row")
	}
	if rgba(th.Background(RowAdded, false, false).GetBackground()) != rgba(th.AddedLine.GetBackground()) {
		t.Error("added row must use the added tint")
	}
	if rgba(th.RowStyle(th.TableName, true, false).GetBackground()) != rgba(th.Cursor.GetBackground()) {
		t.Error("RowStyle must add the cursor background")
	}
}

func TestRowStyleIdle(t *testing.T) {
	th := Default(true)
	idle := th.RowStyleIdle(th.TableName)
	if idle.GetFaint() || rgba(idle.GetBackground()) != rgba(th.IdleBackground(RowPlain).GetBackground()) {
		t.Error("RowStyleIdle must use the idle background and normal intensity")
	}
	if rgba(idle.GetBackground()) == rgba(th.Cursor.GetBackground()) {
		t.Error("the idle background must differ from the cursor background")
	}
	if th.RowStyle(th.TableName, true, false).GetFaint() {
		t.Error("the focused cursor row must not be faint")
	}
}

func TestDarkAndLightTintsDiffer(t *testing.T) {
	d, l := Default(true), Default(false)
	pairs := map[string][2]color.Color{
		"added":     {d.AddedLine.GetBackground(), l.AddedLine.GetBackground()},
		"removed":   {d.RemovedLine.GetBackground(), l.RemovedLine.GetBackground()},
		"cursor":    {d.Cursor.GetBackground(), l.Cursor.GetBackground()},
		"selection": {d.Selection.GetBackground(), l.Selection.GetBackground()},
		"match":     {d.MatchCurrent.GetBackground(), l.MatchCurrent.GetBackground()},
		"idle":      {d.IdleBackground(RowPlain).GetBackground(), l.IdleBackground(RowPlain).GetBackground()},
	}
	for name, p := range pairs {
		if rgba(p[0]) == rgba(p[1]) {
			t.Errorf("%s tint is the same for dark and light", name)
		}
	}
}
