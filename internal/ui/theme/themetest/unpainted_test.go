package themetest

import "testing"

// Each view below shows at least one cell without a theme background on a terminal. Unpainted must report it.
func TestUnpaintedReportsBlindSpots(t *testing.T) {
	for name, view := range map[string]string{
		"reverse with no foreground shows the terminal foreground as background": "\x1b[7;48;2;1;2;3mX\x1b[m",
		"a tab skips cells that keep the terminal background":                    "\x1b[48;2;1;2;3mA\tB\x1b[m",
		"an underline colour 58;2;0;0;41 reads as a background code":             "\x1b[58;2;0;0;41mX\x1b[m",
		"a bare 48 with no colour is not a background":                           "\x1b[48mX\x1b[m",
	} {
		if got := Unpainted(view); len(got) == 0 {
			t.Errorf("%s: Unpainted reports nothing for %q", name, view)
		}
	}
}

// The colon form is valid SGR; Unpainted must not report a painted cell as a hole.
func TestUnpaintedAcceptsColonForm(t *testing.T) {
	if got := Unpainted("\x1b[48:2::1:2:3mX\x1b[m"); len(got) != 0 {
		t.Errorf("colon form: false hole %v", got)
	}
}
