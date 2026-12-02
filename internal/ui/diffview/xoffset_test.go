package diffview

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

const ruler = "0123456789abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// codeAt returns the plain code text of line i, drawn at offset x.
func codeAt(t testing.TB, m *Model, i, x int) string {
	t.Helper()
	m.SetX(x)
	if m.X() != x {
		t.Fatalf("SetX(%d) gave %d", x, m.X())
	}
	return ansi.Strip(m.drawLine(i, 0))[m.gutter:]
}

// narrow returns a model with a text area of 20 cells.
func narrow(t testing.TB, lines ...string) *Model {
	t.Helper()
	m := newModel(t, 31, 10, fileOf(lines...))
	if m.textArea() != 20 {
		t.Fatalf("text area %d", m.textArea())
	}
	return m
}

func TestScrollXLimits(t *testing.T) {
	m := narrow(t, " "+ruler, " short")
	if m.X() != 0 {
		t.Fatalf("X = %d", m.X())
	}
	top := len(ruler) - 20
	if m.ScrollX(-1) {
		t.Error("ScrollX(-1) at 0 reports a change")
	}
	if !m.ScrollX(8) || m.X() != 8 {
		t.Errorf("ScrollX(8): X = %d", m.X())
	}
	if !m.ScrollX(1000) || m.X() != top {
		t.Errorf("ScrollX(1000): X = %d, want %d", m.X(), top)
	}
	if m.ScrollX(1) || m.SetX(top+50) {
		t.Error("a move past the limit reports a change")
	}
	if !m.SetX(3) || m.X() != 3 || m.SetX(3) {
		t.Errorf("SetX(3): X = %d", m.X())
	}
	if !m.SetX(-4) || m.X() != 0 {
		t.Errorf("SetX(-4): X = %d", m.X())
	}
	short := narrow(t, " abc")
	if short.ScrollX(8) || short.SetX(1) || short.X() != 0 {
		t.Error("a short content must not scroll")
	}
}

func TestScrollXWidthCountsRealWidth(t *testing.T) {
	m := narrow(t, " \tx", " "+strings.Repeat("日", 20))
	m.ScrollX(1000)
	if m.X() != 20 {
		t.Errorf("max X = %d, want 20 (40 cells less 20)", m.X())
	}
	m.SetTabWidth(8)
	if m.X() != 20 {
		t.Errorf("X after tab change = %d", m.X())
	}
}

func TestScrollXClampOnResize(t *testing.T) {
	m := narrow(t, " "+ruler)
	m.SetX(1000)
	m.setContentSize(41, 10)
	if want := len(ruler) - 30; m.X() != want {
		t.Errorf("X = %d, want %d", m.X(), want)
	}
	m.setContentSize(200, 10)
	if m.X() != 0 {
		t.Errorf("X = %d after a resize to a wide view", m.X())
	}
	plain(t, m)
}

func TestScrollXResetAndKeep(t *testing.T) {
	m := narrow(t, " "+ruler, " b")
	m.SetX(30)
	m.SetFile(fileOf(" "+ruler, " c"), true)
	if m.X() != 30 {
		t.Errorf("refresh: X = %d, want 30", m.X())
	}
	m.SetFile(fileOf(" "+ruler[:40]), true)
	if m.X() != 20 {
		t.Errorf("refresh with shorter text: X = %d, want 20", m.X())
	}
	m.SetX(10)
	m.SetFile(fileOf(" "+ruler), false)
	if m.X() != 0 {
		t.Errorf("new file: X = %d, want 0", m.X())
	}
	m.SetX(5)
	m.SetFile(diff.File{}, false)
	if m.X() != 0 {
		t.Errorf("empty file: X = %d", m.X())
	}
}

func TestDrawOffsets(t *testing.T) {
	top := len(ruler) - 20
	m := narrow(t, " "+ruler)
	want := func(x int) string {
		switch {
		case x == 0:
			return ruler[:19] + "…"
		case x == top:
			return "…" + ruler[x+1:]
		}
		return "…" + ruler[x+1:x+19] + "…"
	}
	for _, x := range []int{0, 1, 8, top} {
		if got := codeAt(t, m, 0, x); got != want(x) {
			t.Errorf("x=%d: got %q want %q", x, got, want(x))
		}
	}
	if got := codeAt(t, m, 0, 8); got != "…9abcdefghijklmnopq…" {
		t.Errorf("x=8: got %q", got)
	}
}

func TestDrawTabs(t *testing.T) {
	m := narrow(t, " x\ty"+strings.Repeat(" ", 30)+"z", " \t\tindented"+strings.Repeat(".", 30))
	// "x   y": the tab spans columns 1 to 3.
	if got := codeAt(t, m, 0, 2); !strings.HasPrefix(got, "… y ") {
		t.Errorf("tab cut: got %q", got)
	}
	if got := codeAt(t, m, 0, 3); !strings.HasPrefix(got, "…y ") {
		t.Errorf("tab cut before the next text: got %q", got)
	}
	if got := codeAt(t, m, 1, 2); !strings.HasPrefix(got, "      indented") {
		t.Errorf("blank hidden: got %q", got)
	}
	if got := codeAt(t, m, 1, 8); !strings.HasPrefix(got, "indented") {
		t.Errorf("blank hidden by a full indent: got %q", got)
	}
}

func TestDrawWide(t *testing.T) {
	dots := strings.Repeat(".", 30)
	m := narrow(t, " 日本語abc"+dots, " a😀b"+dots, " xéy"+dots)
	cases := []struct {
		line, x int
		prefix  string
	}{
		{0, 1, "…本語abc.."},
		{0, 2, "… 語abc.."},
		{0, 3, "…語abc.."},
		{1, 2, "…b.."},
		{1, 1, "… b.."},
		{2, 1, "…y.."},
		{2, 2, "….."},
	}
	for _, c := range cases {
		got := codeAt(t, m, c.line, c.x)
		if !strings.HasPrefix(got, c.prefix) || text.Width(got) != 20 {
			t.Errorf("line %d x=%d: got %q want prefix %q (width %d)", c.line, c.x, got, c.prefix, text.Width(got))
		}
	}
}

func TestDrawEmptyAndShortLines(t *testing.T) {
	m := narrow(t, " "+ruler, " ", " ab", " é", "    ")
	for _, x := range []int{1, 8, 40} {
		for i := 1; i <= 4; i++ {
			if x == 1 && i > 1 {
				continue
			}
			if got := codeAt(t, m, i, x); strings.TrimSpace(strings.TrimPrefix(got, "…")) != "" || text.Width(got) != 20 {
				t.Errorf("line %d x=%d: got %q, want only blanks", i, x, got)
			}
		}
	}
	for _, x := range []int{8, 40} {
		for i := 2; i <= 3; i++ {
			codeAt(t, m, i, x)
			if got := ansi.Strip(m.drawLine(i, 0))[m.gutter:]; !strings.HasPrefix(got, "…") {
				t.Errorf("line %d x=%d: a hidden text shows no ellipsis: %q", i, x, got)
			}
		}
		for _, i := range []int{1, 4} {
			codeAt(t, m, i, x)
			if strings.Contains(m.drawLine(i, 0), "…") {
				t.Errorf("line %d x=%d: a line with no text shows an ellipsis", i, x)
			}
		}
	}
	if got := codeAt(t, m, 2, 0); !strings.HasPrefix(got, "ab ") {
		t.Errorf("x=0: got %q", got)
	}
}

func TestMaxXCountsShownRowsOnly(t *testing.T) {
	lines := []string{" " + ruler}
	for range 12 {
		lines = append(lines, " c")
	}
	lines = append(lines, "+added", " c")
	m := newModel(t, 31, 30, fileOf(lines...))
	m.SetFullFile(false, 1)
	if m.SetX(5) || m.X() != 0 {
		t.Errorf("hunk form: moved to %d although the long line is folded", m.X())
	}
	m.SetFullFile(true, 1)
	if !m.SetX(5) {
		t.Fatal("full form: the long line does not allow a move")
	}
	m.SetFullFile(false, 1)
	if m.X() != 0 {
		t.Errorf("hunk form: offset %d stays after the long line is folded", m.X())
	}
}

func TestOffsetKeepsGutterAndCards(t *testing.T) {
	f := load(t, "modified")
	m := newModel(t, 60, 24, f)
	o, n := goSpans(f)
	m.SetHighlight(o, n)
	m.SetCards([]Card{draft("a", 3, 5, "Return the error. Do not log it here."), draft("b", 9, 11, "Second.")})
	before := strings.Split(check(t, m), "\n")
	if !m.SetX(8) {
		t.Fatal("the file has no line wider than the text area")
	}
	after := strings.Split(check(t, m), "\n")
	cards, codes := 0, 0
	for y := range before {
		s := ansi.Strip(before[y])
		if strings.ContainsAny(s, "│╭╰") {
			cards++
			if before[y] != after[y] {
				t.Errorf("row %d: card row changed", y)
			}
			continue
		}
		codes++
		if a, b := styled(ansi.Truncate(before[y], m.gutter, "")), styled(ansi.Truncate(after[y], m.gutter, "")); !slices.Equal(a, b) {
			t.Errorf("row %d: gutter changed", y)
		}
	}
	if cards == 0 || codes == 0 {
		t.Errorf("view has %d card rows and %d code rows", cards, codes)
	}
}

type cellStyle struct {
	r     rune
	state string
}

// styled lists each shown character with the escape codes that are active on it.
func styled(s string) []cellStyle {
	var out []cellStyle
	state := ""
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			j := i + 2
			for j < len(s) && (s[j] < '@' || s[j] > '~') {
				j++
			}
			seq := s[i : j+1]
			if seq == "\x1b[m" || seq == "\x1b[0m" {
				state = ""
			} else {
				state += seq
			}
			i = j + 1
			continue
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		out = append(out, cellStyle{r, state})
		i += w
	}
	return out
}

func wordStyles(cells []cellStyle, word string) []string {
	rs := []rune(word)
	for i := 0; i+len(rs) <= len(cells); i++ {
		ok := true
		for k, r := range rs {
			if cells[i+k].r != r {
				ok = false
				break
			}
		}
		if ok {
			var out []string
			for k := range rs {
				out = append(out, cells[i+k].state)
			}
			return out
		}
	}
	return nil
}

func TestOffsetKeepsStylesOnText(t *testing.T) {
	line := "\tif value := compute(\"hello world\", 1); value != nil { return nil } // hello again and again and again and again"
	f := fileOf(" first", "+"+line, "-"+line, " last")
	m := newModel(t, 60, 10, f)
	o, n := goSpans(f)
	m.SetHighlight(o, n)
	m.SetSearch("hello")
	words := []string{"hello", "return", "compute", "value"}
	for _, i := range []int{1, 2} {
		for _, fl := range []uint8{0, fMarker | fCursorBg | fMatchCurrent, fSelected, fMarker | fCursorIdle} {
			m.SetX(0)
			base := styled(m.drawLine(i, fl))
			m.SetX(8)
			moved := styled(m.drawLine(i, fl))
			seen := 0
			for _, w := range words {
				a, b := wordStyles(base, w), wordStyles(moved, w)
				if a == nil || b == nil {
					continue
				}
				seen++
				if !slices.Equal(a, b) {
					t.Errorf("line %d flags %d: styles of %q differ:\n%q\n%q", i, fl, w, a, b)
				}
			}
			if seen < 3 {
				t.Errorf("line %d: only %d words visible at both offsets", i, seen)
			}
		}
	}
	m.SetX(8)
	row := styled(m.drawLine(1, 0))
	hello, other := wordStyles(row, "hello"), wordStyles(row, "value")
	if hello == nil || slices.Equal(hello, wordStyles(styled(strings.Replace(m.drawLine(1, 0), "hello", "hxllo", 1)), "hxllo")) || other == nil {
		t.Error("the match has no own style")
	}
}

func TestSearchChangesOffsetOnlyWhenNeeded(t *testing.T) {
	far := " " + strings.Repeat("a", 60) + "needle" + strings.Repeat("b", 40)
	near := " xx needle " + strings.Repeat("c", 80)
	m := newModel(t, 50, 10, fileOf(" start", far, near, near, far))
	if m.SetSearch("needle") != 4 {
		t.Fatal("matches")
	}
	visible := func() bool { return strings.Contains(plain(t, m), "needle") }
	if m.X() == 0 || !visible() {
		t.Fatalf("a match outside the view must scroll: X = %d\n%s", m.X(), plain(t, m))
	}
	if x := m.X(); x > 60 || x < 60-8-1 {
		t.Errorf("X = %d, want some context before column 60", x)
	}
	m.Handle(keys.NextMatch)
	if cur(m) != 2 || m.X() != 0 || !visible() {
		t.Errorf("next match on the left: line %d, X = %d", cur(m), m.X())
	}
	m.SetX(2)
	m.Handle(keys.Up)
	m.Handle(keys.Down)
	if m.X() != 2 {
		t.Errorf("a motion key changed X to %d", m.X())
	}
	m.Handle(keys.NextMatch)
	if cur(m) != 3 || m.X() != 2 {
		t.Errorf("a visible match moved X to %d (line %d)", m.X(), cur(m))
	}
	m.Handle(keys.PreviousMatch)
	if cur(m) != 2 || m.X() != 2 {
		t.Errorf("a visible match moved X to %d (line %d)", m.X(), cur(m))
	}
	m.Handle(keys.PreviousMatch)
	if cur(m) != 1 || m.X() == 2 || !visible() {
		t.Errorf("previous match: line %d, X = %d", cur(m), m.X())
	}
}

func TestPaintWithOffset(t *testing.T) {
	f := fileOf(" a"+strings.Repeat("x", 80), " 日本語"+strings.Repeat("日", 30)+"\tz", "-c"+strings.Repeat("y", 70), "+d😀"+strings.Repeat("é", 60), "@@ gap", " e", " "+strings.Repeat("z", 90), " ")
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		for _, dark := range []bool{true, false} {
			m := New(theme.New("github", dark, profile))
			m.setContentSize(40, 30)
			m.SetFile(f, false)
			o, n := goSpans(f)
			m.SetHighlight(o, n)
			m.SetCards([]Card{draft("a", 3, 3, "Body."), {ID: "b", Start: 6, End: 6, State: review.Sent, Body: "x"}})
			m.SetSearch("x")
			for _, x := range []int{0, 1, 2, 8, 1 << 20} {
				m.SetX(x)
				for _, focused := range []bool{true, false} {
					m.SetFocused(focused)
					if bad := themetest.Unpainted(check(t, m)); len(bad) != 0 {
						t.Errorf("dark=%v profile=%v x=%d focused=%v: unpainted cells:\n%s", dark, profile, m.X(), focused, strings.Join(bad, "\n"))
					}
				}
			}
		}
	}
}

func TestOffsetSweepKeepsWidth(t *testing.T) {
	var ls []string
	for _, c := range oddCases {
		ls = append(ls, "+"+c)
	}
	for _, needle := range []string{"", "a", "👩"} {
		for tab := 1; tab <= 8; tab += 3 {
			for w := 8; w < 40; w += 3 {
				m := newModel(t, w, 40, fileOf(ls...))
				m.SetTabWidth(tab)
				m.SetSearch(needle)
				for x := 0; x < 120; x++ {
					m.SetX(x)
					for i, l := range m.file.Lines {
						for _, fl := range []uint8{0, fMarker | fCursorBg | fMatchCurrent} {
							row := m.drawLine(i, fl)
							if !utf8.ValidString(row) || text.Width(row) != m.width {
								t.Fatalf("needle=%q tab=%d w=%d x=%d line %q: width %d: %q", needle, tab, w, m.X(), l.Text, text.Width(row), ansi.Strip(row))
							}
						}
					}
				}
			}
		}
	}
}

func TestOffsetAsciiOracle(t *testing.T) {
	for w := 14; w < 30; w++ {
		m := newModel(t, w, 5, fileOf(" "+ruler, "+  indent"+ruler))
		tw := m.textArea()
		for x := 0; x < len(ruler); x++ {
			if !m.SetX(x) && m.X() != x {
				break
			}
			for i := 0; i < 2; i++ {
				d := m.display(i)
				got := ansi.Strip(m.drawLine(i, 0))[m.gutter:]
				want, lead := "", 0
				if len(d) > x {
					start := x
					if strings.TrimLeft(d[:x], " ") != "" {
						want, start, lead = "…", x+1, 1
					}
					rest := d[start:]
					if len(rest) > tw-lead {
						rest = rest[:tw-lead-1] + "…"
					}
					want += rest
				}
				want += spaces(tw - text.Width(want))
				if got != want {
					t.Fatalf("w=%d x=%d line %d: got %q want %q", w, m.X(), i, got, want)
				}
			}
		}
	}
}

func TestSpeedHeldScrollX(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector slows the code")
	}
	if testing.Short() {
		t.Skip("timing")
	}
	m := bigModel(t)
	m.setContentSize(80, 50)
	m.View()
	var times []time.Duration
	for range 100 {
		s := time.Now()
		if !m.ScrollX(8) {
			m.SetX(0)
		}
		m.View()
		times = append(times, time.Since(s))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(5*time.Millisecond)
	t.Logf("ScrollX + View: median %v, worst %v (limit %v)", med, slices.Max(times), limit)
	if med > limit {
		t.Errorf("held scroll too slow: %v", med)
	}
}

func BenchmarkScrollXAndView(b *testing.B) {
	m := bigModel(b)
	m.View()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !m.ScrollX(8) {
			m.SetX(0)
		}
		m.View()
	}
}

func longFile() diff.File {
	long := "\tfunc veryLongName(argumentOne string, argumentTwo int, argumentThree []byte) (resultOne string, resultTwo error) { return \"\", nil } // a trailing comment that runs on"
	return fileOf(" package long", " ", " "+long, "-"+long, "+"+long+" and on", " \t\tshort", " "+strings.Repeat("0123456789", 20), "+\t// 日本語のコメント "+strings.Repeat("日本", 40), " end")
}

func TestGoldenOffset(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
	}{
		{"x8", func(m *Model) {
			m.SetFile(longFile(), false)
			m.SetX(8)
		}},
		{"xmax", func(m *Model) {
			m.SetFile(longFile(), false)
			m.ScrollX(1 << 20)
		}},
		{"xodd", func(m *Model) {
			m.SetFile(parse(t, oddDiff), false)
			m.SetX(8)
		}},
		{"xodd-max", func(m *Model) {
			m.SetFile(parse(t, oddDiff), false)
			m.ScrollX(1 << 20)
		}},
		{"xcards", func(m *Model) {
			m.SetFile(longFile(), false)
			m.SetCards([]Card{draft("a", 2, 3, "Return the error. Do not log it here."), draft("b", 5, 6, "Second card.")})
			m.SetX(8)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { goldenSizes(t, c.name, c.setup) })
	}
}

func TestOffsetClampsAfterAStageInTheHunkForm(t *testing.T) {
	m := newModel(t, 31, 30, fileOf(" c", "+"+ruler, " c", " c", " c", " c", " c", " c", " c", " c", "+tail", " c"))
	m.SetFullFile(false, 1)
	if !m.SetX(40) || m.X() != 40 {
		t.Fatalf("the long change does not allow a move: x=%d", m.X())
	}
	m.SetFile(fileOf(" c", "+"+ruler[:30], " c", " c", " c", " c", " c", " c", " c", " c", "+tail", " c"), true)
	if want := 30 - m.textArea(); m.X() != want {
		t.Errorf("x=%d after the shown rows got shorter, want %d", m.X(), want)
	}
	m.SetFile(fileOf(" c", " c", " c", " c", " c", " c", " c", " c", " c", "+tail", " c"), true)
	if m.X() != 0 {
		t.Errorf("x=%d after the long change left the view, want 0", m.X())
	}
}
