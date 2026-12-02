package text

import (
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// WrapRow is one screen row of a wrapped line. Start and End are byte offsets in the line. Rune is the rune index of Start.
// Indent is the number of blank cells that the caller draws before the row. It is 0 for the first row.
type WrapRow struct {
	Start, End, Rune, Indent int
}

// WrapRows breaks a line in rows of at most width cells. The line must hold no control character and no tab.
// A row ends at a space when the next word does not fit. A word wider than a row is cut at a cell.
// A run of spaces at a break stays in the row up to the edge, and the spaces after the edge are dropped.
// A continuation row has the indent of the line, at most half of the width. A cell wider than a row stays alone in its row.
func WrapRows(line string, width int) []WrapRow {
	if width < 1 || len(line) <= width {
		return []WrapRow{{End: len(line)}}
	}
	lead := 0
	for lead < len(line) && line[lead] == ' ' {
		lead++
	}
	indent := min(lead, width/2)

	var rows []WrapRow
	row := WrapRow{}
	limit := width
	cur, atBreak := 0, 0
	brk, brkRune := -1, 0
	seenText := false
	next := func(start, startRune int) {
		row = WrapRow{Start: start, Rune: startRune, Indent: indent}
		limit = width - indent
		cur, brk, seenText = 0, -1, false
	}
	pos, r := 0, 0
	for pos < len(line) {
		g, w := cluster(line, pos)
		space := w == 1 && line[pos] == ' '
		if w > 0 && cur+w > limit && cur > 0 {
			switch {
			case space:
				row.End = pos
				rows = append(rows, row)
				for pos < len(line) && line[pos] == ' ' {
					pos++
					r++
				}
				next(pos, r)
			case brk >= 0:
				row.End = brk
				rows = append(rows, row)
				carried := cur - atBreak
				next(brk, brkRune)
				cur, seenText = carried, true
			default:
				row.End = pos
				rows = append(rows, row)
				next(pos, r)
			}
			continue
		}
		cur += w
		pos += g
		r += runeCount(line[pos-g : pos])
		if space {
			if seenText {
				brk, brkRune, atBreak = pos, r, cur
			}
		} else if w > 0 {
			seenText = true
		}
	}
	if row.Start < len(line) || len(rows) == 0 {
		row.End = len(line)
		rows = append(rows, row)
	}
	return rows
}

// cluster returns the byte length and the width of the grapheme cluster at pos.
func cluster(s string, pos int) (n, w int) {
	if c := s[pos]; c < 0x80 && (pos+1 == len(s) || s[pos+1] < 0x80) {
		return 1, 1
	}
	g, w := ansi.FirstGraphemeCluster(s[pos:], ansi.GraphemeWidth)
	return len(g), w
}

func runeCount(s string) int {
	if len(s) == 1 {
		return 1
	}
	return utf8.RuneCountInString(s)
}
