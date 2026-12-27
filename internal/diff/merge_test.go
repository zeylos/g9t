package diff

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

type contentLine struct {
	text         string
	cr, noEOLEnd bool
}

func splitContent(s string) []contentLine {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "\n")
	noEOL := parts[len(parts)-1] != ""
	if !noEOL {
		parts = parts[:len(parts)-1]
	}
	out := make([]contentLine, len(parts))
	for i, p := range parts {
		out[i].text = strings.TrimSuffix(p, "\r")
		out[i].cr = strings.HasSuffix(p, "\r")
		out[i].noEOLEnd = noEOL && i == len(parts)-1
	}
	return out
}

// trio sets HEAD, the index and the working tree of the file "f" in a temporary repository, and reads the two diffs the way the product reads them.
type trio struct{ c *randomCheck }

func newTrio(t *testing.T) trio {
	r := testutil.NewRepo(t)
	return trio{&randomCheck{t: t, r: r, total: map[string]int{}, ok: map[string]int{}, blobs: map[string]string{}}}
}

func (tr trio) set(head, index, work string, hasHead, hasIndex, hasWork bool) {
	tr.c.setIndex(head, hasHead)
	if _, err := gitIn(tr.c.r, "", "commit", "-q", "--allow-empty", "-m", "x"); err != nil {
		tr.c.t.Fatal(err)
	}
	tr.c.setIndex(index, hasIndex)
	tr.c.setWork(work, hasWork)
}

func (tr trio) diffs(unified string, hasIndex, hasWork bool, extra ...string) (staged, unstaged *File) {
	t := tr.c.t
	t.Helper()
	opts := append([]string{"--default-prefix", "--no-textconv", unified}, extra...)
	partial := unified != fullContext
	if raw := gitDiff(t, tr.c.r, append(opts, "--cached", "HEAD", "--", "f")...); len(raw) > 0 {
		f := mustParse(t, raw)
		f.Partial = partial
		staged = &f
	}
	var raw []byte
	untracked := false
	switch {
	case hasIndex:
		raw = gitDiff(t, tr.c.r, append(opts, "--", "f")...)
	case hasWork:
		untracked = true
		raw = gitDiff(t, tr.c.r, append(opts, "--no-index", "--", "/dev/null", "f")...)
	}
	if len(raw) > 0 {
		f := mustParse(t, raw)
		f.Partial = partial
		if untracked {
			f.Status = '?'
		}
		unstaged = &f
	}
	return staged, unstaged
}

func mrow(kind Kind, old, new int, text string, st Stage) Line {
	return Line{Kind: kind, Old: old, New: new, Text: text, Stage: st}
}

func TestMergeSixKinds(t *testing.T) {
	tr := newTrio(t)
	tr.set("a\nb\nc\nd\n", "a\nc\nd\nS3\nS6\n", "a\nc\nS3\nW4\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	want := []Line{
		mrow(Context, 1, 1, "a", StageNone),
		mrow(Removed, 2, 0, "b", Staged),
		mrow(Context, 3, 2, "c", StageNone),
		mrow(Removed, 4, 0, "d", Unstaged),
		mrow(Added, 0, 3, "S3", Staged),
		mrow(Removed, 0, 0, "S6", IndexOnly),
		mrow(Added, 0, 4, "W4", Unstaged),
	}
	if !reflect.DeepEqual(m.File.Lines, want) {
		t.Fatalf("got  %+v\nwant %+v", m.File.Lines, want)
	}
	wantOrigins := []Origin{{1, 0, 0}, {0, 1, -1}, {2, 2, 1}, {3, 3, 2}, {4, 4, 3}, {5, 5, 4}, {0, -1, 5}}
	if !reflect.DeepEqual(m.Origins, wantOrigins) {
		t.Errorf("origins %+v\nwant    %+v", m.Origins, wantOrigins)
	}
	if !m.File.Merged || m.File.Partial || m.File.Path != "f" || m.File.Status != 'M' {
		t.Errorf("file %+v", m.File)
	}
	if wantHunks := []Hunk{{1, 2}, {3, 7}}; !reflect.DeepEqual(m.File.Hunks, wantHunks) {
		t.Errorf("hunks %v, want %v", m.File.Hunks, wantHunks)
	}

	for _, tc := range []struct {
		name             string
		r                Range
		stageN, unstageN int
		discardN         int
	}{
		{"all", Range{0, 7}, 3, 3, 3},
		{"unchanged and kind 5", Range{2, 4}, 1, 0, 1},
		{"unchanged only", Range{0, 1}, 0, 0, 0},
		{"kind 5 only", Range{3, 4}, 1, 0, 1},
		{"kind 2 only", Range{1, 2}, 0, 1, 0},
		{"kind 6 only", Range{5, 6}, 1, 1, 1},
		{"kind 3 to kind 4", Range{4, 7}, 2, 2, 2},
		{"empty", Range{3, 3}, 0, 0, 0},
		{"outside", Range{-5, 99}, 3, 3, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, a := range patchActions {
				want := map[string]int{"stage": tc.stageN, "unstage": tc.unstageN, "discard": tc.discardN}[a.name]
				patch, n, err := a.build(m, tc.r)
				if n != want || err != nil || (patch != "") != (want > 0) {
					t.Errorf("%s: %q, %d, %v; want %d lines", a.name, patch, n, err, want)
				}
			}
		})
	}

	plain, pos := m.Plain()
	wantPos := []int{0, 1, 2, 3, 4, -1, 5}
	if !reflect.DeepEqual(pos, wantPos) {
		t.Errorf("plain positions %v", pos)
	}
	if plain.Merged || len(plain.Lines) != 6 || !reflect.DeepEqual(plain.Hunks, []Hunk{{1, 2}, {3, 6}}) {
		t.Errorf("plain %+v", plain)
	}
	if OldText(plain) != "a\nb\nc\nd" || NewText(plain) != "a\nc\nS3\nW4" {
		t.Errorf("plain text %q -> %q", OldText(plain), NewText(plain))
	}
	for _, l := range plain.Lines {
		if l.Stage != StageNone {
			t.Errorf("plain line with a stage: %+v", l)
		}
	}
	if !m.File.Merged {
		t.Error("Plain changed the merged file")
	}
}

func TestMergeNilSides(t *testing.T) {
	if _, err := Merge(nil, nil); err == nil {
		t.Error("two nil sides: no error")
	}
	tr := newTrio(t)
	tr.set("a\nb\n", "a\nB\n", "a\nB\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	if s == nil || u != nil {
		t.Fatalf("setup: %v %v", s, u)
	}
	m, err := Merge(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Line{mrow(Context, 1, 1, "a", StageNone), mrow(Removed, 2, 0, "b", Staged), mrow(Added, 0, 2, "B", Staged)}
	if !reflect.DeepEqual(m.File.Lines, want) || m.Unstaged != nil {
		t.Errorf("staged only: %+v", m.File.Lines)
	}

	tr.set("a\nb\n", "a\nb\n", "a\nB\n", true, true, true)
	s, u = tr.diffs(fullContext, true, true)
	if m, err = Merge(nil, u); err != nil {
		t.Fatal(err)
	}
	want = []Line{mrow(Context, 1, 1, "a", StageNone), mrow(Removed, 2, 0, "b", Unstaged), mrow(Added, 0, 2, "B", Unstaged)}
	if !reflect.DeepEqual(m.File.Lines, want) || m.Staged != nil {
		t.Errorf("unstaged only: %+v", m.File.Lines)
	}
	if patch, n, err := m.UnstagePatch(Range{0, 3}); patch != "" || n != 0 || err != nil {
		t.Errorf("unstage on a file with nothing staged: %q, %d, %v", patch, n, err)
	}
}

func TestMergeStagedThenEdited(t *testing.T) {
	tr := newTrio(t)
	tr.set("a\nb\nc\n", "a\nB\nc\n", "a\nB2\nc\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	want := []Line{
		mrow(Context, 1, 1, "a", StageNone),
		mrow(Removed, 2, 0, "b", Staged),
		mrow(Removed, 0, 0, "B", IndexOnly),
		mrow(Added, 0, 2, "B2", Unstaged),
		mrow(Context, 3, 3, "c", StageNone),
	}
	if !reflect.DeepEqual(m.File.Lines, want) {
		t.Errorf("got %+v", m.File.Lines)
	}
	if !reflect.DeepEqual(m.File.Hunks, []Hunk{{1, 4}}) {
		t.Errorf("hunks %v", m.File.Hunks)
	}
}

func TestMergeUntrackedLike(t *testing.T) {
	tr := newTrio(t)
	tr.set("", "", "x\ny\n", false, false, true)
	s, u := tr.diffs(fullContext, false, true)
	if s != nil || u == nil {
		t.Fatalf("setup: %v %v", s, u)
	}
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	want := []Line{mrow(Added, 0, 1, "x", Unstaged), mrow(Added, 0, 2, "y", Unstaged)}
	if !reflect.DeepEqual(m.File.Lines, want) || m.File.Status != '?' {
		t.Errorf("got %+v, status %c", m.File.Lines, m.File.Status)
	}
}

func TestMergeStatus(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		head, index, work          string
		hasHead, hasIndex, hasWork bool
		want                       byte
		wantLines                  int
	}{
		{"modified twice", "a\n", "b\n", "c\n", true, true, true, 'M', 3},
		{"added then edited", "", "a\n", "b\n", false, true, true, 'A', 2},
		{"added then deleted", "", "a\n", "", false, true, false, 'D', 1},
		{"deleted in the index then untracked again", "a\n", "", "b\n", true, false, true, 'M', 2},
		{"deleted in the work tree after a stage", "a\n", "b\n", "", true, true, false, 'D', 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newTrio(t)
			tr.set(tc.head, tc.index, tc.work, tc.hasHead, tc.hasIndex, tc.hasWork)
			s, u := tr.diffs(fullContext, tc.hasIndex, tc.hasWork)
			m, err := Merge(s, u)
			if err != nil {
				t.Fatal(err)
			}
			if m.File.Status != tc.want || len(m.File.Lines) != tc.wantLines {
				t.Errorf("status %c, %d lines: %+v", m.File.Status, len(m.File.Lines), m.File.Lines)
			}
		})
	}
}

func TestMergeRename(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("old.txt", numbered(10, "line "))
	r.Commit("init")
	r.Git("mv", "old.txt", "new.txt")
	r.Write("new.txt", strings.Replace(numbered(10, "line "), "line 5\n", "edited\n", 1))
	staged := mustParse(t, gitDiff(t, r, fullContext, "--cached", "HEAD"))
	unstaged := mustParse(t, gitDiff(t, r, fullContext, "--", "new.txt"))
	if staged.Status != 'R' {
		t.Fatalf("setup: %+v", staged)
	}
	m, err := Merge(&staged, &unstaged)
	if err != nil {
		t.Fatal(err)
	}
	if m.File.Path != "new.txt" || m.File.OldPath != "old.txt" || m.File.Status != 'R' {
		t.Errorf("names: %+v", m.File)
	}
	if len(m.File.Lines) != 11 || !reflect.DeepEqual(m.File.Hunks, []Hunk{{4, 6}}) {
		t.Errorf("lines %d, hunks %v", len(m.File.Lines), m.File.Hunks)
	}
	if m.Staged == nil || len(m.Staged.Lines) != 0 {
		t.Error("the pure rename side must stay in Staged with no line")
	}
	if patch, n, err := m.UnstagePatch(Range{0, 11}); patch != "" || n != 0 || err != nil {
		t.Errorf("a pure rename has no line to unstage: %q, %d, %v", patch, n, err)
	}
}

func TestMergeNoLines(t *testing.T) {
	bin := &File{Path: "b", Status: 'M', Binary: true}
	text := &File{Path: "b", Status: 'M', Lines: []Line{ctx(1, 1, "a"), rem(2, "b")}, Hunks: []Hunk{{1, 2}}}
	for _, tc := range []struct{ s, u *File }{{bin, nil}, {nil, bin}, {bin, text}, {text, bin}} {
		m, err := Merge(tc.s, tc.u)
		if err != nil {
			t.Fatal(err)
		}
		if !m.File.Binary || len(m.File.Lines) != 0 || len(m.File.Hunks) != 0 || m.Staged != tc.s || m.Unstaged != tc.u {
			t.Errorf("binary: %+v", m)
		}
	}
	modeOnly := &File{Path: "m", Status: 'M', OldMode: "100644", NewMode: "100755"}
	m, err := Merge(modeOnly, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.File.Lines) != 0 || m.File.OldMode != "100644" || m.File.NewMode != "100755" || m.Staged != modeOnly {
		t.Errorf("mode change: %+v", m)
	}
	if m, err = Merge(modeOnly, modeOnly); err != nil || len(m.File.Lines) != 0 {
		t.Errorf("two sides with no line: %+v, %v", m, err)
	}
	mixed, err := Merge(modeOnly, text)
	if err != nil || len(mixed.File.Lines) != 2 || mixed.File.OldMode != "100644" {
		t.Errorf("a side with no line leaves the lines of the other: %+v, %v", mixed, err)
	}
}

func TestMergeMismatch(t *testing.T) {
	s := &File{Path: "f", Status: 'M', Lines: []Line{ctx(1, 1, "a"), add(2, "b")}, Hunks: []Hunk{{1, 2}}}
	u := &File{Path: "f", Status: 'M', Lines: []Line{ctx(1, 1, "x"), ctx(2, 2, "b")}}
	if _, err := Merge(s, u); err == nil {
		t.Error("lines that differ: no error")
	}
	short := &File{Path: "f", Status: 'M', Lines: []Line{ctx(1, 1, "a")}}
	if _, err := Merge(s, short); err == nil {
		t.Error("full diffs of two lengths: no error")
	}
}

func TestMergeEndOfLine(t *testing.T) {
	for _, tc := range []struct{ name, head, index, work string }{
		{"no newline everywhere", "a\nb", "a\nB", "a\nB2"},
		{"newline added in the work tree", "a\nb", "a\nb", "a\nb\n"},
		{"newline added in the index", "a\nb", "a\nb\n", "a\nb\n"},
		{"line added after an unterminated line", "a\nb", "a\nb\nc", "a\nb\nc\nd"},
		{"unterminated line removed", "a\nb", "a", "a\n"},
		{"carriage returns", "a\r\nb\r\nc\r\n", "a\r\nB\r\nc\r\n", "a\r\nB\r\nC\r\n"},
		{"carriage return on the last line", "a\r\nb\r", "a\r\nb\r\n", "a\r\nb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newTrio(t)
			tr.set(tc.head, tc.index, tc.work, true, true, true)
			s, u := tr.diffs(fullContext, true, true)
			if s == nil && u == nil {
				t.Skip("no change")
			}
			m, err := Merge(s, u)
			if err != nil {
				t.Fatal(err)
			}
			checkFullMerge(t, m, tc.head, tc.index, tc.work)
		})
	}

	tr := newTrio(t)
	tr.set("a\r\nb\r\n", "a\r\nB\r\n", "a\r\nB\r\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range m.File.Lines {
		if !l.CR {
			t.Errorf("CR lost: %+v", l)
		}
	}

	tr.set("a\nb", "a\nb", "a\nB", true, true, true)
	s, u = tr.diffs(fullContext, true, true)
	if m, err = Merge(s, u); err != nil {
		t.Fatal(err)
	}
	want := []Line{mrow(Context, 1, 1, "a", StageNone), mrow(Removed, 2, 0, "b", Unstaged), mrow(Added, 0, 2, "B", Unstaged)}
	want[1].NoEOL, want[2].NoEOL = true, true
	if !reflect.DeepEqual(m.File.Lines, want) {
		t.Errorf("got %+v", m.File.Lines)
	}
}

func TestMergePartialZones(t *testing.T) {
	base := numbered(60, "line ")
	edit := func(s string, n int) string {
		return strings.Replace(s, "line "+itoa(n)+"\n", "line "+itoa(n)+" x\n", 1)
	}

	t.Run("far zones", func(t *testing.T) {
		tr := newTrio(t)
		index, work := edit(base, 10), edit(edit(base, 10), 40)
		tr.set(base, index, work, true, true, true)
		s, u := tr.diffs("-U3", true, true)
		m, err := Merge(s, u)
		if err != nil {
			t.Fatal(err)
		}
		if !m.File.Partial || len(m.File.Lines) != 2+7+1+8 {
			t.Fatalf("partial %v, %d lines", m.File.Partial, len(m.File.Lines))
		}
		gaps := map[int]string{}
		for i, l := range m.File.Lines {
			if l.Kind == Gap {
				gaps[i] = l.Text
			}
		}
		wantGaps := map[int]string{0: "@@ -7,7 +7,7 @@", 9: "@@ -37,7 +37,7 @@"}
		if !reflect.DeepEqual(gaps, wantGaps) {
			t.Errorf("gaps %v, want %v", gaps, wantGaps)
		}
		checkPartialMerge(t, m, base, index, work)
	})

	t.Run("zones that overlap", func(t *testing.T) {
		tr := newTrio(t)
		index, work := edit(base, 10), edit(edit(base, 10), 14)
		tr.set(base, index, work, true, true, true)
		s, u := tr.diffs("-U3", true, true)
		m, err := Merge(s, u)
		if err != nil {
			t.Fatal(err)
		}
		gapCount := 0
		for _, l := range m.File.Lines {
			if l.Kind == Gap {
				gapCount++
			}
		}
		if gapCount != 1 || !m.File.Partial {
			t.Errorf("gaps %d, partial %v", gapCount, m.File.Partial)
		}
		checkPartialMerge(t, m, base, index, work)
	})

	t.Run("staged diff only far from the unstaged diff", func(t *testing.T) {
		tr := newTrio(t)
		index := strings.Replace(base, "line 20\n", "", 1)
		work := edit(index, 50)
		tr.set(base, index, work, true, true, true)
		s, u := tr.diffs("-U1", true, true)
		m, err := Merge(s, u)
		if err != nil {
			t.Fatal(err)
		}
		checkPartialMerge(t, m, base, index, work)
		var numbers []int
		for _, l := range m.File.Lines {
			if l.Kind != Gap && l.New > 0 {
				numbers = append(numbers, l.New)
			}
		}
		if want := []int{19, 20, 48, 49, 50}; !reflect.DeepEqual(numbers, want) {
			t.Errorf("working tree numbers %v, want %v", numbers, want)
		}
	})

	t.Run("full diff next to a partial diff", func(t *testing.T) {
		tr := newTrio(t)
		index, work := edit(base, 10), edit(edit(base, 10), 40)
		tr.set(base, index, work, true, true, true)
		s, _ := tr.diffs(fullContext, true, true)
		_, u := tr.diffs("-U3", true, true)
		m, err := Merge(s, u)
		if err != nil {
			t.Fatal(err)
		}
		if m.File.Partial || len(m.File.Lines) != 62 {
			t.Errorf("partial %v, %d lines", m.File.Partial, len(m.File.Lines))
		}
		checkFullMerge(t, m, base, index, work)
	})
}

func TestMergeRangeIsContiguous(t *testing.T) {
	tr := newTrio(t)
	tr.set("a\nb\nc\nd\ne\n", "a\nB\nc\nD\ne\n", "a\nB\nC\nD2\ne\nf\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	checkRangesContained(t, m)
}

func TestMergeTypeChange(t *testing.T) {
	plain := &File{Path: "f", Status: 'M', Lines: []Line{{Kind: Removed, Old: 1, Text: "a"}, {Kind: Added, New: 1, Text: "b"}}}
	typed := &File{Path: "f", Status: 'T', Lines: []Line{{Kind: Added, New: 1, Text: "target"}}}
	for _, c := range []struct {
		name             string
		staged, unstaged *File
	}{
		{"staged only", typed, nil},
		{"unstaged only", nil, typed},
		{"staged with plain unstaged", typed, plain},
		{"plain staged with unstaged", plain, typed},
		{"both", typed, typed},
	} {
		m, err := Merge(c.staged, c.unstaged)
		if !errors.Is(err, ErrTypeChange) || errors.Is(err, ErrMismatch) || m != nil {
			t.Errorf("%s: Merge = %v, %v; want ErrTypeChange only", c.name, m, err)
		}
	}
}
