package diffview

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
)

type cell struct {
	text, bg string
}

// cellsOf returns one cell per screen column of a styled line, with the background SGR in force.
func cellsOf(s string) []cell {
	var out []cell
	bg := ""
	for len(s) > 0 {
		if loc := sgrPattern.FindStringIndex(s); loc != nil && loc[0] == 0 {
			ps := strings.Split(sgrPattern.FindStringSubmatch(s)[1], ";")
			for i := 0; i < len(ps); i++ {
				n, _ := strconv.Atoi(ps[i])
				switch {
				case n == 0 || n == 49:
					bg = ""
				case n == 48 && i+1 < len(ps) && ps[i+1] == "2" && i+4 < len(ps):
					bg = strings.Join(ps[i:i+5], ";")
					i += 4
				case n == 48 && i+2 < len(ps):
					bg = strings.Join(ps[i:i+3], ";")
					i += 2
				case (n == 38) && i+1 < len(ps) && ps[i+1] == "2":
					i += 4
				case n == 38:
					i += 2
				}
			}
			s = s[loc[1]:]
			continue
		}
		end := len(s)
		if loc := sgrPattern.FindStringIndex(s); loc != nil {
			end = loc[0]
		}
		chunk := s[:end]
		s = s[end:]
		for len(chunk) > 0 {
			c, w := nextCluster(chunk)
			chunk = chunk[len(c):]
			out = append(out, cell{c, bg})
			for k := 1; k < w; k++ {
				out = append(out, cell{"", bg})
			}
		}
	}
	return out
}

func rowCells(t *testing.T, m *Model, y int) []cell {
	t.Helper()
	ls := strings.Split(checkFull(t, m), "\n")
	return cellsOf(ls[y])
}

// bgs returns the background of each code cell of the view row y, as a string of letters: S strong, R the given row background, ? other.
func bgs(t *testing.T, m *Model, y int, strong, row color.Color) string {
	t.Helper()
	cs := rowCells(t, m, y)
	var b strings.Builder
	for _, c := range cs[m.gutter : len(cs)-1] {
		switch c.bg {
		case bgSGR(strong):
			b.WriteByte('S')
		case bgSGR(row):
			b.WriteByte('R')
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func strongBG(row theme.Row) color.Color {
	return themeDark().ChangedCode(0, row).GetBackground()
}

func rowBG(row theme.Row, cursor, sel bool) color.Color {
	return themeDark().Background(row, cursor, sel).GetBackground()
}

func pairFile() diff.File {
	return fileOf(" keep", "-foo(bar, baz)", "+foo(bar, qux)", " end")
}

func toSpans(rs [][2]int) []diff.Span {
	var out []diff.Span
	for _, r := range rs {
		out = append(out, diff.Span{Start: r[0], End: r[1]})
	}
	return out
}

func TestMapSpans(t *testing.T) {
	mark := func(d string, rs [][2]int) string {
		var b strings.Builder
		p := 0
		for _, r := range rs {
			b.WriteString(d[p:r[0]] + "[" + d[r[0]:r[1]] + "]")
			p = r[1]
		}
		return b.String() + d[p:]
	}
	tests := []struct {
		name  string
		tab   int
		raw   string
		spans [][2]int
		want  string
	}{
		{"tab at column 0", 4, "\tfoo", [][2]int{{0, 1}}, "[    ]foo"},
		{"tab at column 2", 4, "ab\tc", [][2]int{{2, 3}}, "ab[  ]c"},
		{"tab at column 3 with width 8", 8, "abc\td", [][2]int{{3, 4}}, "abc[     ]d"},
		{"text and tab", 4, "a\tb", [][2]int{{0, 2}}, "[a   ]b"},
		{"tab before the span", 4, "\t\tx", [][2]int{{2, 3}}, "        [x]"},
		{"sanitized byte", 4, "a\xffb", [][2]int{{1, 2}}, "a[\ufffd]b"},
		{"sanitized control", 4, "a\x01b\x02c", [][2]int{{3, 4}}, "a?b[?]c"},
		{"multi-byte", 4, "café au", [][2]int{{3, 5}}, "caf[é] au"},
		{"wide then tab", 4, "日\tx", [][2]int{{3, 4}}, "日[  ]x"},
		{"wide span then tab", 4, "日本\tx", [][2]int{{0, 6}}, "[日本]    x"},
		{"combining", 4, "éa", [][2]int{{0, 3}}, "[é]a"},
		{"zwj cluster before tab", 4, "x 👨\u200d👩\u200d👧\ty", [][2]int{{16, 20}}, "x [👨\u200d👩\u200d👧]    y"},
		{"span starts inside a mark cluster", 4, "e\u0301te", [][2]int{{1, 3}}, "[e\u0301]te"},
		{"span ends inside a cluster", 4, "ae\u0301t", [][2]int{{0, 2}}, "[ae\u0301]t"},
		{"two spans in one cluster merge", 4, "e\u0301\u0301t", [][2]int{{1, 3}, {3, 5}}, "[e\u0301\u0301]t"},
		{"two spans", 4, "a\tb\tc", [][2]int{{0, 1}, {3, 4}}, "[a]   b[   ]c"},
		{"no spans", 4, "a\tb", nil, "a   b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newModel(t, 40, 5, fileOf("-"+tt.raw))
			m.SetTabWidth(tt.tab)
			got := m.mapSpans(0, toSpans(tt.spans))
			if s := mark(m.display(0), got); s != tt.want {
				t.Errorf("got %q, want %q", s, tt.want)
			}
		})
	}
	t.Run("invalid spans", func(t *testing.T) {
		m := newModel(t, 40, 5, fileOf("-abc"))
		for _, sp := range [][][2]int{{{2, 9}}, {{2, 3}, {1, 2}}, {{-1, 1}}} {
			func() {
				defer func() {
					if recover() != nil {
						t.Errorf("%v: panic", sp)
					}
				}()
				if got := m.mapSpans(0, toSpans(sp)); got != nil {
					t.Errorf("%v: got %v, want nil", sp, got)
				}
			}()
		}
	})
}

func TestChangedCells(t *testing.T) {
	m := newModel(t, 40, 6, pairFile())
	strongR, strongA := strongBG(theme.RowRemoved), strongBG(theme.RowAdded)
	if bgSGR(strongR) == bgSGR(rowBG(theme.RowRemoved, false, false)) {
		t.Fatal("the strong background equals the row background")
	}
	// The cursor is on the removed line: the cursor background shows only outside the changed part.
	got := bgs(t, m, 1, strongR, rowBG(theme.RowRemoved, true, false))
	if want := "RRRRRRRRRSSSRRRRRRRRRRRRRRRRRR"[:len(got)]; got != want {
		t.Errorf("cursor row: %q, want %q", got, want)
	}
	if got, want := bgs(t, m, 2, strongA, rowBG(theme.RowAdded, false, false)), "RRRRRRRRRSSSRRRRRRRRRRRRRRRRRR"; got != want[:len(got)] {
		t.Errorf("idle added row: %q, want %q", got, want)
	}
	if got := bgs(t, m, 0, strongA, rowBG(theme.RowPlain, false, false)); strings.ContainsAny(got, "S?") {
		t.Errorf("context row: %q", got)
	}
	// The text of the changed part is the changed word.
	cs := rowCells(t, m, 2)
	var s strings.Builder
	for _, c := range cs {
		if c.bg == bgSGR(strongA) {
			s.WriteString(c.text)
		}
	}
	if s.String() != "qux" {
		t.Errorf("strong cells hold %q, want qux", s.String())
	}
}

func TestChangedSameInEveryState(t *testing.T) {
	strongR := strongBG(theme.RowRemoved)
	states := map[string]func(m *Model){
		"cursor":     func(m *Model) {},
		"selection":  func(m *Model) { m.Handle(keys.Select); m.Handle(keys.Down) },
		"idle":       func(m *Model) { m.SetFocused(false) },
		"not on row": func(m *Model) { m.Handle(keys.Down); m.Handle(keys.Down) },
	}
	var first []cell
	for name, setup := range states {
		m := newModel(t, 40, 6, pairFile())
		setup(m)
		cs := rowCells(t, m, 1)
		var strong []cell
		for i, c := range cs {
			if c.bg == bgSGR(strongR) {
				strong = append(strong, cell{fmt.Sprint(i, c.text), c.bg})
			}
		}
		if len(strong) != 3 {
			t.Errorf("%s: %d strong cells, want 3", name, len(strong))
		}
		if first == nil {
			first = strong
		} else if fmt.Sprint(first) != fmt.Sprint(strong) {
			t.Errorf("%s: strong cells %v differ from %v", name, strong, first)
		}
	}
}

func TestChangedUnderSearchMatch(t *testing.T) {
	m := newModel(t, 40, 6, pairFile())
	m.SetSearch("ar, q")
	strongA := strongBG(theme.RowAdded)
	matchBG := bgSGR(m.th.MatchCurrent.GetBackground())
	cs := rowCells(t, m, 2)
	text := ""
	for _, c := range cs[m.gutter:] {
		switch c.bg {
		case matchBG:
			text += "M"
		case bgSGR(strongA):
			text += "S"
		default:
			text += "."
		}
	}
	if !strings.HasPrefix(text, ".....MMMMM") {
		t.Errorf("match must show on top of the changed part: %q", text)
	}
	if strings.Count(text, "M") != 5 || strings.Count(text, "S") != 2 {
		t.Errorf("match cells: %q", text)
	}
}

func TestChangedTab(t *testing.T) {
	m := newModel(t, 40, 6, fileOf("-\tfoo()", "+\t\tfoo()"))
	strongA := strongBG(theme.RowAdded)
	got := bgs(t, m, 1, strongA, rowBG(theme.RowAdded, false, false))
	if !strings.HasPrefix(got, "RRRRSSSSRRR") {
		t.Errorf("added tab must show as 4 strong cells: %q", got)
	}
	if got := bgs(t, m, 0, strongBG(theme.RowRemoved), rowBG(theme.RowRemoved, true, false)); strings.Contains(got, "S") {
		t.Errorf("removed line has no change: %q", got)
	}
	m.SetTabWidth(8)
	got = bgs(t, m, 1, strongA, rowBG(theme.RowAdded, false, false))
	if !strings.HasPrefix(got, "RRRRRRRRSSSSSSSSRRR") {
		t.Errorf("tab width 8: %q", got)
	}
}

func TestChangedWrapAcrossRows(t *testing.T) {
	m := newModel(t, 20, 8, fileOf("-aaaaaaaa bbbbbbbb cccccccc", "+aaaaaaaa BBBBBBBBBBBB cccccccc"))
	m.SetWrap(true)
	strongA := strongBG(theme.RowAdded)
	var rows []string
	total := 0
	ls := strings.Split(checkFull(t, m), "\n")
	for y := range ls {
		cs := cellsOf(ls[y])
		var s strings.Builder
		for _, c := range cs[m.gutter : len(cs)-1] {
			if c.bg == bgSGR(strongA) {
				s.WriteString(c.text)
			}
		}
		if s.Len() > 0 {
			rows = append(rows, s.String())
		}
		total += s.Len()
	}
	if total != 12 || len(rows) < 2 {
		t.Errorf("the changed part must show on two rows, 12 cells in all: %q", rows)
	}
	if strings.Join(rows, "") != "BBBBBBBBBBBB" {
		t.Errorf("strong text %q", rows)
	}
}

func TestChangedHorizontalScroll(t *testing.T) {
	m := newModel(t, 30, 6, fileOf("-aaaaaaaa bbbbbbbb cccccccc dddddddd", "+aaaaaaaa BBBBBBBB cccccccc dddddddd"))
	strongA := strongBG(theme.RowAdded)
	strongText := func() string {
		cs := rowCells(t, m, 1)
		var s strings.Builder
		for _, c := range cs[m.gutter : len(cs)-1] {
			if c.bg == bgSGR(strongA) {
				s.WriteString(c.text)
			}
		}
		return s.String()
	}
	if got := strongText(); got != "BBBBBBBB" {
		t.Errorf("x=0: %q", got)
	}
	m.SetX(12)
	if got := strongText(); got != "BBBB" {
		t.Errorf("cut on the left (x=12): %q", got)
	}
	m.SetX(0)
	m.setContentSize(24, 6)
	if got := strongText(); got != "BBB" {
		t.Errorf("cut on the right: %q", got)
	}
	m.SetX(10)
	if got := strongText(); got != "BBBBBB" {
		t.Errorf("cut on both sides: %q", got)
	}
}

func TestChangedWideCluster(t *testing.T) {
	m := newModel(t, 30, 6, fileOf("-名前 = 山田 x", "+名前 = 田中 x"))
	strongA := strongBG(theme.RowAdded)
	cs := rowCells(t, m, 1)
	var s strings.Builder
	for _, c := range cs[m.gutter:] {
		if c.bg == bgSGR(strongA) {
			s.WriteString(c.text)
		}
	}
	if s.String() != "中" {
		t.Errorf("strong text %q", s.String())
	}
	m.SetX(8)
	for x := 6; x < 14; x++ {
		m.SetX(x)
		checkFull(t, m)
	}
}

func strongOf(t *testing.T, m *Model, y int, row theme.Row) string {
	t.Helper()
	strong := bgSGR(strongBG(row))
	var s strings.Builder
	cs := rowCells(t, m, y)
	for _, c := range cs[m.gutter : len(cs)-1] {
		if c.bg == strong {
			s.WriteString(c.text)
		}
	}
	return s.String()
}

func TestChangedSplitCluster(t *testing.T) {
	tests := []struct {
		name, old, new, wantOld, wantNew string
	}{
		{"zwj emoji before a tab", "x 👨\u200d👩\u200d👧\ty", "x 👨\u200d👩\u200d👦\ty", "👨\u200d👩\u200d👧", "👨\u200d👩\u200d👦"},
		{"combining accent", "e\u0301te", "e\u0300te", "e\u0301", "e\u0300"},
		{"mark after a control character", "a\x01\u0301b", "a\x01\u0300b", "?\u0301", "?\u0300"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newModel(t, 40, 6, fileOf("-"+tt.old, "+"+tt.new))
			if got := strongOf(t, m, 0, theme.RowRemoved); got != tt.wantOld {
				t.Errorf("removed line: strong text %q, want %q", got, tt.wantOld)
			}
			if got := strongOf(t, m, 1, theme.RowAdded); got != tt.wantNew {
				t.Errorf("added line: strong text %q, want %q", got, tt.wantNew)
			}
		})
	}
}

func TestChangedUnpaintedTheme(t *testing.T) {
	f := pairFile()
	un := theme.New("github", true, colorprofile.ANSI)
	if un.HasChanged() {
		t.Fatal("the unpainted theme has a changed style")
	}
	m := New(un)
	m.setContentSize(40, 6)
	m.SetFile(f, false)
	calls := 0
	old := changesOf
	changesOf = func(f *diff.File, h diff.Hunk) [][]diff.Span { calls++; return old(f, h) }
	defer func() { changesOf = old }()
	m.View()
	if calls != 0 {
		t.Errorf("the unpainted theme computed %d hunks", calls)
	}
	if strings.Contains(ansi.Strip(m.View()), "\x1b") {
		t.Error("escape in stripped output")
	}
}

func TestChangedPureBlocks(t *testing.T) {
	m := newModel(t, 40, 6, fileOf(" a", "+new line one", "+new line two", " b", "-gone one", "-gone two"))
	for y := 0; y < 6; y++ {
		for _, c := range rowCells(t, m, y) {
			if c.bg == bgSGR(strongBG(theme.RowAdded)) || c.bg == bgSGR(strongBG(theme.RowRemoved)) {
				t.Fatalf("row %d has a strong cell", y)
			}
		}
	}
}

func TestChangedAfterThemeAndTab(t *testing.T) {
	m := newModel(t, 40, 6, fileOf("-\tfoo(a)", "+\tfoo(b)"))
	strongA := strongBG(theme.RowAdded)
	before := bgs(t, m, 1, strongA, rowBG(theme.RowAdded, false, false))
	m.SetTabWidth(2)
	after := bgs(t, m, 1, strongA, rowBG(theme.RowAdded, false, false))
	if before == after || strings.Count(before, "S") != 1 || strings.Count(after, "S") != 1 {
		t.Errorf("tab width: %q then %q", before, after)
	}
	m.SetTheme(theme.New("github", false, colorprofile.TrueColor))
	light := theme.New("github", false, colorprofile.TrueColor)
	cs := rowCells(t, m, 1)
	want := bgSGR(light.ChangedCode(0, theme.RowAdded).GetBackground())
	n := 0
	for _, c := range cs {
		if c.bg == want {
			n++
		}
	}
	if n != 1 {
		t.Errorf("light theme: %d strong cells", n)
	}
	m.SetTheme(theme.New("github", true, colorprofile.ANSI))
	for _, c := range rowCells(t, m, 1) {
		if c.bg == want || c.bg == bgSGR(strongA) {
			t.Fatal("the unpainted theme keeps a strong cell")
		}
	}
}

func hunkFile(n int) diff.File {
	var ls []string
	for i := 0; i < n; i++ {
		ls = append(ls, fmt.Sprintf(" context %d", i),
			fmt.Sprintf("-\tcall(arg%d, value)", i), fmt.Sprintf("+\tcall(arg%d, other)", i))
	}
	return fileOf(ls...)
}

func TestChangedLazy(t *testing.T) {
	calls := map[diff.Hunk]int{}
	old := changesOf
	changesOf = func(f *diff.File, h diff.Hunk) [][]diff.Span { calls[h]++; return old(f, h) }
	defer func() { changesOf = old }()
	m := newModel(t, 60, 12, hunkFile(1000))
	m.SetHighlight(goSpans(hunkFile(1000)))
	if len(calls) != 0 {
		t.Fatalf("SetFile computed %d hunks", len(calls))
	}
	m.View()
	m.View()
	if len(calls) == 0 || len(calls) > 6 {
		t.Errorf("first view computed %d hunks", len(calls))
	}
	m.Handle(keys.Down)
	m.Handle(keys.Up)
	m.SetFocused(false)
	m.View()
	for h, n := range calls {
		if n != 1 {
			t.Errorf("hunk %v computed %d times", h, n)
		}
	}
	m.Handle(keys.Bottom)
	m.View()
	if len(calls) > 12 {
		t.Errorf("%d hunks computed after a jump to the end", len(calls))
	}
}

func TestChangedPartialAndSmall(t *testing.T) {
	f := fileOf(" a", "-x := 1", "+x := 2", "@@ gap", "+only added", " b")
	m := newModel(t, 40, 10, f)
	m.SetFullFile(false, 1)
	m.SetWrap(true)
	checkFull(t, m)
	m.SetWrap(false)
	checkFull(t, m)
	m2 := New(themeDark())
	m2.setContentSize(40, 5)
	m2.SetFile(diff.File{Binary: true}, false)
	checkFull(t, m2)
	m3 := newModel(t, 40, 5, fileOf(" a", " b"))
	checkFull(t, m3)
}

func TestSpeedHunksHeldScroll(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("timing")
	}
	f := hunkFile(2000)
	m := newModel(t, 160, 50, f)
	m.SetHighlight(goSpans(f))
	m.View()
	var times []time.Duration
	for i := 0; i < 1500; i++ {
		s := time.Now()
		m.Handle(keys.Down)
		m.View()
		times = append(times, time.Since(s))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(5*time.Millisecond)
	t.Logf("held j over 2000 hunks: median %v (limit %v)", med, limit)
	if med > limit {
		t.Errorf("held scroll too slow: %v", med)
	}
}

func changedGoldenFile() diff.File {
	return fileOf(
		" func (s *Store) Get(key string) (string, error) {",
		"-\tv, ok := s.items[key]",
		"+\tv, ok := s.items[strings.ToLower(key)]",
		" \tif !ok {",
		"-\t\treturn \"\", fmt.Errorf(\"missing %q\", key)",
		"+\t\treturn \"\", fmt.Errorf(\"missing key %q in store\", key)",
		" \t}",
		"-\treturn v, nil",
		"+\treturn strings.TrimSpace(v), nil // trimmed",
		" }",
		"-const limit = 100",
		"+const limit = 250",
	)
}

func TestGoldenChanged(t *testing.T) {
	for _, name := range []string{"github", "opencode"} {
		t.Run(name, func(t *testing.T) {
			f := changedGoldenFile()
			m := New(theme.New(name, true, colorprofile.TrueColor))
			m.setContentSize(80, 24)
			m.SetFocused(true)
			m.SetFile(f, false)
			o, n := goSpans(f)
			m.SetHighlight(o, n)
			testutil.Golden(t, "ansi-changed-"+name+"-80x24", checkFull(t, m))
		})
	}
}
