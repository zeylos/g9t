package diffview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

type mrow struct {
	kind     diff.Kind
	old, new int
	stage    diff.Stage
	text     string
}

func mergedOf(partial bool, rows ...mrow) diff.File {
	f := diff.File{Merged: true, Partial: partial}
	for _, r := range rows {
		f.Lines = append(f.Lines, diff.Line{Kind: r.kind, Old: r.old, New: r.new, Stage: r.stage, Text: r.text})
	}
	start := -1
	for i, l := range f.Lines {
		ch := l.Kind == diff.Added || l.Kind == diff.Removed
		if ch && start < 0 {
			start = i
		}
		if !ch && start >= 0 {
			f.Hunks = append(f.Hunks, diff.Hunk{Start: start, End: i})
			start = -1
		}
	}
	if start >= 0 {
		f.Hunks = append(f.Hunks, diff.Hunk{Start: start, End: len(f.Lines)})
	}
	return f
}

// sixKinds has one row of each kind of the design: context, staged removal, staged add, unstaged add, unstaged removal, index only.
func sixKinds() diff.File {
	return mergedOf(false,
		mrow{diff.Context, 12, 12, diff.StageNone, "func Log(ctx context.Context) {"},
		mrow{diff.Removed, 13, 0, diff.Staged, "\told line"},
		mrow{diff.Added, 0, 13, diff.Staged, "\tnew line"},
		mrow{diff.Context, 14, 14, diff.StageNone, "\tx := 1"},
		mrow{diff.Added, 0, 15, diff.Unstaged, "\ty := 2"},
		mrow{diff.Removed, 15, 0, diff.Unstaged, "\tz := 3"},
		mrow{diff.Context, 16, 16, diff.StageNone, "\treturn x"},
		mrow{diff.Removed, 0, 0, diff.IndexOnly, "\tfoo()"},
		mrow{diff.Added, 0, 17, diff.Unstaged, "\tfoo(1)"},
		mrow{diff.Context, 17, 18, diff.StageNone, "}"},
	)
}

func partialMerged() diff.File {
	return mergedOf(true,
		mrow{diff.Gap, 0, 0, diff.StageNone, "@@ -10,3 +10,4 @@ func Log"},
		mrow{diff.Context, 10, 10, diff.StageNone, "a := 1"},
		mrow{diff.Added, 0, 11, diff.Staged, "b := 2"},
		mrow{diff.Context, 11, 12, diff.StageNone, "c := 3"},
		mrow{diff.Gap, 0, 0, diff.StageNone, "@@ -90,3 +91,3 @@ func Run"},
		mrow{diff.Context, 90, 91, diff.StageNone, "d := 4"},
		mrow{diff.Removed, 91, 0, diff.Unstaged, "e := 5"},
		mrow{diff.Added, 0, 92, diff.Unstaged, "e := 6"},
		mrow{diff.Removed, 0, 0, diff.IndexOnly, "f := 7"},
		mrow{diff.Context, 92, 93, diff.StageNone, "g := 8"},
	)
}

func richModel(name string, dark bool, f diff.File, w, h int) *Model {
	m := New(theme.New(name, dark, colorprofile.TrueColor))
	m.setContentSize(w, h)
	m.SetFocused(true)
	m.SetFile(f, false)
	return m
}

func TestGoldenMerged(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
	}{
		{"merged", func(m *Model) { m.SetFile(sixKinds(), false) }},
		{"merged-cursor-staged", func(m *Model) {
			m.SetFile(sixKinds(), false)
			m.Handle(keys.Down)
		}},
		{"merged-selection", func(m *Model) {
			m.SetFile(sixKinds(), false)
			m.Handle(keys.Select)
			for i := 0; i < 4; i++ {
				m.Handle(keys.Down)
			}
		}},
		{"merged-partial", func(m *Model) { m.SetFile(partialMerged(), false) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { goldenSizes(t, c.name, c.setup) })
	}
}

func TestGoldenMergedWrap(t *testing.T) {
	f := sixKinds()
	f.Lines[2].Text = "\tnew line that is long enough to wrap on a narrow screen of forty cells"
	f.Lines[7].Text = "\tfoo(a, b, c, d, e, f, g, h, i, j, k, l, m, n, o, p, q, r, s, t, u, v, w)"
	m := New(themeDark())
	m.setContentSize(40, 24)
	m.SetFocused(true)
	m.SetFile(f, false)
	m.SetWrap(true)
	out := ansi.Strip(checkFull(t, m))
	testutil.Golden(t, "merged-wrap-40x24", out)
	for _, l := range strings.Split(out, "\n") {
		if cont := string([]rune(l)[:m.gutter]); strings.TrimSpace(cont) == "" {
			continue
		} else if strings.ContainsAny(cont, "●○◐") && !strings.ContainsAny(cont, "+-") {
			t.Errorf("a mark with no sign in the gutter: %q", l)
		}
	}
}

func TestGoldenMergedANSI(t *testing.T) {
	t.Run("cursor-staged", func(t *testing.T) {
		m := richModel("github", true, sixKinds(), 80, 24)
		m.Handle(keys.Down)
		testutil.Golden(t, "ansi-merged-github-80x24", checkFull(t, m))
	})
	t.Run("selection", func(t *testing.T) {
		m := richModel("github", true, sixKinds(), 80, 24)
		m.Handle(keys.Select)
		for i := 0; i < 4; i++ {
			m.Handle(keys.Down)
		}
		testutil.Golden(t, "ansi-merged-selection-github-80x24", checkFull(t, m))
	})
	t.Run("light", func(t *testing.T) {
		m := richModel("opencode", false, sixKinds(), 80, 24)
		testutil.Golden(t, "ansi-merged-opencode-light-80x24", checkFull(t, m))
	})
}

func TestMergedGutterCells(t *testing.T) {
	m := newModel(t, 60, 14, sixKinds())
	rows := strings.Split(plain(t, m), "\n")
	want := []string{
		"  12  12     func Log(ctx context.Context) {",
		"> 13     ● -     old line",
		"      13 ● +     new line",
		"  14  14         x := 1",
		"      15 ○ +     y := 2",
		"  15     ○ -     z := 3",
		"  16  16         return x",
		"         ◐ -     foo()",
		"      17 ○ +     foo(1)",
		"  17  18     }",
	}
	for i, w := range want {
		if got := strings.TrimRight(rows[i], " "); got != w {
			t.Errorf("row %d:\n got %q\nwant %q", i, got, w)
		}
	}
	if m.gutter != 2*m.nw+7 {
		t.Errorf("gutter %d, want %d", m.gutter, 2*m.nw+7)
	}
}

func TestStageMarksAreOneCell(t *testing.T) {
	for _, s := range []diff.Stage{diff.StageNone, diff.Staged, diff.Unstaged, diff.IndexOnly} {
		mark := stageMark(s)
		if w := text.Width(mark); w != 1 {
			t.Errorf("stage %d: mark %q is %d cells wide", s, mark, w)
		}
		if c, w := nextCluster(mark); c != mark || w != 1 {
			t.Errorf("stage %d: mark %q is not one grapheme cluster of one cell: %q %d", s, mark, c, w)
		}
	}
	for want, s := range map[string]diff.Stage{"●": diff.Staged, "○": diff.Unstaged, "◐": diff.IndexOnly} {
		if stageMark(s) != want {
			t.Errorf("stage %d: mark %q, want %q", s, stageMark(s), want)
		}
	}
	if stageMark(diff.Stage(200)) != " " {
		t.Error("an unknown stage must show a blank")
	}
}

func TestMergedMarkHasSignColour(t *testing.T) {
	m := richModel("github", true, sixKinds(), 80, 24)
	for i, l := range m.file.Lines {
		if l.Kind == diff.Context {
			continue
		}
		st, sign := newLineStyle(l, 0, true)
		sg := m.paint(st.key(roleSign))
		row := m.drawLine(i, 0)
		if !strings.Contains(row, sg.wrap(stageMark(l.Stage))+m.paint(st.key(roleBG)).wrap(" ")+sg.wrap(sign)) {
			t.Errorf("line %d: the mark and the sign must share one style: %q", i, row)
		}
	}
}

func TestStagedRowsHaveWeakerBackground(t *testing.T) {
	m := richModel("github", true, sixKinds(), 80, 24)
	bgOf := func(i int) string {
		st, _ := newLineStyle(m.file.Lines[i], 0, true)
		return m.paint(st.key(roleBG)).pre
	}
	staged, unstaged, index := bgOf(1), bgOf(5), bgOf(7)
	if staged == unstaged || bgOf(2) == bgOf(4) {
		t.Error("a staged row must have another background than an unstaged row")
	}
	if unstaged != bgOf(8) && bgOf(4) != bgOf(8) {
		t.Error("unstaged rows must share one background")
	}
	if index != unstaged {
		t.Error("an index-only row must keep the full removed background")
	}
	if !strings.Contains(m.drawLine(1, 0), staged) || strings.Contains(m.drawLine(1, 0), unstaged) {
		t.Error("the staged row must paint the staged background only")
	}
	if bgOf(0) == staged || bgOf(3) == bgOf(2) {
		t.Error("a staged row must differ from a context row")
	}
}

func TestMergedRowKeyHasStage(t *testing.T) {
	m := richModel("github", true, sixKinds(), 80, 24)
	before := m.View()
	m.file.Lines[4].Stage = diff.Staged
	if m.View() == before {
		t.Error("a line that changes from unstaged to staged must be drawn again")
	}
	m.SetWrap(true)
	before = m.View()
	m.file.Lines[4].Stage = diff.Unstaged
	if m.View() == before {
		t.Error("with wrap on, a line that changes stage must be drawn again")
	}
}

func TestMergedSetFileRedrawsStageChange(t *testing.T) {
	const row = 4
	for _, wrap := range []bool{false, true} {
		for _, keep := range []bool{true, false} {
			m := richModel("github", true, sixKinds(), 80, 24)
			m.SetWrap(wrap)
			bgOf := func(l diff.Line) string {
				st, _ := newLineStyle(l, 0, true)
				return m.paint(st.key(roleBG)).pre
			}
			unstagedBG := bgOf(m.file.Lines[row])
			if !strings.Contains(m.drawLine(row, 0), unstagedBG) {
				t.Fatalf("wrap %v keep %v: the unstaged row must paint the unstaged background", wrap, keep)
			}
			f := sixKinds()
			f.Lines[row].Stage = diff.Staged
			m.SetFile(f, keep)
			stagedBG := bgOf(m.file.Lines[row])
			if stagedBG == unstagedBG {
				t.Fatalf("wrap %v keep %v: the staged and the unstaged background must differ", wrap, keep)
			}
			if got := m.drawLine(row, 0); !strings.Contains(got, stagedBG) || strings.Contains(got, unstagedBG) || !strings.Contains(ansi.Strip(got), "●") {
				t.Errorf("wrap %v keep %v: the row must show the mark and the staged background after SetFile: %q", wrap, keep, got)
			}
			if v := m.View(); !strings.Contains(v, stagedBG) {
				t.Errorf("wrap %v keep %v: the view must show the staged background", wrap, keep)
			}
		}
	}
}

func TestNotMergedIgnoresStage(t *testing.T) {
	plainFile := sixKinds()
	plainFile.Merged = false
	marked := plainFile
	marked.Lines = append([]diff.Line(nil), plainFile.Lines...)
	for i := range plainFile.Lines {
		plainFile.Lines[i].Stage = diff.StageNone
	}
	for _, wrap := range []bool{false, true} {
		for _, row := range []int{0, 3} {
			a, b := richModel("github", true, plainFile, 60, 12), richModel("github", true, marked, 60, 12)
			a.SetWrap(wrap)
			b.SetWrap(wrap)
			a.Handle(keys.Down)
			b.Handle(keys.Down)
			for k := 0; k < row; k++ {
				a.Handle(keys.Down)
				b.Handle(keys.Down)
			}
			if a.gutter != 2*a.nw+5 || b.gutter != a.gutter {
				t.Errorf("a file that is not merged has gutter %d and %d, want %d", a.gutter, b.gutter, 2*a.nw+5)
			}
			if a.View() != b.View() {
				t.Errorf("wrap %v: a file that is not merged must draw the same with or without a stage", wrap)
			}
			if v := ansi.Strip(a.View()); strings.ContainsAny(v, "●○◐") {
				t.Errorf("a file that is not merged shows a mark:\n%s", v)
			}
		}
	}
}

func TestMergedViewKeepsWidth(t *testing.T) {
	for _, w := range []int{1, 5, 9, 12, 13, 14, 20, 40} {
		for _, wrap := range []bool{false, true} {
			m := richModel("github", true, partialMerged(), w, 10)
			m.SetWrap(wrap)
			checkFull(t, m)
			m.Handle(keys.Select)
			m.Handle(keys.Down)
			checkFull(t, m)
		}
	}
}

func TestStagedRowIn256Colours(t *testing.T) {
	for _, c := range []struct {
		name         string
		dark         bool
		sameAsPlain  bool
		wantStagedBg string
	}{{"light", false, true, "48;2;255;255;255"}, {"dark", true, false, "48;5;235"}} {
		t.Run(c.name, func(t *testing.T) {
			m := New(theme.New("github", c.dark, colorprofile.ANSI256))
			m.setContentSize(80, 24)
			m.SetFocused(true)
			m.SetFile(sixKinds(), false)
			bgOf := func(i int) string {
				st, _ := newLineStyle(m.file.Lines[i], 0, true)
				return m.paint(st.key(roleBG)).pre
			}
			// Row 3 is a context row, row 2 a staged added row.
			staged, plainBg := bgOf(2), bgOf(3)
			row := m.drawLine(2, 0)
			if (staged == plainBg) != c.sameAsPlain {
				t.Errorf("staged background %q, plain background %q, same want %v", staged, plainBg, c.sameAsPlain)
			}
			if !strings.Contains(row, staged) {
				t.Errorf("the staged row must paint its background %q: %q", staged, row)
			}
			if c.wantStagedBg != "" && !strings.Contains(staged, c.wantStagedBg) {
				t.Errorf("staged background %q, want %q", staged, c.wantStagedBg)
			}
			l := m.file.Lines[2]
			st, sign := newLineStyle(l, 0, true)
			sg := m.paint(st.key(roleSign))
			if !strings.Contains(row, sg.wrap(stageMark(l.Stage))+m.paint(st.key(roleBG)).wrap(" ")+sg.wrap(sign)) {
				t.Errorf("the mark must show with the sign colour: %q", row)
			}
		})
	}
}
