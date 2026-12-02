package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	darkBody  = "#0d1117"
	lightBody = "#ffffff"
)

func bodyBackground(a *Model) string {
	r, g, b, _ := a.th.Pane(lipgloss.NewStyle()).GetBackground().RGBA()
	const digits = "0123456789abcdef"
	return string([]byte{'#', digits[r>>12&15], digits[r>>8&15], digits[g>>12&15], digits[g>>8&15], digits[b>>12&15], digits[b>>8&15]})
}

func modelWithMode(mode string) *Model {
	cfg := testConfig()
	cfg.Theme.Mode = mode
	return New(Options{Config: cfg}).(*Model)
}

func TestThemeModeAutoFollowsTerminal(t *testing.T) {
	t.Parallel()
	a := modelWithMode("auto")
	if got := bodyBackground(a); got != darkBody {
		t.Errorf("before an answer: got %s, want the dark body", got)
	}
	a.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	if got := bodyBackground(a); got != lightBody {
		t.Errorf("light terminal: got %s, want the light body", got)
	}
	a.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#000000")})
	if got := bodyBackground(a); got != darkBody {
		t.Errorf("dark terminal: got %s, want the dark body", got)
	}
}

func TestThemeModeFixedIgnoresTerminal(t *testing.T) {
	t.Parallel()
	for mode, want := range map[string]string{"dark": darkBody, "light": lightBody} {
		a := modelWithMode(mode)
		if got := bodyBackground(a); got != want {
			t.Errorf("%s at start: got %s, want %s", mode, got, want)
		}
		for _, color := range []string{"#ffffff", "#000000"} {
			a.Update(tea.BackgroundColorMsg{Color: lipgloss.Color(color)})
			if got := bodyBackground(a); got != want {
				t.Errorf("%s with terminal %s: got %s, want %s", mode, color, got, want)
			}
		}
	}
}

func TestThemeModeAskTerminalOnlyInAuto(t *testing.T) {
	t.Parallel()
	for mode, want := range map[string]bool{"auto": true, "": true, "dark": false, "light": false} {
		if got := modelWithMode(mode).autoTheme(); got != want {
			t.Errorf("mode %q: autoTheme is %v, want %v", mode, got, want)
		}
	}
}
