package app

import (
	"strings"
	"testing"
)

func TestRawLinesStripEscapeSequences(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"colours", "\x1b[33m98a9555\x1b[m subject \x1b[1;31mbold\x1b[0m", "98a9555 subject bold"},
		{"cursor move", "a\x1b[2Kb\x1b[10;5Hc", "abc"},
		{"osc 52 with bel", "x\x1b]52;c;aGVsbG8=\x07y", "xy"},
		{"osc 8 hyperlink", "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ end", "link end"},
		{"dcs", "a\x1bP1$r0m\x1b\\b", "ab"},
		{"apc", "a\x1b_data\x1b\\b", "ab"},
		{"two byte escape", "a\x1b=b\x1bMc", "abc"},
		{"no end at the end", "text\x1b]52;c;aGVsbG8=", "text"},
		{"lone escape", "a\x1b", "a"},
		{"other control byte", "a\x01b", "a?b"},
	}
	for _, tt := range tests {
		got := strings.Join(rawLines(tt.in), "\n")
		if got != tt.want {
			t.Errorf("%s: %q gives %q, want %q", tt.name, tt.in, got, tt.want)
		}
	}
}

func TestRawWindowSequenceSplitAcrossBatches(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.feedRaw("a \x1b[3")
	if contains(h, "[3") || contains(h, "?[") {
		t.Errorf("the tail shows a half sequence:\n%s", h.screen())
	}
	h.feedRaw("1mred\x1b]8;;http://x")
	h.feedRaw("\x07link\x1b]8;;\x07\n")
	if got := h.win().output(); got != "a redlink\n" {
		t.Errorf("output %q", got)
	}
	if !contains(h, "a redlink") {
		t.Errorf("screen:\n%s", h.screen())
	}
}

func TestRawWindowCopyMatchesTheWindow(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.feedRaw("\x1b[33mabc\x1b[m one\n\x1b]52;c;eA==\x07two\n")
	h.endRaw(nil)
	h.keys("y")
	got := h.copied()
	if len(got) != 1 || got[0] != "abc one\ntwo\n" {
		t.Errorf("copied %q", got)
	}
}

func TestRawWindowLateStopKeepsTheExitCode(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.raws[0].late = true
	h.keys("<C-c>")
	h.endRaw(exitError(t, "3"))
	if h.message() != "git log: exit code 3" || contains(h, "stopped") {
		t.Errorf("message %q:\n%s", h.message(), h.screen())
	}
}

func TestRawWindowSmallTerminalShowsOneRow(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 40, 3)
	h.rawGit("log")
	if !contains(h, "git log: running, <C-c> stops it") {
		t.Errorf("running:\n%s", h.screen())
	}
	h.endRaw(exitError(t, "2"))
	if !contains(h, "git log: exit code 2, <Esc> closes") {
		t.Errorf("ended:\n%s", h.screen())
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Error("<Esc> does not close the window")
	}
}

func TestShutdownTwice(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.a.Shutdown()
	h.a.Shutdown()
	if h.raws[0].shutdowns != 1 {
		t.Errorf("shutdowns %d", h.raws[0].shutdowns)
	}
	h2 := newRawHarness(t, 120, 36)
	h2.a.Shutdown()
}

func TestCopyTooLargeForOSC52(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	big := strings.Repeat("x", osc52Limit+1)
	h.run(h.a.copy(big))
	if len(h.copied()) != 0 {
		t.Error("a text above the limit went to OSC 52")
	}
	want := "The text is too large for the terminal clipboard (73 KB). Install xclip, wl-copy or pbcopy."
	if h.message() != want {
		t.Errorf("message %q", h.message())
	}
	h.run(h.a.copy(strings.Repeat("x", osc52Limit)))
	if len(h.copied()) != 1 || !strings.HasPrefix(h.message(), "Copied") {
		t.Errorf("copied %d, message %q", len(h.copied()), h.message())
	}
	fakeNative{}.install(h)
	h.run(h.a.copy(big))
	if len(h.copied()) != 2 || !strings.HasPrefix(h.message(), "Copied") {
		t.Errorf("a native tool must take a large text: copied %d, message %q", len(h.copied()), h.message())
	}
}
