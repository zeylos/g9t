package themetest

import "testing"

// TestUnpaintedParsesAdversarialSGR feeds the parser sequences that a terminal reads in a known way. holes is the number of lines that a terminal shows with an unpainted cell, or that must count as a hole.
func TestUnpaintedParsesAdversarialSGR(t *testing.T) {
	for _, c := range []struct {
		name, view string
		holes      int
	}{
		{"leading zeros", "\x1b[048;005;007mX\x1b[m", 0},
		{"zero reset with leading zeros", "\x1b[48;5;7;000mX\x1b[m", 1},
		{"empty parameter in the middle resets", "\x1b[48;5;7;;1mX\x1b[m", 1},
		{"empty parameter before the colour", "\x1b[;48;5;7mX\x1b[m", 0},
		{"256 cut at the end", "\x1b[48;5mX\x1b[m", 1},
		{"256 cut keeps the earlier background", "\x1b[44;48;5mX\x1b[m", 0},
		{"colon true colour with colour space", "\x1b[48:2:0:1:2:3mX\x1b[m", 0},
		{"colon true colour cut", "\x1b[48:2:1:2mX\x1b[m", 1},
		{"zero in the middle", "\x1b[48;5;7;0;1mX\x1b[m", 1},
		{"cursor movement is a hole", "\x1b[48;5;7mA\x1b[3CB\x1b[m", 1},
		{"erase line is a hole", "\x1b[48;5;7mA\x1b[K\x1b[m", 1},
		{"8-bit CSI is a hole", "\x1b[48;5;7mA\u009b0mB", 1},
		{"private mode is a hole", "\x1b[48;5;7mA\x1b[?25lB\x1b[m", 1},
		{"OSC with BEL", "\x1b[48;5;7m\x1b]8;;http://x\aX\x1b]8;;\a\x1b[m", 0},
		{"OSC with ST", "\x1b[48;5;7m\x1b]0;title\x1b\\X\x1b[m", 0},
		{"OSC never closed is a hole", "\x1b[48;5;7m\x1b]8;;http://xX\x1b[m", 1},
		{"wide runes", "\x1b[48;5;7m漢字\x1b[m", 0},
		{"zero-width joiner", "\x1b[48;5;7m👩‍💻\x1b[m", 0},
		{"grapheme cluster", "\x1b[48;5;7mé🇫🇷\x1b[m", 0},
		{"tab is a hole", "\x1b[48;5;7mA\tB\x1b[m", 1},
		{"reverse with background only", "\x1b[48;5;7;7mX\x1b[m", 1},
		{"reverse with both", "\x1b[38;5;1;48;5;7;7mX\x1b[m", 0},
		{"39 does not touch the background", "\x1b[48;5;7;38;5;1;39mX\x1b[m", 0},
		{"bare 48 then 44", "\x1b[48;44mX\x1b[m", 0},
	} {
		if got := Unpainted(c.view); len(got) != c.holes {
			t.Errorf("%s %q: Unpainted = %q, want %d lines", c.name, c.view, got, c.holes)
		}
	}
}
