package app

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

const darkBodyBackground = "2;13;17;23"

// holdHarness starts a model that asks the terminal, as the program does.
func holdHarness(t *testing.T, mode string) *harness {
	t.Helper()
	cfg := testConfig()
	cfg.Theme.Mode = mode
	harnessRequestBG = func() tea.Msg { return nil }
	t.Cleanup(func() { harnessRequestBG = nil })
	h, init := newHarnessLazy(t, shortRepo(t), 80, 24, cfg)
	h.run(init)
	return h
}

func (h *harness) drawn() (painted, dark bool) {
	h.t.Helper()
	view := h.a.View().Content
	if view == "" {
		return false, false
	}
	return true, strings.Contains(strings.Join(themetest.Backgrounds(view), ","), darkBodyBackground)
}

func TestHoldAutoLightAnswerNeverDrawsDark(t *testing.T) {
	h := holdHarness(t, "auto")
	if painted, _ := h.drawn(); painted {
		t.Fatal("a frame is drawn before the terminal answers")
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if painted, _ := h.drawn(); painted {
		t.Fatal("a frame is drawn before the terminal gives the background")
	}
	h.send(tea.BackgroundColorMsg{Color: color.White})
	painted, dark := h.drawn()
	if !painted || dark {
		t.Errorf("first frame painted %v dark %v, want a light frame", painted, dark)
	}
}

func TestHoldAutoNoAnswerDrawsDarkAfterTheLimit(t *testing.T) {
	h := holdHarness(t, "auto")
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if painted, _ := h.drawn(); painted {
		t.Fatal("a frame is drawn before the limit")
	}
	sawLimit := false
	for _, m := range h.timers {
		if _, ok := m.(themeHoldExpired); ok {
			sawLimit = true
			h.send(m)
		}
	}
	if !sawLimit {
		t.Fatal("Init did not start the time limit")
	}
	painted, dark := h.drawn()
	if !painted || !dark {
		t.Errorf("after the limit: painted %v dark %v, want a dark frame", painted, dark)
	}
}

func TestHoldFixedModeDoesNotWaitForTheBackground(t *testing.T) {
	for mode, wantDark := range map[string]bool{"dark": true, "light": false} {
		h := holdHarness(t, mode)
		h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
		painted, dark := h.drawn()
		if !painted || dark != wantDark {
			t.Errorf("mode %s: painted %v dark %v, want dark %v with no terminal answer", mode, painted, dark, wantDark)
		}
	}
}

func TestHoldWaitsForTheColourProfile(t *testing.T) {
	for _, mode := range []string{"dark", "auto"} {
		h := holdHarness(t, mode)
		h.send(tea.BackgroundColorMsg{Color: color.Black})
		if painted, _ := h.drawn(); painted {
			t.Errorf("mode %s: a frame is drawn before the colour profile", mode)
		}
		h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
		view := h.a.View().Content
		if view == "" || themetest.HasBackground(view) {
			t.Errorf("mode %s: a 16-colour terminal must get an unpainted frame, got a background or nothing", mode)
		}
	}
}

func TestHoldKeepsTheKeysThatArriveDuringTheHold(t *testing.T) {
	h := holdHarness(t, "auto")
	h.keys("?")
	if painted, _ := h.drawn(); painted {
		t.Fatal("a frame is drawn during the hold")
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.send(tea.BackgroundColorMsg{Color: color.White})
	if h.top().title() != "help" {
		t.Fatalf("the key of the hold is lost: the top screen is %q", h.top().title())
	}
	if view := ansi.Strip(h.a.View().Content); !strings.Contains(view, "Keys of the view diff") {
		t.Error("the first frame does not show the help view that the key opened")
	}
}

func TestNoRequestNoHold(t *testing.T) {
	cfg := testConfig()
	cfg.Theme.Mode = "auto"
	h, start := newHarnessLazy(t, shortRepo(t), 80, 24, cfg)
	h.run(start)
	if painted, _ := h.drawn(); !painted {
		t.Error("a model that does not ask the terminal holds its first frame")
	}
}
