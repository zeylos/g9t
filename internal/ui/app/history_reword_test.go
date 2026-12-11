package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func rewordShort(r *testutil.Repo, rev string) string { return r.Git("rev-parse", "--short", rev) }

func boxTitleIs(t *testing.T, h *harness, want string) {
	t.Helper()
	h.has(want)
}

func TestRewordManyBoxesAndConfirmation(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	beforeTrees := logLines(r, "%T")
	h := historyHarness(t, r)
	h.keys("V", "j", "j", "r")
	boxTitleIs(t, h, "Reword "+rewordShort(r, "HEAD~2")+" (1 of 3)")
	if got := h.a.textBox().box.Value(); got != "commit 1\n\nbody 1" {
		t.Fatalf("first box %q", got)
	}
	h.a.textBox().box.SetValue("one new")
	h.keys("<C-s>")
	boxTitleIs(t, h, "Reword "+rewordShort(r, "HEAD~1")+" (2 of 3)")
	h.a.textBox().box.SetValue("two new")
	h.keys("<C-s>")
	boxTitleIs(t, h, "Reword "+rewordShort(r, "HEAD")+" (3 of 3)")
	h.a.textBox().box.SetValue("three new")
	h.keys("<C-s>")
	h.has("Reword 3 commits?", "Branch: main", "commit 1", "3 commits get a new hash")
	h.keys("y")
	h.finishOps()
	if got := h.message(); got != "Reworded 3 commits" {
		t.Errorf("message %q", got)
	}
	if got := strings.Join(logLines(r, "%s"), "|"); got != "three new|two new|one new|commit 0" {
		t.Errorf("subjects %q", got)
	}
	if strings.Join(logLines(r, "%T"), "|") != strings.Join(beforeTrees, "|") {
		t.Error("a tree changed")
	}
}

func TestRewordManyEscCancelsAll(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	before := r.Git("log", "--format=%H %s")
	h := historyHarness(t, r)
	h.keys("V", "j", "r")
	h.a.textBox().box.SetValue("typed in the first box")
	h.keys("<C-s>")
	boxTitleIs(t, h, "(2 of 2)")
	h.keys("<Esc>")
	if h.a.input != nil {
		h.keys("y")
	}
	if h.a.input != nil || len(h.ops) != 0 || len(h.a.rewrites.drafts) != 0 {
		t.Errorf("input %v, ops %d, drafts %v", h.a.input, len(h.ops), h.a.rewrites.drafts)
	}
	if r.Git("log", "--format=%H %s") != before {
		t.Error("the history changed")
	}
}

func TestRewordManyNoChange(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	h.keys("V", "j", "r", "<C-s>", "<C-s>")
	if h.message() != "No change" || h.a.input != nil || len(h.ops) != 0 {
		t.Errorf("message %q, input %v, ops %d", h.message(), h.a.input, len(h.ops))
	}
}

func TestRewordManyEmptyTextStaysOpen(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	h.keys("V", "j", "r")
	h.a.textBox().box.SetValue("  ")
	h.keys("<C-s>")
	if h.message() != "The commit text is empty" || h.a.textBox() == nil {
		t.Errorf("message %q", h.message())
	}
	boxTitleIs(t, h, "(1 of 2)")
}

func TestRewordManyUnchangedTextIsSkipped(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	before := logLines(r, "%H")
	h := historyHarness(t, r)
	h.keys("V", "j", "j", "r")
	h.keys("<C-s>")
	h.a.textBox().box.SetValue("two new")
	h.keys("<C-s>")
	h.a.textBox().box.SetValue("three new")
	h.keys("<C-s>")
	h.has("Reword 2 commits?", "2 commits get a new hash")
	h.hasNot(rewordShort(r, "HEAD~2") + " commit 1")
	h.keys("y")
	h.finishOps()
	if got := strings.Join(logLines(r, "%s"), "|"); got != "three new|two new|commit 1|commit 0" {
		t.Errorf("subjects %q", got)
	}
	after := logLines(r, "%H")
	if after[2] != before[2] || after[3] != before[3] {
		t.Error("an unchanged commit got a new hash")
	}
}

func TestRewordManyNoKeepsTheLastBox(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.keys("V", "j", "r")
	h.a.textBox().box.SetValue("first text")
	h.keys("<C-s>")
	h.a.textBox().box.SetValue("second text")
	h.keys("<C-s>", "n")
	tb := h.a.textBox()
	if tb == nil || tb.box.Value() != "second text" {
		t.Fatal("the last box did not come back with its text")
	}
	boxTitleIs(t, h, "(2 of 2)")
	h.keys("<C-s>")
	h.has("Reword 2 commits?")
	h.keys("y")
	h.finishOps()
	if got := strings.Join(logLines(r, "%s"), "|"); got != "second text|first text|commit 0" {
		t.Errorf("subjects %q", got)
	}
}

func TestRewordManyFailureKeepsDrafts(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	hook := filepath.Join(r.Dir, ".git", "hooks", "commit-msg")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho no >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := r.Git("log", "--format=%H %s")
	h := historyHarness(t, r)
	h.keys("V", "j", "r")
	h.a.textBox().box.SetValue("first text")
	h.keys("<C-s>")
	h.keys("<C-s>")
	h.has("Reword?")
	h.keys("y")
	h.finishOps()
	if r.Git("log", "--format=%H %s") != before {
		t.Error("the history changed")
	}
	if len(h.a.rewrites.drafts) != 1 {
		t.Fatalf("drafts %v", h.a.rewrites.drafts)
	}
	for h.a.top().name() != "commits" {
		h.keys("<Esc>")
	}
	h.keys("<Esc>", "g", "g", "V", "j", "r")
	if tb := h.a.textBox(); tb == nil || tb.box.Value() != "first text" {
		t.Fatalf("the first box does not offer the draft: %s", h.screen())
	}
	h.keys("<C-s>")
	if tb := h.a.textBox(); tb == nil || tb.box.Value() != "commit 2\n\nbody 2" {
		t.Fatal("the second box offers a draft")
	}
	if len(h.a.rewrites.drafts) != 0 {
		t.Errorf("drafts stay: %v", h.a.rewrites.drafts)
	}
}

func upstreamAtSecondOfFive(t *testing.T) (*testutil.Repo, *harness) {
	t.Helper()
	r := historyRepo(t, 2)
	addRemote(t, r)
	for i := 2; i < 5; i++ {
		r.Write(fmt.Sprintf("f%d.txt", i), "x\n")
		r.Commit(fmt.Sprintf("commit %d", i))
	}
	return r, historyHarness(t, r)
}

func TestRewordManyUpstreamWarning(t *testing.T) {
	t.Parallel()
	t.Run("changed commit is not on the upstream", func(t *testing.T) {
		_, h := upstreamAtSecondOfFive(t)
		h.keys("j", "V", "j", "j", "r", "<C-s>", "<C-s>")
		h.a.textBox().box.SetValue("new")
		h.keys("<C-s>")
		h.has("Reword?", "2 commits get a new hash")
		h.hasNot("on the upstream")
	})
	t.Run("changed commit is on the upstream", func(t *testing.T) {
		_, h := upstreamAtSecondOfFive(t)
		h.keys("j", "V", "j", "j", "r")
		h.a.textBox().box.SetValue("new")
		h.keys("<C-s>", "<C-s>", "<C-s>")
		h.has("Reword?", "4 commits get a new hash", "on the upstream")
	})
}

func TestRewordManyEscAsksAfterAnEarlierChange(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	before := r.Git("log", "--format=%H %s")
	h := historyHarness(t, r)
	h.keys("V", "j", "r")
	h.a.textBox().box.SetValue("changed")
	h.keys("<C-s>", "<Esc>")
	h.has("Close the text box?")
	h.keys("n")
	if h.a.textBox() == nil {
		t.Fatal("the box closed after no")
	}
	h.keys("<Esc>", "y")
	if h.a.input != nil || len(h.ops) != 0 || r.Git("log", "--format=%H %s") != before {
		t.Error("the sequence did not cancel")
	}
	h.keys("V", "j", "r", "<Esc>")
	if h.a.input != nil {
		t.Error("<Esc> asked with no change")
	}
}
