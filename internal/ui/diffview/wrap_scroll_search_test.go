package diffview

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
)

var textChunks = []string{"abc ", "x", "    ", "日本", "é", "e\u0301", "👍🏽", "👨\u200d👩\u200d👧", "\t", "ab\tc", "Ω", "z", "0123456789"}

func chunkText(r *rand.Rand, ascii bool, maxLen int) string {
	var b strings.Builder
	if r.Intn(3) == 0 {
		b.WriteString(strings.Repeat(" ", r.Intn(12)))
	}
	n := r.Intn(maxLen + 1)
	for b.Len() < n {
		if ascii {
			b.WriteString(textChunks[[]int{0, 1, 2, 12, 11}[r.Intn(5)]])
		} else {
			b.WriteString(textChunks[r.Intn(len(textChunks))])
		}
	}
	return b.String()
}

func chunkFile(r *rand.Rand) (diff.File, []Card) {
	var ls []string
	n := 1 + r.Intn(25)
	for i := 0; i < n; i++ {
		ln := chunkText(r, r.Intn(3) > 0, []int{5, 30, 300, 1200}[r.Intn(4)])
		ls = append(ls, string(" +-"[r.Intn(3)])+ln)
	}
	f := fileOf(ls...)
	f.Lines[len(f.Lines)-1].NoEOL = r.Intn(2) == 0
	var cards []Card
	if r.Intn(2) == 0 {
		cards = append(cards, draft("a", 0, min(1, n-1), "A card with a body that is long enough to wrap in a narrow box."))
		cards = append(cards, draft("b", n-1, n-1, "last"))
	}
	return f, cards
}

// checkPosition asserts that the view is not past its last valid position and that topRow is inside the top item.
func checkPosition(t testing.TB, m *Model, tag string) {
	t.Helper()
	if !m.wrap || len(m.rows) == 0 || m.height <= 0 || m.width <= 0 {
		return
	}
	if m.topRow < 0 || m.topRow >= m.rowHeight(m.top) {
		t.Fatalf("%s: topRow %d of item %d with %d rows", tag, m.topRow, m.top, m.rowHeight(m.top))
	}
	if tot := totalRows(m); absTop(m) > max(tot-m.height, 0) {
		t.Fatalf("%s: the view is at row %d, past the last valid row %d (top %d+%d)", tag, absTop(m), max(tot-m.height, 0), m.top, m.topRow)
	}
}

func TestWrapJToLastLineAfterTallLine(t *testing.T) {
	m := wrapModel(t, 10, 5, linesOf(5, 60, 5, 5))
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	checkPosition(t, m, "after j j")
	if ls := strings.Split(plain(t, m), "\n"); strings.TrimSpace(ls[4]) == "" {
		t.Errorf("blank last row while rows of the file are above the screen")
	}
	before := absTop(m)
	m.Scroll(-1)
	if absTop(m) != before-1 {
		t.Errorf("one wheel step up moved the view from %d to %d", before, absTop(m))
	}
}

func TestWrapCursorLineComesFromBelowToTheBottom(t *testing.T) {
	m := wrapModel(t, 10, 6, linesOf(5, 5, 5, 5, 25, 5))
	m.Handle(keys.Bottom)
	m.Handle(keys.Top)
	for i := 0; i < 5; i++ {
		m.Handle(keys.Down)
		y, h, ok := m.LineScreenRows(cur(m))
		if !ok || h != m.rowHeight(m.curRow()) || y+h > 6 {
			t.Fatalf("j %d: the cursor line is not all on the screen: y %d h %d", i, y, h)
		}
		checkPosition(t, m, fmt.Sprint("j ", i))
	}
	for i := 0; i < 5; i++ {
		m.Handle(keys.Up)
		if y, _, _ := m.LineScreenRows(cur(m)); y != 0 && absTop(m) != 0 && m.topRow == 0 && y > 5 {
			t.Fatalf("k %d: the cursor line is at row %d", i, y)
		}
		checkPosition(t, m, fmt.Sprint("k ", i))
	}
}

func normRows(s string) []string {
	ls := strings.Split(s, "\n")
	for i := range ls {
		if ls[i] != "" {
			ls[i] = " " + ls[i][1:]
		}
	}
	return ls
}

func TestWrapWheelReachesEveryRow(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	for iter := 0; iter < 200; iter++ {
		f, cards := chunkFile(r)
		w, h := 12+r.Intn(100), 1+r.Intn(60)
		m := newModel(t, w, h, f)
		m.SetWrap(true)
		m.SetCards(cards)
		m.Handle(keys.Top)
		total := totalRows(m)
		tag := fmt.Sprintf("iter %d %dx%d total %d", iter, w, h, total)
		last := max(total-h, 0)
		prev := normRows(plain(t, m))
		for p := 0; p < last; p++ {
			m.Scroll(1)
			if absTop(m) != p+1 {
				t.Fatalf("%s: position %d, want %d", tag, absTop(m), p+1)
			}
			got := normRows(plain(t, m))
			for y := 0; y+1 < h; y++ {
				if got[y] != prev[y+1] {
					t.Fatalf("%s pos %d row %d: got %q, want %q", tag, p+1, y, got[y], prev[y+1])
				}
			}
			prev = got
		}
		m.Scroll(1)
		if absTop(m) != last {
			t.Fatalf("%s: scroll past the end: %d", tag, absTop(m))
		}
		for p := last; p > 0; p-- {
			m.Scroll(-1)
			if absTop(m) != p-1 {
				t.Fatalf("%s: up from %d gives %d", tag, p, absTop(m))
			}
		}
	}
}

func TestWrapRandomOperationsKeepAValidPosition(t *testing.T) {
	r := rand.New(rand.NewSource(31))
	acts := append(append([]keys.Action{}, motionKeys...), keys.ToggleWrap, keys.ToggleWrap)
	for iter := 0; iter < 150; iter++ {
		f, cards := chunkFile(r)
		w, h := 1+r.Intn(120), 1+r.Intn(60)
		m := newModel(t, w, h, f)
		m.SetWrap(true)
		m.SetCards(cards)
		m.SetSearch("ab")
		for step := 0; step < 80; step++ {
			var what string
			cursorMove := false
			switch k := r.Intn(15); {
			case k < 6:
				a := acts[r.Intn(len(acts))]
				what = string(a)
				bc := m.curRow()
				ok := m.Handle(a)
				cursorMove = ok && bc != m.curRow() && slicesHas([]keys.Action{keys.Down, keys.Up, keys.Top, keys.Bottom, keys.NextHunk, keys.PreviousHunk, keys.NextMatch, keys.PreviousMatch}, a)
			case k < 8:
				d := r.Intn(19) - 9
				what = fmt.Sprint("scroll ", d)
				m.Scroll(d)
			case k < 9:
				y := r.Intn(h)
				what = fmt.Sprint("click ", y)
				m.Click(y)
			case k < 10:
				w, h = 1+r.Intn(120), 1+r.Intn(60)
				what = fmt.Sprint("size ", w, "x", h)
				m.setContentSize(w, h)
			case k < 11:
				what = "set file keep"
				m.SetFile(f, true)
			case k < 12:
				nl := 1 + r.Intn(len(f.Lines))
				bc := m.curRow()
				ok := m.GoToNewLine(nl)
				what = fmt.Sprint("go to new line ", nl)
				cursorMove = ok && bc != m.curRow()
			case k < 13:
				what = "set cards"
				m.SetCards(cards[:r.Intn(len(cards)+1)])
			case k < 14:
				what = "next comment"
				cursorMove = m.Handle(keys.NextComment)
			default:
				what = "full file"
				m.SetFullFile(r.Intn(2) == 0, r.Intn(4))
			}
			tag := fmt.Sprintf("iter %d %dx%d step %d %s", iter, w, h, step, what)
			check(t, m)
			checkPosition(t, m, tag)
			if m.wrap && m.curRow() >= 0 && m.width > 0 && m.height > 0 {
				y, hh, ok := m.rowAt(m.curRow())
				if !ok && !strings.HasPrefix(what, "scroll") {
					t.Fatalf("%s: cursor item %d is not on the screen (top %d+%d)", tag, m.curRow(), m.top, m.topRow)
				}
				if full := m.rowHeight(m.curRow()); ok && cursorMove && full <= m.height && hh != full {
					t.Fatalf("%s: cursor item of %d rows shows %d rows at %d", tag, full, hh, y)
				}
			}
		}
	}
}

func slicesHas(s []keys.Action, a keys.Action) bool {
	for _, x := range s {
		if x == a {
			return true
		}
	}
	return false
}

// markedRows returns the code text of rows [from, to) of the view; a cell with another style than the first plain cell shows in upper case and the others in lower case.
func markedRows(t testing.TB, m *Model, from, to int, plainRune rune) []string {
	cells := viewCells(t, m)
	plainState := ""
	for _, row := range cells[from:to] {
		for _, c := range row[m.gutter:] {
			if plainState == "" && c.r == plainRune {
				plainState = c.state
			}
		}
	}
	var out []string
	for _, row := range cells[from:to] {
		var b strings.Builder
		for _, c := range row[m.gutter:] {
			ch := strings.ToLower(string(c.r))
			if c.state != plainState && c.r != ' ' {
				ch = strings.ToUpper(ch)
			}
			b.WriteString(ch)
		}
		out = append(out, b.String())
	}
	return out
}

// naiveMatches scans the whole text from byte 0, with no shared code: the first match, then the next one after its end.
func naiveMatches(d, needle string, fold bool) string {
	hay, nd := d, needle
	if fold {
		hay, nd = strings.ToLower(d), strings.ToLower(needle)
	}
	b := []byte(strings.ToLower(d))
	for from := 0; from+len(nd) <= len(hay); {
		i := strings.Index(hay[from:], nd)
		if i < 0 {
			break
		}
		for p := from + i; p < from+i+len(nd); p++ {
			b[p] = b[p] - 'a' + 'A'
		}
		from += i + len(nd)
	}
	return string(b)
}

func TestWrapOffSearchOverlapAtEachOffset(t *testing.T) {
	d := "zz" + strings.Repeat("ab", 60)
	exp := naiveMatches(d, "aba", false)
	m := newModel(t, 60, 3, fileOf(" other", " "+d, " zz"))
	m.SetSearch("aba")
	m.Handle(keys.Up)
	for x := 0; x <= 30; x++ {
		m.SetX(x)
		pr := 'z'
		if x > 0 {
			pr = '…'
		}
		row := markedRows(t, m, 1, 2, pr)[0]
		start := 0
		if x > 0 {
			start = x + 1
			row = strings.TrimPrefix(row, "…")
		}
		row = strings.TrimSuffix(strings.TrimRight(row, " "), "…")
		if want := exp[start : start+len(row)]; row != want {
			t.Errorf("x %d: got %s, want %s", x, row, want)
		}
	}
}

func flatWrapRows(t testing.TB, m *Model, line, from, n int, plainRune rune) string {
	rows := markedRows(t, m, from, from+n, plainRune)
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.TrimRight(r, " "))
	}
	return b.String()
}

func TestWrapSearchOverlapAtEachTextArea(t *testing.T) {
	d := "zz" + strings.Repeat("ab", 60)
	exp := naiveMatches(d, "aba", false)
	for tw := 5; tw <= 40; tw++ {
		m := wrapModel(t, tw, 40, fileOf(" other", " "+d))
		m.SetSearch("aba")
		m.Handle(keys.Up)
		n := m.layout(1).rows
		if got := flatWrapRows(t, m, 1, 1, n, 'z'); got != exp {
			t.Fatalf("tw %d:\n got %s\nwant %s", tw, got, exp)
		}
	}
}

func TestWrapSearchNeedleAtRowStartAndAcrossABreak(t *testing.T) {
	// tw 10: the needle "needle" starts exactly at row 1; a second one crosses the break of row 2.
	d := "zzzzzzzzzz" + "needle" + "zzzz" + "zzzzzzzz" + "needle" + "zz"
	m := wrapModel(t, 10, 12, fileOf(" other", " "+d))
	m.SetSearch("needle")
	m.Handle(keys.Up)
	n := m.layout(1).rows
	want := naiveMatches(d, "needle", false)
	if got := flatWrapRows(t, m, 1, 1, n, 'z'); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
	if !strings.Contains(want, "NEEDLE") || strings.Count(want, "NEEDLE") != 2 {
		t.Fatalf("bad reference %s", want)
	}
	rows := markedRows(t, m, 2, 3, 'z')[0]
	if !strings.HasPrefix(rows, "NEEDLE") {
		t.Fatalf("row 1 does not start with the match: %q", rows)
	}
}

func TestWrapSearchFold(t *testing.T) {
	d := "zz" + strings.Repeat("aBaB", 20) + "zz"
	for _, needle := range []string{"aba", "ABA", "Bab"} {
		fold := needle == strings.ToLower(needle)
		for _, wrap := range []bool{false, true} {
			var m *Model
			if wrap {
				m = wrapModel(t, 21, 12, fileOf(" other", " "+d))
			} else {
				m = newModel(t, 11+len(d), 3, fileOf(" other", " "+d))
			}
			m.SetSearch(needle)
			m.Handle(keys.Up)
			var got string
			if wrap {
				got = flatWrapRows(t, m, 1, 1, m.layout(1).rows, 'z')
			} else {
				got = strings.TrimRight(markedRows(t, m, 1, 2, 'z')[0], " ")
			}
			if want := naiveMatches(d, needle, fold); got != want {
				t.Errorf("needle %q wrap %v:\n got %s\nwant %s", needle, wrap, got, want)
			}
		}
	}
}

func TestWrapWideClusterInARowOfOneCell(t *testing.T) {
	m := wrapModel(t, 1, 6, fileOf(" a日b"))
	rows := strings.Split(plain(t, m), "\n")
	var got []string
	for _, r := range rows[:3] {
		got = append(got, strings.TrimRight(r[m.gutter:], " "))
	}
	if strings.Join(got, "|") != "a|…|b" {
		t.Fatalf("rows %q", got)
	}
	m = wrapModel(t, 2, 6, fileOf(" "+" 日日"))
	if l := m.layout(0); l.ind != 1 {
		t.Fatalf("indent %d", l.ind)
	}
	if v := ansi.Strip(m.drawWrapRow(0, 1, 0)); !strings.Contains(v, "…") {
		t.Fatalf("a wide cluster in a row of 1 cell has no sign: %q", v)
	}
	if text.Width(m.drawWrapRow(0, 1, 0)) != m.width {
		t.Fatal("row width")
	}
}
