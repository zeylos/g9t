package app

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/config"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func opencodeBackgrounds(t *testing.T, mode string) string {
	t.Helper()
	cfg := config.Default()
	cfg.Theme.Mode = mode
	h := newHarnessConfig(t, shortRepo(t), 80, 24, cfg)
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	return strings.Join(themetest.Backgrounds(h.a.View().Content), ",")
}

func TestDefaultThemeHoldsForTheProfileAndTheTerminal(t *testing.T) {
	wantLight, wantDark := opencodeBackgrounds(t, "light"), opencodeBackgrounds(t, "dark")
	harnessRequestBG = func() tea.Msg { return nil }
	t.Cleanup(func() { harnessRequestBG = nil })
	h, start := newHarnessLazy(t, shortRepo(t), 80, 24, config.Default())
	h.run(start)
	if !h.a.holdTheme || !h.a.holdProfile {
		t.Fatalf("holdTheme %v holdProfile %v, want true and true", h.a.holdTheme, h.a.holdProfile)
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.send(tea.BackgroundColorMsg{Color: color.White})
	if h.a.holdTheme || h.a.holdProfile || h.a.View().Content == "" {
		t.Fatal("the two answers do not release the first frame")
	}
	got := strings.Join(themetest.Backgrounds(h.a.View().Content), ",")
	if got != wantLight || got == wantDark {
		t.Errorf("backgrounds %q, want the light variant %q and not %q", got, wantLight, wantDark)
	}
}

func TestDefaultThemeIsOpencodeAuto(t *testing.T) {
	t.Parallel()
	a := New(Options{Config: config.Default()}).(*Model)
	if a.cfg.Theme.Name != "opencode" || a.cfg.Theme.Mode != "auto" || !a.autoTheme() || !a.isDark() {
		t.Errorf("got %q, %q, autoTheme %v, isDark %v", a.cfg.Theme.Name, a.cfg.Theme.Mode, a.autoTheme(), a.isDark())
	}
}

func TestUnknownThemeNameGivesOpencode(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.Theme.Name = "night"
	if a := New(Options{Config: cfg}).(*Model); a.cfg.Theme.Name != "opencode" {
		t.Errorf("got %q", a.cfg.Theme.Name)
	}
}
