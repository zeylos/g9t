package diff

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// predictSide returns the content of the side that a patch changes, as the model says: the index for a stage or an unstage, the working tree for a discard.
func predictSide(m *Merged, picked func(i int) bool, action string) string {
	var rows []Line
	for i, l := range m.File.Lines {
		in := m.Origins[i].Index > 0
		if action == "discard" {
			in = l.New > 0
		}
		switch {
		case !picked(i):
		case action != "discard" && l.Stage == IndexOnly:
			in = false
		case action == "stage" && l.Stage == Unstaged, action == "unstage" && l.Stage == Staged:
			in = !in
		case action == "discard" && (l.Stage == Unstaged || l.Stage == IndexOnly):
			in = !in
		}
		if in {
			rows = append(rows, l)
		}
	}
	var b strings.Builder
	for i, l := range rows {
		b.WriteString(l.Text)
		if l.CR {
			b.WriteByte('\r')
		}
		if i < len(rows)-1 || !l.NoEOL {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

type patchAction struct {
	name  string
	build func(*Merged, Range) (string, int, error)
	args  []string
}

var patchActions = []patchAction{
	{"stage", (*Merged).StagePatch, []string{"apply", "--cached", "-"}},
	{"unstage", (*Merged).UnstagePatch, []string{"apply", "--cached", "--reverse", "-"}},
	{"discard", (*Merged).DiscardPatch, []string{"apply", "--reverse", "-"}},
}

var (
	allContexts   = []string{fullContext, "-U0", "-U1", "-U3"}
	allAlgorithms = [][]string{nil, {"--minimal"}}
)

type trioContent struct {
	head, index, work          string
	hasHead, hasIndex, hasWork bool
}

// checkPatches builds the patches of every hunk, of the whole file and of random ranges of the merged file of each context and algorithm, applies them with git, and compares the result with the model of the full merge.
func checkPatches(t *testing.T, tr trio, rng *rand.Rand, tc trioContent, contexts []string, algorithms [][]string, randomRanges int, applied map[string]int) {
	t.Helper()
	c := tr.c
	tr.set(tc.head, tc.index, tc.work, tc.hasHead, tc.hasIndex, tc.hasWork)
	reset := func() {
		c.setIndex(tc.index, tc.hasIndex)
		c.setWork(tc.work, tc.hasWork)
	}
	done := map[string]bool{}
	for _, alg := range algorithms {
		reset()
		fs, fu := tr.diffs(fullContext, tc.hasIndex, tc.hasWork, alg...)
		if fs == nil && fu == nil {
			return
		}
		full, err := Merge(fs, fu)
		if err != nil {
			t.Fatalf("head %q index %q work %q: %v", tc.head, tc.index, tc.work, err)
		}
		fullRow := map[rowID]int{}
		for i, l := range full.File.Lines {
			fullRow[rowID{l.Old, full.Origins[i].Index, l.New}] = i
		}
		for _, unified := range contexts {
			reset()
			s, u := tr.diffs(unified, tc.hasIndex, tc.hasWork, alg...)
			m, err := Merge(s, u)
			if err != nil {
				t.Fatalf("%s %v: head %q index %q work %q: %v", unified, alg, tc.head, tc.index, tc.work, err)
			}
			key := fmt.Sprintf("%+v %+v", s, u)
			if done[key] {
				continue
			}
			done[key] = true
			ranges := []Range{{0, len(m.File.Lines)}}
			for _, h := range m.File.Hunks {
				ranges = append(ranges, Range(h))
			}
			for k, n := 0, len(m.File.Lines); k < randomRanges && n > 0; k++ {
				a := rng.Intn(n)
				ranges = append(ranges, Range{a, a + 1 + rng.Intn(n-a)})
			}
			seen := map[Range]bool{}
			for _, r := range ranges {
				if seen[r] {
					continue
				}
				seen[r] = true
				picked := map[int]bool{}
				for i := r.Start; i < r.End; i++ {
					if l := m.File.Lines[i]; l.Kind != Gap {
						picked[fullRow[rowID{l.Old, m.Origins[i].Index, l.New}]] = true
					}
				}
				for _, a := range patchActions {
					patch, n, err := a.build(m, r)
					detail := fmt.Sprintf("%s %s %v %v\nhead %q index %q work %q\nmerged %+v\nfull %+v\npatch:\n%s", a.name, unified, alg, r, tc.head, tc.index, tc.work, m.File.Lines, full.File.Lines, patch)
					switch {
					case errors.Is(err, errNoContext):
						applied["no context"]++
						continue
					case err != nil:
						t.Errorf("%s: no patch: %v\n%s", a.name, err, detail)
						continue
					case n == 0:
						if patch != "" {
							t.Errorf("%s: a patch for no line\n%s", a.name, detail)
						}
						continue
					}
					reset()
					_, err = gitIn(c.r, patch, a.args...)
					want := predictSide(full, func(i int) bool { return picked[i] }, a.name)
					got, other, wantOther := c.index(), c.work(), tc.work
					if a.name == "discard" {
						got, other, wantOther = c.work(), c.index(), tc.index
					}
					c.record(a.name, err, got, want, detail)
					if err == nil && other != wantOther {
						t.Errorf("%s changed the other side: got %q, want %q\n%s", a.name, other, wantOther, detail)
					}
					applied[a.name]++
				}
			}
		}
	}
}

func TestMergeRandomStageAndUnstage(t *testing.T) {
	iterations := 28
	if testing.Short() {
		iterations = 10
	}
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed line endings %v", mixed), func(t *testing.T) {
			t.Parallel()
			tr := newTrio(t)
			rng := rand.New(rand.NewSource(23))
			applied := map[string]int{}
			for it := 0; it < iterations; it++ {
				var tc trioContent
				tc.head, tc.hasHead = randomContent(rng, mixed)
				tc.index, tc.hasIndex = randomContent(rng, mixed)
				tc.work, tc.hasWork = randomContent(rng, mixed)
				if rng.Intn(6) == 0 {
					tc.head, tc.hasHead = "", false
				}
				if rng.Intn(6) == 0 {
					tc.index, tc.hasIndex = "", false
				}
				if rng.Intn(6) == 0 {
					tc.work, tc.hasWork = "", false
				}
				if rng.Intn(3) == 0 {
					tc.work, tc.hasWork = tc.index, tc.hasIndex
				}
				checkPatches(t, tr, rng, tc, allContexts, allAlgorithms, 1, applied)
			}
			t.Logf("applied %v", applied)
			for _, a := range patchActions {
				if applied[a.name] < iterations/2 {
					t.Errorf("too few %s patches: %v", a.name, applied)
				}
			}
		})
	}
}

type rowID struct{ old, index, new int }

func TestMergeRandomPartialPatches(t *testing.T) {
	iterations := 6
	if testing.Short() {
		iterations = 4
	}
	tr := newTrio(t)
	rng := rand.New(rand.NewSource(31))
	applied := map[string]int{}
	for it := 0; it < iterations; it++ {
		headWords := randomWords(rng, 20+rng.Intn(30))
		indexWords := editWords(rng, headWords, 10)
		workWords := editWords(rng, indexWords, 10)
		tc := trioContent{
			head: joinWords(headWords, true), index: joinWords(indexWords, true), work: joinWords(workWords, true),
			hasHead: true, hasIndex: true, hasWork: true,
		}
		checkPatches(t, tr, rng, tc, allContexts[1:], allAlgorithms, 2, applied)
	}
	t.Logf("applied %v", applied)
	for _, a := range patchActions {
		if applied[a.name] < iterations {
			t.Errorf("too few %s patches: %v", a.name, applied)
		}
	}
}

// rowsWhere returns the positions of the merged lines that satisfy the test.
func rowsWhere(m *Merged, test func(Line) bool) []int {
	var rows []int
	for i, l := range m.File.Lines {
		if test(l) {
			rows = append(rows, i)
		}
	}
	return rows
}

func replaceLine(content string, n int, with string) string {
	return strings.Replace(content, "line "+itoa(n)+"\n", with, 1)
}

// TestMergePatchAcrossGap covers a merged hunk that crosses a Gap of a source diff: 2*context+1 lines that only the index added lie between two lines that the working tree edits.
func TestMergePatchAcrossGap(t *testing.T) {
	head := numbered(60, "line ")
	for _, context := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("context %d", context), func(t *testing.T) {
			index := replaceLine(head, 21, strings.Repeat("new\n", 2*context+1)+"line 21\n")
			work := replaceLine(replaceLine(index, 20, "line 20 w\n"), 21, "line 21 w\n")
			tr := newTrio(t)
			c := tr.c
			read := func() *Merged {
				tr.set(head, index, work, true, true, true)
				s, u := tr.diffs(fmt.Sprintf("-U%d", context), true, true)
				m, err := Merge(s, u)
				if err != nil {
					t.Fatal(err)
				}
				if len(m.File.Hunks) != 1 || len(m.Unstaged.Hunks) < 2 {
					t.Fatalf("the model must have one merged hunk across a gap: %v, %v", m.File.Hunks, m.Unstaged.Hunks)
				}
				return m
			}
			whole := func(m *Merged) Range { return Range{0, len(m.File.Lines)} }
			t.Run("stage all", func(t *testing.T) {
				m := read()
				patch, n, err := m.StagePatch(whole(m))
				if err != nil || n != 4 {
					t.Fatalf("n %d, error %v", n, err)
				}
				if _, err := gitIn(c.r, patch, "apply", "--cached", "-"); err != nil {
					t.Fatalf("%v\n%s", err, patch)
				}
				if got := c.index(); got != work {
					t.Errorf("index %q, want %q", got, work)
				}
			})
			t.Run("stage the first removal", func(t *testing.T) {
				m := read()
				rows := rowsWhere(m, func(l Line) bool { return l.Stage == Unstaged && l.Kind == Removed })
				patch, n, err := m.StagePatch(Range{rows[0], rows[0] + 1})
				if err != nil || n != 1 {
					t.Fatalf("n %d, error %v", n, err)
				}
				if _, err := gitIn(c.r, patch, "apply", "--cached", "-"); err != nil {
					t.Fatalf("%v\n%s", err, patch)
				}
				if got, want := c.index(), replaceLine(index, 20, ""); got != want {
					t.Errorf("index %q, want %q", got, want)
				}
			})
			t.Run("discard all", func(t *testing.T) {
				m := read()
				patch, _, err := m.DiscardPatch(whole(m))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := gitIn(c.r, patch, "apply", "--reverse", "-"); err != nil {
					t.Fatalf("%v\n%s", err, patch)
				}
				if got := c.work(); got != index {
					t.Errorf("working tree %q, want %q", got, index)
				}
				if got := c.index(); got != index {
					t.Errorf("index %q changed", got)
				}
			})
			t.Run("discard the first added line", func(t *testing.T) {
				m := read()
				rows := rowsWhere(m, func(l Line) bool { return l.Stage == Unstaged && l.Kind == Added })
				patch, n, err := m.DiscardPatch(Range{rows[0], rows[0] + 1})
				if err != nil || n != 1 {
					t.Fatalf("n %d, error %v", n, err)
				}
				if _, err := gitIn(c.r, patch, "apply", "--reverse", "-"); err != nil {
					t.Fatalf("%v\n%s", err, patch)
				}
				if got, want := c.work(), strings.Replace(work, "line 20 w\n", "", 1); got != want {
					t.Errorf("working tree %q, want %q", got, want)
				}
			})
			t.Run("unstage all", func(t *testing.T) {
				m := read()
				patch, n, err := m.UnstagePatch(whole(m))
				if err != nil || n != 2*context+1 {
					t.Fatalf("n %d, error %v", n, err)
				}
				if _, err := gitIn(c.r, patch, "apply", "--cached", "--reverse", "-"); err != nil {
					t.Fatalf("%v\n%s", err, patch)
				}
				if got := c.index(); got != head {
					t.Errorf("index %q, want %q", got, head)
				}
			})
		})
	}
}

// TestMergePatchAcrossGapUnstage covers the mirror case: lines that the working tree removed lie between two lines that the index edited.
func TestMergePatchAcrossGapUnstage(t *testing.T) {
	head := numbered(60, "line ")
	for _, context := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("context %d", context), func(t *testing.T) {
			first, last := 20, 21+2*context+1
			index := replaceLine(replaceLine(head, first, "line "+itoa(first)+" s\n"), last, "line "+itoa(last)+" s\n")
			work := index
			for k := first + 1; k < last; k++ {
				work = replaceLine(work, k, "")
			}
			tr := newTrio(t)
			c := tr.c
			tr.set(head, index, work, true, true, true)
			s, u := tr.diffs(fmt.Sprintf("-U%d", context), true, true)
			m, err := Merge(s, u)
			if err != nil {
				t.Fatal(err)
			}
			if len(m.File.Hunks) != 1 || len(m.Staged.Hunks) < 2 {
				t.Fatalf("the model must have one merged hunk across a gap: %v, %v", m.File.Hunks, m.Staged.Hunks)
			}
			patch, n, err := m.UnstagePatch(Range{0, len(m.File.Lines)})
			if err != nil || n != 4 {
				t.Fatalf("n %d, error %v", n, err)
			}
			if _, err := gitIn(c.r, patch, "apply", "--cached", "--reverse", "-"); err != nil {
				t.Fatalf("%v\n%s", err, patch)
			}
			if got := c.index(); got != head {
				t.Errorf("index %q, want %q", got, head)
			}
			tr.set(head, index, work, true, true, true)
			patch, n, err = m.StagePatch(Range{0, len(m.File.Lines)})
			if err != nil || n != 2*context+1 {
				t.Fatalf("n %d, error %v", n, err)
			}
			if _, err := gitIn(c.r, patch, "apply", "--cached", "-"); err != nil {
				t.Fatalf("%v\n%s", err, patch)
			}
			if got := c.index(); got != work {
				t.Errorf("index %q, want %q", got, work)
			}
		})
	}
}

func TestMergePatchNothingToTake(t *testing.T) {
	tr := newTrio(t)
	tr.set("a\nb\n", "a\nb\n", "a\nc\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	patch, n, err := m.UnstagePatch(Range{0, len(m.File.Lines)})
	if patch != "" || n != 0 || err != nil {
		t.Errorf("unstage with no staged change: %q, %d, %v", patch, n, err)
	}
	patch, n, err = m.StagePatch(Range{0, 1})
	if patch != "" || n != 0 || err != nil {
		t.Errorf("stage of a context line: %q, %d, %v", patch, n, err)
	}
	if _, n, err = m.StagePatch(Range{0, len(m.File.Lines)}); n != 2 || err != nil {
		t.Errorf("stage all: %d, %v", n, err)
	}
	bin := &File{Path: "f", Status: 'M', Binary: true}
	m, err = Merge(nil, bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = m.StagePatch(Range{0, 0}); err == nil {
		t.Error("a binary file has no patch")
	}
}
