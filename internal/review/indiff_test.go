package review

import (
	"bytes"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func lines(n int, change map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if s, ok := change[i]; ok {
			if s == "" {
				continue
			}
			b.WriteString(s + "\n")
			continue
		}
		b.WriteString("l" + strconv.Itoa(i) + "\n")
	}
	return b.String()
}

func stagedDiff(t *testing.T, r *testutil.Repo, context string) diff.File {
	t.Helper()
	r.Git("add", "-A")
	cmd := exec.Command("git", "-c", "core.quotePath=false", "diff", "--cached", "--no-color", "--no-ext-diff", "-M", context)
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	f, err := diff.Parse(out.Bytes())
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return f
}

// twoHunks: line 10 replaced, line 25 deleted. Hunk 1 is old 7-13 / new 7-13. Hunk 2 is old 22-28 / new 22-27.
func twoHunks(t *testing.T, context string) diff.File {
	r := testutil.NewRepo(t)
	r.Write("a.txt", lines(30, nil))
	r.Commit("init")
	r.Write("a.txt", lines(30, map[int]string{10: "X10", 25: ""}))
	return stagedDiff(t, r, context)
}

type want struct {
	in       bool
	old, new int
}

func TestInDiffTwoHunks(t *testing.T) {
	tests := []struct {
		name       string
		side       LineSide
		start, end int
		want       want
	}{
		{"first line of hunk 1", SideNew, 7, 7, want{true, 7, 7}},
		{"last line of hunk 1", SideNew, 13, 13, want{true, 13, 13}},
		{"just before hunk 1", SideNew, 6, 6, want{}},
		{"just after hunk 1", SideNew, 14, 14, want{}},
		{"between hunks", SideNew, 16, 16, want{}},
		{"added line", SideNew, 10, 10, want{true, 0, 10}},
		{"removed line", SideOld, 10, 10, want{true, 10, 0}},
		{"old number on the new side is the new line", SideNew, 11, 11, want{true, 11, 11}},
		{"removed line of hunk 2", SideOld, 25, 25, want{true, 25, 0}},
		{"context after the removal, new", SideNew, 25, 25, want{true, 26, 25}},
		{"context after the removal, old", SideOld, 26, 26, want{true, 26, 25}},
		{"last line of hunk 2, new", SideNew, 27, 27, want{true, 28, 27}},
		{"after hunk 2, new", SideNew, 28, 28, want{}},
		{"last line of hunk 2, old", SideOld, 28, 28, want{true, 28, 27}},
		{"after hunk 2, old", SideOld, 29, 29, want{}},
		{"range in one hunk", SideNew, 8, 12, want{true, 12, 12}},
		{"range of the whole hunk", SideNew, 7, 13, want{true, 13, 13}},
		{"range over two hunks", SideNew, 12, 23, want{}},
		{"range over the gap, from the end of hunk 1", SideNew, 13, 22, want{}},
		{"range that leaves the hunk", SideNew, 12, 14, want{}},
		{"range over the removal on the old side", SideOld, 23, 27, want{true, 27, 26}},
		{"line 0", SideNew, 0, 0, want{}},
		{"end before start", SideNew, 9, 8, want{}},
	}
	for _, ctxArg := range []string{"-U3", "-U2147483647"} {
		f := twoHunks(t, ctxArg)
		for _, tt := range tests {
			t.Run(ctxArg+"/"+tt.name, func(t *testing.T) {
				got := InDiff(f, tt.side, tt.start, tt.end)
				if got.InDiff != tt.want.in || got.OldLine != tt.want.old || got.NewLine != tt.want.new {
					t.Fatalf("got %+v, want %+v", got, tt.want)
				}
			})
		}
	}
}

func TestInDiffFirstHunkAtStart(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("a.txt", lines(30, nil))
	r.Commit("init")
	r.Write("a.txt", lines(30, map[int]string{1: "X1"}))
	f := stagedDiff(t, r, "-U3")
	for _, tt := range []struct {
		line int
		in   bool
	}{{1, true}, {4, true}, {5, false}, {30, false}} {
		if got := InDiff(f, SideNew, tt.line, tt.line); got.InDiff != tt.in {
			t.Errorf("line %d: got %+v", tt.line, got)
		}
	}
}

func TestInDiffNewAndDeletedFile(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("old.txt", lines(5, nil))
	r.Commit("init")
	r.Remove("old.txt")
	r.Write("new.txt", "n1\nn2\nn3\n")
	r.Git("add", "-A")
	del := stagedDiffOf(t, r, "old.txt")
	add := stagedDiffOf(t, r, "new.txt")
	if got := InDiff(add, SideNew, 3, 3); got != (Placement{true, 0, 3}) {
		t.Errorf("new file: %+v", got)
	}
	if got := InDiff(add, SideNew, 1, 4); got.InDiff {
		t.Errorf("new file, past the end: %+v", got)
	}
	if got := InDiff(add, SideOld, 1, 1); got.InDiff {
		t.Errorf("new file, old side: %+v", got)
	}
	if got := InDiff(del, SideOld, 5, 5); got != (Placement{true, 5, 0}) {
		t.Errorf("deleted file: %+v", got)
	}
	if got := InDiff(del, SideNew, 1, 1); got.InDiff {
		t.Errorf("deleted file, new side: %+v", got)
	}
}

func stagedDiffOf(t *testing.T, r *testutil.Repo, path string) diff.File {
	t.Helper()
	cmd := exec.Command("git", "diff", "--cached", "--no-color", "--no-ext-diff", "-M", "-U3", "--", path)
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	f, err := diff.Parse(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestInDiffRename(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("a.txt", lines(20, nil))
	r.Commit("init")
	r.Git("mv", "a.txt", "b.txt")
	f := stagedDiff(t, r, "-U3")
	if f.Status != 'R' || len(f.Hunks) != 0 {
		t.Fatalf("pure rename: %+v", f)
	}
	if got := InDiff(f, SideNew, 1, 1); got.InDiff {
		t.Errorf("pure rename: %+v", got)
	}
	r.Write("b.txt", lines(20, map[int]string{10: "X10"}))
	f = stagedDiff(t, r, "-U3")
	if f.Status != 'R' || f.Path != "b.txt" || f.OldPath != "a.txt" {
		t.Fatalf("rename: %+v", f)
	}
	if got := InDiff(f, SideNew, 10, 10); got != (Placement{true, 0, 10}) {
		t.Errorf("rename, changed line: %+v", got)
	}
	if got := InDiff(f, SideNew, 1, 1); got.InDiff {
		t.Errorf("rename, far line: %+v", got)
	}
}

func TestInDiffNoHunk(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("bin.dat", "a\x00b\n")
	r.Write("run.sh", "echo\n")
	r.Commit("init")
	r.Write("bin.dat", "c\x00d\n")
	r.Git("update-index", "--chmod=+x", "run.sh")
	for _, p := range []string{"bin.dat", "run.sh"} {
		r.Git("add", "-A")
		f := stagedDiffOf(t, r, p)
		if got := InDiff(f, SideNew, 1, 1); got.InDiff {
			t.Errorf("%s: %+v", p, got)
		}
	}
	if got := InDiff(diff.File{}, SideNew, 1, 1); got.InDiff {
		t.Errorf("empty file: %+v", got)
	}
}
