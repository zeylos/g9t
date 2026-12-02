package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func TestColorProfileMessageRebuildsTheme(t *testing.T) {
	t.Parallel()
	a := New(Options{}).(*Model)
	if _, ok := a.th.AddedLine.GetBackground().(ansi.IndexedColor); ok {
		t.Fatal("the default theme must be the 24-bit theme")
	}
	a.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
	if _, ok := a.th.AddedLine.GetBackground().(ansi.IndexedColor); !ok {
		t.Error("a 256-colour profile must give indexed backgrounds")
	}
	a.Update(tea.BackgroundColorMsg{})
	if _, ok := a.th.AddedLine.GetBackground().(ansi.IndexedColor); !ok {
		t.Error("a background colour answer must keep the profile")
	}
	if !a.th.Painted() {
		t.Error("a 256-colour profile must give the painted theme")
	}
	a.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if _, none := a.th.AddedLine.GetBackground().(lipgloss.NoColor); !none || a.th.Painted() {
		t.Error("a 16-colour profile must give the unpainted theme")
	}
}
