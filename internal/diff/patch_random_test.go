package diff

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func randomContent(rng *rand.Rand, mixed bool) (content string, present bool) {
	n := rng.Intn(6)
	if n == 0 && rng.Intn(3) == 0 {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteByte(byte('a' + rng.Intn(4)))
		if mixed && rng.Intn(2) == 0 {
			b.WriteByte('\r')
		}
		if i < n-1 || rng.Intn(3) != 0 {
			b.WriteByte('\n')
		}
	}
	return b.String(), true
}

// expectedContent applies a selection to the model. Forward keeps the selected Added lines and drops the selected Removed lines.
func expectedContent(f File, selected func(int) bool, d Direction) string {
	var kept []Line
	for i, l := range f.Lines {
		keep := false
		switch l.Kind {
		case Context:
			keep = true
		case Added:
			keep = selected(i) == (d == Forward)
		case Removed:
			keep = selected(i) == (d == Reverse)
		}
		if keep {
			kept = append(kept, l)
		}
	}
	var b strings.Builder
	for i, l := range kept {
		b.WriteString(l.Text)
		if l.CR {
			b.WriteByte('\r')
		}
		if i < len(kept)-1 || !l.NoEOL {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func gitIn(r *testutil.Repo, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	cmd.Stdin = strings.NewReader(stdin)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%w: %s", err, stderr.String())
	}
	return out.String(), nil
}

type randomCheck struct {
	t     *testing.T
	r     *testutil.Repo
	total map[string]int
	ok    map[string]int
	blobs map[string]string
}

func (c *randomCheck) setIndex(content string, present bool) {
	c.t.Helper()
	if !present {
		if _, err := gitIn(c.r, "", "update-index", "--force-remove", "f"); err != nil {
			c.t.Fatal(err)
		}
		return
	}
	blob, ok := c.blobs[content]
	if !ok {
		out, err := gitIn(c.r, content, "hash-object", "-w", "--stdin")
		if err != nil {
			c.t.Fatal(err)
		}
		blob = strings.TrimSpace(out)
		c.blobs[content] = blob
	}
	if _, err := gitIn(c.r, "", "update-index", "--add", "--cacheinfo", "100644,"+blob+",f"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *randomCheck) setWork(content string, present bool) {
	c.t.Helper()
	path := filepath.Join(c.r.Dir, "f")
	os.Remove(path)
	if present {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			c.t.Fatal(err)
		}
	}
}

func (c *randomCheck) index() string {
	out, err := gitIn(c.r, "", "show", ":f")
	if err != nil {
		return ""
	}
	return out
}

func (c *randomCheck) work() string {
	b, _ := os.ReadFile(filepath.Join(c.r.Dir, "f"))
	return string(b)
}

func (c *randomCheck) record(use string, err error, got, want string, detail string) {
	c.t.Helper()
	c.total[use]++
	switch {
	case err != nil:
		c.t.Errorf("%s: git apply failed: %v\n%s", use, err, detail)
	case got != want:
		c.t.Errorf("%s: got %q, want %q\n%s", use, got, want, detail)
	default:
		c.ok[use]++
	}
}

func (c *randomCheck) run(f File, forward, reverse, label string, selected func(int) bool, base, cmp string, hasBase, hasCmp bool) {
	c.t.Helper()
	detail := fmt.Sprintf("%s base=%q cmp=%q\nforward:\n%sreverse:\n%s", label, base, cmp, forward, reverse)
	nullForm := func(p string) bool {
		return strings.HasPrefix(p, "--- /dev/null") || strings.Contains(p, "\n+++ /dev/null\n")
	}

	c.setIndex(base, hasBase || !nullForm(forward))
	_, err := gitIn(c.r, forward, "apply", "--cached", "-")
	c.record("stage", err, c.index(), expectedContent(f, selected, Forward), detail)

	c.setWork(cmp, hasCmp || !nullForm(reverse))
	_, err = gitIn(c.r, reverse, "apply", "--reverse", "-")
	c.record("discard", err, c.work(), expectedContent(f, selected, Reverse), detail)

	c.setIndex(cmp, hasCmp || !nullForm(reverse))
	_, err = gitIn(c.r, reverse, "apply", "--cached", "--reverse", "-")
	c.record("unstage", err, c.index(), expectedContent(f, selected, Reverse), detail)
}

func TestPatchRandomSelections(t *testing.T) {
	iterations, minSelections := 200, 200
	if testing.Short() {
		iterations, minSelections = 12, 12
	}
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed line endings %v", mixed), func(t *testing.T) {
			t.Parallel()
			r := testutil.NewRepo(t)
			c := &randomCheck{t: t, r: r, total: map[string]int{}, ok: map[string]int{}, blobs: map[string]string{}}
			rng := rand.New(rand.NewSource(1))
			selections := 0
			for it := 0; it < iterations && !t.Failed(); it++ {
				base, hasBase := randomContent(rng, mixed)
				cmp, hasCmp := randomContent(rng, mixed)
				if (!hasBase && !hasCmp) || base == cmp {
					continue
				}
				c.setIndex(base, hasBase)
				c.setWork(cmp, hasCmp)
				var raw []byte
				if hasBase {
					raw = gitDiff(t, r, fullContext, "--", "f")
				} else {
					raw = gitDiff(t, r, "--no-index", fullContext, "--", "/dev/null", "f")
				}
				f := mustParse(t, raw)
				n := len(f.Lines)
				s := rng.Intn(n + 1)
				e := s + rng.Intn(n-s+1)
				selected := func(i int) bool { return i >= s && i < e }
				fwd, errF := Patch(f, Range{s, e}, Forward)
				rev, errR := Patch(f, Range{s, e}, Reverse)
				if (errF == nil) != (errR == nil) {
					t.Fatalf("errors differ: %v and %v", errF, errR)
				}
				if errF == nil {
					selections++
					c.run(f, fwd, rev, fmt.Sprintf("range [%d,%d)", s, e), selected, base, cmp, hasBase, hasCmp)
				}
				if len(f.Hunks) > 0 {
					h := f.Hunks[rng.Intn(len(f.Hunks))]
					fwd, errF = HunkPatch(f, indexOfHunk(f, h), Forward)
					rev, errR = HunkPatch(f, indexOfHunk(f, h), Reverse)
					if errF != nil || errR != nil {
						t.Fatalf("hunk patch: %v, %v", errF, errR)
					}
					selections++
					c.run(f, fwd, rev, fmt.Sprintf("hunk %v", h), func(i int) bool { return i >= h.Start && i < h.End }, base, cmp, hasBase, hasCmp)
				}
			}
			t.Logf("%d selections; stage %d/%d, unstage %d/%d, discard %d/%d passed", selections,
				c.ok["stage"], c.total["stage"], c.ok["unstage"], c.total["unstage"], c.ok["discard"], c.total["discard"])
			if selections < minSelections {
				t.Errorf("only %d selections", selections)
			}
		})
	}
}

func indexOfHunk(f File, h Hunk) int {
	for i := range f.Hunks {
		if f.Hunks[i] == h {
			return i
		}
	}
	return -1
}

func randomEdit(rng *rand.Rand, lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		switch rng.Intn(14) {
		case 0:
			continue
		case 1:
			l += " edited"
		case 2:
			b.WriteString("inserted " + itoa(i) + "\n")
		}
		b.WriteString(l + "\n")
	}
	return b.String()
}

func TestPatchRandomLittleContext(t *testing.T) {
	iterations, minChecks := 25, 20
	if testing.Short() {
		iterations, minChecks = 5, 4
	}
	r := testutil.NewRepo(t)
	rng := rand.New(rand.NewSource(7))
	checks := 0
	for it := 0; it < iterations; it++ {
		base := numbered(60, "line ")
		cmp := randomEdit(rng, strings.Split(strings.TrimSuffix(base, "\n"), "\n"))
		if cmp == base {
			continue
		}
		for _, n := range []int{1, 2, 3} {
			r.Write("f", base)
			r.Git("add", "f")
			r.Write("f", cmp)
			f := mustParse(t, gitDiff(t, r, "-U"+itoa(n), "--", "f"))
			f.Partial = true
			if len(f.Hunks) == 0 {
				t.Fatalf("seed 7, iteration %d, -U%d: no hunk", it, n)
			}
			h := f.Hunks[rng.Intn(len(f.Hunks))]
			s := h.Start + rng.Intn(h.End-h.Start)
			e := s + 1 + rng.Intn(h.End-s)
			label := fmt.Sprintf("iteration %d, -U%d, range [%d,%d)", it, n, s, e)
			fwd, errF := Patch(f, Range{s, e}, Forward)
			rev, errR := Patch(f, Range{s, e}, Reverse)
			if errF != nil || errR != nil {
				if errors.Is(errF, errNoChange) && errors.Is(errR, errNoChange) {
					continue
				}
				t.Fatalf("%s: %v, %v", label, errF, errR)
			}
			checks++
			if _, err := gitIn(r, fwd, "apply", "--check", "--cached", "-"); err != nil {
				t.Errorf("%s: forward: %v\n%s", label, err, fwd)
			}
			r.Git("add", "f")
			if _, err := gitIn(r, rev, "apply", "--check", "--cached", "--reverse", "-"); err != nil {
				t.Errorf("%s: reverse: %v\n%s", label, err, rev)
			}
			if _, err := gitIn(r, rev, "apply", "--check", "--reverse", "-"); err != nil {
				t.Errorf("%s: reverse on the work tree: %v\n%s", label, err, rev)
			}
		}
	}
	if checks < minChecks {
		t.Errorf("only %d checks", checks)
	}
}
