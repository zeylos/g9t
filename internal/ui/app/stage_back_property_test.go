package app

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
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

func TestStageBackLandsAboveThePlaceProperty(t *testing.T) {
	const cases = 60
	var ran atomic.Int32
	for seed := uint64(1); seed <= cases; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			if propCase(t, seed) {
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

func propCase(t *testing.T, seed uint64) bool {
	rng := rand.New(rand.NewPCG(seed, 7))
	staged := seed%2 == 0
	names := []string{"a.txt", "b.txt"}
	base, work := map[string][]string{}, map[string][]string{}
	for _, name := range names {
		base[name] = propLines(rng, 20+rng.IntN(25))
		work[name] = base[name]
		if rng.IntN(4) > 0 {
			work[name] = propEdit(rng, base[name], strings.ToUpper(name[:1]))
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
		if rng2, ok = hb.diff().dv.Selection(); !ok || !changedIn(f, rng2) {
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
	desc := fmt.Sprintf("seed %d staged=%v target=%s range=%v selection=%v place=%v", seed, staged, target, rng2, selection, place)

	backKey, plainKey := "S", "s"
	if staged {
		backKey, plainKey = "U", "u"
	}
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

	files := map[string]diff.File{}
	for _, name := range names {
		if nf, ok := propDiff(t, rb, staged, name); ok {
			files[name] = nf
		}
	}
	if len(files) == 0 {
		return true
	}
	d := hb.diff()
	idx, onLine := d.dv.CursorLine()
	if !d.hasFile || !onLine {
		t.Fatalf("%s: the view has changes and the cursor is not on a code line:\n%s", desc, hb.screen())
	}
	shown, nf := false, d.dv.File()
	if _, shown = d.dv.ScreenRow(idx); !shown {
		t.Errorf("%s: the cursor line is not in view:\n%s", desc, hb.screen())
	}
	if l := nf.Lines[idx]; !isChanged(l) {
		t.Fatalf("%s: the cursor is on a %s line %q of %s:\n%s", desc, kindName(l.Kind), l.Text, d.path, hb.screen())
	}
	tf, targetLeft := files[target]
	if !targetLeft {
		return true
	}
	entirely, partly := false, false
	for _, h := range tf.Hunks {
		entirely = entirely || placePos(tf, h.End-1) < place
		partly = partly || placePos(tf, h.Start) <= place
	}
	switch {
	case entirely:
		if d.path != target {
			t.Fatalf("%s: a hunk lies above the place and the cursor left %s for %s:\n%s", desc, target, d.path, hb.screen())
		}
		if pos := placePos(nf, idx); pos > place {
			t.Errorf("%s: the cursor is at position %v, below the place:\n%s", desc, pos, hb.screen())
		}
	case !partly && target == "b.txt" && !(selection && changedBefore(f, rng2)):
		if af, ok := files["a.txt"]; ok {
			last := af.Hunks[len(af.Hunks)-1]
			if d.path != "a.txt" || idx != last.Start {
				t.Errorf("%s: no hunk lies above the place; the cursor is on %s index %d, want the last hunk of a.txt at %d:\n%s", desc, d.path, idx, last.Start, hb.screen())
			}
		}
	}
	return true
}

func changedBefore(f diff.File, r diff.Range) bool {
	for _, h := range f.Hunks {
		if h.End > r.Start && h.Start < r.End && h.Start < r.Start {
			return true
		}
	}
	return false
}
