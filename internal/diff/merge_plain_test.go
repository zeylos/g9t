package diff

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// plainCase sets a repository and tells which diffs the product reads for it.
type plainCase struct {
	name   string
	setup  func(r *testutil.Repo)
	path   string // the working tree path
	staged []string
	unstag []string
	status byte // the status of the file in the diffs; an added file is '?' in the plain file
	absent bool // the working tree must not have the file after the patch
}

func plainFile(t *testing.T, c plainCase) (File, *testutil.Repo) {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("seed.txt", "seed\n")
	c.setup(r)
	read := func(args []string) *File {
		if args == nil {
			return nil
		}
		raw := gitDiff(t, r, append([]string{"--full-index", fullContext}, args...)...)
		if len(raw) == 0 {
			return nil
		}
		f := mustParse(t, raw)
		return &f
	}
	s, u := read(c.staged), read(c.unstag)
	if u != nil && len(c.unstag) > 0 && c.unstag[0] == "--no-index" {
		u.Status = '?'
	}
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := m.Plain()
	return plain, r
}

func headCheckout(t *testing.T, r *testutil.Repo) *testutil.Repo {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "clean")
	if out, err := exec.Command("git", "clone", "-q", r.Dir, dir).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v %s", err, out)
	}
	c := &testutil.Repo{Dir: dir}
	return c
}

func applyOnHead(t *testing.T, r *testutil.Repo, patch string) *testutil.Repo {
	t.Helper()
	clean := headCheckout(t, r)
	p := filepath.Join(t.TempDir(), "p.patch")
	if err := os.WriteFile(p, []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"apply", "--check", p}, {"apply", p}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = clean.Dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s\n%s", args, err, out, patch)
		}
	}
	return clean
}

func TestPlainFileOfEachKindGivesAPatchThatAppliesToHead(t *testing.T) {
	cases := []plainCase{
		{
			name:   "untracked file",
			setup:  func(r *testutil.Repo) { r.Commit("first"); r.Write("u.txt", "one\ntwo\n") },
			path:   "u.txt",
			unstag: []string{"--no-index", "--", "/dev/null", "u.txt"},
			status: '?',
		},
		{
			name:   "staged added file",
			setup:  func(r *testutil.Repo) { r.Commit("first"); r.Write("u.txt", "one\ntwo\n"); r.Git("add", "u.txt") },
			path:   "u.txt",
			staged: []string{"--cached", "HEAD", "--", "u.txt"},
			status: 'A',
		},
		{
			name: "added file with unstaged edits",
			setup: func(r *testutil.Repo) {
				r.Commit("first")
				r.Write("u.txt", "one\ntwo\n")
				r.Git("add", "u.txt")
				r.Write("u.txt", "one\nTWO\nthree\n")
			},
			path:   "u.txt",
			staged: []string{"--cached", "HEAD", "--", "u.txt"},
			unstag: []string{"--", "u.txt"},
			status: 'A',
		},
		{
			name: "file deleted in the working tree",
			setup: func(r *testutil.Repo) {
				r.Write("d.txt", "one\ntwo\n")
				r.Commit("first")
				r.Remove("d.txt")
			},
			path:   "d.txt",
			unstag: []string{"--", "d.txt"},
			status: 'D',
			absent: true,
		},
		{
			name: "staged delete",
			setup: func(r *testutil.Repo) {
				r.Write("d.txt", "one\ntwo\n")
				r.Commit("first")
				r.Git("rm", "-q", "d.txt")
			},
			path:   "d.txt",
			staged: []string{"--cached", "HEAD", "--", "d.txt"},
			status: 'D',
			absent: true,
		},
		{
			name: "staged rename with edits",
			setup: func(r *testutil.Repo) {
				r.Write("old.txt", "one\ntwo\nthree\nfour\n")
				r.Commit("first")
				r.Git("mv", "old.txt", "new.txt")
				r.Write("new.txt", "one\nTWO\nthree\nfour\n")
				r.Git("add", "new.txt")
				r.Write("new.txt", "one\nTWO\nthree\nFOUR\n")
			},
			path:   "new.txt",
			staged: []string{"--cached", "-M", "HEAD", "--", "old.txt", "new.txt"},
			unstag: []string{"--", "new.txt"},
			status: 'R',
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plain, r := plainFile(t, c)
			wantStatus := c.status
			if wantStatus == 'A' {
				wantStatus = '?'
			}
			if plain.Status != wantStatus || plain.Merged {
				t.Errorf("plain status %c, merged %v; want %c, false", plain.Status, plain.Merged, wantStatus)
			}
			whole, err := FilePatch(plain)
			if err != nil {
				t.Fatal(err)
			}
			if c.status == 'A' || c.status == '?' {
				if !strings.HasPrefix(whole, "--- /dev/null\n+++ b/"+c.path+"\n") {
					t.Errorf("the header of the file patch:\n%s", whole)
				}
			}
			if c.absent && !strings.Contains(whole, "\n+++ /dev/null\n") {
				t.Errorf("the header of the file patch:\n%s", whole)
			}
			want := workOrAbsent(r, c.path)
			clean := applyOnHead(t, r, whole)
			if got := workOrAbsent(clean, c.path); got != want {
				t.Errorf("file patch gives %q, want %q", got, want)
			}
			if c.status == 'R' {
				return
			}
			if c.status == 'A' || c.status == '?' {
				checkPartialOfAddedFile(t, plain, r, c.path, want)
			}
			part, err := Patch(plain, Range{Start: 0, End: len(plain.Lines)}, Forward)
			if err != nil {
				t.Fatal(err)
			}
			clean = applyOnHead(t, r, part)
			if got := workOrAbsent(clean, c.path); got != want {
				t.Errorf("range patch of all rows gives %q, want %q", got, want)
			}
		})
	}
}

// checkPartialOfAddedFile checks that the patch of the last row only creates the file with that row.
func checkPartialOfAddedFile(t *testing.T, plain File, r *testutil.Repo, path, work string) {
	t.Helper()
	last := len(plain.Lines) - 1
	part, err := Patch(plain, Range{Start: last, End: last + 1}, Forward)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(part, "--- /dev/null\n+++ b/"+path+"\n") {
		t.Errorf("the header of the partial patch:\n%s", part)
	}
	clean := applyOnHead(t, r, part)
	wantLine := plain.Lines[last].Text + "\n"
	if got := workOrAbsent(clean, path); got != wantLine {
		t.Errorf("partial patch gives %q, want %q (working tree %q)", got, wantLine, work)
	}
}

func workOrAbsent(r *testutil.Repo, path string) string {
	b, err := os.ReadFile(filepath.Join(r.Dir, path))
	if err != nil {
		return "<absent>"
	}
	return string(b)
}
