package diff

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// textLines splits a text in lines that keep their line ending. The last line has none when the text has no final newline.
func textLines(s string) []string {
	var out []string
	for s != "" {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			return append(out, s)
		}
		out, s = append(out, s[:i+1]), s[i+1:]
	}
	return out
}

// oracleSplice reverts the staged rows of r on one side of the file, by the numbers of the rows on that side: no patch is used.
// num gives the 1-based number of row i on the side, or 0. It returns false when the result has a line with no newline before another line.
func oracleSplice(m *Merged, r Range, side string, head []string, num func(i int) int) (string, bool) {
	lines := textLines(side)
	drop := make([]bool, len(lines))
	insert := map[int][]string{}
	for i := r.Start; i < r.End && i < len(m.File.Lines); i++ {
		l := m.File.Lines[i]
		if l.Stage != Staged {
			continue
		}
		switch l.Kind {
		case Added:
			drop[num(i)-1] = true
		case Removed:
			at := len(lines)
			for j := i + 1; j < len(m.File.Lines); j++ {
				if m.File.Lines[j].Kind != Gap && num(j) > 0 {
					at = num(j) - 1
					break
				}
			}
			insert[at] = append(insert[at], head[l.Old-1])
		}
	}
	var out []string
	for i := 0; i <= len(lines); i++ {
		out = append(out, insert[i]...)
		if i < len(lines) && !drop[i] {
			out = append(out, lines[i])
		}
	}
	for i, l := range out {
		if i < len(out)-1 && !strings.HasSuffix(l, "\n") {
			return "", false
		}
	}
	return strings.Join(out, ""), true
}

func randomSmallText(rng *rand.Rand, lines []string, noise bool) string {
	var b strings.Builder
	for i, l := range lines {
		b.WriteString(l)
		if noise && rng.Intn(6) == 0 {
			b.WriteByte('\r')
		}
		if i < len(lines)-1 || !noise || rng.Intn(4) != 0 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func smallAlphabet(rng *rand.Rand, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = []string{"a", "b", ""}[rng.Intn(3)]
	}
	return out
}

func smallEdit(rng *rand.Rand, base []string, tag string) []string {
	cur := append([]string{}, base...)
	for e, edits := 0, 1+rng.Intn(3); e < edits; e++ {
		at := rng.Intn(len(cur) + 1)
		switch rng.Intn(4) {
		case 0:
			if at < len(cur) {
				cur = append(cur[:at:at], cur[at+1:]...)
			}
		case 1:
			if at < len(cur) {
				cur[at] = tag
			}
		default:
			ins := append(smallAlphabet(rng, 1+rng.Intn(2)), tag+fmt.Sprint(e))
			cur = append(cur[:at:at], append(ins, cur[at:]...)...)
		}
	}
	return cur
}

// twinTrio makes a file with two equal blocks, a staged change in the second block, and unstaged changes above or next to it.
func twinTrio(rng *rand.Rand) (head, index, work []string) {
	blk := smallAlphabet(rng, 5)
	fill := []string{"f0", "f1", "f2"}
	head = append(append(append([]string{}, blk...), fill...), blk...)
	at := len(blk) + len(fill) + 1 + rng.Intn(3)
	staged := []string{"S"}
	if rng.Intn(2) == 0 {
		staged = []string{blk[rng.Intn(len(blk))]}
	}
	index = append(append(append([]string{}, head[:at]...), staged...), head[at:]...)
	if rng.Intn(3) == 0 {
		index = append(append([]string{}, head[:at]...), head[at+1:]...)
	}
	work = append([]string{}, index...)
	switch rng.Intn(4) {
	case 0:
		work = append(append(append([]string{}, work[:len(blk)]...), "W1", "W2", "W3"), work[len(blk):]...)
	case 1:
		work = append(append(append([]string{}, work[:1]...), staged...), work[1:]...)
	case 2:
		if at+1 < len(work) {
			work[at+1] = "C"
		}
	default:
		work = work[1:]
	}
	return head, index, work
}

// TestRevertPatchRandom applies both patches of RevertPatch with real git on random triples, and compares the index and the working tree with an oracle.
// The oracle splices by the working tree numbers and the index numbers of the rows, and uses no patch.
func TestRevertPatchRandom(t *testing.T) {
	iterations := 40
	if testing.Short() {
		iterations = 8
	}
	for _, twins := range []bool{false, true} {
		t.Run(fmt.Sprintf("twins %v", twins), func(t *testing.T) {
			t.Parallel()
			tr := newTrio(t)
			rng := rand.New(rand.NewSource(61))
			count := map[string]int{}
			for it := 0; it < iterations; it++ {
				var head, index, work []string
				if twins {
					head, index, work = twinTrio(rng)
				} else {
					head = smallAlphabet(rng, 4+rng.Intn(8))
					index = smallEdit(rng, head, "I")
					work = index
					if rng.Intn(3) != 0 {
						work = smallEdit(rng, index, "W")
					}
				}
				noise := rng.Intn(3) == 0
				tc := trioContent{
					head: randomSmallText(rng, head, noise), index: randomSmallText(rng, index, noise), work: randomSmallText(rng, work, noise),
					hasHead: true, hasIndex: true, hasWork: true,
				}
				if !twins {
					switch rng.Intn(10) {
					case 0:
						tc.hasHead, tc.head = false, ""
					case 1:
						tc.hasIndex, tc.index, tc.hasWork, tc.work = false, "", false, ""
					case 2:
						tc.hasWork, tc.work = false, ""
					}
				}
				checkRevert(t, tr, rng, tc, count)
			}
			t.Logf("%v", count)
			if count["applied"] < iterations/2 {
				t.Errorf("too few applied patches: %v", count)
			}
		})
	}
}

func checkRevert(t *testing.T, tr trio, rng *rand.Rand, tc trioContent, count map[string]int) {
	t.Helper()
	c := tr.c
	tr.set(tc.head, tc.index, tc.work, tc.hasHead, tc.hasIndex, tc.hasWork)
	reset := func() {
		c.setIndex(tc.index, tc.hasIndex)
		c.setWork(tc.work, tc.hasWork)
	}
	headLines := textLines(tc.head)
	for _, unified := range allContexts {
		reset()
		s, u := tr.diffs(unified, tc.hasIndex, tc.hasWork)
		if s == nil {
			continue
		}
		m, err := Merge(s, u)
		if err != nil {
			t.Fatalf("head %q index %q work %q: %v", tc.head, tc.index, tc.work, err)
		}
		if m.File.Binary || len(m.File.Lines) == 0 {
			continue
		}
		ranges := []Range{{0, len(m.File.Lines)}}
		for _, h := range m.File.Hunks {
			ranges = append(ranges, Range(h))
		}
		for k := 0; k < 3; k++ {
			a := rng.Intn(len(m.File.Lines))
			ranges = append(ranges, Range{a, a + 1 + rng.Intn(len(m.File.Lines)-a)})
		}
		for _, r := range ranges {
			detail := fmt.Sprintf("%s %v\nhead %q index %q work %q\nrows %+v", unified, r, tc.head, tc.index, tc.work, m.File.Lines)
			rv, err := m.RevertPatch(r)
			if err != nil {
				if errors.Is(err, errNoContext) && unified == "-U0" {
					count["refused: no context in a -U0 diff"]++
					continue
				}
				if errors.Is(err, errNoContext) && m.File.Partial && m.File.Status == 'A' && !hasContextRow(m) {
					count["refused: partial diff of an added file with no context row"]++
					continue
				}
				if err.Error() == "diff: the file is not in the working tree" && !tc.hasWork && tc.hasIndex {
					count["refused: no working tree file"]++
					continue
				}
				t.Errorf("no patch: %v\n%s", err, detail)
				continue
			}
			if rv.N == 0 {
				if rv.Worktree != "" || rv.Index != "" {
					t.Errorf("a patch for no row\n%s", detail)
				}
				continue
			}
			wantWork, ok1 := oracleSplice(m, r, tc.work, headLines, func(i int) int { return m.File.Lines[i].New })
			wantIndex, ok2 := oracleSplice(m, r, tc.index, headLines, func(i int) int { return m.Origins[i].Index })
			if !ok1 || !ok2 {
				count["skipped: oracle needs a newline"]++
				continue
			}
			workExists, indexExists := tc.hasWork, tc.hasIndex
			if wantIndex == "" && !tc.hasHead {
				indexExists = false
			} else if wantIndex != "" {
				indexExists = true
			}
			if wantWork == "" && !tc.hasHead && !indexExists {
				workExists = false
			} else if wantWork != "" {
				workExists = true
			}
			reset()
			if err := CheckBase(rv.Worktree, []byte(tc.work), tc.hasWork); err != nil {
				t.Errorf("the guard refuses the exact patch: %v\n%s\n%s", err, rv.Worktree, detail)
				continue
			}
			if _, err := gitIn(c.r, rv.Worktree, "apply", "--whitespace=nowarn", "-"); err != nil {
				t.Errorf("working tree patch: %v\n%s\n%s", err, rv.Worktree, detail)
				continue
			}
			if _, err := gitIn(c.r, rv.Index, "apply", "--whitespace=nowarn", "--cached", "--reverse", "-"); err != nil {
				t.Errorf("index patch: %v\n%s\n%s", err, rv.Index, detail)
				continue
			}
			_, werr := os.Stat(filepath.Join(c.r.Dir, "f"))
			_, ierr := gitIn(c.r, "", "cat-file", "-e", ":f")
			if (werr == nil) != workExists || c.work() != wantWork {
				t.Errorf("working tree %q (exists %v), want %q (exists %v)\n%s\n%s", c.work(), werr == nil, wantWork, workExists, rv.Worktree, detail)
			}
			if (ierr == nil) != indexExists || c.index() != wantIndex {
				t.Errorf("index %q (exists %v), want %q (exists %v)\n%s\n%s", c.index(), ierr == nil, wantIndex, indexExists, rv.Index, detail)
			}
			count["applied"]++
		}
	}
}

func hasContextRow(m *Merged) bool {
	for _, l := range m.File.Lines {
		if l.Kind == Context {
			return true
		}
	}
	return false
}

func revertOf(t *testing.T, head, index, work string, hasHead, hasIndex, hasWork bool, from, to string) (*Merged, Revert) {
	t.Helper()
	m, rv, err := revertWith(t, fullContext, head, index, work, hasHead, hasIndex, hasWork, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return m, rv
}

// revertWith returns the error of RevertPatch for the rows from to to, with the diffs made by git with the unified option.
func revertWith(t *testing.T, unified, head, index, work string, hasHead, hasIndex, hasWork bool, from, to string) (*Merged, Revert, error) {
	t.Helper()
	tr := newTrio(t)
	tr.set(head, index, work, hasHead, hasIndex, hasWork)
	s, u := tr.diffs(unified, hasIndex, hasWork)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	r := Range{-1, -1}
	for i, l := range m.File.Lines {
		if rowName(l) == from && r.Start < 0 {
			r.Start = i
		}
		if rowName(l) == to {
			r.End = i + 1
		}
	}
	if r.Start < 0 || r.End < 0 {
		t.Fatalf("no rows %q to %q in %+v", from, to, m.File.Lines)
	}
	rv, err := m.RevertPatch(r)
	return m, rv, err
}

func rowName(l Line) string {
	sign := map[Kind]string{Added: "+", Removed: "-", Context: " "}[l.Kind]
	mark := map[Stage]string{Staged: "S", Unstaged: "U", IndexOnly: "I"}[l.Stage]
	return sign + mark + l.Text
}

func spaced(s string) string { return strings.Join(strings.Fields(s), "\n") + "\n" }

// The working tree has an unstaged copy of the staged line in the first block: the patch must name the second block by its number.
func TestRevertPatchWorktreeUsesWorkingTreeNumbers(t *testing.T) {
	head := spaced("a b c d e f g h a b c d e f")
	index := spaced("a b c d e f g h a b c X d e f")
	work := spaced("a b c X d e f g h a b c X d e F")
	_, rv := revertOf(t, head, index, work, true, true, true, "+SX", "+SX")
	t.Logf("working tree patch:\n%s\nindex patch:\n%s", rv.Worktree, rv.Index)
	wantWork := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -10,7 +10,6 @@\n a\n b\n c\n-X\n d\n e\n F\n"
	if rv.Worktree != wantWork {
		t.Errorf("working tree patch:\n%s\nwant:\n%s", rv.Worktree, wantWork)
	}
	if !strings.Contains(rv.Index, "@@ -9,") {
		t.Errorf("index patch has no index numbers:\n%s", rv.Index)
	}
}

func TestRevertPatchHeaders(t *testing.T) {
	t.Run("a file that vanishes", func(t *testing.T) {
		_, rv := revertOf(t, "", "one\ntwo\n", "one\ntwo\n", false, true, true, "+Sone", "+Stwo")
		want := "diff --git a/f b/f\n--- a/f\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-one\n-two\n"
		if rv.Worktree != want || !rv.WorktreeDeletes || rv.WorktreeCreates || rv.IndexCreates {
			t.Errorf("%+v", rv)
		}
	})
	t.Run("a file that stays because the working tree has another line", func(t *testing.T) {
		_, rv := revertOf(t, "", "one\ntwo\n", "one\ntwo\nthree\n", false, true, true, "+Sone", "+Stwo")
		if rv.WorktreeDeletes || strings.Contains(rv.Worktree, "/dev/null") {
			t.Errorf("%+v", rv)
		}
	})
	t.Run("a file that comes back", func(t *testing.T) {
		_, rv := revertOf(t, "one\ntwo\n", "", "", true, false, false, "-Sone", "-Stwo")
		want := "diff --git a/f b/f\nnew file mode 100644\n--- /dev/null\n+++ b/f\n@@ -0,0 +1,2 @@\n+one\n+two\n"
		if rv.Worktree != want || !rv.WorktreeCreates || !rv.IndexCreates {
			t.Errorf("%+v", rv)
		}
		if !strings.Contains(rv.Index, "deleted file mode 100644\n--- a/f\n+++ /dev/null\n@@ -1,2 +0,0 @@") {
			t.Errorf("index patch:\n%s", rv.Index)
		}
	})
	t.Run("some rows of a file that comes back", func(t *testing.T) {
		_, rv := revertOf(t, "one\ntwo\nthree\n", "", "", true, false, false, "-Stwo", "-Stwo")
		if !strings.Contains(rv.Worktree, "@@ -0,0 +1 @@\n+two\n") || !strings.Contains(rv.Index, "@@ -1 +0,0 @@\n-two\n") {
			t.Errorf("%+v", rv)
		}
	})
	t.Run("an untracked file where the index has no entry", func(t *testing.T) {
		_, rv := revertOf(t, "one\ntwo\n", "", "mine\n", true, false, true, "-Stwo", "-Stwo")
		if rv.WorktreeCreates || !rv.IndexCreates {
			t.Errorf("%+v", rv)
		}
	})
}

// The working tree file vanishes only when the index entry vanishes too. The same rule holds for every size of context.
func TestRevertPatchVanishesWithTheIndexEntryForEveryContext(t *testing.T) {
	for _, tc := range []struct {
		name, index, work, from, to string
		vanishes                    bool
	}{
		{"an index line that the working tree lacks keeps both files", "X\nY\n", "X\n", "+SX", "+SX", false},
		{"all index lines are taken", "X\nY\n", "X\nY\n", "+SX", "+SY", true},
		{"the working tree has another line", "X\nY\n", "X\nY\nW\n", "+SX", "+SY", false},
		{"one line only", "X\n", "X\n", "+SX", "+SX", true},
		{"an index line stays in the index", "X\nY\n", "X\nY\n", "+SX", "+SX", false},
	} {
		for _, unified := range allContexts {
			t.Run(tc.name+" "+unified, func(t *testing.T) {
				_, rv, err := revertWith(t, unified, "", tc.index, tc.work, false, true, true, tc.from, tc.to)
				if errors.Is(err, errNoContext) && unified != fullContext {
					t.Skip("a partial diff of an added file has no context row: the index patch has no context")
				}
				if err != nil {
					t.Fatal(err)
				}
				if rv.WorktreeDeletes != tc.vanishes || strings.Contains(rv.Worktree, "/dev/null") != tc.vanishes {
					t.Errorf("deletes %v, want %v\n%s", rv.WorktreeDeletes, tc.vanishes, rv.Worktree)
				}
			})
		}
	}
}

// The working tree has no file and the index has one: the restored lines would make a file that holds only them.
func TestRevertPatchRefusesAMissingWorkingTreeFile(t *testing.T) {
	t.Run("an unstaged deletion", func(t *testing.T) {
		_, _, err := revertWith(t, fullContext, "a\nX\nb\n", "a\nb\n", "", true, true, false, "-SX", "-SX")
		if err == nil || err.Error() != "diff: the file is not in the working tree" {
			t.Fatalf("error %v", err)
		}
	})
	t.Run("a staged deletion keeps working", func(t *testing.T) {
		_, rv, err := revertWith(t, fullContext, "a\nX\nb\n", "", "", true, false, false, "-Sa", "-Sb")
		if err != nil || !rv.WorktreeCreates {
			t.Fatalf("%+v %v", rv, err)
		}
	})
}

func TestSetFileMode(t *testing.T) {
	for _, line := range []string{"new file mode 100644", "deleted file mode 100644"} {
		patch := "diff --git a/f b/f\n" + line + "\n--- a/f\n+++ b/f\n@@ -1 +1 @@\n-new file mode 100644\n+x\n"
		got := SetFileMode(patch, "100755")
		if want := strings.Replace(patch, line, strings.Replace(line, "100644", "100755", 1), 1); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if patch := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1 +1 @@\n-x\n+y\n"; SetFileMode(patch, "100755") != patch {
		t.Error("a patch with no mode line changed")
	}
}

const (
	noTrailing   = "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -2,2 +2 @@\n b\n-X\n"
	insertAfter2 = "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -2,0 +3 @@\n+Z\n"
)

func TestCheckBase(t *testing.T) {
	patch := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -2,3 +2,2 @@\n b\n-X\n c\n"
	for _, tc := range []struct {
		name    string
		content string
		exists  bool
		patch   string
		ok      bool
	}{
		{"exact", "a\nb\nX\nc\nd\n", true, patch, true},
		{"the same lines at another number", "b\nX\nc\nd\n", true, patch, false},
		{"another line", "a\nb\nY\nc\n", true, patch, false},
		{"file too short", "a\nb\n", true, patch, false},
		{"a carriage return the patch lacks", "a\nb\r\nX\nc\n", true, patch, false},
		{"no final newline in the file", "a\nb\nX\nc", true, patch, false},
		{"no file", "", false, patch, false},
		{"no final newline in the patch", "a\nb\nX\nc", true, patch + "\\ No newline at end of file\n", true},
		{"a final newline the patch denies", "a\nb\nX\nc\n", true, patch + "\\ No newline at end of file\n", false},
		{"a carriage return in the patch", "a\nb\r\nX\nc\n", true, strings.Replace(patch, " b\n", " b\r\n", 1), true},
		{"a file that must not exist", "", false, "diff --git a/f b/f\nnew file mode 100644\n--- /dev/null\n+++ b/f\n@@ -0,0 +1 @@\n+x\n", true},
		{"a file that exists but must not", "x\n", true, "diff --git a/f b/f\nnew file mode 100644\n--- /dev/null\n+++ b/f\n@@ -0,0 +1 @@\n+x\n", false},
		{"no trailing context, not at the end", "a\nb\nX\nc\n", true, noTrailing, false},
		{"no trailing context, at the end", "a\nb\nX\n", true, noTrailing, true},
		{"no trailing context, no final newline", "a\nb\nX", true, noTrailing + "\\ No newline at end of file\n", true},
		{"an insertion with no context, not at the end", "a\nb\nc\n", true, insertAfter2, false},
		{"an insertion with no context, at the end", "a\nb\n", true, insertAfter2, true},
		{"no leading context in the middle of the file", "a\nb\nX\nc\nd\n", true, "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -3,2 +3 @@\n-X\n c\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckBase(tc.patch, []byte(tc.content), tc.exists); (err == nil) != tc.ok {
				t.Errorf("error %v, want ok %v", err, tc.ok)
			}
		})
	}
}

// git has no option to refuse a hunk that it finds at another place: it applies the hunk with an offset.
// CheckBase sees the displaced hunk.
func TestCheckBaseSeesWhatGitAppliesWithAnOffset(t *testing.T) {
	tr := newTrio(t)
	c := tr.c
	work := spaced("a b c d e f g h a b c X d e f")
	tr.set(work, work, work, true, true, true)
	patch := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -2,5 +2,4 @@\n b\n c\n-X\n d\n e\n"
	cmd := exec.Command("git", "apply", "-v", "-")
	cmd.Dir, cmd.Env, cmd.Stdin = c.r.Dir, c.r.Env(), strings.NewReader(patch)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "offset 8") {
		t.Fatalf("git did not apply the patch with an offset: %v %q", err, out)
	}
	if CheckBase(patch, []byte(work), true) == nil {
		t.Error("CheckBase accepts a patch that git applies with an offset")
	}
}

// git looks for a hunk with no trailing context at the end of the file only. It does not use the line numbers of the hunk.
func TestCheckBaseSeesAHunkThatGitMovesToTheEnd(t *testing.T) {
	tr := newTrio(t)
	c := tr.c
	work := "a\nb\nX\nc\nb\nX\n"
	tr.set(work, work, work, true, true, true)
	cmd := exec.Command("git", "apply", "-v", "-")
	cmd.Dir, cmd.Env, cmd.Stdin = c.r.Dir, c.r.Env(), strings.NewReader(noTrailing)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "offset 3") || c.work() != "a\nb\nX\nc\nb\n" {
		t.Fatalf("git did not move the hunk to the end: %v %q work %q", err, out, c.work())
	}
	if CheckBase(noTrailing, []byte(work), true) == nil {
		t.Error("CheckBase accepts a hunk that git moves to the end")
	}
}

func TestRevertPatchWholeFile(t *testing.T) {
	for _, tc := range []struct {
		name              string
		head, index, work string
		from, to          string
		want              bool
	}{
		{"every changed row is staged and taken", "a\nb\n", "a\nX\nb\n", "a\nX\nb\n", "+SX", "+SX", true},
		{"a staged row is not taken", "a\nb\n", "a\nX\nY\nb\n", "a\nX\nY\nb\n", "+SX", "+SX", false},
		{"an unstaged row stays", "a\nb\n", "a\nX\nb\n", "a\nX\nb\nW\n", "+SX", "+SX", false},
		{"an index only row stays", "a\nb\n", "a\nX\nY\nb\n", "a\nX\nb\n", "+SX", "+SX", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, rv, err := revertWith(t, fullContext, tc.head, tc.index, tc.work, true, true, true, tc.from, tc.to)
			if err != nil {
				t.Fatal(err)
			}
			if rv.WholeFile != tc.want {
				t.Errorf("WholeFile %v, want %v", rv.WholeFile, tc.want)
			}
		})
	}
}
