package text

import (
	"slices"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Cell is one display cell. A wide character takes a start cell with Wide and a continuation cell with Cont.
type Cell struct {
	S    string
	Tag  int // the style tag of the caller
	Wide bool
	Cont bool
}

// AppendCells adds the cells of s to dst. tag gives the tag of the rune at a rune index. A zero-width cluster joins the cell before it.
func AppendCells(dst []Cell, s string, tag func(rune int) int) []Cell {
	last, r := -1, 0
	for s != "" {
		g, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(g):]
		if w <= 0 {
			if last >= 0 {
				dst[last].S += g
			}
		} else {
			t := tag(r)
			last = len(dst)
			dst = append(dst, Cell{S: g, Tag: t, Wide: w > 1})
			for range w - 1 {
				dst = append(dst, Cell{Tag: t, Cont: true})
			}
		}
		r += utf8.RuneCountInString(g)
	}
	return dst
}

// Window returns width cells of cells from x, with blanks after the end.
// A wide character that the cut splits becomes a blank. The first cell becomes an ellipsis when non-blank text hides on the left, the last cell when it hides on the right.
// ellTag gives the tag of an ellipsis from the cell that it replaces. width must be greater than 0.
func Window(cells []Cell, x, width int, ellTag func(replaced Cell) int) []Cell {
	win := make([]Cell, width)
	for i := range win {
		if j := x + i; j < len(cells) {
			win[i] = cells[j]
		} else {
			win[i] = Cell{S: " "}
		}
	}
	isText := func(c Cell) bool { return !c.Cont && c.S != " " }
	hiddenLeft := slices.ContainsFunc(cells[:min(x, len(cells))], isText)
	hiddenRight := slices.ContainsFunc(cells[min(x+width, len(cells)):], isText)
	blank := func(c Cell) Cell { return Cell{S: " ", Tag: c.Tag} }
	last := width - 1
	if win[0].Cont {
		win[0] = blank(win[0])
	}
	if win[last].Wide {
		win[last] = blank(win[last])
	}
	if hiddenLeft {
		if win[0].Wide && last > 0 {
			win[1] = blank(win[1])
		}
		win[0] = Cell{S: ellipsis, Tag: ellTag(win[0])}
	}
	if hiddenRight {
		if win[last].Cont && last > 0 {
			win[last-1] = blank(win[last-1])
		}
		win[last] = Cell{S: ellipsis, Tag: ellTag(win[last])}
	}
	return win
}
