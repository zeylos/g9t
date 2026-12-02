package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

const opencodeDarkBody = "#080808"

func TestThemeCommandSelectsTheme(t *testing.T) {
	h := newHarness(t, shortRepo(t), 80, 24)
	h.command("theme opencode")
	if got := bodyBackground(h.a); got != opencodeDarkBody {
		t.Errorf("body background %s, want %s", got, opencodeDarkBody)
	}
	if !strings.Contains(strings.Join(themetest.Backgrounds(h.a.View().Content), ","), "2;8;8;8") {
		t.Error("the next frame does not paint the opencode body")
	}
	if got := h.message(); got != "Theme: opencode, dark (auto)" {
		t.Errorf("message %q", got)
	}
}

func TestThemeCommandSelectsMode(t *testing.T) {
	h := newHarness(t, shortRepo(t), 80, 24)
	h.command("theme light")
	if got := bodyBackground(h.a); got != lightBody {
		t.Errorf("body background %s, want %s", got, lightBody)
	}
	if got := h.message(); got != "Theme: github, light" {
		t.Errorf("message %q", got)
	}
}

func TestThemeCommandTakesAnyOrder(t *testing.T) {
	var got [2]string
	for i, line := range []string{"theme opencode light", "theme light opencode"} {
		h := newHarness(t, shortRepo(t), 80, 24)
		h.command(line)
		got[i] = h.message() + " " + bodyBackground(h.a) + " " + h.a.cfg.Theme.Name + h.a.cfg.Theme.Mode
	}
	if got[0] != got[1] || !strings.HasPrefix(got[0], "Theme: opencode, light ") {
		t.Errorf("got %q and %q", got[0], got[1])
	}
}

func TestThemeCommandRejectsWrongWords(t *testing.T) {
	for line, want := range map[string]string{
		"theme xyz":             "Unknown theme: xyz. Use github or opencode, and auto, dark or light.",
		"theme github opencode": "Usage: :theme [<name>] [<mode>]",
		"theme dark light":      "Usage: :theme [<name>] [<mode>]",
	} {
		h := newHarness(t, shortRepo(t), 80, 24)
		h.command(line)
		if got := h.message(); got != want {
			t.Errorf("%s: message %q, want %q", line, got, want)
		}
		if h.a.cfg.Theme.Name != "github" || h.a.cfg.Theme.Mode != "auto" {
			t.Errorf("%s changed the theme", line)
		}
	}
}

func TestThemeCommandShowsState(t *testing.T) {
	h := newHarness(t, shortRepo(t), 80, 24)
	h.command("theme github")
	if got := h.message(); got != "Theme: github, dark (auto)" {
		t.Errorf("message %q", got)
	}
}

func TestThemeCommandAutoAsksTerminalOnce(t *testing.T) {
	h := newHarness(t, shortRepo(t), 80, 24)
	asked := 0
	h.a.requestBG = func() tea.Msg { asked++; return nil }
	h.command("theme light")
	h.command("theme auto")
	if asked != 1 || h.a.holdTheme || h.message() != "Theme: github, light (auto)" {
		t.Errorf("asked %d, hold %v, message %q", asked, h.a.holdTheme, h.message())
	}
	h.send(tea.BackgroundColorMsg{Color: lipgloss.Color("#000000")})
	if got := bodyBackground(h.a); got != darkBody {
		t.Errorf("after the answer: body %s, want %s", got, darkBody)
	}
}

func TestThemeCommandPaintsOpenViews(t *testing.T) {
	for name, open := range map[string]func(h *harness){
		"help":         func(h *harness) { h.keys("?") },
		"confirmation": func(h *harness) { h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard")) },
	} {
		h := newHarness(t, shortRepo(t), 80, 24)
		open(h)
		h.run(cmdTheme(h.a, []string{"opencode", "light"}))
		view, _ := h.frame()
		for _, hole := range themetest.Unpainted(view) {
			t.Errorf("%s: unpainted row %s", name, hole)
		}
	}
}
