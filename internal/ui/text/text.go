// Package text cuts and pads strings by display width.
package text

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const ellipsis = "…"

func Width(s string) int { return ansi.StringWidth(s) }

func ExpandTabs(s string, tabWidth int) string {
	out, _ := ExpandTabsFrom(s, 0, tabWidth)
	return out
}

// ExpandTabsFrom expands the tabs of s when s starts at column col. It also returns the column after s.
func ExpandTabsFrom(s string, col, tabWidth int) (string, int) {
	i := strings.IndexByte(s, '\t')
	if i < 0 {
		return s, col + cellWidth(s)
	}
	var b strings.Builder
	b.Grow(len(s) + 2*tabWidth)
	for i >= 0 {
		b.WriteString(s[:i])
		col += cellWidth(s[:i])
		if tabWidth > 0 {
			n := tabWidth - col%tabWidth
			col += n
			for n > 0 {
				k := min(n, len(blanks))
				b.WriteString(blanks[:k])
				n -= k
			}
		}
		s = s[i+1:]
		i = strings.IndexByte(s, '\t')
	}
	b.WriteString(s)
	col += cellWidth(s)
	return b.String(), col
}

const blanks = "                "

func cellWidth(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 || c == 0x1b {
			return ansi.StringWidth(s)
		}
		if c >= 0x20 && c != 0x7f {
			n++
		}
	}
	return n
}

func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, ellipsis)
}

func Fit(s string, width int) string {
	return FitStyle(s, width, lipgloss.NewStyle())
}

func FitStyle(s string, width int, pad lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	s = oneLine(s)
	s = Truncate(s, width)
	if n := width - ansi.StringWidth(s); n > 0 {
		s += pad.Render(strings.Repeat(" ", n))
	}
	return s
}

func BlockStyle(lines []string, width, height int, pad lipgloss.Style) []string {
	if height <= 0 {
		return nil
	}
	out := make([]string, height)
	for i := range out {
		if i < len(lines) {
			out[i] = FitStyle(lines[i], width, pad)
		} else {
			out[i] = FitStyle("", width, pad)
		}
	}
	return out
}

func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n\t") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(s)
}
