package diffview

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
)

var sweepHeights = []int{0, 1, 3, 4, 5, 13, 24, 60}

func TestSizeSweep(t *testing.T) {
	files := []diff.File{parse(t, oddDiff), load(t, "modified")}
	for w0 := 0; w0 <= 200; w0 += 10 {
		if testing.Short() && w0%60 != 0 {
			continue
		}
		t.Run(fmt.Sprint("w", w0), func(t *testing.T) {
			t.Parallel()
			wide := map[rune]int{}
			for w := w0; w < w0+10 && w <= 200; w++ {
				for file, ff := range files {
					m := newModel(t, w, 0, ff)
					o, n := goSpans(ff)
					for h := 0; h <= 60; h++ {
						if file == 1 && !slices.Contains(sweepHeights, h) {
							continue
						}
						sweepOne(t, m, wide, ff, o, n, file, w, h)
					}
				}
			}
		})
	}
}

func sweepOne(t *testing.T, m *Model, wide map[rune]int, ff diff.File, o, n [][]highlight.Span, file, w, h int) {
	m.setContentSize(w, h)
	m.SetFile(ff, false)
	m.SetFocused(true)
	m.SetMessage("")
	m.SetFullFile(true, 3)
	m.SetHighlight(o, n)
	m.SetCards([]Card{draft("a", 1, 2, "Body with\ttab and 日本語 wide words, long enough to wrap twice or more in a narrow box"),
		{ID: "b", Start: 3, End: 3, Label: "L4", Age: "1h", State: review.Sent, Flags: []string{"stale", "not in diff"}, Body: ""},
		draft("c", 3, 3, "second card on the same line"), draft("d", len(ff.Lines)-1, len(ff.Lines)-1, "last")})
	m.SetSearch("a")
	steps := []func(){
		func() {},
		func() { m.Handle(keys.Select); m.Handle(keys.Down); m.Handle(keys.Down) },
		func() { m.GoToCard("b") },
		func() { m.SetFocused(false) },
		func() { m.Handle(keys.ToggleContext) },
		func() { m.Handle(keys.Bottom) },
		func() { m.SetMessage("Binary file") },
	}
	for k, s := range steps {
		s()
		sweepCheck(t, m, wide, fmt.Sprintf("file %d %dx%d step %d", file, w, h, k))
	}
}

// sweepCheck is geomCheck with a cheap width count: the sweep text has no multi-rune cluster.
func sweepCheck(t *testing.T, m *Model, wide map[rune]int, tag string) {
	t.Helper()
	v := m.View()
	if m.height == 0 {
		if v != "" {
			t.Fatalf("%s: h0 view %q", tag, v)
		}
		return
	}
	ls := strings.Split(v, "\n")
	if len(ls) != m.height {
		t.Fatalf("%s: %d lines want %d", tag, len(ls), m.height)
	}
	for i, l := range ls {
		if w := cells(l, wide); w != m.outer || strings.ContainsAny(l, "\t\r") {
			t.Fatalf("%s: line %d width %d want %d: %q", tag, i, w, m.outer, ansi.Strip(l))
		}
	}
}

func cells(l string, wide map[rune]int) int {
	n := 0
	for i := 0; i < len(l); {
		switch c := l[i]; {
		case c == 0x1b:
			for i < len(l) && l[i] != 'm' {
				i++
			}
			i++
		case c < 0x80:
			n++
			i++
		default:
			r, size := utf8.DecodeRuneInString(l[i:])
			w, ok := wide[r]
			if !ok {
				w = text.Width(string(r))
				wide[r] = w
			}
			n += w
			i += size
		}
	}
	return n
}
