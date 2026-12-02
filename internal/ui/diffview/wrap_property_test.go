package diffview

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
)

func longRandomText(r *rand.Rand) string {
	var b strings.Builder
	for n := r.Intn(6); n >= 0; n-- {
		b.WriteString(randomText(r))
	}
	return b.String()
}

func randomWrapFile(r *rand.Rand) (ls []string) {
	for n := 1 + r.Intn(40); n > 0; n-- {
		ls = append(ls, string(" +-"[r.Intn(3)])+longRandomText(r))
	}
	return ls
}

var motionKeys = []keys.Action{keys.Down, keys.Up, keys.HalfPageDown, keys.HalfPageUp, keys.PageDown, keys.PageUp, keys.Top, keys.Bottom,
	keys.NextHunk, keys.PreviousHunk, keys.NextMatch, keys.PreviousMatch, keys.NextComment, keys.PreviousComment, keys.Select, keys.ToggleContext}

func TestWrapPropertyKeysAndScrolls(t *testing.T) {
	r := rand.New(rand.NewSource(21))
	iters := 200
	if testing.Short() {
		iters = 60
	}
	for iter := 0; iter < iters; iter++ {
		f := fileOf(randomWrapFile(r)...)
		w, h := 1+r.Intn(200), 1+r.Intn(60)
		if iter%3 == 0 {
			w = 1 + r.Intn(30)
		}
		m := newModel(t, w, h, f)
		m.SetWrap(true)
		if iter%2 == 0 {
			o, n := goSpans(f)
			m.SetHighlight(o, n)
		}
		n := len(f.Lines)
		m.SetCards([]Card{draft("a", 0, min(1, n-1), "A card with a body that is long enough to wrap in a narrow box."), draft("b", n-1, n-1, "last")})
		m.SetSearch("a")
		tag := func(step int, what string) string {
			return fmt.Sprintf("iter %d %dx%d step %d %s", iter, w, h, step, what)
		}
		for step := 0; step < 60; step++ {
			var what string
			moved := false
			switch k := r.Intn(10); {
			case k < 6:
				a := motionKeys[r.Intn(len(motionKeys))]
				what = string(a)
				m.Handle(a)
				moved = true
			case k < 8:
				d := r.Intn(19) - 9
				what = fmt.Sprint("scroll ", d)
				m.Scroll(d)
				moved = true
			case k < 9:
				y := r.Intn(h)
				what = fmt.Sprint("click ", y)
				m.Click(y)
				moved = true
			default:
				w, h = 1+r.Intn(200), 1+r.Intn(60)
				what = fmt.Sprint("size ", w, "x", h)
				m.setContentSize(w, h)
				moved = true
			}
			check(t, m)
			checkPosition(t, m, tag(step, what))
			if m.curRow() >= 0 && moved {
				if _, _, ok := m.rowAt(m.curRow()); !ok {
					t.Fatalf("%s: cursor row %d is not on the screen (top %d+%d of %d)", tag(step, what), m.curRow(), m.top, m.topRow, len(m.rows))
				}
			}
			if m.topRow < 0 || m.top < 0 || m.top >= max(len(m.rows), 1) {
				t.Fatalf("%s: position %d+%d", tag(step, what), m.top, m.topRow)
			}
		}
	}
}

func TestWrapPropertyRowsJoinToTheText(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for iter := 0; iter < 300; iter++ {
		f := fileOf(randomWrapFile(r)...)
		tw := 2 + r.Intn(60)
		m := wrapModel(t, tw, 5, f)
		m.SetTabWidth(1 + r.Intn(8))
		for i := range f.Lines {
			d := m.display(i)
			l := m.layout(i)
			if want, _ := refRows(d, tw); strings.Join(want, "|") != strings.Join(layoutRows(m, i), "|") {
				t.Fatalf("iter %d tw %d line %d: rows %q, want %q", iter, tw, i, layoutRows(m, i), want)
			}
			var joined strings.Builder
			for k := 0; k < l.rows; k++ {
				a, b := l.rowRange(k)
				joined.WriteString(d[a:b])
				cells := ansi.Strip(m.drawWrapRow(i, k, 0))[m.gutter:]
				if k > 0 {
					cells = cells[l.ind:]
				}
				capRow := tw
				if k > 0 {
					capRow -= l.ind
				}
				if text.Width(d[a:b]) > capRow {
					if c, _ := nextCluster(d[a:b]); capRow >= 2 || c != d[a:b] || strings.TrimRight(cells, " ") != "…" {
						t.Fatalf("iter %d tw %d line %d row %d: %q does not fit a row of %d cells and is not drawn as an ellipsis: %q", iter, tw, i, k, d[a:b], capRow, cells)
					}
					continue
				}
				if strings.TrimRight(cells, " ") != strings.TrimRight(d[a:b], " ") {
					t.Fatalf("iter %d tw %d line %d row %d: drawn %q, want %q", iter, tw, i, k, cells, d[a:b])
				}
			}
			if joined.String() != d {
				t.Fatalf("iter %d: rows of line %d join to %q, want %q", iter, i, joined.String(), d)
			}
		}
	}
}

func TestWrapSweepWidths(t *testing.T) {
	f := fileOf(randomWrapFile(rand.New(rand.NewSource(3)))...)
	for w := 1; w <= 200; w++ {
		for _, h := range []int{1, 2, 7, 60} {
			m := newModel(t, w, h, f)
			m.SetWrap(true)
			for _, a := range []keys.Action{keys.Bottom, keys.PageUp, keys.Top, keys.HalfPageDown} {
				m.Handle(a)
				check(t, m)
				checkPosition(t, m, fmt.Sprint(w, "x", h, " ", a))
				if _, _, ok := m.rowAt(m.curRow()); !ok && m.curRow() >= 0 {
					t.Fatalf("%dx%d %s: cursor not on the screen", w, h, a)
				}
			}
		}
	}
}
