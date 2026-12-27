package app

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func propLines(rng *rand.Rand, n int) []string {
	alphabet := []string{"x", "", "x", "", "y", "x"}
	out := make([]string, n)
	for i := range out {
		out[i] = alphabet[rng.IntN(len(alphabet))]
	}
	return out
}

func propEdit(rng *rand.Rand, base []string, tag string) []string {
	cur := append([]string{}, base...)
	for e, edits := 0, 1+rng.IntN(4); e < edits && len(cur) >= 4; e++ {
		at, k := rng.IntN(len(cur)), 1+rng.IntN(4)
		var ins []string
		for j := 0; j < k; j++ {
			switch rng.IntN(4) {
			case 0:
				ins = append(ins, fmt.Sprintf("%s%d_%d", tag, e, j))
			case 1:
				ins = append(ins, "")
			default:
				ins = append(ins, "x")
			}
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

func propText(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// propDiff parses the full diff of one file in the view, or returns false when the file has no change there.
func propDiff(t *testing.T, r *testutil.Repo, staged bool, path string) (diff.File, bool) {
	t.Helper()
	args := []string{"diff", "--no-color", "-U100000"}
	if staged {
		args = append(args, "--cached")
	}
	cmd := exec.Command("git", append(args, "--", path)...)
	cmd.Dir, cmd.Env = r.Dir, r.Env()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		return diff.File{}, false
	}
	f, err := diff.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	return f, len(f.Hunks) > 0
}

// With repeated lines, git can stage another equal row than the selected one, so the cursor must be on a row that the key can take, or no such row lies before it.
func TestStageBackLandsAboveThePlaceProperty(t *testing.T) {
	runBackProperty(t, false)
}

// With no repeated line, git cannot realign the lines. S and U act as s and u, and the cursor goes to the exact row of the model:
// the last changed row before the selection in its hunk, else the previous hunk, else the previous file, else the first changed row after the selection in its hunk, else it stays.
func TestStageBackLandsOnTheRowOfTheModelProperty(t *testing.T) {
	runBackProperty(t, true)
}

func runBackProperty(t *testing.T, unique bool) {
	const cases = 60
	var ran atomic.Int32
	for seed := uint64(1); seed <= cases; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			if propCase(t, seed, unique) {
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

func propCase(t *testing.T, seed uint64, unique bool) bool {
	rng := rand.New(rand.NewPCG(seed, 7))
	staged := seed%2 == 0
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
	rs, rb := build(), build()
	if _, ok := propDiff(t, rb, false, target); !ok {
		return false
	}
	open := func(r *testutil.Repo) *harness {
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
	hb, hs := open(rb), open(rs)
	if hb == nil || hs == nil {
		return false
	}
	f := hb.diff().dv.File()
	var rng2 diff.Range
	if selection {
		var ok bool
		if rng2, ok = hb.diff().dv.Selection(); !ok || !hasChangedRowIn(f, rng2) {
			return false
		}
	} else {
		idx, ok := hb.diff().dv.CursorLine()
		if !ok || !isChanged(f.Lines[idx]) {
			return false
		}
		hk, _ := diff.HunkAt(f, idx)
		rng2 = diff.Range{Start: f.Hunks[hk].Start, End: f.Hunks[hk].End}
	}
	place := placePos(f, rng2.Start)
	desc := fmt.Sprintf("seed %d unique=%v staged=%v target=%s range=%v selection=%v place=%v", seed, unique, staged, target, rng2, selection, place)

	backKey, plainKey := "S", "s"
	if staged {
		backKey, plainKey = "U", "u"
	}
	cursorBefore, _ := hb.diff().dv.CursorLine()
	hb.doOp(backKey)
	hs.doOp(plainKey)

	for _, args := range [][]string{{"diff", "--cached"}, {"diff"}} {
		if a, b := rb.Git(args...), rs.Git(args...); a != b {
			t.Fatalf("%s: the index or the work tree differs from %s for %v", desc, plainKey, args)
		}
	}
	for _, name := range names {
		a, _ := os.ReadFile(filepath.Join(rb.Dir, name))
		b, _ := os.ReadFile(filepath.Join(rs.Dir, name))
		if string(a) != string(b) {
			t.Fatalf("%s: %s differs from the result of %s", desc, name, plainKey)
		}
	}

	d := hb.diff()
	idx, onLine := d.dv.CursorLine()
	if !d.hasFile || !onLine {
		t.Fatalf("%s: the view has changes and the cursor is not on a code line:\n%s", desc, hb.screen())
	}
	if _, shown := d.dv.ScreenRow(idx); !shown {
		t.Errorf("%s: the cursor line is not in view:\n%s", desc, hb.screen())
	}
	takes := takesOf(doStage)
	if staged {
		takes = takesOf(doUnstage)
	}
	var other *diff.File
	if af, ok := propDiff(t, rb, staged, "a.txt"); ok && target == "b.txt" {
		other = &af
	}
	if unique {
		wantModelLanding(t, hb, desc, f, rng2, true, target, cursorBefore, other, "a.txt")
		return true
	}
	wantUsefulLanding(t, hb, desc, true, takes, other != nil && d.path == target)
	return true
}

func hasChangedRowIn(f diff.File, r diff.Range) bool {
	return slices.ContainsFunc(f.Lines[r.Start:r.End], isChanged)
}

// modelHunk is the hunk of the last changed row of r (the first one, when back is true).
func modelHunk(f diff.File, r diff.Range, back bool) (int, bool) {
	edge := -1
	for i := r.Start; i < r.End; i++ {
		if isChanged(f.Lines[i]) && (edge < 0 || !back) {
			edge = i
		}
	}
	if edge < 0 {
		return 0, false
	}
	return diff.HunkAt(f, edge)
}

// modelInFile is the model of the rule in one file where each changed row outside r is a row that the key takes:
// the nearest changed row after r in its hunk, else the start of the next hunk; the mirror when back is true.
func modelInFile(f diff.File, r diff.Range, back bool) (int, bool) {
	at, ok := modelHunk(f, r, back)
	if !ok {
		return 0, false
	}
	h := f.Hunks[at]
	if back {
		for i := min(r.Start, h.End) - 1; i >= h.Start; i-- {
			if isChanged(f.Lines[i]) {
				return i, true
			}
		}
		if at > 0 {
			return f.Hunks[at-1].Start, true
		}
		return 0, false
	}
	for i := max(r.End, h.Start); i < h.End; i++ {
		if isChanged(f.Lines[i]) {
			return i, true
		}
	}
	if at+1 < len(f.Hunks) {
		return f.Hunks[at+1].Start, true
	}
	return 0, false
}

// modelOtherSide is the model of the rule when nothing remains in the direction of the key: the nearest changed row of the same hunk on the other side of r.
func modelOtherSide(f diff.File, r diff.Range, back bool) (int, bool) {
	at, ok := modelHunk(f, r, back)
	if !ok {
		return 0, false
	}
	h := f.Hunks[at]
	if back {
		for i := max(r.End, h.Start); i < h.End; i++ {
			if isChanged(f.Lines[i]) {
				return i, true
			}
		}
		return 0, false
	}
	for i := min(r.Start, h.End) - 1; i >= h.Start; i-- {
		if isChanged(f.Lines[i]) {
			return i, true
		}
	}
	return 0, false
}

// wantModelLanding checks the cursor against the model of the rule (D11 and the other side). other is the file that comes next in the direction of the key
// and has work for it (nil when none). The row of that file is its first hunk start, or its last one when back is true.
func wantModelLanding(t *testing.T, h *harness, desc string, f diff.File, r diff.Range, back bool, target string, cursorBefore int, other *diff.File, otherPath string) {
	t.Helper()
	wantPath, wantIdx := target, cursorBefore
	if row, ok := modelInFile(f, r, back); ok {
		wantIdx = row
	} else if other != nil {
		wantPath, wantIdx = otherPath, other.Hunks[0].Start
		if back {
			wantIdx = other.Hunks[len(other.Hunks)-1].Start
		}
	} else if row, ok := modelOtherSide(f, r, back); ok {
		wantIdx = row
	}
	d := h.diff()
	if idx, _ := d.dv.CursorLine(); d.path != wantPath || idx != wantIdx {
		t.Errorf("%s: the cursor is on %s row %d, want %s row %d:\n%s", desc, d.path, idx, wantPath, wantIdx, h.screen())
	}
}

// wantUsefulLanding is the check for repeated lines, where git can stage another equal row than the selected one.
// The cursor must be on a row that the key can take, or no such row may lie in the direction of the key from the cursor.
func wantUsefulLanding(t *testing.T, h *harness, desc string, back bool, takes func(diff.Stage) bool, otherWork bool) {
	t.Helper()
	d := h.diff()
	idx, ok := d.dv.CursorLine()
	if !ok {
		t.Fatalf("%s: the cursor is not on a code line:\n%s", desc, h.screen())
	}
	f := d.dv.File()
	if l := f.Lines[idx]; isChanged(l) && takes(l.Stage) {
		return
	}
	for i, l := range f.Lines {
		if isChanged(l) && takes(l.Stage) && (back && i < idx || !back && i > idx) {
			t.Errorf("%s: the cursor is on row %d with stage %v, and row %d lies in the direction of the key and is a row for it:\n%s", desc, idx, f.Lines[idx].Stage, i, h.screen())
			return
		}
	}
	if otherWork {
		t.Errorf("%s: the cursor stays on row %d though another file has work in the direction of the key:\n%s", desc, idx, h.screen())
	}
}
