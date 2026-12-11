package table

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/theme"
)

func flexTable(width int) *Model {
	m := New(theme.Default(true))
	m.SetColumns([]Column{
		{Title: "NUMBER"},
		{Title: "TITLE", Flex: true, MinFlex: 30},
		{Title: "AUTHOR", Max: 16, Drop: 2},
		{Title: "BRANCH", Max: 24, Drop: 1},
		{Title: "STATE"},
		{Title: "AGE"},
	})
	m.SetRows([]Row{{ID: "1", Cells: []string{"#7", strings.Repeat("long title ", 12), "alice", "feat/login", "review", "3d"}}})
	m.SetSize(width, 4)
	return m
}

func header(m *Model) string { return ansi.Strip(strings.Split(m.View(), "\n")[0]) }

func TestFlexColumnTakesTheRest(t *testing.T) {
	h := header(flexTable(80))
	for _, want := range []string{"NUMBER", "TITLE", "AUTHOR", "BRANCH", "STATE", "AGE"} {
		if !strings.Contains(h, want) {
			t.Errorf("80 columns: no %s in %q", want, h)
		}
	}
	row := ansi.Strip(strings.Split(flexTable(80).View(), "\n")[1])
	if !strings.HasSuffix(strings.TrimRight(row, " "), "3d") {
		t.Errorf("the last column is cut: %q", row)
	}
}

func TestFlexColumnHidesTheDropColumns(t *testing.T) {
	h := header(flexTable(60))
	for _, want := range []string{"NUMBER", "TITLE", "STATE", "AGE"} {
		if !strings.Contains(h, want) {
			t.Errorf("60 columns: no %s in %q", want, h)
		}
	}
	for _, no := range []string{"AUTHOR", "BRANCH"} {
		if strings.Contains(h, no) {
			t.Errorf("60 columns: %s must hide: %q", no, h)
		}
	}
	// BRANCH hides before AUTHOR.
	if h := header(flexTable(70)); strings.Contains(h, "BRANCH") || !strings.Contains(h, "AUTHOR") {
		t.Errorf("70 columns: %q", h)
	}
}

func TestFlexColumnNeverNegative(t *testing.T) {
	for w := 0; w < 40; w++ {
		m := flexTable(w)
		for i, l := range strings.Split(m.View(), "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Errorf("width %d line %d has %d cells", w, i, got)
			}
		}
	}
}

func TestSoftMaxCutsOnlyThePresentLayout(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "KEY", Max: 6, Soft: true}, {Title: "TEXT", Flex: true, MinFlex: 10}})
	m.SetRows([]Row{{ID: "1", Cells: []string{"abcdefghijkl", "x"}}})
	m.SetSize(40, 3)
	row := func() string { return ansi.Strip(strings.Split(m.View(), "\n")[1]) }
	if r := row(); strings.Contains(r, "abcdefghijkl") || !strings.Contains(r, "…") {
		t.Errorf("present layout: %q", r)
	}
	m.ScrollX(1)
	if r := row(); !strings.Contains(r, "abcdefghijkl") {
		t.Errorf("full layout: %q", r)
	}
}
