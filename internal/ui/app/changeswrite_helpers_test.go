package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// absent marks a state of a file that does not exist.
const absent = "\x00"

// trio is the content of one file in HEAD, in the index and in the working tree.
type trio struct{ head, index, work string }

// trioRepo makes a repository where each file has the given content in HEAD, in the index and in the working tree.
func trioRepo(t testing.TB, files map[string]trio) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("base.txt", "base\n")
	for p, f := range files {
		if f.head != absent {
			r.Write(p, f.head)
		}
	}
	r.Commit("first")
	for p, f := range files {
		switch {
		case f.index == absent && f.head != absent:
			r.Git("rm", "-q", "--cached", "--", p)
		case f.index != absent:
			r.Write(p, f.index)
			r.Git("add", "--", p)
		}
	}
	for p, f := range files {
		if f.work == absent {
			if exists(r, p) {
				r.Remove(p)
			}
			continue
		}
		r.Write(p, f.work)
	}
	return r
}

// rowText describes a row of the merged file: the sign, the mark and the text.
func rowText(l diff.Line) string {
	mark := map[diff.Stage]string{diff.Staged: "S", diff.Unstaged: "U", diff.IndexOnly: "I", diff.StageNone: ""}[l.Stage]
	sign := map[diff.Kind]string{diff.Added: "+", diff.Removed: "-", diff.Context: " ", diff.Gap: "@"}[l.Kind]
	return sign + mark + l.Text
}

// cursor describes the cursor row of the open file, as "path row".
func (h *harness) cursor() string {
	h.t.Helper()
	d := h.diff()
	if !d.bodyFocused {
		p, _, _ := d.tr.CursorPath()
		return "tree " + p
	}
	idx, ok := d.dv.CursorLine()
	if !ok {
		return d.path + " (no row)"
	}
	return d.path + " " + rowText(d.dv.File().Lines[idx])
}

func (h *harness) wantCursor(want string) {
	h.t.Helper()
	if got := h.cursor(); got != want {
		h.t.Errorf("cursor %q, want %q\n%s", got, want, h.screen())
	}
}

// rows lists the rows of the open file.
func (h *harness) rows() []string {
	h.t.Helper()
	var out []string
	for _, l := range h.diff().dv.File().Lines {
		out = append(out, rowText(l))
	}
	return out
}

// goTo puts the cursor on the first row with that description, as rowText gives it.
func (h *harness) goTo(row string) {
	h.t.Helper()
	d := h.diff()
	for i, l := range d.dv.File().Lines {
		if rowText(l) == row {
			h.keys("gg")
			for n := 0; n < len(d.dv.File().Lines); n++ {
				if idx, ok := d.dv.CursorLine(); ok && idx == i {
					break
				}
				h.keys("j")
			}
			if idx, ok := d.dv.CursorLine(); !ok || idx != i {
				h.t.Fatalf("the cursor is on row %d, want %d (%q)", idx, i, row)
			}
			return
		}
	}
	h.t.Fatalf("no row %q in %v", row, h.rows())
}

// gitRaw runs git and returns the exact stdout.
func gitRaw(r *testutil.Repo, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	out, err := cmd.Output()
	return string(out), err
}

func indexOf(t testing.TB, r *testutil.Repo, path string) string {
	t.Helper()
	out, err := gitRaw(r, "show", ":"+path)
	if err != nil {
		return absent
	}
	return out
}

func headOf(t testing.TB, r *testutil.Repo, path string) string {
	t.Helper()
	out, err := gitRaw(r, "show", "HEAD:"+path)
	if err != nil {
		return absent
	}
	return out
}

func workOf(t testing.TB, r *testutil.Repo, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Dir, path))
	if err != nil {
		return absent
	}
	return string(b)
}

// state reads the three states of a file from the real repository.
func state(t testing.TB, r *testutil.Repo, path string) trio {
	t.Helper()
	return trio{head: headOf(t, r, path), index: indexOf(t, r, path), work: workOf(t, r, path)}
}

// wantState compares the three states of a file. An empty want field is not compared.
func wantState(t testing.TB, r *testutil.Repo, path string, want trio) {
	t.Helper()
	got := state(t, r, path)
	for _, c := range []struct{ name, got, want string }{
		{"HEAD", got.head, want.head}, {"index", got.index, want.index}, {"working tree", got.work, want.work},
	} {
		if c.want != "" && c.got != c.want {
			t.Errorf("%s of %s:\n%q\nwant:\n%q", c.name, path, c.got, c.want)
		}
	}
}

func lineText(lines ...string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// pressAndFinish presses the keys, and ends the actions that start.
func (h *harness) pressAndFinish(keys ...string) {
	h.t.Helper()
	h.keys(keys...)
	h.finishAllOps()
}
