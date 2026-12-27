package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

const base7 = "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"

func fileRepo(t *testing.T, path, base, work string) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write(path, base)
	r.Commit("first")
	r.Write(path, work)
	return r
}

func cursorText(t *testing.T, h *harness) string {
	t.Helper()
	i, ok := h.diff().dv.CursorLine()
	if !ok {
		t.Fatal("the cursor is not on a code line")
	}
	return h.diff().dv.File().Lines[i].Text
}

func goTo(t *testing.T, h *harness, text string) {
	t.Helper()
	h.keys("gg")
	for i := 0; i < 80; i++ {
		if j, ok := h.diff().dv.CursorLine(); ok && h.diff().dv.File().Lines[j].Text == text {
			return
		}
		h.keys("j")
	}
	t.Fatalf("no line %q", text)
}

func yankEq(t *testing.T, h *harness, keys, want string) {
	t.Helper()
	before := len(h.copied())
	h.keys(keys)
	got := h.copied()
	if len(got) != before+1 {
		t.Fatalf("%s: %d copies, want %d (message %q)", keys, len(got), before+1, h.message())
	}
	if got[before] != want {
		t.Errorf("%s: copied %q, want %q", keys, got[before], want)
	}
}

func yankNone(t *testing.T, h *harness, keys, warning string) {
	t.Helper()
	before := len(h.copied())
	h.keys(keys)
	if len(h.copied()) != before {
		t.Errorf("%s copied %q", keys, h.copied()[before:])
	}
	if h.message() != warning {
		t.Errorf("%s: message %q, want %q", keys, h.message(), warning)
	}
}

func yankApplyCheck(t *testing.T, r *testutil.Repo, patch string, args ...string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "p.patch")
	if err := os.WriteFile(p, []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := r.GitErr(append(append([]string{"apply", "--check"}, args...), p)...); err != nil {
		t.Errorf("git apply --check failed: %v %s\n%s", err, out, patch)
	}
}

func TestYankTextOfLines(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nthree\nfive\nsix\nextra\nseven\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "three")
	yankEq(t, h, "yy", "three")
	goTo(t, h, "extra")
	yankEq(t, h, "yy", "extra")
	goTo(t, h, "four")
	yankEq(t, h, "yy", "four")
	if h.message() != "Copied four" {
		t.Errorf("message %q", h.message())
	}
	goTo(t, h, "two")
	h.keys("Vjj")
	yankEq(t, h, "yy", "two\nTWO\nthree")
	if h.message() != "Copied two (3 lines)" {
		t.Errorf("message %q", h.message())
	}
}

func TestYankReference(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nthree\nfive\nsix\nextra\nseven\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "three")
	yankEq(t, h, "yr", "a.txt:3")
	goTo(t, h, "two")
	yankEq(t, h, "yr", "a.txt:2")
	goTo(t, h, "four")
	yankEq(t, h, "yr", "a.txt:4")
	goTo(t, h, "seven")
	yankEq(t, h, "yr", "a.txt:7")
	goTo(t, h, "two")
	h.keys("Vjj")
	yankEq(t, h, "yr", "a.txt:2-3")
	h.keys("<Esc>")
	goTo(t, h, "four")
	h.keys("V")
	yankEq(t, h, "yr", "a.txt:4")
}

func TestYankReferenceOfRemovedLinesAtEnd(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "x.txt", "a\nb\nc\n", "a\nb\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "c")
	yankEq(t, h, "yr", "x.txt:2")
}

func TestYankReferenceOfDeletedFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("d.txt", "x\ny\n")
	r.Write("keep.txt", "k\n")
	r.Commit("first")
	r.Remove("d.txt")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "x")
	yankEq(t, h, "yr", "d.txt")
}

func TestYankReferenceTemplates(t *testing.T) {
	slow(t)
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nthree\nfive\nsix\nextra\nseven\n")
	cfg := testConfig()
	cfg.Copy = diff.Templates{File: "@{path}", Line: "@{path}#L{line}", Range: "@{path}#L{start}-{end}"}
	h := newHarnessConfig(t, r, 120, 30, cfg)
	goTo(t, h, "three")
	yankEq(t, h, "yr", "@a.txt#L3")
	goTo(t, h, "two")
	h.keys("Vjj")
	yankEq(t, h, "yr", "@a.txt#L2-3")

	r2 := testutil.NewRepo(t)
	r2.Write("d.txt", "x\n")
	r2.Commit("first")
	r2.Remove("d.txt")
	h2 := newHarnessConfig(t, r2, 120, 30, cfg)
	goTo(t, h2, "x")
	yankEq(t, h2, "yr", "@d.txt")
}

func TestYankFilePath(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "my dir/f g.txt", "a\nb\n", "a\nB\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "B")
	yankEq(t, h, "yf", "my dir/f g.txt")
	yankEq(t, h, "yr", "my dir/f g.txt:2")
}

func TestYankPatchOfHunk(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nthree\nfive\nsix\nextra\nseven\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "TWO")
	h.keys("yp")
	got := h.copied()
	if len(got) != 1 {
		t.Fatalf("copies %q, message %q", got, h.message())
	}
	p := got[0]
	for _, want := range []string{"--- a/a.txt", "+++ b/a.txt", "-two\n", "+TWO\n"} {
		if !strings.Contains(p, want) {
			t.Errorf("patch has no %q:\n%s", want, p)
		}
	}
	for _, not := range []string{"-four", "+extra"} {
		if strings.Contains(p, not) {
			t.Errorf("patch has %q:\n%s", not, p)
		}
	}
	yankApplyCheck(t, r, p, "--cached")

	goTo(t, h, "extra")
	h.keys("yp")
	yankApplyCheck(t, r, h.copied()[1], "--cached")
	if !strings.Contains(h.copied()[1], "+extra") {
		t.Errorf("patch %q", h.copied()[1])
	}
}

func TestYankPatchOfSelection(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nTHREE\nfour\nfive\nsix\nseven\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "three")
	h.keys("Vj")
	if cursorText(t, h) != "TWO" {
		t.Fatalf("the selection ends on %q", cursorText(t, h))
	}
	h.keys("yp")
	if len(h.copied()) != 1 {
		t.Fatalf("copies %q, message %q", h.copied(), h.message())
	}
	p := h.copied()[0]
	for _, want := range []string{"-three\n", "+TWO\n", " two\n"} {
		if !strings.Contains(p, want) {
			t.Errorf("patch has no %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "THREE") {
		t.Errorf("patch has an unselected added line:\n%s", p)
	}
	yankApplyCheck(t, r, p, "--cached")
}

func TestYankPatchOutsideHunk(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nthree\nfour\nfive\nsix\nseven\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "seven")
	yankNone(t, h, "yp", "No hunk under the cursor")
}

func TestYankPatchOnContextLineOfHunk(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nthree\nfour\nfive\nsix\nseven\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "one")
	h.keys("yp")
	if len(h.copied()) != 1 || !strings.Contains(h.copied()[0], "+TWO\n") {
		t.Errorf("copies %q, message %q", h.copied(), h.message())
	}
}

func TestYankPatchOfBinaryFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("b.bin", "\x00\x01\x02")
	r.Commit("first")
	r.Write("b.bin", "\x00\x01\x03")
	h := newHarness(t, r, 120, 30)
	if h.message() != "" || !strings.Contains(h.screen(), "Binary file") {
		t.Fatalf("screen %q", h.screen())
	}
	h.keys("yp")
	if len(h.copied()) != 0 || h.message() != "No patch for this file" {
		t.Errorf("copies %q message %q", h.copied(), h.message())
	}
	yankEq(t, h, "yf", "b.bin")
}

func TestYankKeepsRealText(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "t.txt", "a\n\told é\nc\n", "a\n\tnew é\u00a0日本\nc\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "\tnew é\u00a0日本")
	yankEq(t, h, "yy", "\tnew é\u00a0日本")
	if strings.Contains(h.message(), "\t") {
		t.Errorf("message %q has a tab", h.message())
	}
}

func TestYankMenuLegendAndKeys(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", base7, "one\nTWO\nthree\nfour\nfive\nsix\nseven\n")
	h := newHarness(t, r, 140, 30)
	goTo(t, h, "TWO")
	normal := squash(h.legend())
	if strings.Contains(normal, "reference") {
		t.Errorf("normal legend has menu entries: %s", normal)
	}
	h.keys("y")
	leg := squash(h.legend())
	for _, want := range []string{"<y> text", "<r> reference", "<p> patch", "<f> file path"} {
		if !strings.Contains(leg, want) {
			t.Errorf("menu legend has no %q: %s", want, leg)
		}
	}
	h.keys("<Esc>")
	if squash(h.legend()) != normal || len(h.a.stack) != 1 || len(h.copied()) != 0 {
		t.Errorf("<Esc> did not close the menu only: %s", squash(h.legend()))
	}
	line := cursorText(t, h)
	h.keys("y", "x")
	if len(h.copied()) != 0 || squash(h.legend()) != normal {
		t.Errorf("an unknown key copied %q or kept the menu", h.copied())
	}
	h.keys("k")
	if cursorText(t, h) == line {
		t.Error("the key after the closed menu did not reach the view")
	}
	h.keys("y", "y")
	if len(h.copied()) != 1 {
		t.Errorf("copies %q", h.copied())
	}
}

func TestYankNothingHere(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 30)
	h.command("diff")
	h.keys("y")
	if h.message() != "Nothing to yank here" || h.a.input != nil {
		t.Errorf("message %q input %v", h.message(), h.a.input)
	}
}

func TestYankMenuOfScreenWithoutYank(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 30)
	h.run(h.a.push(stubScreen{newTextScreen(h.a, "plain", "plain", "x")}))
	h.keys("y")
	if h.message() != "Nothing to yank here" {
		t.Errorf("message %q", h.message())
	}
}

type stubScreen struct{ *textScreen }

func (stubScreen) yank() {}

func TestYankCommentPromptNotLoaded(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	h.seed(wt("a.go", 10, "One", a1Text))
	id := h.a.rv.rev.Comments[0].ID
	h.run(h.a.copyPrompt(id))
	if got := h.copied(); len(got) != 1 || !strings.Contains(got[0], "One") {
		t.Errorf("copied %q", got)
	}
	h.run(h.a.copyPrompt("none"))
	if h.message() != "No comment to copy" {
		t.Errorf("message %q", h.message())
	}
	h.a.rv.headOK = false
	h.run(h.a.copyPrompt(id))
	if h.message() != reviewNotLoaded {
		t.Errorf("message %q", h.message())
	}
}

func treeRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("src/a.txt", "1\n2\n3\n")
	r.Write("src/b.txt", "1\n")
	r.Write("top.txt", "x\n")
	r.Commit("first")
	r.Write("src/a.txt", "1\nX\n3\n")
	r.Write("src/b.txt", "2\n")
	r.Write("top.txt", "y\n")
	return r
}

func TestYankTree(t *testing.T) {
	t.Parallel()
	r := treeRepo(t)
	h := newHarness(t, r, 120, 30)
	h.keys("<Tab>", "gg")
	if p, dir, _ := h.diff().tr.CursorPath(); p != "src" || !dir {
		t.Fatalf("cursor on %q", p)
	}
	yankEq(t, h, "yy", "src")
	yankEq(t, h, "yf", "src")
	yankNone(t, h, "yp", "No patch of a directory")
	h.keys("V")
	yankEq(t, h, "yy", "src/a.txt\nsrc/b.txt")
	h.keys("<Esc>", "j")
	yankEq(t, h, "yy", "src/a.txt")
	yankEq(t, h, "yf", "src/a.txt")
	h.keys("Vj")
	yankEq(t, h, "yf", "src/a.txt\nsrc/b.txt")
	h.keys("<Esc>")
}

func TestYankTreePatch(t *testing.T) {
	t.Parallel()
	r := treeRepo(t)
	h := newHarness(t, r, 120, 30)
	h.keys("<Tab>", "gg", "j")
	yankEq(t, h, "yp", fileText(t, h, "src/a.txt"))
	h.keys("j")
	if p, _, _ := h.diff().tr.CursorPath(); p != "src/b.txt" {
		t.Fatalf("cursor on %q", p)
	}
	h.keys("yp")
	if len(h.copied()) != 2 {
		t.Fatalf("copies %q, message %q", h.copied(), h.message())
	}
	p := h.copied()[1]
	for _, want := range []string{"a/src/b.txt", "-1\n", "+2\n"} {
		if !strings.Contains(p, want) {
			t.Errorf("patch has no %q:\n%s", want, p)
		}
	}
	yankApplyCheck(t, r, p, "--cached")
	h.keys("j", "yp")
	yankApplyCheck(t, r, h.copied()[2], "--cached")
	if !strings.Contains(h.copied()[2], "-x\n+y\n") {
		t.Errorf("patch %q", h.copied()[2])
	}
}

func fileText(t *testing.T, h *harness, path string) string {
	t.Helper()
	var f diff.File
	if d := h.diff(); d.path == path {
		f = d.dv.File()
	} else {
		t.Fatalf("file %s is not open", path)
	}
	p, err := diff.FilePatch(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestYankRenamedFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	var b strings.Builder
	for i := 0; i < 12; i++ {
		b.WriteString("line of text number " + string(rune('a'+i)) + "\n")
	}
	r.Write("old.txt", b.String())
	r.Commit("first")
	r.Remove("old.txt")
	r.Write("new dir/new name.txt", strings.Replace(b.String(), "number c", "number C", 1))
	r.Git("add", "-A")
	h := newHarness(t, r, 120, 30)
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	h.keys("<CR>")
	if h.diff().path != "new dir/new name.txt" {
		t.Fatalf("open file %q", h.diff().path)
	}
	goTo(t, h, "line of text number C")
	yankEq(t, h, "yf", "new dir/new name.txt")
	yankEq(t, h, "yr", "new dir/new name.txt:3")
	h.keys("<Tab>")
	h.keys("yp")
	p := h.copied()[2]
	for _, want := range []string{"rename from old.txt", "rename to new dir/new name.txt"} {
		if !strings.Contains(p, want) {
			t.Errorf("patch has no %q:\n%s", want, p)
		}
	}
	h.keys("yf")
	if got := h.copied()[3]; got != "new dir/new name.txt" {
		t.Errorf("tree path %q", got)
	}
}

func TestYankTextView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 30)
	h.run(h.a.push(newTextScreen(h.a, "message", "message", "first\nsecond\n")))
	h.keys("y")
	if leg := squash(h.legend()); !strings.Contains(leg, "<y> all text") {
		t.Errorf("legend %s", leg)
	}
	h.keys("y")
	if got := h.copied(); len(got) != 1 || got[0] != "first\nsecond\n" {
		t.Errorf("copied %q", got)
	}
	if h.message() != "Copied first (2 lines)" {
		t.Errorf("message %q", h.message())
	}
}

func TestYankPatchOfUntrackedFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("seed.txt", "seed\n")
	r.Commit("seed")
	r.Write("u.txt", "one\ntwo\nthree\n")
	h := newHarness(t, r, 120, 30)
	goTo(t, h, "one")
	h.keys("yp")
	full := h.copied()[len(h.copied())-1]
	goTo(t, h, "two")
	h.keys("Vj", "yp")
	part := h.copied()[len(h.copied())-1]
	clean := testutil.NewRepo(t)
	clean.Write("seed.txt", "seed\n")
	clean.Commit("seed")
	for name, p := range map[string]string{"full": full, "partial": part} {
		if !strings.HasPrefix(p, "--- /dev/null\n+++ b/u.txt\n") {
			t.Errorf("%s patch header:\n%s", name, p)
		}
		yankApplyCheck(t, clean, p)
		yankApplyCheck(t, clean, p, "--cached")
	}
}

func TestYankFilePatchOfAddedFilesAppliesToHead(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("seed.txt", "seed\n")
	r.Commit("seed")
	r.Write("a.txt", "one\ntwo\n")
	r.Git("add", "a.txt")
	r.Write("a.txt", "one\nTWO\nthree\n")
	r.Write("u.txt", "x\ny\n")
	h := newHarness(t, r, 120, 30)
	h.keys("<Tab>", "gg")
	var patches []string
	for _, p := range []string{"a.txt", "u.txt"} {
		if cur, _, _ := h.diff().tr.CursorPath(); cur != p {
			t.Fatalf("the tree cursor is on %q, want %q", cur, p)
		}
		h.keys("yp")
		patches = append(patches, h.copied()[len(h.copied())-1])
		h.keys("j")
	}
	for i, p := range []string{"a.txt", "u.txt"} {
		if !strings.HasPrefix(patches[i], "--- /dev/null\n+++ b/"+p+"\n") {
			t.Errorf("%s patch header:\n%s", p, patches[i])
		}
		clean := testutil.NewRepo(t)
		clean.Write("seed.txt", "seed\n")
		clean.Commit("seed")
		yankApplyCheck(t, clean, patches[i])
		file := filepath.Join(clean.Dir, "p.patch")
		if err := os.WriteFile(file, []byte(patches[i]), 0o644); err != nil {
			t.Fatal(err)
		}
		clean.Git("apply", file)
		if got, want := workOf(t, clean, p), workOf(t, r, p); got != want {
			t.Errorf("%s after the patch %q, want %q", p, got, want)
		}
	}
}
