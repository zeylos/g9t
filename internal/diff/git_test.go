package diff

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func TestParseGitModified(t *testing.T) {
	for _, path := range []string{"dir with space/f.txt", "café.txt", "plain.txt"} {
		t.Run(path, func(t *testing.T) {
			r := testutil.NewRepo(t)
			r.Write(path, "one\ntwo\nthree\nfour\n")
			r.Commit("init")
			r.Write(path, "one\n2\nthree\nfour\nfive\n")
			f := mustParse(t, gitDiff(t, r, fullContext, "--", path))
			want := File{Path: path, Status: 'M',
				Lines: []Line{ctx(1, 1, "one"), rem(2, "two"), add(2, "2"), ctx(3, 3, "three"), ctx(4, 4, "four"), add(5, "five")},
				Hunks: []Hunk{{1, 3}, {5, 6}}}
			f.OldBlob, f.NewBlob = "", ""
			if !reflect.DeepEqual(f, want) {
				t.Errorf("got  %+v\nwant %+v", f, want)
			}
		})
	}
}

func TestParseGitSpecialPaths(t *testing.T) {
	r := testutil.NewRepo(t)
	path := "ta\tb\"c\\d.txt"
	r.Write(path, "x\n")
	r.Commit("init")
	r.Write(path, "y\n")
	f := mustParse(t, gitDiff(t, r, fullContext, "--", path))
	if f.Path != path || f.Status != 'M' || len(f.Hunks) != 1 {
		t.Errorf("got %+v", f)
	}
}

func TestParseGitCRLF(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("c.txt", "a\r\nb\r\nc\r\n")
	r.Commit("init")
	r.Write("c.txt", "a\r\nB\r\nc\r\n")
	f := mustParse(t, gitDiff(t, r, fullContext, "--", "c.txt"))
	want := []Line{cr(ctx(1, 1, "a")), cr(rem(2, "b")), cr(add(2, "B")), cr(ctx(3, 3, "c"))}
	if !reflect.DeepEqual(f.Lines, want) {
		t.Errorf("got %+v", f.Lines)
	}
}

func TestParseGitNoNewline(t *testing.T) {
	tests := []struct {
		name, base, now string
		want            []Line
	}{
		{"both sides", "a\nb", "a\nB", []Line{ctx(1, 1, "a"), noEOL(rem(2, "b")), noEOL(add(2, "B"))}},
		{"both sides unchanged last line", "a\nb", "A\nb", []Line{rem(1, "a"), add(1, "A"), noEOL(ctx(2, 2, "b"))}},
		{"base side", "a\nb", "a\nb\n", []Line{ctx(1, 1, "a"), noEOL(rem(2, "b")), add(2, "b")}},
		{"compare side", "a\nb\n", "a\nb", []Line{ctx(1, 1, "a"), rem(2, "b"), noEOL(add(2, "b"))}},
		{"line added at the end", "a\nb", "a\nb\nc", []Line{ctx(1, 1, "a"), noEOL(rem(2, "b")), add(2, "b"), noEOL(add(3, "c"))}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := testutil.NewRepo(t)
			r.Write("n.txt", tc.base)
			r.Commit("init")
			r.Write("n.txt", tc.now)
			f := mustParse(t, gitDiff(t, r, fullContext, "--", "n.txt"))
			if !reflect.DeepEqual(f.Lines, tc.want) {
				t.Errorf("got  %+v\nwant %+v", f.Lines, tc.want)
			}
		})
	}
}

func TestParseGitRename(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("old name.txt", numbered(10, "line "))
	r.Commit("init")
	if err := os.MkdirAll(filepath.Join(r.Dir, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Git("mv", "old name.txt", "dir/new name.txt")
	r.Write("dir/new name.txt", strings.Replace(numbered(10, "line "), "line 5\n", "five\n", 1))
	raw := gitDiff(t, r, fullContext, "HEAD", "--", "old name.txt", "dir/new name.txt")
	f := mustParse(t, raw)
	if f.Status != 'R' || f.Path != "dir/new name.txt" || f.OldPath != "old name.txt" {
		t.Fatalf("got %+v\n%s", f, raw)
	}
	if len(f.Hunks) != 1 || f.Lines[f.Hunks[0].Start].Text != "line 5" || f.Lines[f.Hunks[0].Start+1].Text != "five" {
		t.Errorf("bad hunks: %+v", f)
	}
	one := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "dir/new name.txt"))
	if one.Status != 'A' {
		t.Errorf("one path gives status %c, want A", one.Status)
	}
}

func TestParseGitPureRenameAndMode(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("a.txt", "x\ny\n")
	r.Write("m.sh", "echo\n")
	r.Commit("init")
	r.Git("mv", "a.txt", "b.txt")
	if err := os.Chmod(filepath.Join(r.Dir, "m.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "a.txt", "b.txt"))
	if f.Status != 'R' || f.Path != "b.txt" || f.OldPath != "a.txt" || len(f.Lines) != 0 {
		t.Errorf("rename: %+v", f)
	}
	m := mustParse(t, gitDiff(t, r, fullContext, "--", "m.sh"))
	if m.Status != 'M' || m.Path != "m.sh" || len(m.Lines) != 0 {
		t.Errorf("mode: %+v", m)
	}
}

func TestParseGitNewDeletedBinaryEmptyTypeChange(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("del.txt", "a\nb\n")
	r.Write("bin.dat", "a\x00b\n")
	r.Write("link", "hi\n")
	r.Commit("init")
	r.Remove("del.txt")
	r.Write("new.txt", "n1\nn2\n")
	r.Write("empty.txt", "")
	r.Write("bin.dat", "a\x00c\n")
	r.Write("bin2.dat", "\x00\x01")
	r.Remove("link")
	if err := os.Symlink("target", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	r.Git("add", "-A", "-N")

	d := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "del.txt"))
	if d.Status != 'D' || d.Path != "del.txt" || !reflect.DeepEqual(d.Lines, []Line{rem(1, "a"), rem(2, "b")}) {
		t.Errorf("deleted: %+v", d)
	}
	n := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "new.txt"))
	if n.Status != 'A' || n.Path != "new.txt" || !reflect.DeepEqual(n.Lines, []Line{add(1, "n1"), add(2, "n2")}) {
		t.Errorf("new: %+v", n)
	}
	e := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "empty.txt"))
	if e.Status != 'A' || e.Path != "empty.txt" || len(e.Lines) != 0 || len(e.Hunks) != 0 {
		t.Errorf("empty: %+v", e)
	}
	for _, p := range []string{"bin.dat", "bin2.dat"} {
		b := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", p))
		if !b.Binary || b.Path != p || len(b.Lines) != 0 {
			t.Errorf("binary %s: %+v", p, b)
		}
	}
	if b := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "bin2.dat")); b.Status != 'A' {
		t.Errorf("new binary status %c", b.Status)
	}
	l := mustParse(t, gitDiff(t, r, fullContext, "HEAD", "--", "link"))
	if l.Status != 'T' || l.Path != "link" || !reflect.DeepEqual(l.Lines, []Line{noEOL(add(1, "target"))}) {
		t.Errorf("type change: %+v", l)
	}
}

func TestParseGitUntracked(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("seed", "x\n")
	r.Commit("init")
	r.Write("untr é.txt", "a\nb\n")
	f := mustParse(t, gitDiff(t, r, "--no-index", fullContext, "--", "/dev/null", "untr é.txt"))
	if f.Status != 'A' || f.Path != "untr é.txt" || len(f.Lines) != 2 || f.Lines[1] != add(2, "b") {
		t.Errorf("got %+v", f)
	}
}

func TestParseGitScatteredChanges(t *testing.T) {
	r := testutil.NewRepo(t)
	base := numbered(2000, "line ")
	r.Write("big.txt", base)
	r.Commit("init")
	now := base
	for _, n := range []int{100, 500, 900, 1300, 1700} {
		now = strings.Replace(now, "line "+itoa(n)+"\n", "changed "+itoa(n)+"\n", 1)
	}
	r.Write("big.txt", now)

	full := mustParse(t, gitDiff(t, r, fullContext, "--", "big.txt"))
	if full.Partial || len(full.Lines) != 2005 || len(full.Hunks) != 5 {
		t.Fatalf("full form: partial %v, %d lines, %d hunks", full.Partial, len(full.Lines), len(full.Hunks))
	}
	rs := Fold(full, 3)
	if len(rs) != 5 {
		t.Fatalf("Fold gives %d ranges, want 5", len(rs))
	}
	for i, r := range rs {
		h := full.Hunks[i]
		if r.Start != h.Start-3 || r.End != h.End+3 {
			t.Errorf("range %d = %+v, hunk %+v", i, r, h)
		}
	}

	part := mustParse(t, gitDiff(t, r, "-U3", "--", "big.txt"))
	if !part.Partial || len(part.Hunks) != 5 {
		t.Fatalf("hunk form: partial %v, %d hunks", part.Partial, len(part.Hunks))
	}
	gaps := 0
	for _, l := range part.Lines {
		if l.Kind == Gap {
			gaps++
		}
	}
	if gaps != 5 || part.Lines[0].Kind != Gap {
		t.Errorf("gaps = %d, first kind %v", gaps, part.Lines[0].Kind)
	}
	if got := Fold(part, 3); len(got) != 1 || got[0] != (Range{0, len(part.Lines)}) {
		t.Errorf("Fold of the hunk form gives %+v", got)
	}
	if got := Fold(part, 0); len(got) != 10 {
		t.Errorf("Fold with no context gives %d ranges, want 5 hunks and 5 gaps", len(got))
	}
	for i, h := range part.Hunks {
		if part.Lines[h.Start].Text != "line "+itoa([]int{100, 500, 900, 1300, 1700}[i]) {
			t.Errorf("hunk %d starts at %+v", i, part.Lines[h.Start])
		}
	}
}

func TestRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	cases := map[string][2]string{
		"modified":       {"a\nb\nc\nd\n", "a\nB\nc\nd\ne\n"},
		"no newline":     {"a\nb", "a\nb\nc"},
		"base no eol":    {"a\nb", "a\nb\n"},
		"new no eol":     {"a\nb\n", "a\nb"},
		"first line":     {"a\nb\n", "z\na\nb\n"},
		"blank lines":    {"\n\na\n\n", "\na\n\n\nb\n"},
		"spaces":         {"  \n a \n", "  \n a  \n"},
		"diff-like text": {"diff --git a/x b/x\n@@ -1 +1 @@\n", "diff --git a/y b/y\n@@ -1 +1 @@\n--- x\n+++ y\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := testutil.NewRepo(t)
			r.Write("f.txt", c[0])
			r.Commit("init")
			r.Write("f.txt", c[1])
			f := mustParse(t, gitDiff(t, r, fullContext, "--", "f.txt"))
			base := r.Git("show", "HEAD:f.txt")
			if got, want := OldText(f), strings.TrimSuffix(c[0], "\n"); got != want || strings.TrimSpace(base) != strings.TrimSpace(want) {
				t.Errorf("OldText = %q, want %q", got, want)
			}
			if got, want := NewText(f), strings.TrimSuffix(c[1], "\n"); got != want {
				t.Errorf("NewText = %q, want %q", got, want)
			}
		})
	}
}

func TestRoundTripCRLF(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("f.txt", "a\r\nb\r\n")
	r.Commit("init")
	r.Write("f.txt", "a\r\nc\r\n")
	f := mustParse(t, gitDiff(t, r, fullContext, "--", "f.txt"))
	if OldText(f) != "a\nb" || NewText(f) != "a\nc" {
		t.Errorf("got %q and %q", OldText(f), NewText(f))
	}
}

func TestPatchTypeChangeIsAnError(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("target", "x\n")
	if err := os.Symlink("target", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	r.Commit("init")
	r.Remove("link")
	r.Write("link", "plain\nfile\n")
	f := mustParse(t, gitDiff(t, r, "HEAD", "--", "link"))
	if f.Status != 'T' {
		t.Fatalf("status %c, want T", f.Status)
	}
	const want = "diff: no patch for a type change"
	if _, err := Patch(f, Range{0, len(f.Lines)}, Forward); err == nil || err.Error() != want {
		t.Errorf("Patch error %v", err)
	}
	if _, err := HunkPatch(f, 0, Forward); err == nil || err.Error() != want {
		t.Errorf("HunkPatch error %v", err)
	}
	if _, err := FilePatch(f); err == nil || err.Error() != want {
		t.Errorf("FilePatch error %v", err)
	}
}
