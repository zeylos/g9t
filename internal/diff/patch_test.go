package diff

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func diffOfContents(t *testing.T, path, base, now string, args ...string) File {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write(path, base)
	r.Commit("init")
	r.Write(path, now)
	return mustParse(t, gitDiff(t, r, append([]string{fullContext}, append(args, "--", path)...)...))
}

func inRange(r Range) func(int) bool { return func(i int) bool { return i >= r.Start && i < r.End } }

func hasChange(f File, r Range) bool {
	for _, l := range f.Lines[r.Start:r.End] {
		if l.Kind == Added || l.Kind == Removed {
			return true
		}
	}
	return false
}

func TestPatchRanges(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	base := numbered(30, "line ")
	now := base
	now = strings.Replace(now, "line 3\nline 4\n", "three\nfour\nfour and a half\n", 1)
	now = strings.Replace(now, "line 12\nline 13\n", "", 1)
	now = strings.Replace(now, "line 20\n", "line 20\nnew a\nnew b\n", 1)
	now = strings.Replace(now, "line 28\n", "twenty-eight\n", 1)
	f := diffOfContents(t, "dir with space/p.txt", base, now)
	if len(f.Hunks) != 4 {
		t.Fatalf("got %d hunks", len(f.Hunks))
	}

	find := func(kind Kind, text string) int {
		for i, l := range f.Lines {
			if l.Kind == kind && l.Text == text {
				return i
			}
		}
		t.Fatalf("no line %q", text)
		return -1
	}
	ranges := map[string]Range{
		"whole first hunk":    Range(f.Hunks[0]),
		"whole second hunk":   Range(f.Hunks[1]),
		"whole third hunk":    Range(f.Hunks[2]),
		"whole fourth hunk":   Range(f.Hunks[3]),
		"only added lines":    {find(Added, "three"), find(Added, "four and a half") + 1},
		"only removed lines":  {find(Removed, "line 3"), find(Removed, "line 4") + 1},
		"one removed line":    {find(Removed, "line 13"), find(Removed, "line 13") + 1},
		"one added line":      {find(Added, "new b"), find(Added, "new b") + 1},
		"removed and added":   {find(Removed, "line 4"), find(Added, "four") + 1},
		"two far hunks":       {f.Hunks[1].Start, f.Hunks[2].End},
		"all lines":           {0, len(f.Lines)},
		"change and context":  {find(Removed, "line 28") - 5, min(find(Added, "twenty-eight")+4, len(f.Lines))},
		"first line only":     {0, find(Removed, "line 3") + 1},
		"added in the middle": {find(Added, "four"), find(Added, "four") + 1},
	}
	for name, r := range ranges {
		t.Run(name, func(t *testing.T) {
			p, err := Patch(f, r, Forward)
			if err != nil {
				t.Fatal(err)
			}
			got := applyOn(t, f.Path, base, p, true)
			if want := simulate(f, inRange(r)); got != want {
				t.Errorf("patch:\n%s\ngot:\n%s\nwant:\n%s", p, got, want)
			}
		})
	}

	for i := range f.Hunks {
		p, err := HunkPatch(f, i, Forward)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := applyOn(t, f.Path, base, p, true), simulate(f, inRange(Range(f.Hunks[i]))); got != want {
			t.Errorf("hunk %d: patch:\n%s\ngot:\n%s", i, p, got)
		}
	}
	p, err := FilePatch(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyOn(t, f.Path, base, p, true); got != now {
		t.Errorf("file patch:\n%s\ngot:\n%s", p, got)
	}
}

func TestPatchText(t *testing.T) {
	f := diffOfContents(t, "p.txt", "a\nb\nc\n", "a\nB\nc\n")
	p, err := HunkPatch(f, 0, Forward)
	if err != nil {
		t.Fatal(err)
	}
	want := "--- a/p.txt\n+++ b/p.txt\n@@ -1,3 +1,3 @@\n a\n-b\n+B\n c\n"
	if p != want {
		t.Errorf("got %q, want %q", p, want)
	}
	if p2, err := FilePatch(f); err != nil || p2 != want {
		t.Errorf("FilePatch = %q, %v", p2, err)
	}
	r := Range{2, 3}
	p, err = Patch(f, r, Forward)
	if err != nil {
		t.Fatal(err)
	}
	if want := "--- a/p.txt\n+++ b/p.txt\n@@ -1,3 +1,4 @@\n a\n b\n+B\n c\n"; p != want {
		t.Errorf("got %q, want %q", p, want)
	}
}

func TestPatchExhaustive(t *testing.T) {
	cases := map[string][2]string{
		"modified":                {"a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n", "a\nB\nB2\nd\ne\nf\ng\nh\nI\nj\nk\n"},
		"no newline both":         {"a\nb\nc", "a\nB\nc"},
		"no newline both, last":   {"a\nb\nc", "a\nb\nC"},
		"no newline base only":    {"a\nb", "a\nb\n"},
		"no newline compare only": {"a\nb\n", "a\nb"},
		"append after no newline": {"a\nb", "a\nb\nc\nd"},
		"remove last no newline":  {"a\nb\nc", "a\nb\n"},
		"remove last line":        {"a\nb\nc\n", "a\nb\n"},
		"blank and sign lines":    {"\n+x\n-y\n \n", "\n-y\n+x\n\n z\n"},
		"all lines":               {"a\nb\n", "c\nd\ne\n"},
	}
	inShortRun := map[string]bool{"modified": true, "no newline both": true, "blank and sign lines": true, "append after no newline": true}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if testing.Short() && !inShortRun[name] {
				t.Skip("short run")
			}
			f := diffOfContents(t, "p.txt", c[0], c[1])
			n := len(f.Lines)
			for s := 0; s < n; s++ {
				for e := s + 1; e <= n; e++ {
					r := Range{s, e}
					if !hasChange(f, r) {
						if _, err := Patch(f, r, Forward); err == nil {
							t.Errorf("range %+v: expected an error", r)
						}
						continue
					}
					p, err := Patch(f, r, Forward)
					if err != nil {
						t.Fatalf("range %+v: %v", r, err)
					}
					if got, want := applyOn(t, "p.txt", c[0], p, false), simulate(f, inRange(r)); got != want {
						t.Fatalf("range %+v\npatch:\n%s\ngot %q\nwant %q", r, p, got, want)
					}
				}
			}
		})
	}
}

func TestPatchPartialFile(t *testing.T) {
	r := testutil.NewRepo(t)
	base := numbered(300, "line ")
	r.Write("big.txt", base)
	r.Commit("init")
	now := base
	for _, n := range []int{1, 50, 51, 200, 300} {
		now = strings.Replace(now, "line "+itoa(n)+"\n", "changed "+itoa(n)+"\n", 1)
	}
	now = strings.Replace(now, "line 120\n", "line 120\ninserted\n", 1)
	r.Write("big.txt", now)
	f := mustParse(t, gitDiff(t, r, "-U3", "--", "big.txt"))
	full := mustParse(t, gitDiff(t, r, fullContext, "--", "big.txt"))
	if !f.Partial || len(f.Hunks) != 5 || len(full.Hunks) != 5 {
		t.Fatalf("partial %v, %d hunks", f.Partial, len(f.Hunks))
	}
	for i := range f.Hunks {
		p, err := HunkPatch(f, i, Forward)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := applyOn(t, "big.txt", base, p, true), simulate(full, inRange(Range(full.Hunks[i]))); got != want {
			t.Errorf("hunk %d: patch:\n%s", i, p)
		}
	}
	p, err := FilePatch(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyOn(t, "big.txt", base, p, true); got != now {
		t.Errorf("file patch gives a wrong result:\n%s", p)
	}
	if _, err := Patch(f, Range{0, len(f.Lines)}, Forward); err == nil {
		t.Error("a range with a gap must give an error")
	}
	h := f.Hunks[2]
	if p, err := Patch(f, Range{h.Start - 2, h.End + 2}, Forward); err != nil {
		t.Error(err)
	} else if got, want := applyOn(t, "big.txt", base, p, true), simulate(full, inRange(Range(full.Hunks[2]))); got != want {
		t.Errorf("range patch:\n%s", p)
	}
}

func TestPatchNewAndDeletedFile(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("gone.txt", "a\nb\n")
	r.Write("gone no eol.txt", "a\nb")
	r.Commit("init")
	r.Remove("gone.txt")
	r.Remove("gone no eol.txt")
	r.Write("sub dir/fresh.txt", "x\ny\nz")
	r.Git("add", "-A", "-N")

	n := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "sub dir/fresh.txt"))
	p, err := FilePatch(n)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, "--- /dev/null\n+++ b/sub dir/fresh.txt\t\n@@ -0,0 +1,3 @@\n") {
		t.Errorf("new file patch:\n%s", p)
	}
	dir := t.TempDir()
	if msg := gitApply(t, dir, p, "--check"); msg != "" {
		t.Fatal(msg)
	}
	if msg := gitApply(t, dir, p); msg != "" {
		t.Fatal(msg)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "sub dir/fresh.txt")); err != nil || string(got) != "x\ny\nz" {
		t.Errorf("got %q, %v", got, err)
	}

	for _, name := range []string{"gone.txt", "gone no eol.txt"} {
		d := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", name))
		p, err := FilePatch(d)
		if err != nil {
			t.Fatal(err)
		}
		base := map[string]string{"gone.txt": "a\nb\n", "gone no eol.txt": "a\nb"}[name]
		if got := applyOn(t, name, base, p, true); got != "\x00missing" {
			t.Errorf("%s: file still exists with %q\npatch:\n%s", name, got, p)
		}
	}
}

func TestPatchRename(t *testing.T) {
	r := testutil.NewRepo(t)
	base := numbered(12, "line ")
	r.Write("old name.txt", base)
	r.Commit("init")
	if err := os.MkdirAll(filepath.Join(r.Dir, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Git("mv", "old name.txt", "dir/new\tname.txt")
	now := strings.Replace(base, "line 6\n", "six\n", 1)
	r.Write("dir/new\tname.txt", now)
	f := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "old name.txt", "dir/new\tname.txt"))
	if f.Status != 'R' {
		t.Fatalf("got %+v", f)
	}
	p, err := FilePatch(f)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "old name.txt"), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg := gitApply(t, dir, p, "--check"); msg != "" {
		t.Fatalf("%s\n%s", msg, p)
	}
	if msg := gitApply(t, dir, p); msg != "" {
		t.Fatal(msg)
	}
	got, err := os.ReadFile(filepath.Join(dir, "dir/new\tname.txt"))
	if err != nil || string(got) != now {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestPatchErrors(t *testing.T) {
	f := mustParse(t, []byte("diff --git a/p b/p\n--- a/p\n+++ b/p\n@@ -1,3 +1,3 @@\n a\n-b\n+c\n d\n@@ -9,2 +9,2 @@\n x\n-y\n+z\n"))
	if !f.Partial {
		t.Fatal("expected a partial file")
	}
	checks := map[string]func() error{
		"context only": func() error { _, err := Patch(f, Range{0, 1}, Forward); return err },
		"empty range":  func() error { _, err := Patch(f, Range{3, 3}, Forward); return err },
		"gap":          func() error { _, err := Patch(f, Range{2, 7}, Forward); return err },
		"outside":      func() error { _, err := Patch(f, Range{2, 99}, Forward); return err },
		"negative":     func() error { _, err := Patch(f, Range{-1, 2}, Forward); return err },
		"binary":       func() error { _, err := FilePatch(File{Binary: true, Path: "b"}); return err },
		"no hunk":      func() error { _, err := FilePatch(File{Path: "e", Status: 'A'}); return err },
		"bad hunk":     func() error { _, err := HunkPatch(f, 5, Forward); return err },
		"negative hnk": func() error { _, err := HunkPatch(f, -1, Forward); return err },
	}
	for name, fn := range checks {
		if err := fn(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := Patch(f, Range{2, 4}, Forward); err != nil {
		t.Errorf("valid range: %v", err)
	}
}

func TestPatchSpecialPath(t *testing.T) {
	path := "d ir/ta\tb\"c\\d é.txt"
	f := diffOfContents(t, path, "a\nb\n", "a\nc\n")
	p, err := FilePatch(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyOn(t, path, "a\nb\n", p, true); got != "a\nc\n" {
		t.Errorf("got %q\npatch:\n%s", got, p)
	}
}
