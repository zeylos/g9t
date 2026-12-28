package tree

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func overflowItems() []Item {
	long := strings.Repeat("long", 20)
	return []Item{
		{"a.go", 'M', MarkStaged},
		{"b.go", 'M', MarkUnstaged},
		{"c.go", 'M', MarkPartly},
		{"nomark.go", 'M', MarkNone},
		{"x", 'A', MarkStaged},
		{long + ".go", 'M', MarkPartly},
		{"日本語のファイル名.go", 'M', MarkStaged},
		{"d1/日本語.go", 'D', MarkUnstaged},
		{"d1/d2/d3/deep.go", 'R', MarkPartly},
		{"d1/d2/d3/" + long, '?', MarkUnstaged},
		{"d1/d2/plain.go", 0, MarkNone},
		{"日本/d2/f.go", 'U', MarkUnstaged},
	}
}

func TestRowsNeverExceedThePaneWidth(t *testing.T) {
	for _, loading := range []bool{false, true} {
		for _, focused := range []bool{false, true} {
			for _, collapsed := range []bool{false, true} {
				for w := 0; w <= 60; w++ {
					m := New(theme.Default(true))
					m.SetSize(w, 20)
					m.SetTitle("Changes")
					m.SetLoading(loading)
					m.SetFocused(focused)
					m.SetItems(overflowItems())
					if collapsed {
						for _, p := range []string{"d1", "d1/d2", "日本"} {
							m.closed[p] = true
						}
						m.SetItems(overflowItems())
					}
					for i, l := range strings.Split(m.View(), "\n") {
						if got := text.Width(l); got > w || ansi.StringWidth(l) > w {
							t.Fatalf("width %d loading %v focused %v collapsed %v line %d: width %d: %q", w, loading, focused, collapsed, i, got, ansi.Strip(l))
						}
					}
				}
			}
		}
	}
}

func TestMarkedRowEndsWithABlankColumn(t *testing.T) {
	for w := 8; w <= 60; w++ {
		m := New(theme.Default(true))
		m.SetSize(w, 20)
		m.SetItems(overflowItems())
		for i, l := range strings.Split(ansi.Strip(m.View()), "\n")[1:] {
			if !strings.ContainsAny(l, "●○◐") {
				continue
			}
			if cellAt(l, w-1) != " " {
				t.Errorf("width %d line %d: last column is not blank: %q", w, i, l)
			}
		}
	}
}

func TestMarkedAndUnmarkedRowsAlign(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(20, 5)
	m.SetItems([]Item{{"a.go", 'M', MarkStaged}, {"b.go", 'M', MarkNone}})
	rows := rowsOf(t, m)
	want := []string{" a.go           M ●", " b.go           M"}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d is %q, want %q", i, rows[i], want[i])
		}
	}
}
