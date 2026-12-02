package diffview

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func rowWant(m *Model, i int) string {
	want := text.ExpandTabs(sanitize(m.file.Lines[i].Text), m.tab)
	tw := m.width - m.gutter
	if text.Width(want) > tw {
		want = text.Truncate(want, tw)
	}
	return want + spaces(tw-text.Width(want))
}

// verifyRows checks each code row of m against the expected plain text.
func verifyRows(t *testing.T, m *Model, tag string) int {
	t.Helper()
	m.SetX(0)
	bad := 0
	for i, l := range m.file.Lines {
		if l.Kind == diff.Gap {
			continue
		}
		for _, f := range []uint8{0, fMarker | fCursorBg | fMatchCurrent, fSelected | fRange} {
			row := m.drawLine(i, f)
			if !utf8.ValidString(row) {
				bad++
				if bad < 4 {
					t.Errorf("%s line %d flags %d: invalid UTF-8 in row %q", tag, i, f, row)
				}
				continue
			}
			if w := text.Width(row); w != m.width {
				bad++
				if bad < 4 {
					t.Errorf("%s line %d: width %d want %d: %q", tag, i, w, m.width, ansi.Strip(row))
				}
				continue
			}
			s := ansi.Strip(row)
			if m.width <= m.gutter {
				continue
			}
			got := s[m.gutter:]
			if want := rowWant(m, i); got != want {
				bad++
				if bad < 4 {
					t.Errorf("%s line %d: got %q want %q (raw %q)", tag, i, got, want, l.Text)
				}
			}
		}
	}
	return bad
}

func fileFromText(r *rand.Rand, src string) diff.File {
	var ls []string
	for _, l := range strings.Split(src, "\n") {
		ls = append(ls, string(" +-"[r.Intn(3)])+l)
	}
	return fileOf(ls...)
}

// randomSplit cuts the raw text into spans at random byte positions.
func randomSplit(r *rand.Rand, f diff.File, runeAligned bool) (old, nw [][]highlight.Span) {
	for _, l := range f.Lines {
		var sp []highlight.Span
		s := l.Text
		for s != "" {
			k := 1 + r.Intn(min(len(s), 6))
			if runeAligned {
				for k < len(s) && !utf8.RuneStart(s[k]) {
					k++
				}
			}
			sp = append(sp, highlight.Span{Text: s[:k], Class: highlight.Class(r.Intn(10))})
			s = s[k:]
		}
		switch l.Kind {
		case diff.Context:
			old, nw = append(old, sp), append(nw, sp)
		case diff.Removed:
			old = append(old, sp)
		case diff.Added:
			nw = append(nw, sp)
		}
	}
	return
}

func geomCheck(t *testing.T, m *Model, tag string) {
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
		if w := text.Width(l); w != m.outer || strings.ContainsAny(l, "\t\r\n") {
			t.Fatalf("%s: line %d width %d want %d: %q", tag, i, w, m.outer, ansi.Strip(l))
		}
	}
}

// invariants checks the cursor and viewport rules.
func invariants(t *testing.T, m *Model, tag string) {
	t.Helper()
	if len(m.selRows) == 0 {
		return
	}
	r := m.curRow()
	if r < 0 || r >= len(m.rows) {
		t.Fatalf("%s: cursor row %d invalid (curLine %d onCard %v)", tag, r, m.curLine, m.onCard)
	}
	if m.rows[r].kind == rowSep {
		t.Fatalf("%s: cursor on separator", tag)
	}
	if m.top < 0 || m.top >= len(m.rows) {
		t.Fatalf("%s: top %d of %d", tag, m.top, len(m.rows))
	}
	fits := false
	for i, hh := m.top, 0; i < len(m.rows); i++ {
		hh += m.rowHeight(i)
		if hh > m.height {
			break
		}
		if m.rows[i].kind != rowSep {
			fits = true
		}
	}
	if m.height > 2 && m.message == "" && fits {
		h := 0
		for i := m.top; i <= r && i < len(m.rows); i++ {
			h += m.rowHeight(i)
		}
		if r < m.top || (h > m.height && m.rowHeight(r) <= m.height) {
			for i := max(0, m.top-3); i < min(len(m.rows), r+3); i++ {
				t.Logf("row %d kind %d idx %d h %d", i, m.rows[i].kind, m.rows[i].idx, m.rowHeight(i))
			}
			t.Fatalf("%s: cursor row %d not visible, top %d, h %d height %d", tag, r, m.top, h, m.height)
		}
	}
	if sel, ok := m.Selection(); ok {
		if sel.Start < 0 || sel.End > len(m.file.Lines) || sel.Start >= sel.End {
			t.Fatalf("%s: bad selection %v", tag, sel)
		}
	}
	_, lok := m.CursorLine()
	_, cok := m.CursorCard()
	if lok == cok {
		t.Fatalf("%s: CursorLine ok=%v CursorCard ok=%v", tag, lok, cok)
	}
	if m.width > 0 && m.height > 0 && m.message == "" && r >= m.top {
		ls := strings.Split(ansi.Strip(m.View()), "\n")
		y := 0
		for i := m.top; i < r; i++ {
			y += m.rowHeight(i)
		}
		if y < len(ls) && !strings.HasPrefix(ls[y], ">") {
			t.Fatalf("%s: no > at y=%d: %q", tag, y, ls[y])
		}
		for k, l := range ls {
			if k != y && strings.HasPrefix(l, ">") {
				t.Fatalf("%s: extra > at y=%d", tag, k)
			}
		}
	}
}

func randFile(r *rand.Rand) diff.File {
	n := r.Intn(60)
	var ls []string
	partial := r.Intn(4) == 0
	for i := 0; i < n; i++ {
		if partial && r.Intn(10) == 0 && (len(ls) == 0 || ls[len(ls)-1][0] != '@') {
			ls = append(ls, "@@ -1 +1 @@")
			continue
		}
		k := " "
		if r.Intn(4) == 0 {
			k = string("+-"[r.Intn(2)])
		}
		ls = append(ls, k+randomText(r))
	}
	switch r.Intn(6) {
	case 0:
		for i := range ls {
			ls[i] = "+" + ls[i][1:]
		}
	case 1:
		for i := range ls {
			ls[i] = "-" + ls[i][1:]
		}
	}
	return fileOf(ls...)
}

func randCards(r *rand.Rand, n int) []Card {
	var cs []Card
	for k := r.Intn(6); k > 0; k-- {
		s := r.Intn(n+3) - 1
		e := s + r.Intn(4)
		body := strings.TrimSpace(strings.Repeat("word ", r.Intn(40)))
		cs = append(cs, Card{ID: fmt.Sprint("c", r.Intn(8)), Start: s, End: e, Label: "L", State: review.State([]string{"draft", "sent"}[r.Intn(2)]), Body: body, Flags: []string{"stale"}})
	}
	return cs
}

func TestGoroot(t *testing.T) {
	var files []string
	filepath.Walk(filepath.Join(runtime.GOROOT(), "src", "strings"), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && info.Size() < 200000 && filepath.Ext(p) == ".go" {
			files = append(files, p)
		}
		return nil
	})
	if len(files) == 0 {
		t.Skip("no Go source")
	}
	r := rand.New(rand.NewSource(1))
	for k, p := range files {
		b, _ := os.ReadFile(p)
		f := fileFromText(r, string(b))
		m := newModel(t, []int{20, 40, 80, 133}[k%4], 30, f)
		m.SetTabWidth([]int{1, 2, 4, 8, 3}[k%5])
		if k%3 > 0 {
			o, n := randomSplit(r, f, k%3 == 2)
			m.SetHighlight(o, n)
		}
		if k%2 == 0 {
			m.SetSearch("e")
		}
		if verifyRows(t, m, filepath.Base(p)) > 0 {
			t.FailNow()
		}
	}
}

var oddCases = []string{
	"\tx", "a\tb", "ab\tc", "abc\td", "日\tx", "日本\t語", "é\tx", "👨‍👩‍👧\tx", "☺️\tx",
	"🇫🇷\tz", "\x1b[31mred", "a\rb", "\u0085x", "‮abc", "x​y", "\x00\x01\x7f", "",
	strings.Repeat("日", 100), strings.Repeat("a\t", 50), strings.Repeat("é", 80), strings.Repeat("😀", 70),
	strings.Repeat("👨‍👩‍👧", 30), strings.Repeat("🇫🇷", 30), strings.Repeat("é", 40),
	"\xff\xfe bad utf8", "abc\xe6\x97", "ẞȺx Ⱥ ẞ ⱥ", "\t👨‍👩‍👧\t🇫🇷\tx",
}

func TestOddText(t *testing.T) {
	for _, needle := range []string{"", "a", "👩", "ⱥ", "́"} {
		for _, spans := range []bool{false, true} {
			for tab := 1; tab <= 8; tab += 4 {
				for w := 0; w < 50; w++ {
					var ls []string
					for _, c := range oddCases {
						ls = append(ls, "+"+c)
					}
					f := fileOf(ls...)
					m := newModel(t, w, 40, f)
					m.SetTabWidth(tab)
					if spans {
						var sp [][]highlight.Span
						for _, l := range f.Lines {
							var s []highlight.Span
							for i := range l.Text {
								s = append(s, highlight.Span{Text: l.Text[i : i+1], Class: highlight.Class(1 + i%3)})
							}
							sp = append(sp, s)
						}
						m.SetHighlight(nil, sp)
					}
					m.SetSearch(needle)
					if verifyRows(t, m, fmt.Sprintf("needle=%q spans=%v tab=%d w=%d", needle, spans, tab, w)) > 0 {
						t.FailNow()
					}
				}
			}
		}
	}
}

func TestSearchFoldOffsets(t *testing.T) {
	m := newModel(t, 60, 5, fileOf("+ẞȺx Ⱥ ẞ ⱥ"))
	if n := m.SetSearch("ⱥ"); n != 1 {
		t.Fatalf("count %d", n)
	}
	row := m.drawLine(0, 0)
	if !utf8.ValidString(row) {
		t.Fatalf("search highlight cuts a rune: %q", row)
	}
	if got := ansi.Strip(row)[m.gutter:]; !strings.HasPrefix(got, "ẞȺx Ⱥ ẞ ⱥ") {
		t.Fatalf("text changed: %q", got)
	}
}

func TestSearchCutsAtClusterEdge(t *testing.T) {
	m := newModel(t, 14+7, 5, fileOf("+👨‍👩‍👧"))
	m.SetFocused(false)
	m.SetSearch("👩")
	if w := text.Width(m.drawLine(0, 0)); w != m.width {
		t.Fatalf("row width %d, want %d", w, m.width)
	}
	if got := ansi.Strip(m.drawLine(0, 0))[m.gutter:]; !strings.HasPrefix(got, "👨‍👩‍👧") {
		t.Fatalf("cluster split: %q", got)
	}
}

func geometryCases() map[string]struct {
	f   diff.File
	set func(m *Model)
} {
	part := fileOf("@@ -1,2 +1,2 @@ func\tfoo(x int)\t日本", " a", "-b", "+c", "@@ -9 +9 @@", " z")
	type tc = struct {
		f   diff.File
		set func(m *Model)
	}
	card := func(c Card) func(m *Model) { return func(m *Model) { m.SetCards([]Card{c}) } }
	body := func(b string) func(m *Model) { return card(draft("a", 1, 1, b)) }
	return map[string]tc{
		"gap-tab":              {part, nil},
		"message-tab":          {numbered(5, 2), func(m *Model) { m.SetMessage("Load\tfailed: x") }},
		"message-newline":      {numbered(5, 2), func(m *Model) { m.SetMessage("a\nb") }},
		"card-trailing-spaces": {numbered(5, 2), body("word" + strings.Repeat(" ", 300))},
		"card-leading-spaces":  {numbered(5, 2), body(strings.Repeat(" ", 300) + "x")},
		"card-trailing-space":  {numbered(5, 2), body(strings.Repeat("x", 24) + " \nDone.\n\n\n")},
		"card-vs16":            {numbered(5, 2), body(strings.Repeat("☺️", 100))},
		"card-zwj":             {numbered(5, 2), body(strings.Repeat("👨‍👩‍👧", 60))},
		"card-flags":           {numbered(5, 2), body(strings.Repeat("🇫🇷 ", 60))},
		"card-tabs":            {numbered(5, 2), body("\t\tindent\tand\ttabs " + strings.Repeat("\t", 40))},
		"card-wide-label":      {numbered(5, 2), card(Card{ID: "a", Start: 1, End: 1, Label: strings.Repeat("日", 60), State: review.Draft, Flags: []string{"stale"}, Body: "x"})},
		"card-tab-label":       {numbered(5, 2), card(Card{ID: "a", Start: 1, End: 1, Label: "L1\tL2", Age: "1\th", State: review.Draft, Flags: []string{"a\tb", "c\nd"}, Body: "x"})},
		"card-tall":            {numbered(5, 2), body(strings.Repeat("line\n", 60))},
	}
}

func TestGeometryCases(t *testing.T) {
	for name, c := range geometryCases() {
		t.Run(name, func(t *testing.T) {
			for w := 0; w <= 120; w++ {
				for _, h := range []int{0, 3, 4, 12} {
					m := newModel(t, w, h, c.f)
					if c.set != nil {
						c.set(m)
					}
					for _, focus := range []bool{true, false} {
						m.SetFocused(focus)
						geomCheck(t, m, fmt.Sprintf("%s %dx%d", name, w, h))
						m.Handle(keys.Down)
						geomCheck(t, m, fmt.Sprintf("%s %dx%d down", name, w, h))
					}
				}
			}
		})
	}
}

func TestFuzzActions(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	acts := []keys.Action{keys.Down, keys.Up, keys.HalfPageDown, keys.HalfPageUp, keys.PageDown, keys.PageUp, keys.Top, keys.Bottom,
		keys.Select, keys.ToggleContext, keys.NextHunk, keys.PreviousHunk, keys.NextMatch, keys.PreviousMatch, keys.NextComment, keys.PreviousComment}
	for iter := 0; iter < 150; iter++ {
		f := randFile(r)
		m := newModel(t, r.Intn(100), r.Intn(40), f)
		var log []string
		for step := 0; step < 60; step++ {
			var op string
			switch k := r.Intn(31); {
			case k < 16:
				op = string(acts[k])
				m.Handle(acts[k])
			case k == 16:
				g := randFile(r)
				keep := r.Intn(2) == 0
				op = fmt.Sprint("SetFile keep=", keep, " n=", len(g.Lines))
				m.SetFile(g, keep)
			case k == 17:
				op = "SetCards"
				m.SetCards(randCards(r, len(m.file.Lines)))
			case k == 18:
				op = "SetFullFile"
				m.SetFullFile(r.Intn(2) == 0, r.Intn(4))
			case k == 19:
				w, h := r.Intn(100), r.Intn(40)
				op = fmt.Sprint("SetSize ", w, h)
				m.setContentSize(w, h)
			case k == 20:
				op = "SetSearch"
				m.SetSearch([]string{"a", "Z", "日", "", "func", "😀"}[r.Intn(6)])
			case k == 21:
				y := r.Intn(45)
				op = fmt.Sprint("Click ", y)
				m.Click(y)
			case k == 22:
				d := r.Intn(21) - 10
				op = fmt.Sprint("Scroll ", d)
				m.Scroll(d)
			case k == 23:
				op = "GoToNewLine"
				m.GoToNewLine(r.Intn(70))
			case k == 24:
				op = "GoToCard"
				m.GoToCard(fmt.Sprint("c", r.Intn(8)))
			case k == 25:
				op = "TabWidth"
				m.SetTabWidth(r.Intn(9))
			case k == 26:
				op = "GoToLastHunk"
				m.GoToLastHunk()
			case k == 27:
				op = "ClearSearch"
				m.ClearSearch()
			case k == 28:
				op = "Focus"
				m.SetFocused(r.Intn(2) == 0)
			case k == 29:
				op = "SetTheme"
				m.SetTheme(theme.Default(r.Intn(2) == 0))
			default:
				op = "Highlight"
				o, n := randomSplit(r, m.file, r.Intn(2) == 0)
				m.SetHighlight(o, n)
			}
			log = append(log, op)
			tag := fmt.Sprintf("iter %d step %d [%s]", iter, step, strings.Join(log[max(0, len(log)-6):], ", "))
			invariants(t, m, tag)
			geomCheck(t, m, tag)
			if m.search != "" {
				checkMatches(t, m, tag)
			}
		}
	}
}

func checkMatches(t *testing.T, m *Model, tag string) {
	t.Helper()
	n := 0
	for i, l := range m.file.Lines {
		if l.Kind == diff.Gap || m.file.Partial && m.lineRow[i] < 0 {
			continue
		}
		if hasMatch(m.display(i), m.needle, []rune(m.needle), m.fold) {
			n++
		}
	}
	if n != m.MatchCount() {
		t.Fatalf("%s: MatchCount %d, want %d", tag, m.MatchCount(), n)
	}
}

func TestHiddenCharactersReplaced(t *testing.T) {
	for _, c := range []rune{0x202e, 0x2066, 0x200b, 0x00ad, 0xe0041, 0x2062, 0x3164} {
		raw := "a" + string(c) + "b\tneedle"
		m := newModel(t, 40, 5, fileOf(" "+raw))
		out := plain(t, m)
		if strings.ContainsRune(out, c) {
			t.Errorf("U+%04X reaches the frame", c)
		}
		if !strings.Contains(out, "a?b") {
			t.Errorf("U+%04X: frame has no a?b: %q", c, out)
		}
		if got := m.File().Lines[0].Text; got != raw {
			t.Errorf("U+%04X: raw text changed: %q", c, got)
		}
		m.SetSearch("needle")
		if d := m.display(0); strings.Index(d, "needle") != 3+m.tab-3%m.tab {
			t.Errorf("U+%04X: match column in %q", c, d)
		}
	}
}
