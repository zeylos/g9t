package overlay

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const wrapCommit = "Fix the stale cache of the branch list\n\n" +
	"The branch list kept the data of the last refresh when the user changed the repository from the command palette, so the table showed branches that do not exist in the new repository. This change clears the cache on each switch.\n\n" +
	"  - first item of a list that has a long text, which must continue under the dash with the indent\n" +
	"  * second item with the path internal/ui/overlay/textview_with_a_very_long_name_that_does_not_break.go inside\n\n" +
	"    func example() { return strings.Repeat(\"indented code block of a commit message\", 3) }\n" +
	"\tTab line with a long text that wraps after the tab was expanded to four cells of blank\n\n" +
	"日本語の長い行のテスト日本語の長い行のテスト and some text after the wide characters\n\n" +
	"Signed-off-by: A Person <a.person@example.com>"

const wrapHelp = "Keys of the diff view\n\n" +
	"  j / k / Down / Up      move the cursor one line down or up in the current table or view\n" +
	"  Ctrl-d / Ctrl-u        move half a screen down or up\n" +
	"  gg / G                 go to the first or to the last line of the text\n" +
	"  /  n  N                search in the text, then go to the next or to the previous match\n" +
	"  w                      wrap or cut the long lines of the text in the view on the screen\n" +
	"  q / Esc                close the view and go back to the table of the files\n"

const wrapGit = " internal/ui/overlay/textview_wrap_test.go                          | 120 ++++++++++++++\n" +
	" .../very/long/path/with/many/directories/and/a/file/name_of_the_file.go | 4 +-\n" +
	" internal/ui/overlay/textview.go                                          | 210 +++++++++++++++++++--\n" +
	" 3 files changed, 330 insertions(+), 4 deletions(-)\n" +
	"rename internal/{old_directory_name => new_directory_name}/a_long_file_name.go (100%)"

var wrapTexts = map[string]string{"commit": wrapCommit, "help": wrapHelp, "git": wrapGit, "scroll": scrollBody}

func wrapView(w, h int, body string) *TextView {
	v := NewTextView(theTheme())
	v.SetBare(true)
	v.SetWrap(true)
	v.SetSize(w, h)
	v.SetText("", body)
	return v
}

func screen(t *testing.T, v *TextView) []string {
	t.Helper()
	return viewRows(t, v, v.width, v.height)
}

func trimmed(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = strings.TrimRight(r, " ")
	}
	return out
}

func checkPos(t *testing.T, v *TextView) {
	t.Helper()
	if v.total() == 0 {
		return
	}
	if v.top < 0 || v.top >= v.total() || v.topRow < 0 || v.topRow >= len(v.rowsOf(v.top)) {
		t.Fatalf("bad position (%d,%d) of %d lines", v.top, v.topRow, v.total())
	}
	ml, mr := v.maxPos()
	if v.top > ml || v.top == ml && v.topRow > mr {
		t.Fatalf("position (%d,%d) is after the end (%d,%d)", v.top, v.topRow, ml, mr)
	}
}

const longRows = "abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi abcdefghi "

func TestTextViewWrapOffByDefault(t *testing.T) {
	v := NewTextView(theTheme())
	if v.Wrap() {
		t.Fatal("wrap must be off by default")
	}
}

func TestTextViewWrapDrawsRows(t *testing.T) {
	v := wrapView(10, 5, "hello brave new world\n    - item with long text\nend")
	want := []string{"hello", "brave new", "world", "    - item", "    with"}
	if got := trimmed(screen(t, v)); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	v.Handle(keys.Bottom)
	want = []string{"    - item", "    with", "    long", "    text", "end"}
	if got := trimmed(screen(t, v)); !slices.Equal(got, want) {
		t.Fatalf("at the bottom: got %q, want %q", got, want)
	}
}

func TestTextViewWrapJoinedRowsGiveTheText(t *testing.T) {
	for name, body := range wrapTexts {
		for w := 2; w <= 100; w++ {
			v := wrapView(w, 1000, body)
			got := strings.NewReplacer(" ", "", "\n", "").Replace(plain(v.View()))
			var lines []string
			for _, l := range v.lines {
				lines = append(lines, l)
			}
			want := strings.ReplaceAll(strings.Join(lines, ""), " ", "")
			if got != want {
				t.Fatalf("%s width %d: rows lose text\ngot  %q\nwant %q", name, w, got, want)
			}
		}
	}
}

func TestTextViewWrapRowsKeepBytes(t *testing.T) {
	for name, body := range wrapTexts {
		v := wrapView(17, 10, body)
		for i, l := range v.lines {
			rows := v.rowsOf(i)
			var b strings.Builder
			for _, r := range rows {
				b.WriteString(l[r.Start:r.End])
			}
			if strings.ReplaceAll(b.String(), " ", "") != strings.ReplaceAll(l, " ", "") {
				t.Fatalf("%s line %d: rows %q do not give %q", name, i, b.String(), l)
			}
		}
	}
}

func TestTextViewWrapSweep(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	body := scrollBody + "\n" + wrapCommit + "\n" + wrapHelp + "\n" + wrapGit
	acts := []keys.Action{keys.Down, keys.Up, keys.Top, keys.Bottom, keys.HalfPageDown, keys.HalfPageUp, keys.PageDown, keys.PageUp, keys.NextMatch, keys.PreviousMatch}
	for w := 1; w <= 120; w++ {
		for h := 1; h <= 40; h++ {
			for _, bare := range []bool{false, true} {
				if bare && (w+h)%7 != 0 {
					continue
				}
				v := NewTextView(theTheme())
				v.SetBare(bare)
				v.SetWrap(true)
				v.SetSize(w, h)
				v.SetText("a title", body)
				if (w*h)%4 == 0 {
					v.SetSearch("e")
				}
				checkRect(t, v.View(), w, h)
				for range 2 {
					switch rng.Intn(3) {
					case 0:
						v.Scroll(rng.Intn(61) - 30)
					case 1:
						v.SetSize(1+rng.Intn(120), 1+rng.Intn(40))
						w2, h2 := v.width, v.height
						checkRect(t, v.View(), w2, h2)
						v.SetSize(w, h)
					default:
						v.Handle(acts[rng.Intn(len(acts))])
					}
					checkPos(t, v)
					checkRect(t, v.View(), w, h)
				}
			}
		}
	}
}

func TestTextViewWrapScrollsByRows(t *testing.T) {
	v := wrapView(10, 4, "head\n"+longRows+"\ntail")
	if n := len(v.rowsOf(1)); n != 13 {
		t.Fatalf("the long line has %d rows, want 13", n)
	}
	pos := func() [2]int { return [2]int{v.top, v.topRow} }
	steps := []struct {
		name string
		do   func()
		want [2]int
	}{
		{"down", func() { v.Handle(keys.Down) }, [2]int{1, 0}},
		{"down in the line", func() { v.Handle(keys.Down) }, [2]int{1, 1}},
		{"up", func() { v.Handle(keys.Up) }, [2]int{1, 0}},
		{"up to the line before", func() { v.Handle(keys.Up) }, [2]int{0, 0}},
		{"up at the top", func() { v.Handle(keys.Up) }, [2]int{0, 0}},
		{"half page", func() { v.Handle(keys.HalfPageDown) }, [2]int{1, 1}},
		{"page", func() { v.Handle(keys.PageDown) }, [2]int{1, 5}},
		{"half page up", func() { v.Handle(keys.HalfPageUp) }, [2]int{1, 3}},
		{"page up", func() { v.Handle(keys.PageUp) }, [2]int{0, 0}},
		{"wheel", func() { v.Scroll(3) }, [2]int{1, 2}},
		{"wheel up", func() { v.Scroll(-3) }, [2]int{0, 0}},
		{"bottom", func() { v.Handle(keys.Bottom) }, [2]int{1, 10}},
		{"down at the bottom", func() { v.Handle(keys.Down) }, [2]int{1, 10}},
		{"page down at the bottom", func() { v.Handle(keys.PageDown) }, [2]int{1, 10}},
		{"up from the bottom", func() { v.Handle(keys.Up) }, [2]int{1, 9}},
		{"top", func() { v.Handle(keys.Top) }, [2]int{0, 0}},
		{"huge wheel", func() { v.Scroll(1 << 30) }, [2]int{1, 10}},
		{"huge wheel up", func() { v.Scroll(-(1 << 30)) }, [2]int{0, 0}},
	}
	for _, s := range steps {
		s.do()
		if got := pos(); got != s.want {
			t.Fatalf("%s: position %v, want %v", s.name, got, s.want)
		}
	}
	v.Handle(keys.Bottom)
	if !v.AtBottom() {
		t.Error("AtBottom must be true after G")
	}
	v.Handle(keys.Up)
	if v.AtBottom() {
		t.Error("AtBottom must be false one row above the end")
	}
	v.ToBottom()
	if !v.AtBottom() || pos() != [2]int{1, 10} {
		t.Errorf("ToBottom: %v", pos())
	}
	got := trimmed(screen(t, v))
	want := []string{"abcdefghi", "abcdefghi", "abcdefghi", "tail"}
	if !slices.Equal(got, want) {
		t.Errorf("last screen %q, want %q", got, want)
	}
}

func TestTextViewWrapShortTextDoesNotScroll(t *testing.T) {
	v := wrapView(20, 10, "a\nb\nc")
	v.Handle(keys.PageDown)
	v.Handle(keys.Bottom)
	if v.top != 0 || v.topRow != 0 || !v.AtBottom() {
		t.Errorf("position (%d,%d)", v.top, v.topRow)
	}
}

func TestTextViewWrapKeepsFirstLine(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetBare(true)
	v.SetSize(30, 6)
	v.SetText("", strings.Repeat("a line of the text that wraps at the width of thirty\n", 40))
	v.Scroll(20)
	v.SetWrap(true)
	if v.top != 20 || v.topRow != 0 {
		t.Fatalf("wrap on: position (%d,%d)", v.top, v.topRow)
	}
	v.Handle(keys.Down)
	v.Handle(keys.Down)
	v.Handle(keys.Down)
	line := v.top
	v.SetWrap(false)
	if v.top != line || v.topRow != 0 {
		t.Fatalf("wrap off: position (%d,%d), want line %d", v.top, v.topRow, line)
	}
	if !v.Handle(keys.ToggleWrap) || !v.Wrap() {
		t.Fatal("the toggle must turn wrap on and report a change")
	}
	if !v.Handle(keys.ToggleWrap) || v.Wrap() {
		t.Fatal("the toggle must turn wrap off and report a change")
	}
}

func TestTextViewWrapResizeKeepsFirstLine(t *testing.T) {
	v := wrapView(10, 4, "head\n"+longRows+"\ntail")
	v.Handle(keys.Down)
	v.Handle(keys.PageDown)
	start := v.rowsOf(v.top)[v.topRow].Start
	for _, w := range []int{20, 7, 40, 10, 1, 33} {
		v.SetSize(w, 4)
		checkPos(t, v)
		if v.top != 1 {
			t.Fatalf("width %d: first line %d, want 1", w, v.top)
		}
		rows := v.rowsOf(1)
		r := rows[v.topRow]
		if w >= 7 && (r.Start > start || start >= r.End+w) {
			t.Fatalf("width %d: the first row starts at byte %d, the old row at %d", w, r.Start, start)
		}
		start = r.Start
	}
}

func TestTextViewWrapTextChangeResets(t *testing.T) {
	v := wrapView(10, 4, "head\n"+longRows+"\ntail")
	v.Handle(keys.Bottom)
	v.SetText("", "new text")
	if v.top != 0 || v.topRow != 0 || len(v.rowCache) != 0 {
		t.Errorf("position (%d,%d), cache %d", v.top, v.topRow, len(v.rowCache))
	}
}

func ansiView(w, h int, body string) *TextView {
	v := NewTextView(theme.New("github", true, colorprofile.ANSI))
	v.SetBare(true)
	v.SetWrap(true)
	v.SetSize(w, h)
	v.SetText("", body)
	return v
}

func styledRows(v *TextView, base *TextView) []int {
	base.top, base.topRow = v.top, v.topRow
	a, b := strings.Split(v.View(), "\n"), strings.Split(base.View(), "\n")
	var out []int
	for i := range a {
		if a[i] != b[i] {
			out = append(out, i)
		}
	}
	return out
}

func TestTextViewWrapSearchShowsTheRow(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		fmt.Fprintf(&b, "filler %d\n", i)
	}
	b.WriteString("alpha beta gamma delta epsilon zeta eta theta needle iota kappa lambda mu nu\n")
	for i := range 30 {
		fmt.Fprintf(&b, "more %d\n", i)
	}
	b.WriteString("the second needle is here and the text goes on for a long way after it")
	body := b.String()
	v, base := ansiView(16, 3, body), ansiView(16, 3, body)
	if n := v.SetSearch("needle"); n != 2 {
		t.Fatalf("%d matches", n)
	}
	rows := trimmed(strings.Split(plain(v.View()), "\n"))
	at := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "needle") })
	if at < 0 || v.topRow == 0 {
		t.Fatalf("the match row is not on the screen (row offset %d): %q", v.topRow, rows)
	}
	if got := styledRows(v, base); !slices.Equal(got, []int{at}) {
		t.Fatalf("styled rows %v, the match is on row %d", got, at)
	}
	first := rows
	if !v.Handle(keys.NextMatch) {
		t.Fatal("n must report a change")
	}
	rows = trimmed(strings.Split(plain(v.View()), "\n"))
	if !strings.Contains(strings.Join(rows, "|"), "second needle") && !strings.Contains(strings.Join(rows, "|"), "needle") {
		t.Fatalf("second match not on the screen: %q", rows)
	}
	if slices.Equal(rows, first) {
		t.Fatal("n did not move")
	}
	v.Handle(keys.PreviousMatch)
	if got := trimmed(strings.Split(plain(v.View()), "\n")); !slices.Equal(got, first) {
		t.Fatalf("N back: %q, want %q", got, first)
	}
	if v.top == 0 && v.topRow == 0 || v.X() != 0 {
		t.Error("search moved the offset")
	}
}

func TestTextViewWrapSearchKeepsVisibleRow(t *testing.T) {
	v := wrapView(16, 6, "alpha beta gamma delta epsilon zeta eta theta needle iota kappa lambda mu nu")
	v.Handle(keys.Down)
	pos := [2]int{v.top, v.topRow}
	v.SetSearch("needle")
	if got := [2]int{v.top, v.topRow}; got != pos {
		t.Errorf("a match on the screen moved the view: %v to %v", pos, got)
	}
}

func TestTextViewWrapSearchSplitMatch(t *testing.T) {
	body := "hello brave new world and more words\nfiller"
	v, base := ansiView(8, 3, body), ansiView(8, 3, body)
	v.SetSearch("o b")
	rows := trimmed(strings.Split(plain(v.View()), "\n"))
	if rows[0] != "hello" || rows[1] != "brave" {
		t.Fatalf("rows %q", rows)
	}
	if got := styledRows(v, base); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("a match across a break must style both rows, got %v", got)
	}
}

func TestTextViewWrapSearchJumpFromBelow(t *testing.T) {
	v := wrapView(16, 4, longRows+"\nneedle\n"+strings.Repeat("x\n", 20))
	v.Handle(keys.Bottom)
	v.SetSearch("needle")
	checkPos(t, v)
	if !strings.Contains(plain(v.View()), "needle") {
		t.Fatalf("no match on the screen:\n%s", plain(v.View()))
	}
}

func TestTextViewWrapNoOffset(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetSize(20, 8)
	v.SetText("t", scrollBody)
	v.SetX(16)
	v.SetWrap(true)
	if v.X() != 0 {
		t.Fatalf("x = %d after wrap on", v.X())
	}
	if v.ScrollX(5) || v.SetX(7) || v.X() != 0 {
		t.Fatal("the offset must not move while wrap is on")
	}
	v.SetWrap(false)
	never := NewTextView(theTheme())
	never.SetSize(20, 8)
	never.SetText("t", scrollBody)
	if v.View() != never.View() || v.X() != 0 {
		t.Fatalf("wrap off must give the cut form again:\n%s\n%s", plain(v.View()), plain(never.View()))
	}
	if !v.SetX(3) || v.X() != 3 {
		t.Fatal("the offset must work again with wrap off")
	}
}

func TestTextViewWrapOffDoesNoRowWork(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetBare(true)
	v.SetText("", scrollBody)
	steps := []struct {
		name string
		do   func()
	}{
		{"SetSize", func() { v.SetSize(20, 4) }},
		{"AppendLines", func() { v.AppendLines([]string{strings.Repeat("long ", 40), "two"}) }},
		{"Pin", func() { v.Pin("pinned") }},
		{"SetTail", func() { v.SetTail(strings.Repeat("tail ", 40)) }},
		{"View", func() { v.View() }},
		{"DropFront", func() { v.DropFront(2) }},
		{"ToBottom", func() { v.ToBottom() }},
		{"AtBottom", func() { v.AtBottom() }},
		{"keys", func() { v.Handle(keys.PageDown); v.Handle(keys.Bottom); v.Handle(keys.Up) }},
		{"SetTail empty", func() { v.SetTail("") }},
	}
	for _, s := range steps {
		s.do()
		if v.layouts != 0 || len(v.rowCache) != 0 {
			t.Fatalf("%s did row work with wrap off (%d layouts)", s.name, v.layouts)
		}
	}
}

func TestTextViewWrapStreamKeepsWorking(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetBare(true)
	v.SetWrap(true)
	v.SetSize(12, 3)
	v.SetText("", "one two three four\nfive")
	v.Handle(keys.Bottom)
	v.AppendLines([]string{"six seven eight nine ten"})
	v.SetTail("partial tail line here")
	v.Handle(keys.Bottom)
	checkPos(t, v)
	got := trimmed(screen(t, v))
	if got[2] != "line here" || !strings.Contains(strings.Join(got, "|"), "partial") {
		t.Errorf("tail rows %q", got)
	}
	v.Pin("pinned")
	v.DropFront(1)
	checkPos(t, v)
	checkRect(t, v.View(), 12, 3)
}

func TestTextViewWrapRowWorkIsLazy(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetBare(true)
	v.SetText("", longTextLines(10000))
	v.SetWrap(true)
	v.SetSize(80, 30)
	if v.layouts > 2*30+2 {
		t.Errorf("SetSize laid out %d lines", v.layouts)
	}
	v.layouts = 0
	v.Handle(keys.Bottom)
	v.View()
	v.SetSize(60, 30)
	v.View()
	if v.layouts > 200 {
		t.Errorf("a jump and a resize laid out %d lines", v.layouts)
	}
}

func TestTextViewWrapGolden(t *testing.T) {
	for _, c := range []struct {
		name, body string
	}{{"commit", wrapCommit}, {"help", wrapHelp}} {
		for _, sz := range [][2]int{{40, 16}, {72, 12}} {
			v := NewTextView(theTheme())
			v.SetWrap(true)
			v.SetSize(sz[0], sz[1])
			v.SetText(c.name+" title", c.body)
			checkRect(t, v.View(), sz[0], sz[1])
			name := fmt.Sprintf("textview_wrap_%s_%dx%d", c.name, sz[0], sz[1])
			testutil.Golden(t, name, plain(v.View())+"\n")
			v.Handle(keys.Bottom)
			testutil.Golden(t, name+"_bottom", plain(v.View())+"\n")
		}
	}
}

func longTextLines(n int) string {
	var b strings.Builder
	for i := range n {
		if i%100 == 7 {
			b.WriteString(strings.Repeat("a long line with many words in it ", 20))
		} else {
			fmt.Fprintf(&b, "line %d of the text with some words to fill the row of the view\n", i)
			continue
		}
		b.WriteString("\n")
	}
	return b.String()
}

func median(n int, f func(i int)) time.Duration {
	d := make([]time.Duration, n)
	for i := range d {
		t0 := time.Now()
		f(i)
		d[i] = time.Since(t0)
	}
	slices.Sort(d)
	return d[n/2]
}

func TestTextViewWrapSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	v := NewTextView(theTheme())
	v.SetWrap(true)
	v.SetSize(80, 30)
	v.SetText("t", longTextLines(10000))
	v.SetSearch("words")
	acts := []keys.Action{keys.Down, keys.PageDown, keys.HalfPageDown, keys.Up, keys.PageUp, keys.NextMatch}
	press := median(201, func(i int) { v.Handle(acts[i%len(acts)]); v.View() })
	resize := median(201, func(i int) { v.SetSize(60+i%2*30, 30) })
	resizeView := median(201, func(i int) { v.SetSize(60+i%2*30, 30); v.View() })
	v.SetSize(80, 30)
	end := median(101, func(i int) { v.Handle(keys.Top); v.SetSize(80+i%2, 30); v.Handle(keys.Bottom); v.View() })
	t.Logf("key press + View: %v, SetSize: %v, SetSize + View: %v, G + View: %v", press, resize, resizeView, end)
	for name, d := range map[string]time.Duration{"key press": press, "resize": resize, "resize and draw": resizeView, "G": end} {
		if d > 5*time.Millisecond {
			t.Errorf("%s: median %v, limit 5ms", name, d)
		}
	}
}

func TestTextViewWrapHugeLine(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	v := NewTextView(theTheme())
	v.SetWrap(true)
	v.SetSize(80, 30)
	v.SetText("t", "head\n"+strings.Repeat("word ", 196000)+"\ntail")
	first := median(1, func(int) { v.Handle(keys.Down); v.View() })
	press := median(101, func(i int) { v.Handle(keys.PageDown); v.View() })
	t.Logf("first draw of a line of 980,000 cells: %v, key press + View: %v", first, press)
	if press > 5*time.Millisecond {
		t.Errorf("key press: median %v, limit 5ms", press)
	}
}

func TestTextViewWrapToggleKeepsRows(t *testing.T) {
	v := wrapView(10, 4, "head\n"+longRows+"\ntail")
	v.Handle(keys.Bottom)
	v.View()
	for i := range 3 {
		v.rowsOf(i)
	}
	laid := v.layouts
	v.SetWrap(false)
	v.SetWrap(true)
	for i := range 3 {
		v.rowsOf(i)
	}
	if v.layouts != laid {
		t.Errorf("a toggle laid out %d lines again", v.layouts-laid)
	}
}

func TestTextViewWrapToggleThenWidthChange(t *testing.T) {
	v := wrapView(10, 4, "head\n"+longRows+"\ntail")
	v.View()
	v.SetWrap(false)
	v.SetSize(25, 4)
	v.SetWrap(true)
	got := v.rowsOf(1)
	want := text.WrapRows(v.lines[1], 25)
	if !slices.Equal(got, want) {
		t.Errorf("rows of the old width after a toggle: %d rows, want %d", len(got), len(want))
	}
}

func TestTextViewWrapToggleThenTextChange(t *testing.T) {
	v := wrapView(10, 4, "head\n"+longRows+"\ntail")
	v.View()
	v.SetWrap(false)
	v.SetText("", "x\n"+strings.Repeat("word ", 30))
	v.SetWrap(true)
	if got, want := v.rowsOf(1), text.WrapRows(v.lines[1], 10); !slices.Equal(got, want) {
		t.Errorf("rows of the old text after a toggle")
	}
}

func TestTextViewWrapPinWithTopRow(t *testing.T) {
	v := wrapView(10, 3, "aaaa bbbb cccc dddd eeee ffff\nx\ny\nz")
	v.Scroll(2)
	v.Pin("pinned")
	checkPos(t, v)
	if got := trimmed(screen(t, v)); got[0] != "eeee ffff" {
		t.Errorf("the first row changed after Pin: %q", got)
	}
}

func TestTextViewWrapStreamCallsKeepPosition(t *testing.T) {
	calls := map[string]func(v *TextView){
		"Pin":         func(v *TextView) { v.Pin("pinned line of text") },
		"DropFront":   func(v *TextView) { v.DropFront(1) },
		"AppendLines": func(v *TextView) { v.AppendLines([]string{"one two three four five six seven", "x"}) },
		"SetTail":     func(v *TextView) { v.SetTail("a tail with words that wrap in the view") },
		"SetTail off": func(v *TextView) { v.SetTail("") },
	}
	body := "aaaa bbbb cccc dddd eeee ffff gggg hhhh\nnext line with some words to wrap\nz\n" + strings.Repeat("filler line\n", 5)
	for _, call := range calls {
		for _, start := range []int{0, 1, 2, 3, 5, 9, 1000} {
			for _, bottom := range []bool{false, true} {
				v := wrapView(10, 3, body)
				v.Scroll(start)
				if bottom {
					v.Handle(keys.Bottom)
				}
				call(v)
				checkPos(t, v)
				checkRect(t, v.View(), 10, 3)
				call(v)
				checkPos(t, v)
				v.Handle(keys.Bottom)
				call(v)
				checkPos(t, v)
				checkRect(t, v.View(), 10, 3)
			}
		}
	}
}

func TestTextViewWrapWideCellInNarrowViewShowsSign(t *testing.T) {
	v := wrapView(1, 4, "日本a")
	got := trimmed(screen(t, v))
	if got[0] != "…" || got[1] != "…" || got[2] != "a" {
		t.Errorf("rows %q: a wide character in a 1 cell view must show an ellipsis", got)
	}
}
