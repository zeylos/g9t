package text

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestDimSGRForms(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"true colour":           "\x1b[38;2;200;100;50;48;2;255;255;255mx\x1b[0m",
		"fg only":               "\x1b[38;2;255;0;0mx",
		"256 cube":              "\x1b[38;5;196mx",
		"256 grey":              "\x1b[48;5;240mx",
		"256 base":              "\x1b[38;5;9mx",
		"16 fg":                 "\x1b[31mx",
		"16 bg":                 "\x1b[44mx",
		"bright fg":             "\x1b[91mx",
		"bright bg":             "\x1b[107mx",
		"colon true colour":     "\x1b[38:2::200:100:50mx",
		"colon 256":             "\x1b[48:5:21mx",
		"combined with bold":    "\x1b[1;38;2;200;100;50;48;2;20;40;60;4mx",
		"attributes only":       "\x1b[1;3;4;7mx\x1b[m",
		"resets":                "\x1b[0mx\x1b[mx\x1b[39mx\x1b[49mx",
		"no colour":             "plain text",
		"other sequences":       "\x1b]8;;http://a\x07x\x1b]8;;\x07\x1b[2K",
		"incomplete colour":     "\x1b[38;2;1mx",
		"underline colour kept": "\x1b[58;2;10;20;30mx",
	}
	want := map[string]string{
		"true colour":           "\x1b[38;2;82;41;21;48;2;105;105;105mx\x1b[0m",
		"fg only":               "\x1b[38;2;105;0;0mx",
		"256 cube":              "\x1b[38;2;105;0;0mx",
		"256 grey":              "\x1b[48;2;36;36;36mx",
		"256 base":              "\x1b[38;2;105;0;0mx",
		"16 fg":                 "\x1b[38;2;84;0;0mx",
		"16 bg":                 "\x1b[48;2;0;0;98mx",
		"bright fg":             "\x1b[38;2;105;0;0mx",
		"bright bg":             "\x1b[48;2;105;105;105mx",
		"colon true colour":     "\x1b[38;2;82;41;21mx",
		"colon 256":             "\x1b[48;2;0;0;105mx",
		"combined with bold":    "\x1b[1;38;2;82;41;21;48;2;8;16;25;4mx",
		"attributes only":       tests["attributes only"],
		"resets":                tests["resets"],
		"no colour":             tests["no colour"],
		"other sequences":       tests["other sequences"],
		"incomplete colour":     tests["incomplete colour"],
		"underline colour kept": tests["underline colour kept"],
	}
	for name, in := range tests {
		if got := Dim(in, DimKeep); got != want[name] {
			t.Errorf("%s: got %q, want %q", name, got, want[name])
		}
	}
}

func TestDimKeepsTextAndWidth(t *testing.T) {
	t.Parallel()
	in := "\x1b[48;2;10;20;30m日本語 a\x1b[1;38;5;33mé\x1b[0m \x1b[31mz"
	got := Dim(in, DimKeep)
	if ansi.Strip(got) != ansi.Strip(in) || ansi.StringWidth(got) != ansi.StringWidth(in) {
		t.Errorf("text or width changed: %q", got)
	}
	if Dim(got, 1) != got {
		t.Errorf("a keep of 1 changes the line: %q", Dim(got, 1))
	}
}

func TestDimDoesNotInventBackground(t *testing.T) {
	t.Parallel()
	got := Dim("\x1b[38;2;200;0;0mred\x1b[0m", DimKeep)
	if want := "\x1b[38;2;82;0;0mred\x1b[0m"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
