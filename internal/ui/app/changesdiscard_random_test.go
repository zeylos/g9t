package app

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// oracleAlphabet is small on purpose: the files repeat their lines, and the blank line repeats most.
var oracleAlphabet = []string{"a", "b", ""}

func oracleLines(rng *rand.Rand, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = oracleAlphabet[rng.IntN(len(oracleAlphabet))]
	}
	return out
}

// oracleEdit inserts, deletes, replaces lines and copies blocks, with repeated texts most of the time.
func oracleEdit(rng *rand.Rand, base []string, tag string) []string {
	cur := append([]string{}, base...)
	for e, edits := 0, 1+rng.IntN(3); e < edits; e++ {
		at := rng.IntN(len(cur) + 1)
		switch rng.IntN(5) {
		case 0:
			if at < len(cur) {
				k := min(1+rng.IntN(2), len(cur)-at)
				cur = append(cur[:at:at], cur[at+k:]...)
			}
		case 1:
			if len(cur) > 2 {
				s := rng.IntN(len(cur) - 1)
				k := min(2+rng.IntN(3), len(cur)-s)
				blk := append([]string{}, cur[s:s+k]...)
				cur = append(cur[:at:at], append(blk, cur[at:]...)...)
			}
		default:
			var ins []string
			for j := 0; j < 1+rng.IntN(3); j++ {
				if rng.IntN(3) == 0 {
					ins = append(ins, fmt.Sprintf("%s%d", tag, e))
				} else {
					ins = append(ins, oracleAlphabet[rng.IntN(len(oracleAlphabet))])
				}
			}
			cur = append(cur[:at:at], append(ins, cur[at:]...)...)
		}
	}
	return cur
}

// oracleTwins makes HEAD with two equal blocks, a staged edit in the second block, and unstaged edits that shift or break its place.
func oracleTwins(rng *rand.Rand) trio {
	blk := oracleLines(rng, 7)
	var fill []string
	for i := 0; i < 2+rng.IntN(8); i++ {
		fill = append(fill, fmt.Sprintf("f%d", i))
	}
	head := joinSlices(blk, fill, blk)
	at := len(blk) + len(fill) + 2 + rng.IntN(3)
	index := append([]string{}, head...)
	staged := []string{"S1"}
	if rng.IntN(2) == 0 {
		staged = []string{blk[rng.IntN(len(blk))]}
	}
	switch rng.IntN(3) {
	case 0:
		index = joinSlices(index[:at], staged, index[at:])
	case 1:
		index = joinSlices(index[:at], index[at+1:])
	default:
		index = joinSlices(index[:at], staged, index[at+1:])
	}
	work := append([]string{}, index...)
	for e := 0; e < 1+rng.IntN(2); e++ {
		switch rng.IntN(4) {
		case 0:
			var ins []string
			for i := 0; i < 1+rng.IntN(14); i++ {
				ins = append(ins, fmt.Sprintf("W%d", i))
			}
			p := len(blk) + rng.IntN(len(fill)+1)
			work = joinSlices(work[:p], ins, work[p:])
		case 1:
			p := rng.IntN(len(blk))
			work = joinSlices(work[:p], staged, work[p:])
		case 2:
			p := at - 3 + rng.IntN(7)
			if p >= 0 && p < len(work) {
				work[p] = "C" + work[p]
			}
		default:
			p := rng.IntN(len(blk))
			work = joinSlices(work[:p], work[p+1:])
		}
	}
	return trio{head: propText(head), index: propText(index), work: propText(work)}
}

func joinSlices(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func oracleTrios(rng *rand.Rand, twins bool) map[string]trio {
	files := map[string]trio{}
	if twins {
		files["f1.txt"] = oracleTwins(rng)
		return files
	}
	n := 1 + rng.IntN(3)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("f%d.txt", i+1)
		head := oracleLines(rng, 6+rng.IntN(14))
		index := oracleEdit(rng, head, "I")
		work := index
		if rng.IntN(10) < 7 {
			work = oracleEdit(rng, index, "W")
		}
		f := trio{head: propNoise(rng, propText(head)), index: propNoise(rng, propText(index)), work: propNoise(rng, propText(work))}
		if rng.IntN(4) == 0 {
			f.work = f.index
		}
		switch rng.IntN(14) {
		case 0:
			f.head = absent
		case 1:
			f.index, f.work = absent, absent
		case 2:
			f.head, f.work = absent, f.index
		}
		files[name] = f
	}
	return files
}

func oracleSplit(s string) []string {
	if s == absent || s == "" {
		return nil
	}
	return strings.SplitAfter(strings.TrimSuffix(s, "\n"), "\n")
}

func oracleFixLast(lines []string, s string) []string {
	if len(lines) > 0 && strings.HasSuffix(s, "\n") && !strings.HasSuffix(lines[len(lines)-1], "\n") {
		lines[len(lines)-1] += "\n"
	}
	return lines
}

// oracleSplice removes and inserts lines by their numbers in the side, in the order of the merged rows.
// num gives the 1-based line number of row i in the side (0 when the side has no such line).
func oracleSplice(f diff.File, rg diff.Range, side string, head []string, num func(i int) int) (string, bool) {
	lines := oracleFixLast(oracleSplit(side), side)
	keep := make([]bool, len(lines))
	for i := range keep {
		keep[i] = true
	}
	ins := map[int][]string{}
	for i := rg.Start; i < rg.End && i < len(f.Lines); i++ {
		l := f.Lines[i]
		if l.Stage != diff.Staged {
			continue
		}
		switch l.Kind {
		case diff.Added:
			n := num(i)
			if n < 1 || n > len(lines) {
				return "", false
			}
			keep[n-1] = false
		case diff.Removed:
			if l.Old < 1 || l.Old > len(head) {
				return "", false
			}
			pos := len(lines)
			for j := i + 1; j < len(f.Lines); j++ {
				if f.Lines[j].Kind != diff.Gap && num(j) > 0 {
					pos = num(j) - 1
					break
				}
			}
			ins[pos] = append(ins[pos], head[l.Old-1])
		}
	}
	var out []string
	for i := 0; i <= len(lines); i++ {
		out = append(out, ins[i]...)
		if i < len(lines) && keep[i] {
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

// discardTally counts the outcome of each case of a random test, with the reason of each refusal.
type discardTally struct {
	mu    sync.Mutex
	count map[string]int
}

func (d *discardTally) add(reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.count == nil {
		d.count = map[string]int{}
	}
	d.count[reason]++
}

func (d *discardTally) String() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var parts []string
	for k, v := range d.count {
		parts = append(parts, fmt.Sprintf("%s: %d", k, v))
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

// P5: a confirmed <C-x> on staged rows of files with repeated and blank lines gives the index and the working tree of an oracle.
// The oracle splices the HEAD lines by the working tree numbers and the index numbers of the rows, and uses no patch.
// The twin mode makes two equal blocks, a staged change in the second block, and unstaged changes above, inside and next to it.
func TestChangesDiscardStagedRandomTwins(t *testing.T)   { randomStagedDiscard(t, true) }
func TestChangesDiscardStagedRandomGeneral(t *testing.T) { randomStagedDiscard(t, false) }

func randomStagedDiscard(t *testing.T, twins bool) {
	var tally discardTally
	runProps(t, "random staged discard", func(t *testing.T, seed uint64) bool {
		rng := rand.New(rand.NewPCG(seed, 77))
		files := oracleTrios(rng, twins)
		r := trioRepo(t, files)
		reason := oracleDiscardCase(t, r, rng, files)
		tally.add(reason)
		return strings.HasPrefix(reason, "wrote") || strings.HasPrefix(reason, "refused")
	})
	t.Cleanup(func() { t.Logf("%s", tally.String()) })
}

func oracleDiscardCase(t *testing.T, r *testutil.Repo, rng *rand.Rand, files map[string]trio) string {
	var paths []string
	for p := range files {
		if strings.Contains(r.Git("status", "--porcelain", "--", p), p) {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return "skipped: no change"
	}
	slices.Sort(paths)
	open := paths[rng.IntN(len(paths))]
	h := changesView(t, r)
	h.treeAt(open)
	h.keys("<CR>")
	d := h.diff()
	if d.path != open || !d.bodyFocused || d.merged == nil || len(d.merged.File.Lines) != len(d.dv.File().Lines) {
		return "skipped: no merged rows"
	}
	f, m := d.dv.File(), d.merged
	rg, ok := propStagedRange(rng, h, f)
	if !ok || !stagedOnly(f, rg) {
		return "skipped: no staged range"
	}
	before := state(t, r, open)
	others := map[string]trio{}
	for p := range files {
		if p != open {
			others[p] = state(t, r, p)
		}
	}
	snapshot := repoSnapshot(t, r)
	head := oracleFixLast(oracleSplit(before.head), before.head)
	wantWork, ok1 := oracleSplice(f, rg, before.work, head, func(i int) int { return f.Lines[i].New })
	wantIndex, ok2 := oracleSplice(f, rg, before.index, head, func(i int) int { return m.Origins[i].Index })
	rows := strings.Join(h.rowsOf(f), "\n")
	predicted := nearestStayingText(h, f, rg)
	h.keys("<C-x>")
	if _, open := h.a.input.(*confirmState); !open {
		return "skipped: no dialog: " + h.message()
	}
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	if repoSnapshot(t, r) == snapshot {
		if strings.HasPrefix(h.message(), "Discarded") {
			t.Errorf("success message with no write")
		}
		return "refused: " + h.message()
	}
	if !ok1 || !ok2 {
		return "skipped: the oracle needs a newline"
	}
	got := state(t, r, open)
	norm := func(s string) string {
		if s == absent {
			return ""
		}
		return s
	}
	bad := norm(got.work) != wantWork || norm(got.index) != wantIndex || got.head != before.head
	for p, was := range others {
		if state(t, r, p) != was {
			bad = true
		}
	}
	if bad {
		t.Errorf("WRONG WRITE in %s, range %v\nrows:\n%s\nbefore %+v\nindex %q\n want %q\nwork  %q\n want %q", open, rg, rows, before, got.index, wantIndex, got.work, wantWork)
		return "wrong"
	}
	if !strings.HasPrefix(h.message(), "Discarded") {
		t.Errorf("message %q after a write", h.message())
	}
	if d := h.diff(); d.path == open {
		if i, ok := d.dv.CursorLine(); ok && d.dv.File().Lines[i].Text != predicted {
			t.Errorf("CURSOR on %q, predicted %q; range %v\nrows:\n%s\nafter:\n%s", d.dv.File().Lines[i].Text, predicted, rg, rows, strings.Join(h.rowsOf(d.dv.File()), "\n"))
		}
	}
	return "wrote"
}

// nearestStayingText is the text of the nearest row that the discard of rg does not remove. A tie goes to the row below.
func nearestStayingText(h *harness, f diff.File, rg diff.Range) string {
	c, ok := h.diff().dv.CursorLine()
	if !ok {
		return ""
	}
	for dd := 0; dd < len(f.Lines); dd++ {
		for _, i := range []int{c + dd, c - dd} {
			if i < 0 || i >= len(f.Lines) || f.Lines[i].Kind == diff.Gap {
				continue
			}
			l := f.Lines[i]
			if i >= rg.Start && i < rg.End && l.Stage == diff.Staged && l.Kind == diff.Added {
				continue
			}
			return l.Text
		}
	}
	return ""
}
