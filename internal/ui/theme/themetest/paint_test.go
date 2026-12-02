package themetest

import (
	"strings"
	"testing"
)

func TestBackgrounds(t *testing.T) {
	view := "\x1b[38;2;1;2;3;48;2;4;5;6mab\x1b[m \x1b[41mc\x1b[m\n\x1b[44md\x1b[49me"
	got := strings.Join(Backgrounds(view), ",")
	if want := "2;4;5;6,41,44,none"; got != want {
		t.Errorf("Backgrounds = %q, want %q", got, want)
	}
}

func TestNoForeground(t *testing.T) {
	view := "\x1b[38;5;9mred\x1b[m\n\x1b[41mplain\x1b[m\n\x1b[41m  \x1b[m"
	bad := NoForeground(view)
	if len(bad) != 1 || !strings.HasPrefix(bad[0], "2:") {
		t.Errorf("NoForeground = %q, want line 2 only", bad)
	}
}

func TestHasBackground(t *testing.T) {
	if HasBackground("\x1b[1;38;5;9mx\x1b[m") {
		t.Error("a foreground is not a background")
	}
	if !HasBackground("\x1b[48;5;9mx\x1b[m") {
		t.Error("a 256-colour background must count")
	}
}
