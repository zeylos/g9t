package app

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// distinctLines makes lines that no other line of the file repeats, so that the rows of a diff name one line each.
func distinctLines(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%02d", prefix, i+1)
	}
	return out
}

// distinctEdit deletes, replaces and inserts some lines. Each new line has a tag that no other line has.
func distinctEdit(rng *rand.Rand, lines []string, tag string) []string {
	var out []string
	n := 0
	for _, l := range lines {
		switch rng.IntN(8) {
		case 0:
		case 1:
			n++
			out = append(out, fmt.Sprintf("%s-%d", tag, n))
		case 2:
			n++
			out = append(out, l, fmt.Sprintf("%s-%d", tag, n))
		default:
			out = append(out, l)
		}
	}
	return out
}

func distinctTrio(rng *rand.Rand, tag string) trio {
	head := distinctLines(tag+"h", 5+rng.IntN(10))
	index := head
	if rng.IntN(10) < 8 {
		index = distinctEdit(rng, head, tag+"i")
	}
	work := index
	if rng.IntN(2) == 0 {
		work = distinctEdit(rng, index, tag+"w")
	}
	f := trio{head: propNoise(rng, propText(head)), index: propNoise(rng, propText(index)), work: propNoise(rng, propText(work))}
	if rng.IntN(3) == 0 {
		f.work = f.index
	}
	switch rng.IntN(12) {
	case 0:
		f.head = absent
	case 1:
		f.index, f.work = absent, absent
	}
	return f
}

// oracleDiscardStaged builds the index and the working tree that a staged discard of the range must give, from the rows only:
// a taken staged added row leaves both, a taken staged removed row comes back in both, and each other row stays as it is.
func oracleDiscardStaged(f diff.File, rg diff.Range) (index, work string) {
	var idx, wt []diff.Line
	for i, l := range f.Lines {
		taken := i >= rg.Start && i < rg.End && l.Stage == diff.Staged
		var inIndex, inWork bool
		switch {
		case l.Kind == diff.Gap:
			continue
		case l.Kind == diff.Context:
			inIndex, inWork = true, true
		case l.Stage == diff.Staged && l.Kind == diff.Added:
			inIndex, inWork = !taken, !taken
		case l.Stage == diff.Staged:
			inIndex, inWork = taken, taken
		case l.Stage == diff.Unstaged && l.Kind == diff.Added:
			inWork = true
		default:
			inIndex = true
		}
		if inIndex {
			idx = append(idx, l)
		}
		if inWork {
			wt = append(wt, l)
		}
	}
	return joinRows(idx), joinRows(wt)
}

// propStagedRange picks a hunk or a selection that holds staged rows only, and puts the cursor and the selection on it.
func propStagedRange(rng *rand.Rand, h *harness, f diff.File) (diff.Range, bool) {
	var staged []int
	for i, l := range f.Lines {
		if l.Changed() && l.Stage == diff.Staged {
			staged = append(staged, i)
		}
	}
	if len(staged) == 0 {
		return diff.Range{}, false
	}
	from := staged[rng.IntN(len(staged))]
	rg := diff.Range{Start: from, End: from + 1}
	selected := rng.IntN(2) == 0
	if !selected {
		hunk, _ := diff.HunkAt(f, from)
		rg = diff.Range{Start: f.Hunks[hunk].Start, End: f.Hunks[hunk].End}
		if !stagedOnly(f, rg) {
			selected, rg = true, diff.Range{Start: from, End: from + 1}
		}
	} else {
		to := staged[rng.IntN(len(staged))]
		if wide := (diff.Range{Start: min(from, to), End: max(from, to) + 1}); stagedOnly(f, wide) {
			rg = wide
		}
	}
	if !h.goToIndex(from) {
		return rg, false
	}
	if selected {
		h.keys("V")
		for i := from; i < rg.End-1 && from == rg.Start; i++ {
			h.keys("j")
		}
		for i := from; i > rg.Start && from == rg.End-1; i-- {
			h.keys("k")
		}
	}
	return rg, true
}

// otherFiles describes everything but f1.txt: HEAD, the index entries and the working tree of the other files.
func otherFiles(t testing.TB, r *testutil.Repo) string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(r.Git("ls-files", "-s"), "\n") {
		if !strings.HasSuffix(l, "\tf1.txt") {
			out = append(out, l)
		}
	}
	return fmt.Sprintf("%s\n%s\n%+v\n%q", r.Git("rev-parse", "HEAD"), strings.Join(out, "\n"), state(t, r, "f2.txt"), workOf(t, r, "base.txt"))
}

// P4: a confirmed <C-x> on a hunk or a selection of staged rows gives, in the index and the working tree, the rows of the range as HEAD has them.
// The oracle uses the rows and no patch. When the product refuses, nothing changes.
func TestChangesDiscardStagedProperty(t *testing.T) {
	var succeeded atomic.Int32
	runProps(t, "discard staged", func(t *testing.T, seed uint64) bool {
		rng := rand.New(rand.NewPCG(seed, 31))
		files := map[string]trio{"f1.txt": distinctTrio(rng, "a"), "f2.txt": distinctTrio(rng, "b")}
		r := trioRepo(t, files)
		ok, done := stagedDiscardCase(t, r, rng)
		if done && ok {
			succeeded.Add(1)
		}
		return done
	})
	t.Cleanup(func() {
		n := succeeded.Load()
		t.Logf("%d of %d cases wrote", n, propCases())
		if n < int32(propCases()/4) && !t.Failed() {
			t.Errorf("only %d cases wrote", n)
		}
	})
}

func stagedDiscardCase(t *testing.T, r *testutil.Repo, rng *rand.Rand) (wrote, usable bool) {
	if !strings.Contains(r.Git("status", "--porcelain"), "f1.txt") {
		return false, false
	}
	h := changesView(t, r)
	h.treeAt("f1.txt")
	h.keys("<CR>")
	d := h.diff()
	if d.path != "f1.txt" || !d.bodyFocused || d.merged == nil || d.dv.File().Partial {
		return false, false
	}
	f := d.dv.File()
	rg, ok := propStagedRange(rng, h, f)
	if !ok {
		return false, false
	}
	return checkStagedDiscard(t, r, h, f, rg)
}

// checkStagedDiscard presses <C-x> on the staged range that the cursor and the selection hold, and checks the result against the rows.
func checkStagedDiscard(t *testing.T, r *testutil.Repo, h *harness, f diff.File, rg diff.Range) (wrote, usable bool) {
	t.Helper()
	snapshot, before, others := repoSnapshot(t, r), state(t, r, "f1.txt"), otherFiles(t, r)
	rows := strings.Join(h.rowsOf(f), "\n")
	h.keys("<C-x>")
	if _, open := h.a.input.(*confirmState); open {
		h.wantDialog(stagedTitle)
		h.keys("y")
	}
	h.finishAllOps()
	got := state(t, r, "f1.txt")
	if got == before {
		if after := repoSnapshot(t, r); after != snapshot {
			t.Errorf("a refusal wrote:\n%s\nwas:\n%s", after, snapshot)
		}
		_ = others
		if strings.HasPrefix(h.message(), "Discarded") {
			t.Errorf("message %q with no write\n%s", h.message(), rows)
		}
		return false, true
	}
	index, work := oracleDiscardStaged(f, rg)
	if before.head == absent && index == "" {
		index = absent
	}
	if before.head == absent && work == "" {
		work = absent
	}
	if got.index != index || got.work != work || got.head != before.head {
		t.Errorf("range %v of\n%s\nindex %q want %q\nworking tree %q want %q\nHEAD %q was %q", rg, rows, got.index, index, got.work, work, got.head, before.head)
	}
	if !strings.HasPrefix(h.message(), "Discarded") {
		t.Errorf("message %q after a write", h.message())
	}
	if now := otherFiles(t, r); now != others {
		t.Errorf("another file changed:\n%s\nwas:\n%s", now, others)
	}
	return true, true
}
