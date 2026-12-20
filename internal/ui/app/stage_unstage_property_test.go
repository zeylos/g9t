package app

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// With no repeated line, git cannot realign the lines, so the cursor must land on the same place after s and after u.
func TestUnstageLandsAsStageDoesProperty(t *testing.T) {
	runUnstageProperty(t, true)
}

// With repeated lines, git can realign the lines, so only the index and the cursor rules that hold for any diff are checked.
func TestUnstageOfRepeatedLinesKeepsTheIndexProperty(t *testing.T) {
	runUnstageProperty(t, false)
}

func runUnstageProperty(t *testing.T, unique bool) {
	const cases = 60
	var ran atomic.Int32
	for seed := uint64(1); seed <= cases; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			if unstageCase(t, seed, unique) {
				ran.Add(1)
			}
		})
	}
	t.Cleanup(func() {
		if n := ran.Load(); n < cases/3 {
			t.Errorf("only %d of %d cases ran", n, cases)
		}
	})
}

func uniqueLines(_ *rand.Rand, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("b%d", i)
	}
	return out
}

func uniqueEdit(rng *rand.Rand, base []string, tag string) []string {
	cur := append([]string{}, base...)
	next := 0
	for e, edits := 0, 1+rng.IntN(4); e < edits && len(cur) >= 4; e++ {
		at, k := rng.IntN(len(cur)), 1+rng.IntN(4)
		var ins []string
		for j := 0; j < k; j++ {
			next++
			ins = append(ins, fmt.Sprintf("%s%d_%d", tag, e, next))
		}
		switch rng.IntN(3) {
		case 0:
			cur = append(cur[:at], append(ins, cur[at:]...)...)
		case 1:
			cur = append(cur[:at], cur[min(len(cur), at+k):]...)
		default:
			cur = append(cur[:at], append(ins, cur[min(len(cur), at+rng.IntN(3)+1):]...)...)
		}
	}
	return cur
}

// basePos is the base-side position of the line i: its number, plus 0.5 when the line has none.
func basePos(f diff.File, i int) float64 {
	for j := i; j >= 0; j-- {
		if l := f.Lines[j]; l.Old > 0 && l.Kind != diff.Gap {
			if j == i {
				return float64(l.Old)
			}
			return float64(l.Old) + 0.5
		}
	}
	return 0
}

// changedBeforeRow is the place of a row that does not depend on the context rows: the changed rows above it, and whether it is one.
// An unstage turns the removed lines that it acts on into context rows, a stage drops them, so the row indexes of the mirrored views differ.
func changedBeforeRow(f diff.File, idx int) string {
	n := 0
	for _, l := range f.Lines[:idx] {
		if isChanged(l) {
			n++
		}
	}
	return fmt.Sprintf("%d:%v", n, isChanged(f.Lines[idx]))
}

// changeLines lists the added and removed lines of a diff in sorted order, with no header. Git can realign repeated lines, so the order does not count.
func changeLines(diffText string) string {
	var lines []string
	for _, l := range strings.Split(diffText, "\n") {
		if (strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-")) && !strings.HasPrefix(l, "+++") && !strings.HasPrefix(l, "---") {
			lines = append(lines, l)
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// changedAfterRange tells whether a hunk that the range touches keeps a changed line outside the range.
func changedAfterRange(f diff.File, r diff.Range) bool {
	for _, h := range f.Hunks {
		if h.End <= r.Start || h.Start >= r.End {
			continue
		}
		for i := h.Start; i < h.End; i++ {
			if isChanged(f.Lines[i]) && (i < r.Start || i >= r.End) {
				return true
			}
		}
	}
	return false
}

func hasChange(f diff.File) bool {
	return slices.ContainsFunc(f.Lines, isChanged)
}

func unstageCase(t *testing.T, seed uint64, unique bool) bool {
	rng := rand.New(rand.NewPCG(seed, 11))
	names := []string{"a.txt", "b.txt"}
	base, work := map[string][]string{}, map[string][]string{}
	for _, name := range names {
		lines, edit := propLines, propEdit
		if unique {
			lines, edit = uniqueLines, uniqueEdit
		}
		base[name] = lines(rng, 20+rng.IntN(25))
		work[name] = base[name]
		if rng.IntN(4) > 0 {
			work[name] = edit(rng, base[name], strings.ToUpper(name[:1]))
		}
	}
	target := names[rng.IntN(2)]
	nth, extra, up := rng.IntN(1000), rng.IntN(5), rng.IntN(2) == 0
	selection := extra > 0
	build := func() *testutil.Repo {
		r := testutil.NewRepo(t)
		for _, name := range names {
			r.Write(name, propText(base[name]))
		}
		r.Commit("first")
		for _, name := range names {
			r.Write(name, propText(work[name]))
		}
		return r
	}
	rs, ru := build(), build()
	if _, ok := propDiff(t, rs, false, target); !ok {
		return false
	}
	open := func(r *testutil.Repo, staged bool) *harness {
		var h *harness
		if staged {
			h = stagedView(t, r)
		} else {
			h = newHarness(t, r, 120, 36)
		}
		h.openBody(target)
		h.keys("gg")
		f := h.diff().dv.File()
		changed := 0
		for _, l := range f.Lines {
			if isChanged(l) {
				changed++
			}
		}
		if changed == 0 {
			return nil
		}
		want, seen := nth%changed, 0
		for i := 0; i < len(f.Lines)+2; i++ {
			if idx, ok := h.diff().dv.CursorLine(); ok && isChanged(f.Lines[idx]) {
				if seen == want {
					break
				}
				seen++
			}
			h.keys("j")
		}
		if selection {
			h.keys("V")
			for i := 0; i < extra-1; i++ {
				if up {
					h.keys("k")
				} else {
					h.keys("j")
				}
			}
		}
		return h
	}
	hs, hu := open(rs, false), open(ru, true)
	if hs == nil || hu == nil {
		return false
	}
	f := hu.diff().dv.File()
	var rng2 diff.Range
	if selection {
		var ok bool
		if rng2, ok = hu.diff().dv.Selection(); !ok || !changedIn(f, rng2) {
			return false
		}
	} else {
		idx, ok := hu.diff().dv.CursorLine()
		if !ok || !isChanged(f.Lines[idx]) {
			return false
		}
		hk, _ := diff.HunkAt(f, idx)
		rng2 = diff.Range{Start: f.Hunks[hk].Start, End: f.Hunks[hk].End}
	}
	place := basePos(f, rng2.Start)
	below := false
	for _, h := range f.Hunks {
		below = below || h.Start >= rng2.End
	}
	desc := fmt.Sprintf("seed %d unique=%v target=%s range=%v selection=%v place=%v", seed, unique, target, rng2, selection, place)

	hs.doOp("s")
	hu.doOp("u")

	if a, b := changeLines(ru.Git("diff", "--cached", "-U0")), changeLines(rs.Git("diff", "-U0")); a != b {
		t.Fatalf("%s: the index after u holds\n%s\nthe work tree after s differs from it:\n%s", desc, a, b)
	}
	if a, b := changeLines(ru.Git("diff", "-U0")), changeLines(rs.Git("diff", "--cached", "-U0")); a != b {
		t.Fatalf("%s: the lines that u leaves out of the index are\n%s\nthe lines that s stages are:\n%s", desc, a, b)
	}
	acted := 0
	for _, l := range f.Lines[rng2.Start:rng2.End] {
		if isChanged(l) {
			acted++
		}
	}
	left := 0
	if text := changeLines(ru.Git("diff", "-U0")); text != "" {
		left = strings.Count(text, "\n") + 1
	}
	if got := left; got != acted {
		t.Fatalf("%s: u acted on %d changed lines and the work tree differs from the index by %d", desc, acted, got)
	}
	for _, name := range names {
		a, _ := os.ReadFile(filepath.Join(ru.Dir, name))
		b, _ := os.ReadFile(filepath.Join(rs.Dir, name))
		if string(a) != string(b) {
			t.Fatalf("%s: the work tree file %s differs", desc, name)
		}
	}

	ds, du := hs.diff(), hu.diff()
	if ds.hasFile != du.hasFile {
		t.Fatalf("%s: s leaves a file %v, u leaves a file %v", desc, ds.hasFile, du.hasFile)
	}
	if !du.hasFile {
		return true
	}
	is, _ := ds.dv.CursorLine()
	iu, onLine := du.dv.CursorLine()
	if unique && (ds.path != du.path || changedBeforeRow(ds.dv.File(), is) != changedBeforeRow(du.dv.File(), iu)) {
		t.Fatalf("%s: the cursor is on %s after s and on %s after u, in the mirrored views:\n%s", desc, cursorLine(hs), cursorLine(hu), hu.screen())
	}
	if !onLine {
		t.Fatalf("%s: the cursor is not on a code line:\n%s", desc, hu.screen())
	}
	nf := du.dv.File()
	hasNext := target == names[0] && !slices.Equal(base[names[1]], work[names[1]])
	// The cursor stays when the selection clears the last hunk of the last file.
	clearsLast := selection && !below && !hasNext && !changedAfterRange(f, rng2)
	if selection && du.path == target && hasChange(nf) && !clearsLast {
		if !isChanged(nf.Lines[iu]) {
			t.Errorf("%s: after u on a selection the cursor is on a %s line:\n%s", desc, kindName(nf.Lines[iu].Kind), hu.screen())
		}
		if sf := ds.dv.File(); ds.path == target && hasChange(sf) && !isChanged(sf.Lines[is]) {
			t.Errorf("%s: after s on a selection the cursor is on a %s line:\n%s", desc, kindName(sf.Lines[is].Kind), hs.screen())
		}
	}
	if _, shown := du.dv.ScreenRow(iu); !shown {
		t.Errorf("%s: the cursor line is not in view:\n%s", desc, hu.screen())
	}
	if below && !(selection && changedBefore(f, rng2)) {
		if du.path != target {
			t.Fatalf("%s: a hunk lies below the place and the cursor left %s for %s:\n%s", desc, target, du.path, hu.screen())
		}
		if !isChanged(nf.Lines[iu]) {
			t.Errorf("%s: the cursor is on a %s line:\n%s", desc, kindName(nf.Lines[iu].Kind), hu.screen())
		}
		if pos := basePos(nf, iu); pos < place {
			t.Errorf("%s: the cursor is at base position %v, above the place:\n%s", desc, pos, hu.screen())
		}
	}
	return true
}
