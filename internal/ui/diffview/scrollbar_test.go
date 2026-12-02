package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func TestBarWidth(t *testing.T) {
	for _, tc := range []struct{ width, want int }{{-1, 0}, {0, 0}, {1, 0}, {2, 1}, {3, 1}, {80, 1}} {
		if got := barWidth(tc.width); got != tc.want {
			t.Errorf("barWidth(%d) = %d, want %d", tc.width, got, tc.want)
		}
	}
}

func TestThumbSpan(t *testing.T) {
	tests := []struct {
		name                  string
		total, height, offset int
		wantStart, wantSize   int
	}{
		{"total below height", 5, 10, 0, 0, 0},
		{"total equals height", 10, 10, 0, 0, 0},
		{"offset 0", 100, 10, 0, 0, 1},
		{"last offset", 100, 10, 90, 9, 1},
		{"middle", 20, 10, 5, 3, 5},
		{"just after the top", 100, 10, 1, 1, 1},
		{"just before the bottom", 100, 10, 89, 8, 1},
		{"very long file keeps one row", 1000000, 20, 500000, 10, 1},
		{"half the file", 20, 10, 10, 5, 5},
		{"offset past the end", 20, 10, 99, 5, 5},
		{"negative offset", 20, 10, -4, 0, 5},
		{"height 3 leaves room above and below", 5, 3, 1, 1, 1},
		{"height 2 at the top", 10, 2, 0, 0, 1},
		{"height 2 at the bottom", 10, 2, 8, 1, 1},
		{"height 1", 10, 1, 4, 0, 1},
		{"height 0", 10, 0, 0, 0, 0},
		{"negative height", 10, -1, 0, 0, 0},
		{"no rows", 0, 5, 0, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, size := thumbSpan(tc.total, tc.height, tc.offset)
			if start != tc.wantStart || size != tc.wantSize {
				t.Errorf("thumbSpan(%d, %d, %d) = %d, %d; want %d, %d", tc.total, tc.height, tc.offset, start, size, tc.wantStart, tc.wantSize)
			}
		})
	}
}

func TestThumbSpanTouchesTheEndsOnlyAtTheEnds(t *testing.T) {
	for height := 3; height <= 30; height += 3 {
		for total := height + 1; total < 400; total += 7 {
			last := total - height
			prev := -1
			for off := 0; off <= last; off++ {
				start, size := thumbSpan(total, height, off)
				if size < 1 || start < 0 || start+size > height {
					t.Fatalf("total %d height %d offset %d: span %d+%d is out of the track", total, height, off, start, size)
				}
				if (start == 0) != (off == 0) {
					t.Fatalf("total %d height %d offset %d: start %d", total, height, off, start)
				}
				if (start+size == height) != (off == last) {
					t.Fatalf("total %d height %d offset %d: end %d", total, height, off, start+size)
				}
				if start < prev {
					t.Fatalf("total %d height %d offset %d: the thumb moves up", total, height, off)
				}
				prev = start
			}
		}
	}
}

// barOf returns the plain cell of the scrollbar column on each row.
func barOf(t *testing.T, m *Model) []string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(ansi.Strip(checkFull(t, m)), "\n") {
		r := []rune(l)
		out = append(out, string(r[len(r)-1]))
	}
	return out
}

func thumbRows(cells []string) (first, n int) {
	first = -1
	for i, c := range cells {
		if c == barThumb {
			if first < 0 {
				first = i
			}
			n++
		}
	}
	return first, n
}

func TestScrollbarHiddenWhenTheDiffFits(t *testing.T) {
	m := newModel(t, 30, 10, numbered(10))
	for i, c := range barOf(t, m) {
		if c != " " {
			t.Errorf("row %d: %q, want an empty cell", i, c)
		}
	}
	m.setContentSize(30, 20)
	if got := barOf(t, m); got[0] != " " {
		t.Errorf("larger screen: %q", got)
	}
}

func TestScrollbarColumnIsReservedAndContentIsOneNarrower(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(40, 10)
	if col, ok := m.BarColumn(); !ok || col != 39 || m.width != 39 || m.textArea() != 39-m.gutter {
		t.Fatalf("column %d %v, width %d", col, ok, m.width)
	}
	m.SetFile(numbered(5), false)
	for _, l := range strings.Split(ansi.Strip(checkFull(t, m)), "\n") {
		if len([]rune(l)) != 40 || strings.HasSuffix(l, "│") || strings.HasSuffix(l, "┃") {
			t.Errorf("row %q", l)
		}
	}
	long := strings.Repeat("x", 100)
	m.SetFile(fileOf(" "+long), false)
	got := strings.Split(ansi.Strip(checkFull(t, m)), "\n")[0]
	if want := "…"; !strings.HasSuffix(got, want+" ") {
		t.Errorf("a cut line must end before the scrollbar cell: %q", got)
	}
}

func TestScrollbarNarrowWidths(t *testing.T) {
	for _, w := range []int{0, 1, 2, 3} {
		m := New(theme.Default(true))
		m.SetSize(w, 5)
		m.SetFile(numbered(50), false)
		_, ok := m.BarColumn()
		if ok != (w >= 2) {
			t.Errorf("width %d: BarColumn ok = %v", w, ok)
		}
		if w > 0 {
			checkFull(t, m)
		}
	}
}

func TestScrollbarPosition(t *testing.T) {
	m := newModel(t, 30, 10, numbered(100))
	m.Handle(keys.Top)
	cells := barOf(t, m)
	first, n := thumbRows(cells)
	if first != 0 || n != 1 {
		t.Fatalf("top: thumb at %d, %d rows: %q", first, n, cells)
	}
	if cells[1] != barTrack {
		t.Errorf("track glyph %q", cells[1])
	}
	m.Handle(keys.Down)
	m.Scroll(1)
	if first, _ = thumbRows(barOf(t, m)); first == 0 {
		t.Errorf("thumb stays at the top after a scroll")
	}
	m.Handle(keys.Bottom)
	if first, n = thumbRows(barOf(t, m)); first+n != 10 {
		t.Errorf("bottom: thumb at %d, %d rows", first, n)
	}
	m.Handle(keys.Top)
	m.Scroll(50)
	first, n = thumbRows(barOf(t, m))
	if first <= 0 || first+n >= 10 {
		t.Errorf("middle: thumb at %d, %d rows", first, n)
	}
}

func TestScrollbarCountsWrappedRows(t *testing.T) {
	long := strings.Repeat("ab ", 40)
	var ls []string
	for i := 0; i < 6; i++ {
		ls = append(ls, " "+long)
	}
	f := fileOf(ls...)
	m := newModel(t, 40, 10, f)
	if first, _ := thumbRows(barOf(t, m)); first >= 0 {
		t.Fatalf("6 lines fit with wrap off")
	}
	m.SetWrap(true)
	m.Handle(keys.Top)
	first, n := thumbRows(barOf(t, m))
	if first != 0 || n == 0 || n >= 10 {
		t.Errorf("wrap on, top: thumb at %d, %d rows", first, n)
	}
	m.Handle(keys.Bottom)
	if first, n = thumbRows(barOf(t, m)); first+n != 10 {
		t.Errorf("wrap on, bottom: thumb at %d, %d rows", first, n)
	}
}

func TestScrollbarWithCards(t *testing.T) {
	m := newModel(t, 40, 8, numbered(30))
	m.SetCards([]Card{draft("a", 2, 2, "one\ntwo\nthree"), draft("b", 20, 20, "body")})
	m.Handle(keys.Top)
	if first, _ := thumbRows(barOf(t, m)); first != 0 {
		t.Errorf("top: thumb at %d", first)
	}
	m.Handle(keys.Bottom)
	if first, n := thumbRows(barOf(t, m)); first+n != 8 {
		t.Errorf("bottom: thumb at %d, %d rows", first, n)
	}
}

func TestScrollbarEmptyAndMessage(t *testing.T) {
	m := newModel(t, 30, 5, numbered(50))
	m.SetMessage("Loading")
	if first, _ := thumbRows(barOf(t, m)); first >= 0 {
		t.Errorf("a message has no scrollbar")
	}
	for _, c := range barOf(t, m) {
		if c != " " {
			t.Errorf("message row: %q", c)
		}
	}
	e := newModel(t, 30, 5, fileOf())
	for _, c := range barOf(t, e) {
		if c != " " {
			t.Errorf("empty file: %q", c)
		}
	}
}

func TestScrollbarStyles(t *testing.T) {
	m := newModel(t, 30, 10, numbered(100))
	m.Handle(keys.Top)
	lines := strings.Split(checkFull(t, m), "\n")
	if lines[0] == lines[5] || !strings.Contains(lines[0], barThumb) || !strings.Contains(lines[5], barTrack) {
		t.Errorf("thumb and track must differ: %q %q", lines[0], lines[5])
	}
	mono := New(theme.New(theme.Names[0], true, colorprofile.NoTTY))
	mono.SetSize(30, 10)
	mono.SetFile(numbered(100), false)
	mono.Handle(keys.Top)
	got := barOf(t, mono)
	if got[0] == got[5] {
		t.Errorf("an unpainted theme still shows the thumb: %q", got)
	}
}

func TestScrollbarWithCardsCounts(t *testing.T) {
	body := strings.TrimRight(strings.Repeat("row\n", 12), "\n")
	var cards []Card
	for i := 0; i < 20; i++ {
		cards = append(cards, draft(fmt.Sprint("c", i), i*2, i*2, body))
	}
	plain := newModel(t, 40, 10, numbered(60))
	withCards := newModel(t, 40, 10, numbered(60))
	withCards.SetCards(cards)
	for _, m := range []*Model{plain, withCards} {
		m.Handle(keys.Top)
		m.Scroll(30)
	}
	a, an := thumbRows(barOf(t, plain))
	b, bn := thumbRows(barOf(t, withCards))
	if a == b && an == bn {
		t.Errorf("cards do not change the thumb: %d+%d", a, an)
	}
}

type barText struct {
	name string
	line func(i int) string
}

func barTexts() []barText {
	return []barText{
		{"cyrillic", func(i int) string {
			return " " + strings.Repeat("привет мир ", 1+i%9)
		}},
		{"cjk", func(i int) string { return " " + strings.Repeat("日本語のテキスト", 1+i%7) }},
		{"tabs", func(i int) string {
			return " \tif a\t&&\tb {" + strings.Repeat("\tx = y;", i%11) + "}"
		}},
		{"mixed", func(i int) string {
			switch i % 4 {
			case 0:
				return " " + strings.Repeat("ascii text ", i%13)
			case 1:
				return " \t" + strings.Repeat("жук ", i%8)
			case 2:
				return " " + strings.Repeat("字", i%30)
			}
			return " short"
		}},
	}
}

func TestScrollbarThumbIsMonotonic(t *testing.T) {
	for _, bt := range barTexts() {
		for _, n := range []int{60, 3000} {
			t.Run(fmt.Sprintf("%s/%d", bt.name, n), func(t *testing.T) {
				ls := make([]string, n)
				for i := range ls {
					ls[i] = bt.line(i)
				}
				m := newModel(t, 50, 12, fileOf(ls...))
				m.SetWrap(true)
				m.Handle(keys.Top)
				prevFirst, prevN := thumbRows(barOf(t, m))
				if prevFirst != 0 {
					t.Fatalf("top: thumb at %d", prevFirst)
				}
				walk := func(delta int) {
					for step := 0; step < 100000; step++ {
						top, row := m.top, m.topRow
						m.Scroll(delta)
						if m.top == top && m.topRow == row {
							return
						}
						first, cnt := thumbRows(barOf(t, m))
						if first < 0 {
							t.Fatalf("no thumb at step %d", step)
						}
						if delta > 0 && first < prevFirst || delta < 0 && first > prevFirst {
							t.Fatalf("step %d, delta %d: thumb top %d -> %d", step, delta, prevFirst, first)
						}
						if d := cnt - prevN; d > 1 || d < -1 {
							t.Fatalf("step %d: thumb size %d -> %d", step, prevN, cnt)
						}
						prevFirst, prevN = first, cnt
					}
					t.Fatal("scroll does not end")
				}
				walk(1)
				if first, cnt := thumbRows(barOf(t, m)); first+cnt != 12 {
					t.Errorf("bottom: thumb at %d, %d rows", first, cnt)
				}
				walk(-1)
				if first, _ := thumbRows(barOf(t, m)); first != 0 {
					t.Errorf("back at the top: thumb at %d", first)
				}
			})
		}
	}
}

func TestScrollbarStableAcrossRefresh(t *testing.T) {
	ls := make([]string, 3000)
	for i := range ls {
		ls[i] = " " + strings.Repeat("слово ", 3+i%17)
	}
	m := newModel(t, 50, 12, fileOf(ls...))
	m.SetWrap(true)
	m.Handle(keys.Top)
	m.Scroll(2400)
	first, n := thumbRows(barOf(t, m))
	top, row := m.top, m.topRow
	m.SetFile(m.File(), true)
	if m.top != top || m.topRow != row {
		t.Skipf("the viewport moved: %d/%d -> %d/%d", top, row, m.top, m.topRow)
	}
	if f2, n2 := thumbRows(barOf(t, m)); f2 != first || n2 != n {
		t.Errorf("thumb moved after a refresh: %d+%d -> %d+%d", first, n, f2, n2)
	}
}

func TestScrollbarEstimateIsDeterministicAndInRunes(t *testing.T) {
	m := newModel(t, 41, 10, numbered(1))
	m.SetWrap(true)
	tw := m.textArea()
	cy := " " + strings.Repeat("я", 3*tw)
	if got := m.estLine(cy, tw); got != 4 || got != m.estLine(cy, tw) {
		t.Errorf("estimate %d, want 4 rows for %d cells", got, 3*tw+1)
	}
	prose := " " + strings.Repeat("“quoted” — word… ", 2*tw/16)
	if cells := ansi.StringWidth(prose); cells > 2*tw || cells <= tw {
		t.Fatalf("the prose has %d cells for the width %d", cells, tw)
	}
	if got := m.estLine(prose, tw); got != 2 {
		t.Errorf("prose with curly quotes: estimate %d, want 2 rows", got)
	}
	box := " " + strings.Repeat("─│┌", tw/3-1)
	if got := m.estLine(box, tw); got != 1 {
		t.Errorf("box drawing: estimate %d, want 1 row", got)
	}
	if got, want := m.estLine(" "+strings.Repeat("日", tw), tw), 3; got != want {
		t.Errorf("wide runes: estimate %d, want %d rows", got, want)
	}
}

func BenchmarkScrollbarWrap(b *testing.B) {
	m := bigModel(b)
	m.setContentSize(80, 50)
	m.SetWrap(true)
	m.View()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.scrollbar()
	}
}
