package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Clean makes a text safe for the terminal: a tab, a carriage return or a newline becomes one space, and every other control character (below 0x20, 0x7f, and 0x80 to 0x9f) becomes "?". A format character that can reorder or hide text (bidi controls, line and paragraph separators, BOM, zero width space, word joiner, annotation marks, tag characters, invisible operators, soft hyphen, fillers) also becomes "?".
func Clean(s string) string { return clean(s, false) }

// CleanKeepNewlines is Clean, but it keeps "\n" (for a text of several lines).
func CleanKeepNewlines(s string) string { return clean(s, true) }

func clean(s string, keepNewlines bool) string {
	if !needsClean(s, keepNewlines) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteByte('?')
		case r == '\n' && keepNewlines:
			b.WriteByte('\n')
		case r == '\t' || r == '\r' || r == '\n':
			b.WriteByte(' ')
		case Unsafe(r):
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Unsafe reports whether the terminal must not get r: Clean replaces it with "?". A tab and a newline are unsafe here.
func Unsafe(r rune) bool {
	return r < 0x20 || r >= 0x7f && r <= 0x9f || r >= 0xad && isSpoofing(r)
}

// isSpoofing keeps U+200C, U+200D and the variation selectors, which emoji and some scripts need.
func isSpoofing(r rune) bool {
	switch {
	case r == 0x00ad, r == 0x034f, r == 0x061c, r == 0x115f, r == 0x1160, r == 0x180e, r == 0x200b, r == 0x200e, r == 0x200f,
		r == 0x2060, r == 0x3164, r == 0xfeff, r == 0xffa0, r == 0xe0001:
		return true
	case r >= 0x2028 && r <= 0x202e, r >= 0x2061 && r <= 0x2064, r >= 0x2066 && r <= 0x206f, r >= 0xfff9 && r <= 0xfffb,
		r >= 0xe0020 && r <= 0xe007f:
		return true
	}
	return false
}

func needsClean(s string, keepNewlines bool) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if Unsafe(r) && (r != '\n' || !keepNewlines) {
			return true
		}
	}
	return false
}

// HasUpper reports whether s has an upper case letter (the case rule of a filter and a search).
func HasUpper(s string) bool { return strings.ContainsFunc(s, unicode.IsUpper) }

// Contains reports whether text contains the query: it ignores the case unless the query has an upper case letter.
func Contains(text, query string) bool {
	if HasUpper(query) {
		return strings.Contains(text, query)
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}
