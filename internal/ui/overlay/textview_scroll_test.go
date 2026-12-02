package overlay

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

const scrollBody = "short\n" +
	"0123456789abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ\n" +
	"\n" +
	"日本語の長い行のテスト日本語の長い行のテスト\n" +
	"\tTab then text, and the word needle at the far end of this line of text\n" +
	"needle near the start"

func scrollView(w, h int) *TextView {
	v := NewTextView(theTheme())
	v.SetSize(w, h)
	v.SetText("title", scrollBody)
	return v
}

func viewRows(t *testing.T, v *TextView, w, h int) []string {
	t.Helper()
	out := v.View()
	checkRect(t, out, w, h)
	return strings.Split(plain(out), "\n")
}

func TestTextViewScrollXLimits(t *testing.T) {
	v := scrollView(20, 8)
	widest := text.Width(v.lines[1])
	for _, l := range v.lines {
		widest = max(widest, text.Width(l))
	}
	want := widest - 20
	if v.X() != 0 || v.ScrollX(-1) {
		t.Error("the start offset must be 0")
	}
	if !v.ScrollX(5) || v.X() != 5 {
		t.Errorf("x=%d", v.X())
	}
	if !v.ScrollX(1000) || v.X() != want {
		t.Errorf("x=%d, want %d", v.X(), want)
	}
	if v.ScrollX(1) || v.SetX(want+3) {
		t.Error("the offset must stop at W - T")
	}
	if !v.SetX(0) || v.SetX(0) {
		t.Error("SetX return values")
	}
	short := NewTextView(theTheme())
	short.SetSize(40, 4)
	short.SetText("", "tiny")
	if short.ScrollX(3) || short.X() != 0 {
		t.Error("a text that fits must not scroll")
	}
}

func TestTextViewScrollXResetAndClamp(t *testing.T) {
	v := scrollView(20, 8)
	v.SetX(10)
	v.SetSize(60, 8)
	if v.X() > v.maxX() {
		t.Errorf("x=%d over %d", v.X(), v.maxX())
	}
	v.SetSize(200, 8)
	if v.X() != 0 {
		t.Errorf("a wide view: x=%d", v.X())
	}
	v.SetSize(20, 8)
	v.SetX(1000)
	v.SetText("t", scrollBody)
	if v.X() != 0 {
		t.Errorf("new text must reset the offset: x=%d", v.X())
	}
	v.SetX(1000)
	v.AppendLines([]string{strings.Repeat("z", 300)})
	if v.X() == 0 {
		t.Error("appended lines must keep the offset")
	}
	if v.maxX() != 300-20 {
		t.Errorf("max after append = %d", v.maxX())
	}
	v.SetTail(strings.Repeat("y", 400))
	if v.maxX() != 400-20 {
		t.Errorf("max with tail = %d", v.maxX())
	}
	v.SetX(1000)
	v.SetTail("")
	if v.X() != 280 {
		t.Errorf("tail removed: x=%d", v.X())
	}
	v.DropFront(100)
	v.Pin("pinned line")
	v.DropFront(1000)
	if v.X() != v.maxX() {
		t.Errorf("DropFront: x=%d max=%d", v.X(), v.maxX())
	}
}

func TestTextViewScrollXDraw(t *testing.T) {
	v := scrollView(20, 8)
	base := v.View()
	v.SetX(0)
	if v.View() != base {
		t.Error("offset 0 changed the view")
	}
	rows := viewRows(t, v, 20, 8)
	if !strings.HasSuffix(rows[2], "…") || strings.Contains(rows[1], "…") && !strings.HasPrefix(rows[1], "title") {
		t.Errorf("offset 0 rows: %q", rows)
	}
	v.SetX(1)
	rows = viewRows(t, v, 20, 8)
	if !strings.HasPrefix(rows[1], "…") || !strings.HasPrefix(rows[2], "…") {
		t.Errorf("x=1: %q", rows[1:3])
	}
	if strings.TrimSpace(rows[3]) != "" {
		t.Errorf("an empty line must stay empty: %q", rows[3])
	}
	v.SetX(8)
	rows = viewRows(t, v, 20, 8)
	if want := "…9abcdefghijklmnopq…"; rows[2] != want {
		t.Errorf("x=8: %q, want %q", rows[2], want)
	}
	if strings.TrimSpace(rows[1]) != "…" {
		t.Errorf("a line shorter than the offset: %q", rows[1])
	}
	v.SetX(1000)
	rows = viewRows(t, v, 20, 8)
	if !strings.HasPrefix(rows[2], "…") || strings.HasSuffix(rows[2], "…") {
		t.Errorf("max offset: %q", rows[2])
	}
	if !strings.HasSuffix(strings.TrimRight(rows[2], " "), "XYZ") {
		t.Errorf("the end of the line is hidden: %q", rows[2])
	}
}

func TestTextViewScrollXWide(t *testing.T) {
	v := scrollView(21, 8)
	for x := 0; x <= v.maxX(); x++ {
		v.SetX(x)
		for _, r := range viewRows(t, v, 21, 8) {
			if strings.ContainsRune(r, '�') {
				t.Fatalf("x=%d: %q", x, r)
			}
		}
	}
	v.SetX(1)
	row := viewRows(t, v, 21, 8)[4]
	if !strings.HasPrefix(row, "…") {
		t.Errorf("wide row at x=1: %q", row)
	}
	v.SetX(2)
	row = viewRows(t, v, 21, 8)[4]
	if !strings.HasPrefix(row, "… 語") {
		t.Errorf("a cut wide character must give a blank and an ellipsis: %q", row)
	}
	v.SetX(3)
	row = viewRows(t, v, 21, 8)[4]
	if !strings.HasPrefix(row, "…語") {
		t.Errorf("x=3: %q", row)
	}
	v.SetX(1)
	row = viewRows(t, v, 21, 8)[4]
	if strings.Count(row, " ") < 1 && text.Width(strings.TrimSpace(row)) > 21 {
		t.Errorf("width: %q", row)
	}
}

func TestTextViewScrollXTabs(t *testing.T) {
	v := scrollView(30, 8)
	v.SetX(4)
	row := viewRows(t, v, 30, 8)[5]
	if !strings.HasPrefix(row, "Tab then text") {
		t.Errorf("only blanks are hidden, so no ellipsis: %q", row)
	}
	v.SetX(6)
	row = viewRows(t, v, 30, 8)[5]
	if !strings.HasPrefix(row, "… then text") || strings.Contains(row, "\t") {
		t.Errorf("the tab must expand on the whole line before the cut: %q", row)
	}
}

func TestTextViewScrollXSearch(t *testing.T) {
	v := scrollView(20, 8)
	if n := v.SetSearch("needle"); n != 2 {
		t.Fatalf("matches: %d", n)
	}
	// Line 4 has its match far to the right; line 5 has it at the start.
	cur := v.matchLines[v.current]
	if cur != 4 || v.X() == 0 {
		t.Fatalf("line %d, x=%d", cur, v.X())
	}
	rows := viewRows(t, v, 20, 8)
	if !strings.Contains(strings.Join(rows, "\n"), "needle") {
		t.Errorf("the match must show: %q", rows)
	}
	x := v.X()
	if !v.Handle(keys.NextMatch) {
		t.Fatal("next")
	}
	if v.matchLines[v.current] != 5 || v.X() >= x {
		t.Errorf("line %d, x %d -> %d", v.matchLines[v.current], x, v.X())
	}
	if !strings.Contains(strings.Join(viewRows(t, v, 20, 8), "\n"), "needle") {
		t.Error("the second match must show")
	}
	// A match that is already visible keeps the offset.
	v.SetX(0)
	v.SetSearch("needle")
	v.Handle(keys.NextMatch)
	if v.matchLines[v.current] != 5 {
		t.Fatalf("line %d", v.matchLines[v.current])
	}
	v.SetX(2)
	v.Handle(keys.NextMatch)
	v.Handle(keys.NextMatch)
	v.SetX(v.X())
	x = v.X()
	v.Handle(keys.NextMatch)
	v.Handle(keys.NextMatch)
	if v.X() != x {
		t.Errorf("offset %d -> %d", x, v.X())
	}
}

func TestTextViewScrollXSearchSpans(t *testing.T) {
	th := theme.Default(true)
	v := scrollView(20, 8)
	v.th = th
	v.SetSearch("needle")
	v.SetX(0)
	for _, x := range []int{0, 3, 20, 40} {
		v.SetX(x)
		got := strings.Join(viewRows(t, v, 20, 8), "\n")
		if strings.Count(got, "needle") > 2 {
			t.Errorf("x=%d: %q", x, got)
		}
	}
	line := v.lines[5]
	cells := viewCells(line, v.spansOf(line))
	var hit string
	for _, c := range cells {
		if c.Tag != 0 {
			hit += c.S
		}
	}
	if hit != "needle" {
		t.Errorf("the span covers %q", hit)
	}
	v.SetX(2)
	mark := themetest.Backgrounds(v.paint(line, v.spansOf(line), v.th.Match))
	if len(mark) < 1 {
		t.Error("no background")
	}
}

func TestTextViewScrollXPainted(t *testing.T) {
	for _, dark := range []bool{true, false} {
		for _, surface := range []theme.Surface{theme.SurfaceBody, theme.SurfaceDialog} {
			th := theme.New("github", dark, colorprofile.TrueColor)
			for _, bare := range []bool{false, true} {
				v := paintView(th, surface, bare, "title")
				v.SetSearch("match")
				for _, w := range []int{1, 2, 5, 20, 40} {
					v.SetSize(w, 12)
					for _, x := range []int{0, 1, 8, 1000} {
						v.SetX(x)
						if bad := themetest.Unpainted(v.View()); len(bad) != 0 {
							t.Fatalf("dark=%v bare=%v w=%d x=%d: unpainted cells:\n%s", dark, bare, w, v.X(), strings.Join(bad, "\n"))
						}
						checkRect(t, v.View(), w, 12)
						if got := ansi.StringWidth(strings.Split(v.View(), "\n")[0]); got != w {
							t.Fatalf("width %d, want %d", got, w)
						}
					}
				}
			}
		}
	}
}

func TestTextViewGoldenScrollX(t *testing.T) {
	for _, x := range []int{1, 8, 1000} {
		v := newView(40, 12)
		v.SetText("commit 1234567", scrollBody+"\n"+message())
		v.SetX(x)
		label := fmt.Sprint(x)
		if x == 1000 {
			label = "max"
		}
		checkRect(t, v.View(), 40, 12)
		testutil.Golden(t, "textview_scrollx_x"+label, plain(v.View())+"\n")
	}
	v := newView(30, 12)
	v.SetText("search", scrollBody)
	v.SetSearch("needle")
	testutil.Golden(t, "textview_scrollx_search", plain(v.View())+"\n")
}

func TestTextViewOffsetZeroMeasuresNothing(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetText("t", scrollBody)
	steps := []struct {
		name string
		do   func()
	}{
		{"SetSize", func() { v.SetSize(20, 8) }},
		{"SetTail", func() { v.SetTail("tail") }},
		{"DropFront", func() { v.DropFront(3) }},
		{"AppendLines", func() { v.AppendLines([]string{"one", "two"}) }},
		{"Pin", func() { v.Pin("pinned") }},
		{"SetTail empty", func() { v.SetTail("") }},
		{"SetX(0)", func() { v.SetX(0) }},
	}
	for _, s := range steps {
		s.do()
		if v.widestValid {
			t.Errorf("%s at offset 0 measured the width", s.name)
		}
	}
	if !v.SetX(3) || !v.widestValid {
		t.Error("a move must measure the width")
	}
	v.SetX(0)
	v.AppendLines([]string{"three"})
	if v.widestValid {
		t.Error("a line added at offset 0 must drop the width cache")
	}
}

func TestTextViewSetTailEmptyKeepsTop(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetSize(20, 8)
	v.SetText("t", scrollBody)
	v.SetTail("tail")
	v.ToBottom()
	top := v.top
	v.SetTail("")
	if v.top != top {
		t.Errorf("top = %d after SetTail(\"\"), want %d", v.top, top)
	}
}
