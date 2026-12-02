package app

import (
	"image/color"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func expireHold(h *harness) {
	h.t.Helper()
	timers := h.timers
	h.timers = nil
	n := 0
	for _, m := range timers {
		if _, ok := m.(themeHoldExpired); ok {
			n++
			h.send(m)
		} else {
			h.timers = append(h.timers, m)
		}
	}
	if n != 1 {
		h.t.Fatalf("want one hold timer, got %d", n)
	}
}

// TestHoldLateAnswersAfterTheLimit: a late profile and background still change the theme and never hold again.
func TestHoldLateAnswersAfterTheLimit(t *testing.T) {
	h := holdHarness(t, "auto")
	expireHold(h)
	if painted, dark := h.drawn(); !painted || !dark {
		t.Fatalf("after the limit: painted %v dark %v", painted, dark)
	}
	h.send(tea.BackgroundColorMsg{Color: color.White})
	if painted, dark := h.drawn(); !painted || dark {
		t.Errorf("a late light answer: painted %v dark %v, want a light frame", painted, dark)
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	view := h.a.View().Content
	if view == "" || themetest.HasBackground(view) {
		t.Error("a late 16-colour profile must give an unpainted frame at once")
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.send(themeHoldExpired{})
	if painted, _ := h.drawn(); !painted {
		t.Error("a second profile or a second limit made the frame empty")
	}
	for _, m := range h.timers {
		if _, ok := m.(themeHoldExpired); ok {
			t.Error("a later message started a second hold timer")
		}
	}
}

// TestHoldLateTickAfterAnswers: the tick after both answers changes nothing.
func TestHoldLateTickAfterAnswers(t *testing.T) {
	h := holdHarness(t, "auto")
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.send(tea.BackgroundColorMsg{Color: color.White})
	before := h.a.View().Content
	expireHold(h)
	if after := h.a.View().Content; after != before {
		t.Error("the late tick changed the frame")
	}
}

// TestHoldViewKeepsTheTerminalModes: the empty frame of the hold asks for the same modes as a drawn frame.
func TestHoldViewKeepsTheTerminalModes(t *testing.T) {
	h := holdHarness(t, "auto")
	held := h.a.View()
	if held.Content != "" {
		t.Fatal("no hold")
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.send(tea.BackgroundColorMsg{Color: color.Black})
	drawn := h.a.View()
	if held.AltScreen != drawn.AltScreen || held.MouseMode != drawn.MouseMode || held.ReportFocus != drawn.ReportFocus || held.WindowTitle != drawn.WindowTitle || held.KeyboardEnhancements != drawn.KeyboardEnhancements || held.BackgroundColor != drawn.BackgroundColor {
		t.Errorf("the held frame and the drawn frame ask for other modes: %+v vs %+v", held, drawn)
	}
	if held.Cursor != nil {
		t.Error("the held frame shows a cursor")
	}
}

// TestHoldResizeAndQuit: a resize during the hold applies, and a quit key during the hold quits.
func TestHoldResizeAndQuit(t *testing.T) {
	h := holdHarness(t, "auto")
	h.send(tea.WindowSizeMsg{Width: 60, Height: 15})
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.send(tea.BackgroundColorMsg{Color: color.Black})
	view := h.a.View().Content
	if got := len(splitLines(view)); got != 15 {
		t.Errorf("the first frame after a resize in the hold has %d lines, want 15", got)
	}

	q := holdHarness(t, "dark")
	q.keys("<C-c>")
	if !q.quit {
		t.Error("<C-c> during the hold does not quit")
	}
}

// TestHoldFixedModeNoProfileEndsByTick: mode dark with no profile message ends at the limit.
func TestHoldFixedModeNoProfileEndsByTick(t *testing.T) {
	h := holdHarness(t, "dark")
	if painted, _ := h.drawn(); painted {
		t.Fatal("mode dark draws before the profile")
	}
	expireHold(h)
	if painted, dark := h.drawn(); !painted || !dark {
		t.Errorf("mode dark after the limit: painted %v dark %v", painted, dark)
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
