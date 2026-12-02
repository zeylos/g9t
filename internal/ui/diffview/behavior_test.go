package diffview

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func TestCardBodyWrap(t *testing.T) {
	for _, tc := range []struct {
		body  string
		width int
		want  []string
	}{
		{"abc def ", 10, []string{"abc def"}},
		{"abc def", 4, []string{"abc", "def"}},
		{"abcdefgh", 3, []string{"abc", "def", "gh"}},
		{"    x", 3, []string{"x"}},
		{"  x", 5, []string{"  x"}},
		{"日本語日本語", 5, []string{"日本", "語日", "本語"}},
		{"👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧", 4, []string{"👨‍👩‍👧👨‍👩‍👧", "👨‍👩‍👧"}},
		{"a\n\n\n", 5, []string{"a"}},
		{"a\n\nb", 5, []string{"a", "", "b"}},
		{"a\tb", 8, []string{"a   b"}},
	} {
		got := wrapBody(tc.body, tc.width, 4)
		if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", tc.want) {
			t.Errorf("wrapBody(%q, %d) = %q, want %q", tc.body, tc.width, got, tc.want)
		}
	}
}

func TestTabsInGapAndMessage(t *testing.T) {
	m := newModel(t, 60, 6, fileOf("@@ -1 +1 @@ func\tfoo()", " a", "+b"))
	got := plain(t, m)
	if strings.Contains(got, "\t") || !strings.Contains(got, "func    foo()") {
		t.Fatalf("gap line:\n%s", got)
	}
	m.SetMessage("Load\tfailed")
	if got := plain(t, m); !strings.HasPrefix(got, "Load    failed") {
		t.Fatalf("message: %q", got)
	}
}

func TestSetTheme(t *testing.T) {
	m := newModel(t, 60, 12, numbered(5, 2))
	m.SetCards([]Card{draft("a", 1, 1, "body")})
	m.SetSearch("line")
	dark := m.View()
	m.SetTheme(theme.Default(false))
	light := m.View()
	if dark == light {
		t.Fatal("the view must change with the theme")
	}
	fresh := newModel(t, 60, 12, numbered(5, 2))
	fresh.SetTheme(theme.Default(false))
	fresh.SetCards([]Card{draft("a", 1, 1, "body")})
	fresh.SetSearch("line")
	if light != fresh.View() {
		t.Fatal("a cached style of the old theme remains")
	}
}

func TestTallCardShowsHiddenCount(t *testing.T) {
	for _, h := range []int{3, 4, 5, 8, 20} {
		m := newModel(t, 40, h, numbered(20, 5))
		m.SetCards([]Card{draft("a", 3, 3, strings.Repeat("line\n", 40)+"LAST")})
		m.GoToCard("a")
		got := plain(t, m)
		want := 41 - (max(3, h-1) - 3)
		if !strings.Contains(got, fmt.Sprintf("… %d more lines", want)) || !strings.Contains(got, "╰") || strings.Contains(got, "LAST") {
			t.Fatalf("height %d, want %d hidden:\n%s", h, want, got)
		}
		if i, ok := m.CursorCard(); !ok || i != "a" {
			t.Fatal("cursor must stay on the card")
		}
	}
}

func TestSetCardsKeepsScreenRow(t *testing.T) {
	m := newModel(t, 80, 20, numbered(200, 100))
	m.SetCards([]Card{draft("a", 10, 10, "first"), draft("b", 150, 150, "second")})
	m.GoToCard("b")
	m.Scroll(-5)
	m.GoToCard("b")
	before := m.curRow() - m.top
	m.SetCards([]Card{draft("b", 150, 150, "second")})
	if after := m.curRow() - m.top; after != before {
		t.Fatalf("cursor screen row %d -> %d", before, after)
	}
}

func TestClickRevealsCutCard(t *testing.T) {
	m := newModel(t, 80, 10, numbered(40, 20))
	m.SetCards([]Card{draft("a", 7, 7, "one\ntwo\nthree")})
	m.Handle(keys.Top)
	m.Click(8)
	if id, ok := m.CursorCard(); !ok || id != "a" {
		t.Fatal("click must select the card")
	}
	if m.top == 0 {
		t.Fatal("the card is cut at the bottom and not revealed")
	}
	if got := plain(t, m); !strings.Contains(got, "╰") {
		t.Fatalf("card end not visible:\n%s", got)
	}
}

func TestHiddenLinesAfterGapHaveCount(t *testing.T) {
	f := fileOf("@@ -1 +1 @@", " a", " b", " c", " d", " e", "-f", "+g", " h", " i", " j", " k", " l", "@@ -50 +50 @@", " m", " n", " o", " p", "-q", " r")
	for ctx := 0; ctx < 5; ctx++ {
		m := newModel(t, 60, 40, f)
		m.SetFullFile(false, ctx)
		checkFold(t, m, fmt.Sprint("context ", ctx))
	}
	m := newModel(t, 60, 40, f)
	m.SetFullFile(false, 1)
	got := plain(t, m)
	if !strings.Contains(got, "··· 3 lines ···") {
		t.Fatalf("no count after the gap row:\n%s", got)
	}
}

func checkFold(t *testing.T, m *Model, tag string) {
	t.Helper()
	total, prevCount := 0, false
	seen := map[int]bool{}
	for _, rw := range m.rows {
		switch rw.kind {
		case rowSep:
			if rw.hidden < 0 {
				total++
				prevCount = false
				continue
			}
			if prevCount || rw.hidden == 0 {
				t.Fatalf("%s: bad separator %+v", tag, rw)
			}
			total += rw.hidden
			prevCount = true
		case rowLine:
			if seen[rw.idx] {
				t.Fatalf("%s: duplicate row %d", tag, rw.idx)
			}
			seen[rw.idx] = true
			total++
			prevCount = false
		default:
			prevCount = false
		}
	}
	if total != len(m.file.Lines) {
		t.Fatalf("%s: rows plus hidden lines %d, want %d", tag, total, len(m.file.Lines))
	}
	for _, c := range m.cards {
		for i := c.s; i <= c.e && i >= 0; i++ {
			if m.lineRow[i] < 0 && m.file.Lines[i].Kind != diff.Gap {
				t.Fatalf("%s: card line %d hidden", tag, i)
			}
		}
	}
}

func TestFoldCountsRandom(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for it := 0; it < 1500; it++ {
		n := 1 + r.Intn(60)
		var ls []string
		for i := 0; i < n; i++ {
			switch k := r.Intn(14); {
			case k == 0 && len(ls) > 0 && ls[len(ls)-1][0] != '@':
				ls = append(ls, "@@ -1 +1 @@")
			case k < 3:
				ls = append(ls, "-x", "+y")
			default:
				ls = append(ls, " c")
			}
		}
		m := newModel(t, 80, 20, fileOf(ls...))
		m.SetCards(randCards(r, len(m.file.Lines)))
		m.SetFullFile(false, r.Intn(5))
		checkFold(t, m, fmt.Sprint("iteration ", it))
	}
}

func TestPreviousHunkFromCard(t *testing.T) {
	m := newModel(t, 80, 20, fileOf(" a", "-b", "+c", " d", " e", "-f", "+g", " h"))
	m.SetCards([]Card{draft("x", 6, 6, "under hunk 2")})
	m.GoToCard("x")
	m.Handle(keys.PreviousHunk)
	if l, ok := m.CursorLine(); !ok || l != 5 {
		t.Fatalf("K from a card under hunk 2 goes to %d, want 5", l)
	}
}

func TestSearchFromCardGoesAfterCard(t *testing.T) {
	m := newModel(t, 80, 20, numbered(30, 20))
	m.SetCards([]Card{draft("a", 5, 5, "x")})
	m.GoToCard("a")
	m.SetSearch("line")
	if l, ok := m.CursorLine(); !ok || l != 6 {
		t.Fatalf("cursor at %d, want the line after the card (6)", l)
	}
}

func TestMatchCountFollowsFile(t *testing.T) {
	m := newModel(t, 80, 20, numbered(10))
	if n := m.SetSearch("line 1"); n != 2 || m.MatchCount() != 2 {
		t.Fatalf("n=%d count=%d", n, m.MatchCount())
	}
	m.SetFile(numbered(3), true)
	if m.MatchCount() != 1 {
		t.Fatalf("count after SetFile(keep) %d", m.MatchCount())
	}
	m.ClearSearch()
	if m.MatchCount() != 0 {
		t.Fatalf("count after ClearSearch %d", m.MatchCount())
	}
}

func TestSelectionIncludesHiddenLines(t *testing.T) {
	m := newModel(t, 80, 40, numbered(100, 10, 80))
	m.SetFullFile(false, 3)
	m.Handle(keys.Select)
	m.Handle(keys.NextHunk)
	r, ok := m.Selection()
	if !ok || r.End-r.Start < 60 {
		t.Fatalf("selection %v must include the hidden lines", r)
	}
}

func TestSegmentCutsInsideCluster(t *testing.T) {
	f := fileOf("+a👨‍👩‍👧b")
	for w := 8; w < 30; w++ {
		m := newModel(t, w, 3, f)
		var sp []highlight.Span
		for i := range f.Lines[0].Text {
			sp = append(sp, highlight.Span{Text: f.Lines[0].Text[i : i+1], Class: highlight.Class(1 + i%3)})
		}
		m.SetHighlight(nil, [][]highlight.Span{sp})
		geomCheck(t, m, fmt.Sprint("width ", w))
		if !strings.Contains(ansi.Strip(m.View()), "👨‍👩‍👧") && w >= m.gutter+4 {
			t.Fatalf("width %d: cluster lost", w)
		}
	}
}

func TestSpeedLongLine(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector slows the code")
	}
	if testing.Short() {
		t.Skip("timing")
	}
	long := strings.Repeat("x := y + z; é ", 70000)
	f := fileOf(" a", "+"+long, " b")
	m := newModel(t, 160, 50, f)
	m.SetHighlight(nil, [][]highlight.Span{nil, tokenize(long), nil})
	m.SetSearch("z;")
	m.View()
	var times []time.Duration
	for i := 0; i < 21; i++ {
		s := time.Now()
		m.Handle([]keys.Action{keys.Down, keys.Up}[i%2])
		m.View()
		times = append(times, time.Since(s))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(5*time.Millisecond)
	t.Logf("long line key press median %v, worst %v (limit %v)", med, slices.Max(times), limit)
	if med > limit {
		t.Errorf("key press on a long line takes %v", med)
	}
}

func TestSpeedResizeWithManyCards(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector slows the code")
	}
	if testing.Short() {
		t.Skip("timing")
	}
	m := newModel(t, 160, 50, numbered(20000))
	var cards []Card
	for i := 0; i < 5000; i++ {
		cards = append(cards, Card{ID: fmt.Sprint(i), Start: i * 4, End: i*4 + 1, Label: "L", Body: strings.Repeat("some words here ", 20)})
	}
	m.SetCards(cards)
	m.Handle(keys.NextComment)
	m.View()
	var times []time.Duration
	for i := 0; i < 50; i++ {
		s := time.Now()
		m.setContentSize(100+i%40, 50)
		m.View()
		times = append(times, time.Since(s))
	}
	// The median resists one pause of the scheduler on a loaded machine.
	median, limit := testutil.Median(times), testutil.SpeedLimit(5*time.Millisecond)
	t.Logf("resize with 5000 cards: median %v, worst %v (limit %v)", median, slices.Max(times), limit)
	if median > limit {
		t.Errorf("resize takes %v", median)
	}
}

func TestNoLayoutBeforeNeeded(t *testing.T) {
	m := newModel(t, 80, 20, numbered(1000))
	var cards []Card
	for i := 0; i < 500; i++ {
		cards = append(cards, draft(fmt.Sprint(i), i, i, "body"))
	}
	m.SetCards(cards)
	m.setContentSize(70, 20)
	laid := 0
	for _, c := range m.cards {
		if c.laid {
			laid++
		}
	}
	if laid > 20 {
		t.Fatalf("%d cards wrapped after a resize", laid)
	}
}

func TestGoToEdgeCard(t *testing.T) {
	t.Parallel()
	m := newModel(t, 80, 20, numbered(40, 5))
	m.SetCards([]Card{draft("a", 10, 10, "first"), draft("b", 30, 30, "second")})
	if !m.GoToLastCard() {
		t.Fatal("no last card")
	}
	if id, ok := m.CursorCard(); !ok || id != "b" {
		t.Errorf("last card %q %v", id, ok)
	}
	if !m.GoToFirstCard() {
		t.Fatal("no first card")
	}
	if id, ok := m.CursorCard(); !ok || id != "a" {
		t.Errorf("first card %q %v", id, ok)
	}
	m.Handle(keys.Bottom)
	if !m.GoToFirstCard() {
		t.Fatal("no first card from the bottom")
	}
	if id, _ := m.CursorCard(); id != "a" {
		t.Errorf("first card from the bottom %q", id)
	}

	bare := newModel(t, 80, 20, numbered(40, 5))
	bare.Handle(keys.Down)
	line, _ := bare.CursorLine()
	if bare.GoToFirstCard() || bare.GoToLastCard() {
		t.Error("a file with no card reported a card")
	}
	if got, ok := bare.CursorLine(); !ok || got != line {
		t.Errorf("cursor moved from %d to %d", line, got)
	}
}
