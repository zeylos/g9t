package git

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

const blankBlockSeed = 4

// blankBlock builds a base file with many blank lines and the same file with a block of 34 added lines.
// The block has two pairs of blank lines (rows 8-9 and 22-23) and some single blank lines.
func blankBlock(seed uint64) (base, block string) {
	rng := rand.New(rand.NewPCG(seed, 1))
	var lines []string
	for i := 0; i < 400; i++ {
		if rng.IntN(100) < 25 {
			lines = append(lines, "")
		} else {
			lines = append(lines, fmt.Sprintf("x%d = %d", i, i%5))
		}
	}
	pos := 100 + rng.IntN(200)
	var added []string
	for j := 0; j < 34; j++ {
		switch j {
		case 3, 8, 9, 15, 22, 23, 28:
			added = append(added, "")
		default:
			added = append(added, fmt.Sprintf("new%d()", j))
		}
	}
	withBlock := append(append(append([]string{}, lines[:pos]...), added...), lines[pos:]...)
	return strings.Join(lines, "\n") + "\n", strings.Join(withBlock, "\n") + "\n"
}

func countKinds(f diff.File) (added, removed int) {
	for _, l := range f.Lines {
		switch l.Kind {
		case diff.Added:
			added++
		case diff.Removed:
			removed++
		}
	}
	return
}

func stagePairOfBlanks(t *testing.T, tr *testutil.Repo, r *Repo) {
	t.Helper()
	ctx := context.Background()
	f, err := diff.Parse([]byte(fileDiff(t, r, sides(Index(), Worktree()), "f.py", -1)))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(f.Lines); i++ {
		a, b := f.Lines[i], f.Lines[i+1]
		if a.Kind != diff.Added || b.Kind != diff.Added || a.Text != "" || b.Text != "" {
			continue
		}
		p, err := diff.Patch(f, diff.Range{Start: i, End: i + 2}, diff.Forward)
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.ApplyPatch(ctx, p, true, false)
		mustOK(t, out, err)
		return
	}
	t.Fatal("no pair of added blank lines in the diff")
}

func TestStageBlankPairsLeavesNoDeletedLine(t *testing.T) {
	base, block := blankBlock(blankBlockSeed)
	tr, r := newWriteRepo(t)
	tr.Write("f.py", base)
	tr.Commit("base")
	tr.Write("f.py", block)
	stagePairOfBlanks(t, tr, r)
	stagePairOfBlanks(t, tr, r)

	un, err := diff.Parse([]byte(fileDiff(t, r, sides(Index(), Worktree()), "f.py", -1)))
	if err != nil {
		t.Fatal(err)
	}
	if added, removed := countKinds(un); removed != 0 || added != 30 {
		t.Errorf("unstaged diff: %d added, %d removed; want 30 added, 0 removed", added, removed)
	}
	st, err := diff.Parse([]byte(fileDiff(t, r, sides(Ref("HEAD"), Index()), "f.py", -1)))
	if err != nil {
		t.Fatal(err)
	}
	if added, removed := countKinds(st); removed != 0 || added != 4 {
		t.Errorf("staged diff: %d added, %d removed; want 4 added, 0 removed", added, removed)
	}
	for _, l := range st.Lines {
		if l.Kind == diff.Added && l.Text != "" {
			t.Errorf("staged line %q is not blank", l.Text)
		}
	}
}

func TestMinimalKeepsTheConfiguredAlgorithm(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("f.txt", "b\nc\n{\ne\na\n{\n\n}\nc\ne\na\nd\n")
	tr.Commit("base")
	tr.Write("f.txt", "}\na\n{\na\nd\nb\n\nd\n\n}\n\ne\n")
	seen := map[string]string{}
	for _, algo := range []string{"myers", "histogram", "patience"} {
		tr.Git("config", "diff.algorithm", algo)
		args := []string{"diff", "--no-color", "--no-ext-diff", "--default-prefix", "-U2147483647"}
		if algo == "myers" {
			args = append(args, "--minimal")
		}
		want := tr.Git(append(args, "--", "f.txt")...)
		got := strings.TrimSpace(fileDiff(t, r, sides(Index(), Worktree()), "f.txt", -1))
		if got != want {
			t.Errorf("%s: g9t diff differs from git diff:\n%s\n---\n%s", algo, got, want)
		}
		seen[algo] = got
	}
	if seen["myers"] == seen["histogram"] || seen["myers"] == seen["patience"] || seen["histogram"] == seen["patience"] {
		t.Error("the fixture gives the same diff for two algorithms")
	}
}

func threeValues(seed uint64, lines int) string {
	rng := rand.New(rand.NewPCG(seed, 7))
	var b strings.Builder
	for i := 0; i < lines; i++ {
		b.WriteString([]string{"a\n", "b\n", "c\n"}[rng.IntN(3)])
	}
	return b.String()
}

// plainDiff is the diff that g9t asked for before the fix.
func plainDiff(tr *testutil.Repo, extra ...string) string {
	args := []string{"diff", "--no-color", "--no-ext-diff", "--default-prefix", "--no-textconv", "--submodule=short", "-U2147483647"}
	return tr.Git(append(append(args, extra...), "--", "big.txt")...)
}

func TestMinimalIsOffAboveTheSizeLimit(t *testing.T) {
	tr, r := newWriteRepo(t)
	n := minimalMaxSideBytes/2 + 2000
	tr.Write("big.txt", threeValues(1, n))
	tr.Commit("base")
	tr.Write("big.txt", threeValues(2, n))
	got := strings.TrimSpace(fileDiff(t, r, sides(Index(), Worktree()), "big.txt", -1))
	if want := plainDiff(tr); got != want {
		t.Errorf("a file above the limit does not get the plain diff (%d and %d bytes)", len(got), len(want))
	}
	if got == plainDiff(tr, "--minimal") {
		t.Fatal("the fixture gives the same diff with and without --minimal")
	}
}

func TestMinimalAtTheSizeLimitGetsTheMinimalDiff(t *testing.T) {
	tr, r := newWriteRepo(t)
	n := minimalMaxSideBytes / 2
	tr.Write("big.txt", threeValues(1, n))
	tr.Commit("base")
	tr.Write("big.txt", threeValues(2, n))
	got := strings.TrimSpace(fileDiff(t, r, sides(Index(), Worktree()), "big.txt", -1))
	if want := plainDiff(tr, "--minimal"); got != want {
		t.Errorf("a file at the limit does not get the minimal diff (%d and %d bytes)", len(got), len(want))
	}
}

func TestStageLineAboveTheSizeLimit(t *testing.T) {
	tr, r := newWriteRepo(t)
	n := minimalMaxSideBytes/2 + 2000
	base := threeValues(1, n)
	tr.Write("big.txt", base)
	tr.Commit("base")
	tr.Write("big.txt", base+"tail\n")
	raw := fileDiff(t, r, sides(Index(), Worktree()), "big.txt", -1)
	f, err := diff.Parse([]byte(raw + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range f.Lines {
		if l.Kind != diff.Added {
			continue
		}
		p, err := diff.Patch(f, diff.Range{Start: i, End: i + 1}, diff.Forward)
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.ApplyPatch(context.Background(), p, true, false)
		mustOK(t, out, err)
		if got := tr.Git("diff", "--cached", "--numstat"); got != "1\t0\tbig.txt" {
			t.Errorf("numstat %q", got)
		}
		return
	}
	t.Fatal("no added line")
}

func TestMinimalLosesToTheDriverAlgorithm(t *testing.T) {
	tr, r := newWriteRepo(t)
	old, now := "b\nc\n{\ne\na\n{\n\n}\nc\ne\na\nd\n", "}\na\n{\na\nd\nb\n\nd\n\n}\n\ne\n"
	tr.Write(".gitattributes", "a.txt diff=hist\n")
	tr.Git("config", "diff.hist.algorithm", "histogram")
	tr.Write("a.txt", old)
	tr.Write("b.txt", old)
	tr.Commit("base")
	tr.Write("a.txt", now)
	tr.Write("b.txt", now)
	opts := []string{"diff", "--no-color", "--no-ext-diff", "--default-prefix", "-U2147483647"}
	gotA := strings.TrimSpace(fileDiff(t, r, sides(Index(), Worktree()), "a.txt", -1))
	if want := tr.Git(append(opts, "--histogram", "--", "a.txt")...); gotA != want {
		t.Errorf("a.txt does not follow its driver:\n%s\n---\n%s", gotA, want)
	}
	gotB := strings.TrimSpace(fileDiff(t, r, sides(Index(), Worktree()), "b.txt", -1))
	if want := tr.Git(append(opts, "--minimal", "--", "b.txt")...); gotB != want {
		t.Errorf("b.txt is not minimal:\n%s\n---\n%s", gotB, want)
	}
}

func TestMinimalReadsTheConfigOncePerRefresh(t *testing.T) {
	tr, r := newWriteRepo(t)
	var names []FileChange
	for i := 0; i < 20; i++ {
		p := fmt.Sprintf("f%02d.txt", i)
		tr.Write(p, "one\n")
		names = append(names, FileChange{Path: p, Status: 'M'})
	}
	tr.Commit("base")
	for _, c := range names {
		tr.Write(c.Path, "two\n")
	}
	reads := 0
	inner := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		if slices.Contains(args, "diff.algorithm") && slices.Contains(args, "--get") {
			reads++
		}
		return inner(ctx, dir, args)
	}
	ctx := context.Background()
	rp := resolve(t, r, sides(Index(), Worktree()))
	if _, err := r.Files(ctx, rp); err != nil {
		t.Fatal(err)
	}
	for _, c := range names {
		if _, err := r.FileDiff(ctx, rp, c, 3); err != nil {
			t.Fatal(err)
		}
	}
	if reads != 1 {
		t.Errorf("%d reads of diff.algorithm for 20 files, want 1", reads)
	}
}

func plainDiffOf(tr *testutil.Repo, path string, extra ...string) string {
	args := []string{"diff", "--no-color", "--no-ext-diff", "--default-prefix", "--no-textconv", "--submodule=short", "-U2147483647"}
	return tr.Git(append(append(args, extra...), "--", path)...)
}

func bigPair(t *testing.T, path string) (*testutil.Repo, *Repo) {
	t.Helper()
	tr, r := newWriteRepo(t)
	n := minimalMaxSideBytes/2 + 2000
	tr.Write(path, threeValues(1, n))
	tr.Commit("base")
	tr.Write(path, threeValues(2, n))
	return tr, r
}

func TestMinimalIsOffForACommitAboveTheSizeLimit(t *testing.T) {
	tr, r := bigPair(t, "big.txt")
	tr.Commit("change")
	got := strings.TrimSpace(fileDiff(t, r, Pair{Kind: PairCommit, Compare: Ref("HEAD")}, "big.txt", -1))
	if want := plainDiffOf(tr, "big.txt", "HEAD~1", "HEAD"); got != want {
		t.Errorf("a commit above the limit does not get the plain diff (%d and %d bytes)", len(got), len(want))
	}
}

func TestMinimalIsOffForTheStagedViewAboveTheSizeLimit(t *testing.T) {
	tr, r := bigPair(t, "big.txt")
	tr.Git("add", "big.txt")
	got := strings.TrimSpace(fileDiff(t, r, sides(Ref("HEAD"), Index()), "big.txt", -1))
	if want := plainDiffOf(tr, "big.txt", "--cached"); got != want {
		t.Errorf("the staged view above the limit does not get the plain diff (%d and %d bytes)", len(got), len(want))
	}
}

func TestMinimalIsOffForAPathWithANewline(t *testing.T) {
	const name = "big\nx"
	tr, r := bigPair(t, name)
	tr.Commit("change")
	got := strings.TrimSpace(fileDiff(t, r, Pair{Kind: PairCommit, Compare: Ref("HEAD")}, name, -1))
	if want := plainDiffOf(tr, name, "HEAD~1", "HEAD"); got != want {
		t.Errorf("a path with a newline does not get the plain diff (%d and %d bytes)", len(got), len(want))
	}
}
