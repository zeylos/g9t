package diff

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func TestParseReversePairs(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("seed.txt", "seed\n")
	r.Write("mod.txt", "1\n2\n3\n")
	r.Write("gone.txt", "g\n")
	r.Write("ren.txt", numbered(10, "r "))
	r.Write("mode.sh", "echo\n")
	r.Write("link", "plain\n")
	r.Commit("init")
	r.Write("mod.txt", "1\ntwo\n3\n")
	r.Write("added.txt", "n\n")
	r.Remove("gone.txt")
	r.Git("mv", "ren.txt", "ren2.txt")
	r.Write("ren2.txt", strings.Replace(numbered(10, "r "), "r 5\n", "five\n", 1))
	if err := os.Chmod(filepath.Join(r.Dir, "mode.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Remove("link")
	if err := os.Symlink("seed.txt", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	r.Git("add", "-A")

	reverse := func(paths ...string) File {
		args := append([]string{"--cached", "-R", fullContext, "HEAD", "--"}, paths...)
		return mustParse(t, gitDiff(t, r, args...))
	}
	tests := []struct {
		name    string
		paths   []string
		status  byte
		path    string
		oldPath string
		lines   []Line
	}{
		{"modified", []string{"mod.txt"}, 'M', "mod.txt", "", []Line{ctx(1, 1, "1"), rem(2, "two"), add(2, "2"), ctx(3, 3, "3")}},
		{"added", []string{"gone.txt"}, 'A', "gone.txt", "", []Line{add(1, "g")}},
		{"deleted", []string{"added.txt"}, 'D', "added.txt", "", []Line{rem(1, "n")}},
		{"renamed", []string{"ren.txt", "ren2.txt"}, 'R', "ren.txt", "ren2.txt", nil},
		{"mode only", []string{"mode.sh"}, 'M', "mode.sh", "", nil},
		{"type changed", []string{"link"}, 'T', "link", "", []Line{add(1, "plain")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := reverse(tc.paths...)
			if f.Status != tc.status || f.Path != tc.path || f.OldPath != tc.oldPath {
				t.Fatalf("got %c %q %q, want %c %q %q", f.Status, f.Path, f.OldPath, tc.status, tc.path, tc.oldPath)
			}
			if tc.lines != nil && !reflect.DeepEqual(f.Lines, tc.lines) {
				t.Errorf("lines = %+v", f.Lines)
			}
		})
	}
}

func TestParseFirstBlock(t *testing.T) {
	raw := "diff --git a/f b/f\ndeleted file mode 100644\nindex 1111111..0000000\n--- a/f\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n" +
		"diff --git a/f/y b/f/y\nnew file mode 100644\nindex 0000000..2222222\n--- /dev/null\n+++ b/f/y\n@@ -0,0 +1 @@\n+y\n"
	f := mustParse(t, []byte(raw))
	if f.Path != "f" || f.Status != 'D' || !reflect.DeepEqual(f.Lines, []Line{rem(1, "x")}) {
		t.Errorf("got %+v", f)
	}
}

func TestParseTypeChangeMergesBlocks(t *testing.T) {
	raw := "diff --git a/l b/l\ndeleted file mode 100644\nindex 1111111..0000000\n--- a/l\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n" +
		"diff --git a/l b/l\nnew file mode 120000\nindex 0000000..2222222\n--- /dev/null\n+++ b/l\n@@ -0,0 +1 @@\n+t\n\\ No newline at end of file\n"
	f := mustParse(t, []byte(raw))
	if f.Path != "l" || f.Status != 'T' || !reflect.DeepEqual(f.Lines, []Line{noEOL(add(1, "t"))}) {
		t.Errorf("got %+v", f)
	}
}

func TestParseQuotedBytes(t *testing.T) {
	raw := "diff --git \"a/x\\303y\\377\\t\\\"\" \"b/x\\303y\\377\\t\\\"\"\n--- \"a/x\\303y\\377\\t\\\"\"\n+++ \"b/x\\303y\\377\\t\\\"\"\n@@ -1 +1 @@\n-a\n+b\n"
	f := mustParse(t, []byte(raw))
	if want := "x\xc3y\xff\t\""; f.Path != want {
		t.Errorf("path %q, want %q", f.Path, want)
	}
	rename := "diff --git \"a/o\\377\" \"b/n\\377\"\nsimilarity index 100%\nrename from \"o\\377\"\nrename to \"n\\377\"\n"
	if f := mustParse(t, []byte(rename)); f.Path != "n\xff" || f.OldPath != "o\xff" {
		t.Errorf("rename: %q %q", f.Path, f.OldPath)
	}
}
