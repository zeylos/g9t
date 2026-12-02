package text

import (
	"strings"
	"testing"
)

func none(int) int { return 0 }

func keepTag(c Cell) int { return c.Tag }

func join(cells []Cell) string {
	var b strings.Builder
	for _, c := range cells {
		b.WriteString(c.S)
	}
	return b.String()
}

func TestAppendCells(t *testing.T) {
	const in = "a日e\u0301😀"
	cells := AppendCells(nil, in, none)
	if len(cells) != 6 {
		t.Fatalf("got %d cells, want 6: %+v", len(cells), cells)
	}
	if !cells[1].Wide || !cells[2].Cont || !cells[4].Wide || !cells[5].Cont || cells[3].S != "e\u0301" {
		t.Errorf("cells: %+v", cells)
	}
	if got := join(cells); got != in {
		t.Errorf("join = %q", got)
	}
}

func TestAppendCellsCombiningMark(t *testing.T) {
	cells := AppendCells(nil, "éx", none)
	if len(cells) != 2 || cells[0].S != "é" || cells[1].S != "x" {
		t.Errorf("cells: %+v", cells)
	}
	if got := AppendCells(nil, "́a", none); len(got) != 1 || got[0].S != "a" {
		t.Errorf("a leading mark: %+v", got)
	}
}

func TestAppendCellsTagByRune(t *testing.T) {
	cells := AppendCells(nil, "ab日c", func(r int) int {
		if r >= 1 && r < 3 {
			return 1
		}
		return 0
	})
	tags := ""
	for _, c := range cells {
		tags += string(rune('0' + c.Tag))
	}
	if tags != "01110" {
		t.Errorf("tags = %s", tags)
	}
}

func TestWindow(t *testing.T) {
	cases := []struct {
		name  string
		s     string
		x, w  int
		want  string
		cells int
	}{
		{"plain", "abcdef", 0, 6, "abcdef", 6},
		{"pad", "abc", 0, 5, "abc  ", 5},
		{"left", "abcdef", 2, 4, "…def", 4},
		{"both", "abcdefgh", 2, 4, "…de…", 4},
		{"right only", "abcdefgh", 0, 4, "abc…", 4},
		{"all hidden left", "abc", 5, 4, "…   ", 4},
		{"blanks hidden left", "  abc", 2, 4, "abc ", 4},
		{"blanks hidden right", "abc    ", 0, 3, "abc", 3},
		{"cut wide at left", "日本語", 1, 6, "…本語 ", 6},
		{"cut wide at right", "ab日本", 0, 3, "ab…", 3},
		{"wide at left edge", "日本語", 2, 5, "… 語 ", 5},
		{"width 1", "abc", 1, 1, "…", 1},
		{"width 2 both", "abcdef", 1, 2, "……", 2},
		{"width 3 wide", "日本語", 1, 3, "… …", 3},
		{"combining", "ébcd", 1, 3, "…cd", 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cells := AppendCells(nil, c.s, none)
			win := Window(cells, c.x, c.w, keepTag)
			if len(win) != c.w {
				t.Fatalf("len = %d, want %d", len(win), c.w)
			}
			if got := join(win); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
			if got := Width(join(win)); got != c.w {
				t.Errorf("width = %d, want %d", got, c.w)
			}
		})
	}
}

func TestWindowEllipsisTag(t *testing.T) {
	cells := AppendCells(nil, "abcdefgh", func(int) int { return 7 })
	keep := Window(cells, 2, 4, keepTag)
	if keep[0].Tag != 7 || keep[3].Tag != 7 {
		t.Errorf("kept tags: %+v", keep)
	}
	reset := Window(cells, 2, 4, func(Cell) int { return 0 })
	if reset[0].Tag != 0 || reset[3].Tag != 0 || reset[1].Tag != 7 {
		t.Errorf("reset tags: %+v", reset)
	}
}

func TestWindowBlankKeepsTag(t *testing.T) {
	cells := AppendCells(nil, "日本", func(int) int { return 3 })
	win := Window(cells, 3, 2, keepTag)
	if win[0].S != "…" || win[1].S != " " {
		t.Errorf("win: %+v", win)
	}
	cut := Window(cells, 0, 3, keepTag)
	if cut[2].S != " " || cut[2].Tag != 3 {
		t.Errorf("a cut wide character: %+v", cut)
	}
}
