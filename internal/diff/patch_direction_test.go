package diff

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func applyReverseOn(t *testing.T, path, content, patch string) string {
	t.Helper()
	dir := t.TempDir()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg := gitApply(t, dir, patch, "--reverse"); msg != "" {
		t.Fatalf("git apply --reverse: %s\npatch:\n%s", msg, patch)
	}
	got, err := os.ReadFile(full)
	if err != nil {
		if os.IsNotExist(err) {
			return "\x00missing"
		}
		t.Fatal(err)
	}
	return string(got)
}

func TestPatchDirectionText(t *testing.T) {
	f := diffOfContents(t, "p.txt", "a\nb\nc\n", "a\nB\nc\n")
	forward, err := Patch(f, Range{2, 3}, Forward)
	if err != nil {
		t.Fatal(err)
	}
	if want := "--- a/p.txt\n+++ b/p.txt\n@@ -1,3 +1,4 @@\n a\n b\n+B\n c\n"; forward != want {
		t.Errorf("forward: got %q, want %q", forward, want)
	}
	reverse, err := Patch(f, Range{2, 3}, Reverse)
	if err != nil {
		t.Fatal(err)
	}
	if want := "--- a/p.txt\n+++ b/p.txt\n@@ -1,2 +1,3 @@\n a\n+B\n c\n"; reverse != want {
		t.Errorf("reverse: got %q, want %q", reverse, want)
	}
	if got := applyReverseOn(t, "p.txt", "a\nB\nc\n", reverse); got != "a\nc\n" {
		t.Errorf("reverse result %q", got)
	}
}

func TestPatchKeepsCarriageReturn(t *testing.T) {
	base, now := "a\r\nb\r\nc\n", "a\r\nB\r\nc\n"
	f := diffOfContents(t, "c.txt", base, now)
	if OldText(f) != "a\nb\nc" || NewText(f) != "a\nB\nc" || Text(f, Range{0, len(f.Lines)}) != "a\nb\nB\nc" {
		t.Errorf("text keeps a carriage return: %q %q", OldText(f), NewText(f))
	}
	p, err := HunkPatch(f, 0, Forward)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p, "-b\r\n+B\r\n") || !strings.Contains(p, " a\r\n") || !strings.Contains(p, " c\n") {
		t.Errorf("patch: %q", p)
	}
	if got := applyOn(t, "c.txt", base, p, true); got != now {
		t.Errorf("got %q", got)
	}
	fp, err := FilePatch(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyOn(t, "c.txt", base, fp, true); got != now {
		t.Errorf("file patch: got %q", got)
	}
	rp, err := HunkPatch(f, 0, Reverse)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyReverseOn(t, "c.txt", now, rp); got != base {
		t.Errorf("reverse: got %q", got)
	}
}

func TestPatchPartialSelectionOfWholeFileChange(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("gone.txt", "a\nb\nc\n")
	r.Commit("init")
	r.Remove("gone.txt")
	r.Write("fresh.txt", "x\ny\nz\n")
	r.Git("add", "-A", "-N")
	deleted := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "gone.txt"))
	added := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "fresh.txt"))

	p, err := Patch(deleted, Range{0, 1}, Forward)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, "--- a/gone.txt\n+++ b/gone.txt\n") {
		t.Errorf("deleted, partial:\n%s", p)
	}
	if got := applyOn(t, "gone.txt", "a\nb\nc\n", p, true); got != "b\nc\n" {
		t.Errorf("deleted, partial: got %q", got)
	}
	if p, err = Patch(deleted, Range{0, 3}, Forward); err != nil || !strings.Contains(p, "+++ /dev/null\n") {
		t.Errorf("deleted, all: %q, %v", p, err)
	}
	if p, err = Patch(deleted, Range{0, 3}, Reverse); err != nil || !strings.Contains(p, "+++ /dev/null\n") {
		t.Errorf("deleted, all, reverse: %q, %v", p, err)
	}

	if p, err = Patch(added, Range{1, 2}, Forward); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, "--- a/fresh.txt\n+++ b/fresh.txt\n") {
		t.Errorf("added, partial:\n%s", p)
	}
	if got := applyOn(t, "fresh.txt", "", p, true); got != "y\n" {
		t.Errorf("added, partial: got %q", got)
	}
	if p, err = Patch(added, Range{1, 2}, Reverse); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, "--- a/fresh.txt\n+++ b/fresh.txt\n") {
		t.Errorf("added, partial, reverse:\n%s", p)
	}
	if got := applyReverseOn(t, "fresh.txt", "x\ny\nz\n", p); got != "x\nz\n" {
		t.Errorf("added, partial, reverse: got %q", got)
	}
	if p, err = Patch(added, Range{0, 3}, Reverse); err != nil || !strings.HasPrefix(p, "--- /dev/null\n") {
		t.Errorf("added, all, reverse: %q, %v", p, err)
	}
	if got := applyReverseOn(t, "fresh.txt", "x\ny\nz\n", p); got != "\x00missing" {
		t.Errorf("added, all, reverse: got %q", got)
	}
}

func TestPatchRenameUsesNewPath(t *testing.T) {
	r := testutil.NewRepo(t)
	base := numbered(12, "line ")
	r.Write("old.txt", base)
	r.Commit("init")
	r.Git("mv", "old.txt", "new.txt")
	now := strings.Replace(strings.Replace(base, "line 2\n", "two\n", 1), "line 11\n", "eleven\n", 1)
	r.Write("new.txt", now)
	f := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "old.txt", "new.txt"))
	if f.Status != 'R' || len(f.Hunks) != 2 {
		t.Fatalf("got %+v", f)
	}
	for name, build := range map[string]func(Direction) (string, error){
		"hunk":  func(d Direction) (string, error) { return HunkPatch(f, 1, d) },
		"range": func(d Direction) (string, error) { return Patch(f, Range(f.Hunks[1]), d) },
	} {
		for _, d := range []Direction{Forward, Reverse} {
			p, err := build(d)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "rename") || !strings.HasPrefix(p, "--- a/new.txt\n+++ b/new.txt\n") {
				t.Errorf("%s %v:\n%s", name, d, p)
			}
		}
	}
	p, err := HunkPatch(f, 1, Reverse)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(base, "line 2\n", "two\n", 1)
	if got := applyReverseOn(t, "new.txt", now, p); got != want {
		t.Errorf("reverse of one hunk: got %q", got)
	}
	fp, err := FilePatch(f)
	if err != nil || !strings.Contains(fp, "rename from old.txt\nrename to new.txt\n") {
		t.Errorf("file patch: %q, %v", fp, err)
	}
}

func TestPatchWithLittleContext(t *testing.T) {
	r := testutil.NewRepo(t)
	base := numbered(20, "line ")
	r.Write("p.txt", base)
	r.Commit("init")
	now := strings.Replace(base, "line 5\n", "five\n", 1)
	now = strings.Replace(now, "line 10\n", "", 1)
	now = strings.Replace(now, "line 15\n", "line 15\ninserted\n", 1)
	r.Write("p.txt", now)
	full := mustParse(t, gitDiff(t, r, fullContext, "--", "p.txt"))
	if len(full.Hunks) != 3 {
		t.Fatalf("got %d hunks", len(full.Hunks))
	}

	one := mustParse(t, gitDiff(t, r, "-U1", "--", "p.txt"))
	one.Partial = true
	for i := range one.Hunks {
		for _, d := range []Direction{Forward, Reverse} {
			p, err := HunkPatch(one, i, d)
			if err != nil {
				t.Fatalf("-U1 hunk %d %v: %v", i, d, err)
			}
			if d == Forward {
				if got, want := applyOn(t, "p.txt", base, p, true), simulate(full, inRange(Range(full.Hunks[i]))); got != want {
					t.Errorf("-U1 hunk %d: got\n%s\npatch:\n%s", i, got, p)
				}
			} else if got := applyReverseOn(t, "p.txt", now, p); got == now {
				t.Errorf("-U1 hunk %d reverse changed nothing:\n%s", i, p)
			}
		}
	}

	zero := mustParse(t, gitDiff(t, r, "-U0", "--", "p.txt"))
	zero.Partial = true
	if len(zero.Hunks) != 3 {
		t.Fatalf("-U0: %d hunks", len(zero.Hunks))
	}
	if _, err := HunkPatch(zero, 0, Forward); err == nil {
		t.Error("-U0 modified hunk, forward: expected an error")
	}
	if _, err := HunkPatch(zero, 0, Reverse); err == nil {
		t.Error("-U0 modified hunk, reverse: expected an error")
	}
	if _, err := HunkPatch(zero, 1, Forward); err == nil {
		t.Error("-U0 removed line, forward: expected an error")
	}
	for _, d := range []Direction{Forward, Reverse} {
		if _, err := HunkPatch(zero, 2, d); err == nil {
			t.Errorf("-U0 added line, %v: expected an error", d)
		}
	}
}

func randomFile(rng *rand.Rand) File {
	var f File
	f.Path = "p"
	f.Status = "AMDRCT"[rng.Intn(6)]
	f.Binary = rng.Intn(10) == 0
	f.Partial = rng.Intn(2) == 0
	for i, n := 0, rng.Intn(12); i < n; i++ {
		l := Line{Kind: Kind(rng.Intn(4)), Text: string(rune('a' + rng.Intn(3))), NoEOL: rng.Intn(6) == 0, CR: rng.Intn(4) == 0}
		switch l.Kind {
		case Gap:
			l.Text = []string{"@@ -3,2 +3,2 @@", "@@ -9,0 +10 @@", "@@ nonsense"}[rng.Intn(3)]
		case Context:
			l.Old, l.New = rng.Intn(9), rng.Intn(9)
		case Added:
			l.New = rng.Intn(9)
		case Removed:
			l.Old = rng.Intn(9)
		}
		f.Lines = append(f.Lines, l)
	}
	buildHunks(&f)
	return f
}

func TestExportedFunctionsNeverPanic(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	corpus := []string{"diff --git a/x b/x\n", "--- a/x\n", "+++ b/x\n", "@@ -1,2 +1,2 @@\n", "@@ -0,0 +1 @@\n", " a\n", "-b\n", "+c\n", "\\ No newline at end of file\n", "\n", "rename from x\n", "deleted file mode 100644\n", "Binary files a/x and b/x differ\n", "diff --git \"a/q\" \"b/q\"\n", "@@ -5 +5 @@\n"}
	for it := 0; it < 3000; it++ {
		var raw strings.Builder
		for i, n := 0, rng.Intn(10); i < n; i++ {
			raw.WriteString(corpus[rng.Intn(len(corpus))])
		}
		if f, err := Parse([]byte(raw.String())); err == nil {
			exercise(rng, f)
		}
		exercise(rng, randomFile(rng))
	}
}

func exercise(rng *rand.Rand, f File) {
	n := len(f.Lines)
	pick := func() int { return rng.Intn(n+8) - 4 }
	for i := 0; i < 20; i++ {
		r := Range{pick(), pick()}
		Text(f, r)
		CompareRange(f, r)
		Patch(f, r, Forward)
		Patch(f, r, Reverse)
		idx := pick()
		HunkAt(f, idx)
		NextHunk(f, idx)
		PrevHunk(f, idx)
		HunkPatch(f, rng.Intn(len(f.Hunks)+3)-1, Direction(rng.Intn(2)))
		Fold(f, rng.Intn(5))
		Reference(DefaultTemplates(), f.Path, pick(), pick())
	}
	FilePatch(f)
	OldText(f)
	NewText(f)
}
