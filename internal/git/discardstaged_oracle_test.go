package git

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// orcCase is one repository state of one file. A nil side is absent.
type orcCase struct {
	head, index, work *string
	headPath          string // HEAD name when it differs (rename)
	headExec          bool
	cfg               [][2]string
	attrs             string
}

func sp(s string) *string { return &s }

type orcTally struct {
	mu sync.Mutex
	m  map[string]int
}

func (t *orcTally) add(k string) {
	t.mu.Lock()
	t.m[k]++
	t.mu.Unlock()
}

func (t *orcTally) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	keys := make([]string, 0, len(t.m))
	for k := range t.m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "  %6d %s\n", t.m[k], k)
	}
	return b.String()
}

func orcGit(t testing.TB, dir string, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C",
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e.invalid", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e.invalid")
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return string(out), fmt.Errorf("git %v: %v: %s", args, err, ee.Stderr)
		}
		return string(out), err
	}
	return string(out), nil
}

func orcMust(t testing.TB, dir, stdin string, args ...string) string {
	t.Helper()
	out, err := orcGit(t, dir, stdin, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

const orcPath = "f.txt"

func (c orcCase) hp() string {
	if c.headPath != "" {
		return c.headPath
	}
	return orcPath
}

// orcSetIndex puts the raw bytes in the index, with no filter.
func orcSetIndex(t testing.TB, dir, path string, content *string, mode string) {
	if content == nil {
		orcMust(t, dir, "", "update-index", "--force-remove", "--", path)
		return
	}
	blob := strings.TrimSpace(orcMust(t, dir, *content, "hash-object", "-w", "--no-filters", "--stdin"))
	orcMust(t, dir, "", "update-index", "--add", "--cacheinfo", mode+","+blob+","+path)
}

func orcSetWork(t testing.TB, dir string, content *string, exec bool) {
	p := filepath.Join(dir, orcPath)
	if content == nil {
		os.Remove(p)
		return
	}
	mode := os.FileMode(0o644)
	if exec {
		mode = 0o755
	}
	os.Remove(p)
	if err := os.WriteFile(p, []byte(*content), mode); err != nil {
		t.Fatal(err)
	}
	os.Chmod(p, mode)
}

func (c orcCase) mode() string {
	if c.headExec {
		return "100755"
	}
	return "100644"
}

// orcBuild makes the repository. The caller resets index and work with orcReset.
func orcBuild(t testing.TB, c orcCase) (*testutil.Repo, *Repo) {
	tr := testutil.NewRepo(t)
	tr.Write("seed.txt", "seed\n")
	for _, kv := range c.cfg {
		tr.Git("config", kv[0], kv[1])
	}
	if c.attrs != "" {
		tr.Write(".gitattributes", c.attrs)
	}
	tr.Git("add", "-A")
	if c.head != nil {
		orcSetIndex(t, tr.Dir, c.hp(), c.head, c.mode())
	}
	tr.Git("commit", "-q", "-m", "head")
	r, err := Open(context.Background(), tr.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return tr, r
}

func orcReset(t testing.TB, dir string, c orcCase) {
	if c.headPath != "" {
		orcSetIndex(t, dir, c.headPath, nil, "")
		os.Remove(filepath.Join(dir, c.headPath))
	}
	orcSetIndex(t, dir, orcPath, c.index, c.mode())
	orcSetWork(t, dir, c.work, c.headExec)
	// Refresh the stat info so that git sees the real content.
	orcGit(t, dir, "", "update-index", "-q", "--really-refresh")
}

// orcLoad reads the merged file as the app does.
func orcLoad(ctx context.Context, r *Repo, ctxArg int) (*diff.Merged, ChangeEntry, error) {
	chg, err := r.Changes(ctx)
	if err != nil {
		return nil, ChangeEntry{}, err
	}
	e, ok := chg.Entry(orcPath)
	if !ok {
		for _, x := range chg.Entries {
			if x.Path != "seed.txt" && x.Path != ".gitattributes" {
				e, ok = x, true
			}
		}
	}
	if !ok {
		return nil, e, errors.New("no entry")
	}
	if e.TypeChange() || e.Conflict {
		return nil, e, errors.New("type change")
	}
	d, err := r.ChangeDiff(ctx, chg, e, ctxArg)
	if err != nil {
		return nil, e, err
	}
	parse := func(raw string) (*diff.File, error) {
		if raw == "" {
			return nil, nil
		}
		f, err := diff.Parse([]byte(raw))
		if err != nil {
			return nil, err
		}
		f.Partial = ctxArg >= 0
		return &f, nil
	}
	s, err := parse(d.Staged)
	if err != nil {
		return nil, e, err
	}
	u, err := parse(d.Unstaged)
	if err != nil {
		return nil, e, err
	}
	if e.Unstaged != nil && e.Unstaged.Status == '?' && u != nil {
		u.Status = '?'
	}
	if s == nil && u == nil {
		return nil, e, errors.New("no diff")
	}
	m, err := diff.Merge(s, u)
	if err != nil {
		return nil, e, err
	}
	m.File.Partial = m.File.Partial || ctxArg >= 0
	if m.File.Path == "" {
		m.File.Path = e.Path
	}
	return m, e, nil
}

func orcStagedOnly(f diff.File, r diff.Range) bool {
	found := false
	for i := max(r.Start, 0); i < min(r.End, len(f.Lines)); i++ {
		switch f.Lines[i].Stage {
		case diff.Unstaged, diff.IndexOnly:
			return false
		case diff.Staged:
			found = true
		}
	}
	return found
}

type orcLine struct {
	body string // without "\n"
	eol  bool
}

func orcSplit(s *string) []orcLine {
	if s == nil || *s == "" {
		return nil
	}
	parts := strings.SplitAfter(*s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	out := make([]orcLine, len(parts))
	for i, p := range parts {
		out[i] = orcLine{strings.TrimSuffix(p, "\n"), strings.HasSuffix(p, "\n")}
	}
	return out
}

// orcMap is the reading of a full-context diff old -> new.
type orcMap struct {
	oldToNew map[int]int // context lines
	removed  map[int]bool
	added    map[int]bool
	// anchor of a removed old line: the number of new lines before it.
	anchor map[int]int
}

func orcDiff(t testing.TB, dir string, a, b *string) orcMap {
	m := orcMap{map[int]int{}, map[int]bool{}, map[int]bool{}, map[int]int{}}
	tmp := t.TempDir()
	pa, pb := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	if a == nil {
		pa = "/dev/null"
	} else {
		os.WriteFile(pa, []byte(*a), 0o644)
	}
	if b == nil {
		pb = "/dev/null"
	} else {
		os.WriteFile(pb, []byte(*b), 0o644)
	}
	args := []string{"-c", "diff.algorithm=minimal", "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "-U2147483647", "--", pa, pb}
	out, _ := orcGit(t, dir, "", args...)
	o, n := 0, 0
	inHunk := false
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "@@") {
			inHunk = true
			continue
		}
		if !inHunk || l == "" {
			continue
		}
		switch l[0] {
		case ' ':
			o++
			n++
			m.oldToNew[o] = n
		case '-':
			o++
			m.removed[o] = true
			m.anchor[o] = n
		case '+':
			n++
			m.added[n] = true
		}
	}
	// identical files: no hunk.
	if !inHunk && a != nil && b != nil {
		for i := range orcSplit(a) {
			m.oldToNew[i+1] = i + 1
		}
	}
	return m
}

type orcSrc struct {
	line  orcLine
	label string
}

// orcJoin builds a file from lines: all lines but the last end with "\n"; the last keeps its own eol.
func orcJoin(lines []orcLine) string {
	var b strings.Builder
	for i, l := range lines {
		b.WriteString(l.body)
		if l.eol || i < len(lines)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

type orcExpect struct {
	index      string
	indexGone  bool
	workBase   []orcLine // work lines that stay, in order, with their work numbers
	workNums   []int
	restore    []orcLine // HEAD lines that come back, in HEAD order
	restoreLo  []int     // a restored line goes after work line lo (0: start)
	restoreHi  []int     // and before work line hi (len+1: end)
	workGone   bool
	workExists bool
}

// orcOracle computes the expected result from its own git diffs of the three sides, never from the rows of the merged model.
// It uses only the numbers of the merged rows that the range takes, and it checks that its own diffs agree with them.
// The tests of this file take their case counts from G9T_ORACLE_TWINS, G9T_ORACLE_GENERAL and G9T_ORACLE_START, and a context from G9T_ORACLE_CTX.
func orcOracle(t testing.TB, dir string, c orcCase, m *diff.Merged, rg diff.Range) (orcExpect, error) {
	var ex orcExpect
	head, index, work := orcSplit(c.head), orcSplit(c.index), orcSplit(c.work)
	st := orcDiff(t, dir, c.head, c.index)
	un := orcDiff(t, dir, c.index, c.work)
	workToIndex := map[int]int{}
	for j, w := range un.oldToNew {
		workToIndex[w] = j
	}
	takenAdd := map[int]bool{}  // index numbers
	takenDel := map[int]bool{}  // HEAD numbers
	takenWork := map[int]bool{} // work numbers
	for i := rg.Start; i < rg.End; i++ {
		l := m.File.Lines[i]
		if l.Stage != diff.Staged || !l.Changed() {
			continue
		}
		if l.Kind == diff.Added {
			if c.work == nil {
				return ex, fmt.Errorf("staged added row with no work file")
			}
			j, ok := workToIndex[l.New]
			if !ok || !st.added[j] {
				return ex, fmt.Errorf("oracle: row %d (+%q new %d) is not a staged added line in my diffs", i, l.Text, l.New)
			}
			if index[j-1].body != l.Text+map[bool]string{true: "\r"}[l.CR] {
				return ex, fmt.Errorf("oracle: row %d text %q != index line %d %q", i, l.Text, j, index[j-1].body)
			}
			takenAdd[j] = true
			takenWork[l.New] = true
		} else {
			if !st.removed[l.Old] {
				return ex, fmt.Errorf("oracle: row %d (-%q old %d) is not a staged removed line in my diffs", i, l.Text, l.Old)
			}
			takenDel[l.Old] = true
		}
	}
	var idx []orcLine
	headNums := make([]int, 0)
	for h := range takenDel {
		headNums = append(headNums, h)
	}
	sort.Ints(headNums)
	hp := 0
	for j := 0; j <= len(index); j++ {
		for hp < len(headNums) && st.anchor[headNums[hp]] == j {
			idx = append(idx, head[headNums[hp]-1])
			hp++
		}
		if j < len(index) && !takenAdd[j+1] {
			idx = append(idx, index[j])
		}
	}
	ex.index = orcJoin(idx)
	ex.indexGone = len(idx) == 0 && c.head == nil
	if c.work != nil {
		for w := 1; w <= len(work); w++ {
			if !takenWork[w] {
				ex.workBase = append(ex.workBase, work[w-1])
				ex.workNums = append(ex.workNums, w)
			}
		}
	}
	for _, h := range headNums {
		a := st.anchor[h] // index lines before
		lo, hi := 0, len(work)+1
		for j := a; j >= 1; j-- {
			if w, ok := un.oldToNew[j]; ok {
				lo = w
				break
			}
		}
		for j := a + 1; j <= len(index); j++ {
			if w, ok := un.oldToNew[j]; ok {
				hi = w
				break
			}
		}
		if c.work == nil {
			lo, hi = 0, 1
		}
		ex.restore = append(ex.restore, head[h-1])
		ex.restoreLo = append(ex.restoreLo, lo)
		ex.restoreHi = append(ex.restoreHi, hi)
	}
	n := len(ex.workBase) + len(ex.restore)
	ex.workGone = n == 0 && c.head == nil && c.work != nil && ex.indexGone
	ex.workExists = n > 0 || (c.work != nil && !ex.workGone)
	return ex, nil
}

// orcWorkOK tells that got is workBase with each restored line inserted inside its interval, in HEAD order.
func orcWorkOK(ex orcExpect, got string) bool {
	gl := orcSplit(&got)
	nb, nr := len(ex.workBase), len(ex.restore)
	if len(gl) != nb+nr {
		return false
	}
	// structure: all lines but last end with "\n".
	for i := 0; i < len(gl)-1; i++ {
		if !gl[i].eol {
			return false
		}
	}
	type key struct{ b, r int }
	memo := map[key]bool{}
	var rec func(b, r int) bool
	rec = func(b, r int) bool {
		i := b + r
		if i == len(gl) {
			return true
		}
		k := key{b, r}
		if v, ok := memo[k]; ok {
			return v
		}
		last := i == len(gl)-1
		res := false
		if b < nb && gl[i].body == ex.workBase[b].body && (!last || gl[i].eol == ex.workBase[b].eol) {
			res = rec(b+1, r)
		}
		if !res && r < nr && gl[i].body == ex.restore[r].body && (!last || gl[i].eol == ex.restore[r].eol) {
			prev := 0
			if b > 0 {
				prev = ex.workNums[b-1]
			}
			next := 1 << 30
			if b < nb {
				next = ex.workNums[b]
			}
			// the slot lies between prev and next work lines; it must be inside (lo, hi).
			if next > ex.restoreLo[r] && prev < ex.restoreHi[r] {
				res = rec(b, r+1)
			}
		}
		memo[k] = res
		return res
	}
	return rec(0, 0)
}

func orcRead(dir string) (string, bool, os.FileMode) {
	p := filepath.Join(dir, orcPath)
	info, err := os.Lstat(p)
	if err != nil {
		return "", false, 0
	}
	b, _ := os.ReadFile(p)
	return string(b), true, info.Mode()
}

func orcIndex(t testing.TB, dir string) (string, bool, string) {
	out, err := orcGit(t, dir, "", "ls-files", "-s", "--", orcPath)
	if err != nil || strings.TrimSpace(out) == "" {
		return "", false, ""
	}
	mode := strings.Fields(out)[0]
	blob := strings.Fields(out)[1]
	b := orcMust(t, dir, "", "cat-file", "blob", blob)
	return b, true, mode
}

func orcQuote(s *string) string {
	if s == nil {
		return "<absent>"
	}
	return strconv.Quote(*s)
}

// orcRun runs every staged-only range of a case through the product path and checks the oracle.
func orcRun(t *testing.T, c orcCase, rng *rand.Rand, tally *orcTally, ctxArgs []int) {
	t.Helper()
	tr, r := orcBuild(t, c)
	ctx := context.Background()
	desc := fmt.Sprintf("head %s (%s) index %s work %s exec %v", orcQuote(c.head), c.hp(), orcQuote(c.index), orcQuote(c.work), c.headExec)
	for _, ctxArg := range ctxArgs {
		orcReset(t, tr.Dir, c)
		m, _, err := orcLoad(ctx, r, ctxArg)
		if err != nil {
			tally.add("no merged file: " + err.Error())
			continue
		}
		if m.File.Binary || len(m.File.Lines) == 0 {
			tally.add("no rows")
			continue
		}
		var ranges []diff.Range
		for _, h := range m.File.Hunks {
			ranges = append(ranges, diff.Range(h))
		}
		for k := 0; k < 4; k++ {
			a := rng.IntN(len(m.File.Lines))
			ranges = append(ranges, diff.Range{Start: a, End: a + 1 + rng.IntN(min(4, len(m.File.Lines)-a))})
		}
		seen := map[diff.Range]bool{}
		for _, rg := range ranges {
			if seen[rg] || !orcStagedOnly(m.File, rg) {
				continue
			}
			seen[rg] = true
			orcReset(t, tr.Dir, c)
			// the merged file must still be what we loaded
			detail := fmt.Sprintf("ctx %d range %v\n%s\nrows:\n%s", ctxArg, rg, desc, orcRows(m))
			rv, err := m.RevertPatch(rg)
			if err != nil {
				hasCtx := false
				for _, l := range m.File.Lines {
					if l.Kind == diff.Context {
						hasCtx = true
					}
				}
				tally.add(fmt.Sprintf("refused by RevertPatch (ctx %d, file has a context row %v, added file %v): %v", ctxArg, hasCtx, m.File.Status == 'A', err))
				if c.work == nil && strings.Contains(err.Error(), "not in the working tree") {
					continue
				}
				if ctxArg < 0 {
					t.Errorf("full-context refusal: %v\n%s", err, detail)
				} else if os.Getenv("G9T_ORACLE_VERBOSE") != "" {
					t.Logf("partial refusal: %v\n%s", err, detail)
				}
				continue
			}
			if msg := orcHeaders(rv.Worktree); msg != "" {
				t.Errorf("worktree patch headers: %s\n%s\n%s", msg, rv.Worktree, detail)
			}
			ex, oerr := orcOracle(t, tr.Dir, c, m, rg)
			_, werr := r.DiscardStaged(ctx, rv)
			gotW, wex, wmode := orcRead(tr.Dir)
			gotI, iex, imode := orcIndex(t, tr.Dir)
			if werr != nil {
				tally.add("refused by DiscardStaged: " + firstLine(werr.Error()))
				if len(c.cfg) == 0 && c.attrs == "" && (errors.Is(werr, ErrConversion) || errors.Is(werr, ErrFileChanged)) {
					t.Errorf("WRONG REFUSAL in a repository with no conversion: %v\n%s\nworktree patch:\n%s", werr, detail, rv.Worktree)
				}
				// nothing may change
				if gotW != deref(c.work) || wex != (c.work != nil) {
					t.Errorf("REFUSAL WROTE the working tree: %v\n got %q\n%s\nworktree patch:\n%s", werr, gotW, detail, rv.Worktree)
				}
				if gotI != deref(c.index) || iex != (c.index != nil) {
					t.Errorf("REFUSAL WROTE the index: %v\n got %q\n%s", werr, gotI, detail)
				}
				if os.Getenv("G9T_ORACLE_VERBOSE") != "" {
					t.Logf("refusal: %v\n%s\nworktree patch:\n%s\nindex patch:\n%s", werr, detail, rv.Worktree, rv.Index)
				}
				continue
			}
			if oerr != nil {
				tally.add("written, oracle error")
				t.Errorf("%v\n%s", oerr, detail)
				continue
			}
			bad := false
			if ex.indexGone {
				if iex {
					t.Errorf("index keeps an entry %q (mode %s), want none\n%s\nindex patch:\n%s", gotI, imode, detail, rv.Index)
					bad = true
				}
			} else if !iex || gotI != ex.index {
				t.Errorf("WRONG INDEX %q (exists %v), want %q\n%s\nindex patch:\n%s", gotI, iex, ex.index, detail, rv.Index)
				bad = true
			}
			if ex.workGone {
				if wex {
					t.Errorf("working tree keeps %q, want no file\n%s\nworktree patch:\n%s", gotW, detail, rv.Worktree)
					bad = true
				}
			} else if !wex || !orcWorkOK(ex, gotW) {
				t.Errorf("WRONG WORKING TREE %q (exists %v)\nbase %v restore %v lo %v hi %v\n%s\nworktree patch:\n%s", gotW, wex, ex.workBase, ex.restore, ex.restoreLo, ex.restoreHi, detail, rv.Worktree)
				bad = true
			}
			if wex && c.work == nil && c.headExec && wmode&0o111 == 0 {
				t.Errorf("restored file lost the exec bit: %v\n%s", wmode, detail)
				bad = true
			}
			if iex && c.index == nil && imode != c.mode() {
				t.Errorf("restored index mode %s, want %s\n%s", imode, c.mode(), detail)
				bad = true
			}
			if !bad {
				tally.add(fmt.Sprintf("written ok (partial %v)", m.File.Partial))
			}
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	if len(l) > 90 {
		l = l[:90]
	}
	return l
}

func orcRows(m *diff.Merged) string {
	var b strings.Builder
	for i, l := range m.File.Lines {
		sign := map[diff.Kind]string{diff.Added: "+", diff.Removed: "-", diff.Context: " ", diff.Gap: "~"}[l.Kind]
		mark := map[diff.Stage]string{diff.Staged: "S", diff.Unstaged: "U", diff.IndexOnly: "I"}[l.Stage]
		fmt.Fprintf(&b, "  %2d %s%s %3d %3d %q cr=%v noeol=%v\n", i, sign, mark, l.Old, l.New, l.Text, l.CR, l.NoEOL)
	}
	return b.String()
}

// orcHeaders checks that the new start of each hunk is its old start moved by the earlier hunks: git apply looks at the new start first.
func orcHeaders(patch string) string {
	delta := 0
	for _, l := range strings.Split(patch, "\n") {
		if !strings.HasPrefix(l, "@@ -") {
			continue
		}
		var a, b, c, d int
		f := strings.Fields(l)
		parse := func(s string) (int, int) {
			x, y, ok := strings.Cut(s[1:], ",")
			n, _ := strconv.Atoi(x)
			if !ok {
				return n, 1
			}
			k, _ := strconv.Atoi(y)
			return n, k
		}
		a, b = parse(f[1])
		c, d = parse(f[2])
		so, sn := a, c
		if b == 0 {
			so++
		}
		if d == 0 {
			sn++
		}
		if sn-so != delta {
			return fmt.Sprintf("hunk %q: new start %d, old start %d, delta %d", l, sn, so, delta)
		}
		delta += d - b
	}
	return ""
}
