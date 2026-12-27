package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

// wantPlainWarning checks that the message is a warning with the text, and that no output view opened.
func (h *harness) wantPlainWarning(text string) {
	h.t.Helper()
	if got := h.message(); got != text {
		h.t.Errorf("message %q, want %q", got, text)
	}
	if h.a.msg.kind != chrome.Warning || h.top().name() == "output" {
		h.t.Errorf("the refusal is not a plain warning: kind %v, top %s", h.a.msg.kind, h.top().name())
	}
}

const conversionText = "No patch for these lines: git changes the line ends or the content of this file when it writes it"

// A file that git writes again with other line ends has lines that a write would change outside the range.
func TestChangesDiscardStagedRefusesAFileThatGitConverts(t *testing.T) {
	t.Parallel()
	head := stageLines(8, nil)
	adds := stageLines(8, map[int]string{4: "l04\nA1"})
	r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: adds, work: adds}})
	r.Write(".gitattributes", "m.txt text eol=crlf\n")
	h := changesView(t, r)
	h.openBody("m.txt")
	h.goTo("+SA1")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle)
	before := repoSnapshot(t, r)
	h.keys("y")
	h.finishAllOps()
	h.wantPlainWarning(conversionText)
	if got := repoSnapshot(t, r); got != before {
		t.Errorf("the discard wrote:\n%s\nwas:\n%s", got, before)
	}
}

// The working tree has no file, and the rows of the range would make a file of the restored lines alone.
func TestChangesDiscardStagedRefusesAMissingWorkingTreeFile(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"m.txt": {head: "a\nX\nb\n", index: "a\nb\n", work: absent}})
	h := changesView(t, r)
	h.openBody("m.txt")
	h.goTo("-SX")
	h.keys("V", "<C-x>")
	h.noOp()
	h.wantExactMessage("No patch for these lines: the file is not in the working tree")
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("message kind %v", h.a.msg.kind)
	}
	wantState(t, r, "m.txt", trio{head: "a\nX\nb\n", index: "a\nb\n"})
	if _, err := os.Lstat(filepath.Join(r.Dir, "m.txt")); err == nil {
		t.Error("the working tree file exists")
	}
}

// Nothing was written in these cases: the message is a warning with no output view.
func TestChangesDiscardStagedShowsTheRefusalsOfTheWriterAsWarnings(t *testing.T) {
	t.Parallel()
	t.Run("a file with a special mode", func(t *testing.T) {
		t.Parallel()
		r := trioRepo(t, map[string]trio{"m.txt": {head: "x\n", index: "x\n", work: "x\n"}})
		if err := os.Symlink("target", filepath.Join(r.Dir, "ln")); err != nil {
			t.Fatal(err)
		}
		r.Git("add", "ln")
		r.Commit("link")
		r.Git("rm", "-q", "ln")
		h := changesView(t, r)
		h.openBody("ln")
		h.keys("gg", "<C-x>")
		h.wantDialog(stagedTitle)
		h.keys("y")
		h.finishAllOps()
		h.wantPlainWarning("No restore of a file with a special mode.")
	})
	t.Run("a file that changed", func(t *testing.T) {
		t.Parallel()
		adds := stageLines(8, map[int]string{4: "l04\nA1"})
		r := trioRepo(t, map[string]trio{"m.txt": {head: stageLines(8, nil), index: adds, work: adds}})
		h := changesView(t, r)
		h.openBody("m.txt")
		h.goTo("+SA1")
		h.keys("<C-x>")
		h.wantDialog(stagedTitle)
		r.Write("m.txt", stageLines(8, map[int]string{4: "l04\nA1\nW"}))
		h.keys("y")
		h.finishAllOps()
		h.wantPlainWarning("The file changed. Try again.")
	})
}

// A stop between the two writes leaves the working tree changed and the index as it was. The message says so.
func TestChangesDiscardStagedStopTextSaysThatTheWorkingTreeChanged(t *testing.T) {
	t.Parallel()
	stopped := fmt.Errorf("%w: stopped", git.ErrWorktreeOnly)
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"between the writes", stopped, "The working tree changed, but the index did not: stopped"},
		{"before the first write", context.Canceled, "stopped"},
		{"another error", errors.New("x"), "stopped"},
	} {
		if got := stagedStopText(tc.err); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
