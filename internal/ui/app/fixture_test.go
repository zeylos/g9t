package app

import (
	"fmt"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func goSource(n int, tag string) string {
	var b strings.Builder
	b.WriteString("package main\n\nimport \"fmt\"\n\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "func f%d() string {\n\treturn fmt.Sprint(\"%s\", %d)\n}\n\n", i, tag, i)
	}
	return b.String()
}

// dirtyRepo has two modified files, one new file and one deleted file.
func dirtyRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.go", goSource(8, "old"))
	r.Write("b.go", goSource(3, "old"))
	r.Write("c.txt", "unchanged\n")
	r.Write("d.txt", "to delete\nline two\n")
	r.Commit("first")
	a := strings.Replace(goSource(8, "old"), `"old", 1`, `"new", 1`, 1)
	a = strings.Replace(a, `"old", 6`, `"new", 6`, 1)
	r.Write("a.go", a)
	r.Write("b.go", strings.Replace(goSource(3, "old"), `"old", 0`, `"new", 0`, 1))
	r.Remove("d.txt")
	r.Write("new.txt", "brand new\nsecond\n")
	return r
}

func cleanRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	return r
}

func overlayMenu() overlay.Menu {
	return overlay.Menu{Title: "Yank", Items: []overlay.MenuItem{{Key: "y", Desc: "text", ID: "text"}, {Key: "p", Desc: "patch", ID: "patch"}}}
}
