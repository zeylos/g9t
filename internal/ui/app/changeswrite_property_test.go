package app

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

// propCases is the number of seeds of a property. G9T_PROP_CASES sets it for a longer search.
func propCases() uint64 {
	if n, err := strconv.ParseUint(os.Getenv("G9T_PROP_CASES"), 10, 64); err == nil && n > 0 {
		return n
	}
	if testing.Short() {
		return 6
	}
	return 20
}

// propTrios makes two or three files. Each file has HEAD, index and working tree contents with repeated and blank lines.
// A few files are new, staged then edited, deleted in the working tree, or deleted in the index.
func propTrios(rng *rand.Rand, nfiles int, kinds bool) map[string]trio {
	return propTriosWith(rng, nfiles, kinds, propLines, propEdit)
}

func propTriosWith(rng *rand.Rand, nfiles int, kinds bool, lines func(*rand.Rand, int) []string, edit func(*rand.Rand, []string, string) []string) map[string]trio {
	files := map[string]trio{}
	for i := 0; i < nfiles; i++ {
		name := fmt.Sprintf("f%d.txt", i+1)
		tag := strings.ToUpper(name[:1]) + fmt.Sprint(i)
		head := lines(rng, 4+rng.IntN(8))
		index, work := head, head
		if rng.IntN(10) < 7 {
			index = edit(rng, head, "i"+tag)
		}
		if rng.IntN(10) < 7 {
			work = edit(rng, index, "w"+tag)
		}
		f := trio{head: propText(head), index: propText(index), work: propText(work)}
		if kinds {
			switch rng.IntN(14) {
			case 0:
				f.head, f.index = absent, absent
			case 1:
				f.head = absent
			case 2:
				f.work = absent
			case 3:
				f.index, f.work = absent, absent
			case 4:
				f.head, f.work = absent, absent
			}
		}
		if f.head == absent && f.index == absent && f.work == absent {
			f.work = propText(work)
		}
		files[name] = f
	}
	return files
}

func workBytes(t testing.TB, r *testutil.Repo, files map[string]trio) map[string]string {
	t.Helper()
	out := map[string]string{}
	for p := range files {
		out[p] = workOf(t, r, p)
	}
	return out
}

func sameWork(t *testing.T, r *testutil.Repo, files map[string]trio, want map[string]string) {
	t.Helper()
	for p, w := range want {
		if got := workOf(t, r, p); got != w {
			t.Errorf("working tree of %s changed:\n%q\nwas:\n%q", p, got, w)
		}
	}
}

// runProps runs a property on seeds in parallel. It fails when too few seeds made a usable case.
func runProps(t *testing.T, name string, f func(t *testing.T, seed uint64) bool) {
	t.Helper()
	cases := propCases()
	var ran atomic.Int32
	for seed := uint64(1); seed <= cases; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			if f(t, seed) {
				ran.Add(1)
			}
		})
	}
	t.Cleanup(func() {
		if n := ran.Load(); n < int32(cases/4) && !t.Failed() {
			t.Errorf("%s: only %d of %d cases ran", name, n, cases)
		}
	})
}

// sweep presses the key until the repository is done. A warning that says nothing is left in the hunk sends the cursor on with J, and back with K at the end of the last file.
func sweep(t *testing.T, h *harness, r *testutil.Repo, key, nothing string, done func() bool) bool {
	t.Helper()
	dir, ends := "J", 0
	for step := 0; step < 300 && !done(); step++ {
		before := r.Git("ls-files", "-s")
		h.keys(key)
		h.finishAllOps()
		if r.Git("ls-files", "-s") != before {
			ends = 0
			continue
		}
		if m := h.message(); !strings.HasPrefix(m, nothing) && !strings.HasPrefix(m, "No hunk") {
			t.Errorf("step %d: message %q, want %q or a refusal of the hunk", step, m, nothing)
			return false
		}
		c := h.cursorPos()
		h.keys(dir)
		if h.cursorPos() != c {
			ends = 0
			continue
		}
		dir = map[string]string{"J": "K", "K": "J"}[dir]
		if ends++; ends > 3 {
			return false
		}
	}
	return done()
}

// P1: s, pressed again and again, ends with no unstaged change, and changes neither the working tree nor HEAD.
func TestChangesStageEverythingProperty(t *testing.T) {
	runProps(t, "stage everything", func(t *testing.T, seed uint64) bool {
		rng := rand.New(rand.NewPCG(seed, 21))
		files := propTrios(rng, 2+rng.IntN(2), true)
		r := trioRepo(t, files)
		if r.Git("status", "--porcelain") == "" {
			return false
		}
		work, head := workBytes(t, r, files), r.Git("rev-parse", "HEAD")
		h := changesView(t, r)
		clean := func() bool {
			_, err := r.GitErr("diff", "--quiet")
			return err == nil && r.Git("ls-files", "--others", "--exclude-standard") == ""
		}
		if !sweep(t, h, r, "s", "Nothing to stage", clean) {
			t.Fatalf("unstaged changes remain:\n%s\nfiles: %+v", r.Git("status", "--porcelain"), files)
		}
		sameWork(t, r, files, work)
		if r.Git("rev-parse", "HEAD") != head {
			t.Error("HEAD moved")
		}
		return true
	})
}

// P1 mirror: u, pressed again and again, ends with an index equal to HEAD, but for a pure rename.
func TestChangesUnstageEverythingProperty(t *testing.T) {
	runProps(t, "unstage everything", func(t *testing.T, seed uint64) bool {
		rng := rand.New(rand.NewPCG(seed, 22))
		files := propTrios(rng, 2+rng.IntN(2), true)
		r := trioRepo(t, files)
		if _, err := r.GitErr("diff", "--cached", "--quiet"); err == nil {
			return false
		}
		work, head := workBytes(t, r, files), r.Git("rev-parse", "HEAD")
		h := changesView(t, r)
		// A staged rename that has no changed line is a whole-file change: the keys of a hunk cannot unstage it.
		clean := func() bool {
			for _, l := range strings.Split(r.Git("diff", "--cached", "--numstat", "-M"), "\n") {
				if l != "" && !strings.HasPrefix(l, "0\t0\t") {
					return false
				}
			}
			return true
		}
		if !sweep(t, h, r, "u", "Nothing to unstage", clean) {
			t.Fatalf("staged changes remain:\n%s\nfiles: %+v", r.Git("status", "--porcelain"), files)
		}
		sameWork(t, r, files, work)
		if r.Git("rev-parse", "HEAD") != head {
			t.Error("HEAD moved")
		}
		return true
	})
}

// joinRows writes the rows as git does: a row has a newline unless it is the last row of the file and its side has no final newline.
func joinRows(rows []diff.Line) string {
	var b strings.Builder
	for i, l := range rows {
		b.WriteString(l.Text)
		if l.CR {
			b.WriteString("\r")
		}
		if i < len(rows)-1 || !l.NoEOL {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// oracleIndex builds the index that an action must give, from the rows of the merged file and the rows that the action takes.
func oracleIndex(f diff.File, taken []bool, unstage bool) string {
	var rows []diff.Line
	for i, l := range f.Lines {
		keep := false
		switch {
		case l.Kind == diff.Gap:
		case l.Kind == diff.Context:
			keep = true
		case !unstage && l.Stage == diff.Staged:
			keep = l.Kind == diff.Added
		case !unstage && l.Stage == diff.Unstaged:
			keep = taken[i] == (l.Kind == diff.Added)
		case !unstage && l.Stage == diff.IndexOnly:
			keep = !taken[i]
		case unstage && l.Stage == diff.Staged:
			keep = taken[i] == (l.Kind == diff.Removed)
		case unstage && l.Stage == diff.Unstaged:
			keep = l.Kind == diff.Removed
		case unstage && l.Stage == diff.IndexOnly:
			keep = !taken[i]
		}
		if keep {
			rows = append(rows, l)
		}
	}
	return joinRows(rows)
}

// oracleWork builds the working tree that a discard must give: the taken added rows go, and the taken removed rows come back.
func oracleWork(f diff.File, taken []bool) string {
	var rows []diff.Line
	for i, l := range f.Lines {
		keep := false
		switch {
		case l.Kind == diff.Gap:
		case l.Kind == diff.Context:
			keep = true
		case l.Stage == diff.Staged:
			keep = l.Kind == diff.Added
		case l.Stage == diff.Unstaged:
			keep = taken[i] == (l.Kind == diff.Removed)
		case l.Stage == diff.IndexOnly:
			keep = taken[i]
		}
		if keep {
			rows = append(rows, l)
		}
	}
	return joinRows(rows)
}

// emptyResult tells what git leaves when the rows give an empty file. s removes the entry of a file that the working tree deleted, because its patch deletes the file.
// u removes the entry of a file that HEAD does not have, because its reverse patch deletes the file. A discard deletes an untracked file.
// In each other case an empty file stays.
func emptyResult(k stageKind, headAbsent bool, e git.ChangeEntry) string {
	switch {
	case k == doStage && e.Unstaged != nil && e.Unstaged.Status == 'D':
		return absent
	case k == doUnstage && headAbsent:
		return absent
	case k == doDiscard && e.Unstaged != nil && e.Unstaged.Status == '?':
		return absent
	}
	return ""
}

// rowTaken tells which rows a key takes: s and a discard take the unstaged and the index only rows, u takes the staged and the index only rows.
func rowTaken(k stageKind, s diff.Stage) bool {
	if k == doUnstage {
		return s == diff.Staged || s == diff.IndexOnly
	}
	return s == diff.Unstaged || s == diff.IndexOnly
}

func takenRows(f diff.File, r diff.Range, k stageKind) (taken []bool, any bool) {
	taken = make([]bool, len(f.Lines))
	for i := r.Start; i < r.End; i++ {
		if f.Lines[i].Changed() && rowTaken(k, f.Lines[i].Stage) {
			taken[i], any = true, true
		}
	}
	return taken, any
}

func (h *harness) goToIndex(i int) bool {
	h.t.Helper()
	h.keys("gg")
	for range i {
		h.keys("j")
	}
	idx, ok := h.diff().dv.CursorLine()
	return ok && idx == i
}

// propNoise makes some contents end with no newline, and some lines end with a carriage return.
func propNoise(rng *rand.Rand, s string) string {
	if s == absent || s == "" {
		return s
	}
	lines := strings.SplitAfter(s, "\n")
	for i, l := range lines {
		if l != "" && rng.IntN(8) == 0 {
			lines[i] = strings.TrimSuffix(l, "\n") + "\r\n"
		}
	}
	s = strings.Join(lines, "")
	if rng.IntN(4) == 0 {
		s = strings.TrimSuffix(s, "\n")
	}
	return s
}

func propNoisyTrios(rng *rand.Rand, nfiles int) map[string]trio {
	files := propTrios(rng, nfiles, true)
	for p, f := range files {
		files[p] = trio{head: propNoise(rng, f.head), index: propNoise(rng, f.index), work: propNoise(rng, f.work)}
	}
	return files
}

// propRange picks a hunk or a selection of the open file and puts the cursor and the selection on it.
func propRange(rng *rand.Rand, h *harness, f diff.File) (diff.Range, bool) {
	var changed []int
	for i, l := range f.Lines {
		if l.Changed() {
			changed = append(changed, i)
		}
	}
	from := changed[rng.IntN(len(changed))]
	rg := diff.Range{Start: from, End: from + 1}
	selected := rng.IntN(2) == 0
	if selected {
		to := changed[rng.IntN(len(changed))]
		rg = diff.Range{Start: min(from, to), End: max(from, to) + 1}
	} else {
		hunk, _ := diff.HunkAt(f, from)
		rg = diff.Range{Start: f.Hunks[hunk].Start, End: f.Hunks[hunk].End}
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

// P2: s, u and a confirmed <C-x> on a random hunk or selection change the index (the working tree for <C-x>) at the taken rows only.
// The oracle uses the rows and no patch, and compares the bytes: the files have lines that end with a carriage return and files that have no final newline.
func TestChangesStageOnARandomRangeProperty(t *testing.T) {
	for _, k := range []stageKind{doStage, doUnstage, doDiscard} {
		t.Run(k.label(), func(t *testing.T) {
			runProps(t, "random range", func(t *testing.T, seed uint64) bool {
				return randomRangeCase(t, seed, k)
			})
		})
	}
}

func randomRangeCase(t *testing.T, seed uint64, k stageKind) bool {
	rng := rand.New(rand.NewPCG(seed, 23))
	files := propNoisyTrios(rng, 1)
	r := trioRepo(t, files)
	key := map[stageKind]string{doStage: "s", doUnstage: "u", doDiscard: "<C-x>"}[k]
	h := changesView(t, r)
	d := h.diff()
	if !d.hasFile || d.merged == nil || len(d.dv.File().Hunks) == 0 {
		return false
	}
	f := d.dv.File()
	e, _ := changeEntry(d.chg, "f1.txt")
	rg, ok := propRange(rng, h, f)
	if !ok {
		return false
	}
	taken, any := takenRows(f, rg, k)
	before := state(t, r, "f1.txt")
	if !f.Partial {
		head, index, work := sidesOfRows(f)
		for _, c := range []struct{ name, got, want string }{{"HEAD", before.head, head}, {"index", before.index, index}, {"working tree", before.work, work}} {
			if !sameText(c.got, c.want) {
				t.Errorf("the rows give the %s text %q, the repository has %q\n%s", c.name, c.want, c.got, strings.Join(h.rowsOf(f), "\n"))
			}
		}
	}
	if k == doDiscard && !any && stagedOnly(f, rg) {
		checkStagedDiscard(t, r, h, f, rg)
		return true
	}
	allIndex, work, head := r.Git("ls-files", "-s"), workBytes(t, r, files), r.Git("rev-parse", "HEAD")
	h.keys(key)
	if k == doDiscard && any {
		h.wantDialog("Discard?")
		h.keys("y")
	}
	h.finishAllOps()
	got := state(t, r, "f1.txt")
	if !any {
		if got != before {
			t.Errorf("a state changed with no row to take:\n%+v\nwas:\n%+v", got, before)
		}
		if !strings.HasPrefix(h.message(), "Nothing to") {
			t.Errorf("message %q", h.message())
		}
		return true
	}
	rows := strings.Join(h.rowsOf(f), "\n")
	if k == doDiscard {
		want := oracleWork(f, taken)
		if want == "" {
			want = emptyResult(k, before.head == absent, e)
		}
		if got.work != want {
			t.Errorf("discard on rows %v of\n%s\nworking tree:\n%q\nwant:\n%q\nfiles: %+v", rg, rows, got.work, want, files)
		}
		if r.Git("ls-files", "-s") != allIndex {
			t.Error("the index changed")
		}
	} else {
		want := oracleIndex(f, taken, k == doUnstage)
		if want == "" {
			want = emptyResult(k, before.head == absent, e)
		}
		if got.index != want {
			t.Errorf("%s on rows %v of\n%s\nindex:\n%q\nwant:\n%q\nfiles: %+v", key, rg, rows, got.index, want, files)
		}
		sameWork(t, r, files, work)
	}
	if r.Git("rev-parse", "HEAD") != head {
		t.Error("HEAD moved")
	}
	return true
}

func (h *harness) rowsOf(f diff.File) []string {
	var out []string
	for i, l := range f.Lines {
		out = append(out, fmt.Sprintf("%2d %s", i, rowText(l)))
	}
	return out
}

var propKeys = []string{"s", "S", "u", "U", "J", "K", "j", "k", "V", "<PageDown>", "<PageUp>", "G", "gg", "<Esc>", "<C-d>", "<C-u>"}

func isWriteKey(k string) bool { return slices.Contains([]string{"s", "S", "u", "U"}, k) }

// propSequence has no <Esc> after the first write key. Typed while the refresh of a write is pending, <Esc> drops the kept keys and cancels the goal.
// That is the rule of the present views, and the slow typing never has a refresh pending, so the two typings cannot agree on it.
func propSequence(rng *rand.Rand) []string {
	n := 3 + rng.IntN(8)
	out := make([]string, n)
	written := false
	for i := range out {
		out[i] = propKeys[rng.IntN(len(propKeys))]
		for written && out[i] == "<Esc>" {
			out[i] = propKeys[rng.IntN(len(propKeys))]
		}
		written = written || isWriteKey(out[i])
	}
	return out
}

// typed presses the keys at once, or one by one with the end of each action.
// Fast typing keeps the keys that follow an action, and drops them when another file opens. In slow mode, the keys that follow the first action stop at the first key after which another file is open.
func typed(t *testing.T, r *testutil.Repo, files map[string]trio, fast bool, ks []string) keysResult {
	t.Helper()
	h := changesView(t, r)
	if fast {
		h.keysAtOnce(ks...)
		h.finishAllOps()
	} else {
		burst, start := false, ""
		for _, k := range ks {
			h.keys(k)
			if len(h.ops) > 0 && !burst {
				burst, start = true, h.diff().path
			}
			h.finishAllOps()
			if burst && h.diff().path != start {
				break
			}
		}
	}
	rng, has := h.diff().dv.Selection()
	return keysResult{
		index:  r.Git("ls-files", "-s"),
		cursor: h.cursorPos(),
		work:   fmt.Sprint(workBytes(t, r, files)),
		sel:    fmt.Sprint(has, rng, h.diff().dv.HasSelection()),
	}
}

func (h *harness) cursorPos() string {
	return fmt.Sprintf("%s %d", h.diff().path, cursorIndex(h))
}

func cursorIndex(h *harness) int {
	idx, ok := h.diff().dv.CursorLine()
	if !ok {
		return -1
	}
	return idx
}

// P3: the same keys, typed fast and typed slowly, give the same index and the same cursor.
func TestChangesFastAndSlowKeysProperty(t *testing.T) {
	for _, multi := range []bool{false, true} {
		t.Run(map[bool]string{false: "one file", true: "three files"}[multi], func(t *testing.T) {
			runProps(t, "fast and slow keys", func(t *testing.T, seed uint64) bool {
				rng := rand.New(rand.NewPCG(seed, 24))
				n := 1
				if multi {
					n = 3
				}
				files := propTrios(rng, n, false)
				ks := propSequence(rng)
				slowRepo, fastRepo := trioRepo(t, files), trioRepo(t, files)
				if slowRepo.Git("status", "--porcelain") == "" {
					return false
				}
				slow := typed(t, slowRepo, files, false, ks)
				fast := typed(t, fastRepo, files, true, ks)
				if fast != slow {
					t.Errorf("keys %v\nfast: %+v\nslow: %+v\nfiles: %+v", ks, fast, slow, files)
				}
				return true
			})
		})
	}
}

// P4: s on a hunk of unstaged rows, then u on the same hunk, gives back the first index.
// With repeated lines, git can align the lines in another way after the s, so that the staged rows that were there before join the hunk.
// The repeated-line variant uses files with no staged row before the s: then the hunk is the whole staged diff, and any alignment gives the first index.
func TestChangesStageThenUnstageRestoresTheIndexProperty(t *testing.T) {
	for _, unique := range []bool{true, false} {
		t.Run(map[bool]string{true: "unique lines", false: "repeated lines"}[unique], func(t *testing.T) {
			runProps(t, "stage then unstage", func(t *testing.T, seed uint64) bool {
				return stageThenUnstage(t, seed, unique)
			})
		})
	}
}

func stageThenUnstage(t *testing.T, seed uint64, unique bool) bool {
	rng := rand.New(rand.NewPCG(seed, 25))
	files := propTrios(rng, 1, false)
	if unique {
		files = propTriosWith(rng, 1, false, uniqueLines, uniqueEdit)
	} else {
		f1 := files["f1.txt"]
		f1.index = f1.head
		files["f1.txt"] = f1
	}
	r := trioRepo(t, files)
	h := changesView(t, r)
	d := h.diff()
	if !d.hasFile || d.merged == nil {
		return false
	}
	f := d.dv.File()
	var plain []int
	for j, hk := range f.Hunks {
		if !slices.ContainsFunc(f.Lines[hk.Start:hk.End], func(l diff.Line) bool { return l.Stage != diff.Unstaged }) {
			plain = append(plain, j)
		}
	}
	if len(plain) == 0 {
		return false
	}
	hk := f.Hunks[plain[rng.IntN(len(plain))]]
	before := indexOf(t, r, "f1.txt")
	if !h.goToIndex(hk.Start) {
		return false
	}
	h.keys("s")
	h.finishAllOps()
	if indexOf(t, r, "f1.txt") == before {
		t.Errorf("s did not change the index")
	}
	g := h.diff().dv.File()
	first := f.Lines[hk.Start]
	at := slices.IndexFunc(g.Lines, func(l diff.Line) bool {
		return l.Stage == diff.Staged && l.Text == first.Text && l.New == first.New && l.Old == first.Old
	})
	if at < 0 {
		return false
	}
	hg, _ := diff.HunkAt(g, at)
	size := g.Hunks[hg].End - g.Hunks[hg].Start
	if size != hk.End-hk.Start || slices.ContainsFunc(g.Lines[g.Hunks[hg].Start:g.Hunks[hg].End], func(l diff.Line) bool { return l.Stage != diff.Staged }) {
		if unique {
			t.Errorf("the hunk changed its shape after s:\n%v\nwas:\n%v", h.rows(), h.rowsOf(f))
		}
		return false
	}
	if !h.goToIndex(at) {
		return false
	}
	h.keys("u")
	h.finishAllOps()
	if got := indexOf(t, r, "f1.txt"); got != before {
		t.Errorf("u gave\n%q\nwant\n%q\nfiles: %+v", got, before, files)
	}
	return true
}

// The oracle of P2 expects an empty file or a missing entry from what git does with the patch of each key.
func TestChangesStageWithAnEmptyResult(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		file trio
		row  string
		key  string
		want string
	}{
		{"s leaves an empty file", trio{head: absent, index: "a\n", work: "b\n"}, "-Ia", "s", ""},
		{"u removes the entry", trio{head: absent, index: "a\n", work: "b\n"}, "-Ia", "u", absent},
		{"s removes the entry of a deleted file", trio{head: absent, index: "a\n", work: absent}, "-Ia", "s", absent},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{"f.txt": c.file})
			h := changesView(t, r)
			h.openBody("f.txt")
			h.selectRows(c.row, c.row)
			h.pressAndFinish(c.key)
			if got := indexOf(t, r, "f.txt"); got != c.want {
				t.Errorf("index %q, want %q", got, c.want)
			}
		})
	}
}
