package themetest

import (
	"strings"
	"testing"
)

func TestUnpainted(t *testing.T) {
	ok := "\x1b[38;2;1;2;3;48;2;4;5;6mab\x1b[m\x1b[48;5;7m \x1b[0m"
	if got := Unpainted(ok); len(got) != 0 {
		t.Errorf("painted line reported: %v", got)
	}
	for _, bad := range []string{"plain", "\x1b[38;2;1;2;3mab\x1b[m", "\x1b[48;2;4;5;6ma\x1b[m b"} {
		if got := Unpainted(bad); len(got) != 1 {
			t.Errorf("%q: got %v", bad, got)
		}
	}
}

func TestSGRForms(t *testing.T) {
	for _, c := range []struct {
		name, view string
		holes      int
	}{
		{"combined with reset", "\x1b[0;1;38;2;1;2;3;48;2;4;5;6mX\x1b[m", 0},
		{"colon background", "\x1b[48:2::4:5:6mX\x1b[m", 0},
		{"colon background with no colour space", "\x1b[48:2:4:5:6mX\x1b[m", 0},
		{"colon 256 background", "\x1b[48:5:7mX\x1b[m", 0},
		{"bright background", "\x1b[103mX\x1b[m", 0},
		{"reverse with a foreground", "\x1b[7;38;5;9mX\x1b[m", 0},
		{"reverse cancelled", "\x1b[48;5;1;7;27mX\x1b[m", 0},
		{"background cancelled", "\x1b[48;5;1;49mX\x1b[m", 1},
		{"reset in the middle", "\x1b[48;5;1mA\x1b[0mB", 1},
		{"empty form resets", "\x1b[48;5;1mA\x1b[mB", 1},
		{"reverse cancelled with no background", "\x1b[7;38;5;1;27mX\x1b[m", 1},
		{"underline colour is not a background", "\x1b[58;5;41mX\x1b[m", 1},
		{"underline colour with a background", "\x1b[58:2::0:0:41;44mX\x1b[m", 0},
		{"truncated background", "\x1b[48;2;1;2mX\x1b[m", 1},
		{"hyperlink is not a cell", "\x1b[44m\x1b]8;;http://x\x1b\\X\x1b]8;;\x1b\\\x1b[m", 0},
	} {
		if got := Unpainted(c.view); len(got) != c.holes {
			t.Errorf("%s: Unpainted = %v, want %d lines", c.name, got, c.holes)
		}
	}
}

func TestRuns(t *testing.T) {
	got := Runs("\x1b[38;5;1mab\x1b[48;5;2mcd\x1b[mef")
	want := []Run{{"ab", "5;1", ""}, {"cd", "5;1", "5;2"}, {"ef", "", ""}}
	if len(got) != len(want) {
		t.Fatalf("Runs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("run %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestReverseSwapsColours(t *testing.T) {
	view := "\x1b[7;38;2;1;2;3mX\x1b[m"
	if got := strings.Join(Backgrounds(view), ","); got != "2;1;2;3" {
		t.Errorf("Backgrounds = %q, want the foreground as background", got)
	}
	if got := NoForeground(view); len(got) != 1 {
		t.Errorf("NoForeground = %v, want one line: the cell has no background to show as foreground", got)
	}
}
