package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/ui/text"
)

// wrapModel returns a model with wrap on and a text area of tw cells.
func wrapModel(t testing.TB, tw, h int, f diff.File) *Model {
	t.Helper()
	m := newModel(t, 0, h, f)
	m.SetWrap(true)
	m.setContentSize(m.gutter+tw, h)
	return m
}

// refRows is a slow reference: it breaks d by clusters with the rule of the design.
func refRows(d string, tw int) (rows []string, ind int) {
	lead := len(d) - len(strings.TrimLeft(d, " "))
	ind = min(lead, tw/2)
	capRow, w, cur := tw, 0, ""
	for rest := d; rest != ""; {
		c, cw := nextCluster(rest)
		rest = rest[len(c):]
		if w+cw > capRow && w > 0 {
			rows = append(rows, cur)
			cur, w, capRow = "", 0, tw-ind
		}
		cur += c
		w += cw
	}
	return append(rows, cur), ind
}

func layoutRows(m *Model, i int) []string {
	l := m.layout(i)
	d := m.display(i)
	var out []string
	for k := 0; k < l.rows; k++ {
		a, b := l.rowRange(k)
		out = append(out, d[a:b])
	}
	return out
}

func checkLayout(t *testing.T, tag string, m *Model, i int) {
	t.Helper()
	d := m.display(i)
	tw := m.textArea()
	want, ind := refRows(d, tw)
	got := layoutRows(m, i)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%s: rows %q, want %q", tag, got, want)
	}
	l := m.layout(i)
	if l.ind != ind {
		t.Fatalf("%s: indent %d, want %d", tag, l.ind, ind)
	}
	if strings.Join(got, "") != d {
		t.Fatalf("%s: rows do not join to the text", tag)
	}
	for k, r := range got {
		capRow := tw
		if k > 0 {
			capRow = tw - l.ind
		}
		if c, _ := nextCluster(r); text.Width(r) > capRow && !(capRow < 2 && c == r) {
			t.Fatalf("%s: row %d %q wider than %d", tag, k, r, capRow)
		}
		if l.rowOfByte(len(d)-len(strings.Join(got[k:], ""))) != k && r != "" {
			t.Fatalf("%s: rowOfByte of the start of row %d is wrong", tag, k)
		}
	}
	if l.height() != len(want) && !l.extra {
		t.Fatalf("%s: height %d, want %d", tag, l.height(), len(want))
	}
}

func TestWrapLayoutASCIILengths(t *testing.T) {
	for tw := 1; tw <= 12; tw++ {
		for _, ind := range []int{0, 1, 3, 20} {
			for _, n := range []int{0, tw - 1, tw, tw + 1, 2 * tw, 2*tw + 1, 3 * tw, 5*tw + 2} {
				if n < 0 {
					continue
				}
				d := spaces(min(ind, n)) + strings.Repeat("x", max(n-ind, 0))
				m := wrapModel(t, tw, 5, fileOf(" "+d))
				checkLayout(t, fmt.Sprintf("tw=%d ind=%d n=%d", tw, ind, n), m, 0)
				if !m.layout(0).ascii {
					t.Fatalf("an ASCII line has no arithmetic layout")
				}
			}
		}
	}
}

func TestWrapLayoutIndentLimit(t *testing.T) {
	m := wrapModel(t, 10, 5, fileOf(" "+spaces(8)+"abcdefghijklmnop"))
	l := m.layout(0)
	if l.ind != 5 {
		t.Fatalf("indent %d, want 5", l.ind)
	}
	got := layoutRows(m, 0)
	want := []string{spaces(8) + "ab", "cdefg", "hijkl", "mnop"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("rows %q, want %q", got, want)
	}
	m = wrapModel(t, 10, 5, fileOf(" "+spaces(3)+"abcdefghijklmnop"))
	if l := m.layout(0); l.ind != 3 || l.height() != 3 {
		t.Fatalf("indent %d height %d, want 3 and 3", l.ind, l.height())
	}
}

func TestWrapLayoutTabs(t *testing.T) {
	m := wrapModel(t, 8, 5, fileOf(" \t\tabcdefghijkl"))
	if d := m.display(0); d != "        abcdefghijkl" {
		t.Fatalf("display %q", d)
	}
	checkLayout(t, "tabs", m, 0)
	if l := m.layout(0); l.ind != 4 {
		t.Fatalf("indent %d, want 4 (half of 8)", l.ind)
	}
}

func TestWrapLayoutWideAndCombining(t *testing.T) {
	cases := map[string]string{
		"cjk at the end of a row": "abcd日本語日本語",
		"combining":               "ééééééé",
		"emoji":                   "a👨‍👩‍👧b👨‍👩‍👧c😀d",
		"mixed":                   "  é日ẍy😀  z",
		"only wide":               "日日日日日日日日",
	}
	for name, d := range cases {
		for tw := 2; tw <= 9; tw++ {
			m := wrapModel(t, tw, 5, fileOf(" "+d))
			checkLayout(t, fmt.Sprintf("%s tw=%d", name, tw), m, 0)
		}
	}
	m := wrapModel(t, 5, 5, fileOf(" abcd日本"))
	got := layoutRows(m, 0)
	if strings.Join(got, "|") != "abcd|日本" {
		t.Fatalf("a wide cluster at the end of a row: %q", got)
	}
}

func TestWrapLayoutEmptyAndBlank(t *testing.T) {
	m := wrapModel(t, 6, 5, fileOf(" ", " "+spaces(20), "+x"))
	if h := m.layout(0).height(); h != 1 {
		t.Fatalf("empty line height %d", h)
	}
	checkLayout(t, "blank", m, 1)
	if h := m.layout(1).height(); h != 6 {
		t.Fatalf("blank line height %d, want 6", h)
	}
}

func TestWrapLayoutTinyTextArea(t *testing.T) {
	for tw := 1; tw <= 3; tw++ {
		m := wrapModel(t, tw, 5, fileOf(" "+spaces(5)+"abcdef", " ab日c", " éé"))
		for i := range m.file.Lines {
			checkLayout(t, fmt.Sprint("tw ", tw), m, i)
		}
	}
}

func TestWrapLayoutNarrowerThanGutter(t *testing.T) {
	m := newModel(t, 5, 4, fileOf(" abcdefghij"))
	m.SetWrap(true)
	if h := m.layout(0).height(); h != 1 {
		t.Fatalf("height %d, want 1", h)
	}
	check(t, m)
}

func TestWrapLayoutNoEOLRow(t *testing.T) {
	f := fileOf(" aaaa", " bb", " ")
	for i := range f.Lines {
		f.Lines[i].NoEOL = true
	}
	m := wrapModel(t, 30, 5, f)
	if h := m.layout(1).height(); h != 1 {
		t.Fatalf("a marker that fits: height %d", h)
	}
	m = wrapModel(t, 30, 5, fileOf(" "+strings.Repeat("c", 25)))
	m.file.Lines[0].NoEOL = true
	m.resetText()
	if h := m.layout(0).height(); h != 2 {
		t.Fatalf("a marker that does not fit: height %d, want 2", h)
	}
}

func TestWrapLayoutBudget(t *testing.T) {
	old := maxLayoutBreaks
	maxLayoutBreaks = 40
	defer func() { maxLayoutBreaks = old }()
	var ls []string
	for i := 0; i < 50; i++ {
		ls = append(ls, " é"+strings.Repeat("日", 12))
	}
	m := wrapModel(t, 6, 5, fileOf(ls...))
	for i := range ls {
		checkLayout(t, fmt.Sprint("line ", i), m, i)
		if m.layBudget > maxLayoutBreaks+len(m.layout(i).breaks) {
			t.Fatalf("budget %d over the limit", m.layBudget)
		}
	}
	for i := range ls {
		checkLayout(t, fmt.Sprint("again ", i), m, i)
	}
}

func laidLines(m *Model) int {
	n := 0
	for i := range m.disp {
		if m.disp[i].lay.gen == m.layGen {
			n++
		}
	}
	return n
}

func TestWrapNoLayoutBeforeNeeded(t *testing.T) {
	m := newModel(t, 80, 20, numbered(20000))
	m.SetWrap(true)
	m.setContentSize(70, 20)
	m.setContentSize(60, 25)
	m.SetWrap(false)
	m.SetWrap(true)
	if n := laidLines(m); n > 100 {
		t.Fatalf("%d lines laid out after a resize and a toggle", n)
	}
	m.View()
	m.SetTabWidth(2)
	m.setContentSize(50, 20)
	if n := laidLines(m); n > 100 {
		t.Fatalf("%d lines laid out after a tab change", n)
	}
}
