package text

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanControls(t *testing.T) {
	for c := rune(0); c < 0x20; c++ {
		want := "?"
		if c == '\t' || c == '\r' || c == '\n' {
			want = " "
		}
		if got := Clean("a" + string(c) + "b"); got != "a"+want+"b" {
			t.Errorf("Clean(C0 %#x) = %q", c, got)
		}
	}
	if got := Clean("a\x7fb"); got != "a?b" {
		t.Errorf("DEL: %q", got)
	}
	for c := rune(0x80); c <= 0x9f; c++ {
		if got := Clean("a" + string(c) + "b"); got != "a?b" {
			t.Errorf("Clean(C1 %#x) = %q", c, got)
		}
	}
}

func TestCleanEscapeSequences(t *testing.T) {
	for _, in := range []string{"x\x1b]52;c;QQ==\x07y", "\x1b[2J", "\x1b[31mred\x1b[0m", "\x9b2J"} {
		out := Clean(in)
		if strings.ContainsAny(out, "\x1b\x07\x9b") || !utf8.ValidString(out) {
			t.Errorf("Clean(%q) = %q", in, out)
		}
	}
	if got := Clean("\x1b[2J"); got != "?[2J" {
		t.Errorf("got %q", got)
	}
}

func TestCleanKeepsValidText(t *testing.T) {
	for _, s := range []string{"", "plain", "日本語 é 😀 👨‍👩‍👧 ❤️", "à́"} {
		if got := Clean(s); got != s {
			t.Errorf("Clean(%q) = %q", s, got)
		}
	}
}

func TestCleanInvalidUTF8(t *testing.T) {
	for _, in := range []string{"\xff", "a\xfe\xffb", "\xe6\x97", "\xed\xa0\x80"} {
		out := Clean(in)
		if !utf8.ValidString(out) || strings.ContainsRune(out, utf8.RuneError) {
			t.Errorf("Clean(%q) = %q", in, out)
		}
	}
	if got := Clean("a\xffb"); got != "a?b" {
		t.Errorf("got %q", got)
	}
}

func TestCleanKeepNewlines(t *testing.T) {
	if got := CleanKeepNewlines("a\nb\tc\rd\x1be"); got != "a\nb c d?e" {
		t.Errorf("got %q", got)
	}
	if got := CleanKeepNewlines("\xff\n"); got != "?\n" {
		t.Errorf("got %q", got)
	}
}

func TestCaseRule(t *testing.T) {
	cases := []struct {
		text, query string
		upper, want bool
	}{
		{"Hello", "hello", false, true},
		{"hello", "Hello", true, false},
		{"Hello", "Hello", true, true},
		{"ÉCOLE", "école", false, true},
		{"école", "École", true, false},
		{"École", "École", true, true},
		{"日本語", "本", false, true},
		{"abc", "", false, true},
	}
	for _, c := range cases {
		if got := HasUpper(c.query); got != c.upper {
			t.Errorf("HasUpper(%q) = %v", c.query, got)
		}
		if got := Contains(c.text, c.query); got != c.want {
			t.Errorf("Contains(%q, %q) = %v", c.text, c.query, got)
		}
	}
}

func TestCleanFormatCharacters(t *testing.T) {
	unsafe := []rune{0x061c, 0x200b, 0x200e, 0x200f, 0x2028, 0x2029, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e,
		0x2060, 0x2066, 0x2067, 0x2068, 0x2069, 0xfeff, 0xfff9, 0xfffa, 0xfffb,
		0x2061, 0x2062, 0x2063, 0x2064, 0x206a, 0x206b, 0x206c, 0x206d, 0x206e, 0x206f,
		0xe0001, 0xe0020, 0xe0041, 0xe007f, 0x00ad, 0x180e, 0x115f, 0x1160, 0x3164, 0xffa0, 0x034f}
	for _, c := range unsafe {
		in := "a" + string(c) + "b"
		for name, fn := range map[string]func(string) string{"Clean": Clean, "CleanKeepNewlines": CleanKeepNewlines} {
			if got := fn(in); got != "a?b" {
				t.Errorf("%s(%U) = %q, want a?b", name, c, got)
			}
			if got := Width(fn(in)); got != 3 {
				t.Errorf("Width(%s(%U)) = %d, want 3", name, c, got)
			}
		}
	}
}

func TestCleanKeepsJoinersAndSelectors(t *testing.T) {
	for _, in := range []string{"👨‍👩‍👧", "a‌b", "☺️", "a︀", "日本語 é", "\U000e0100", "\U000e01ef", "🇫🇷", "👩🏽‍💻"} {
		if got := Clean(in); got != in {
			t.Errorf("Clean(%q) = %q", in, got)
		}
	}
}
