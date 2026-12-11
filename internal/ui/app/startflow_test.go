package app

import (
	"errors"
	"testing"
)

func TestStartResolvesAfterKeysViewWasOpened(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	h.keys("?")
	h.run(start)
	h.keys("<Esc>", "<Esc>")
	h.settle()
	h.hasNot(loadingText)
	if d := h.diff(); d.placeholder || !d.listed || len(h.a.stack) != 1 {
		t.Errorf("placeholder %v, listed %v, view %q", d.placeholder, d.listed, h.a.viewPath())
	}
}

func TestStartResultKeepsTheViewsAbove(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	h.keys("?")
	h.run(start)
	if len(h.a.stack) != 2 || h.top().name() != "keys" {
		t.Fatalf("view %q", h.a.viewPath())
	}
	if d := h.a.stack[0].scr.(*diffScreen); d.placeholder {
		t.Error("the placeholder stays below the keys view")
	}
}

func TestStartViewIsAWarningWhenAnotherViewIsOnTop(t *testing.T) {
	t.Parallel()
	h, start := newHarnessDetail(t, dirtyRepo(t), 120, 36, testConfig(), nil, "Configuration error\n\nCause: x")
	h.keys("?")
	h.run(start)
	if h.top().name() != "keys" || len(h.a.stack) != 2 {
		t.Errorf("the start view took the screen: %q", h.a.viewPath())
	}
	if got := h.message(); got != "Configuration error" {
		t.Errorf("message %q", got)
	}
	if h.a.startView != nil {
		t.Error("the start view stays")
	}
}

func TestStartViewShowsWhenThePlaceholderIsOnTop(t *testing.T) {
	t.Parallel()
	h, start := newHarnessDetail(t, dirtyRepo(t), 120, 36, testConfig(), nil, "Configuration error\n\nCause: x")
	h.keys("?", "<Esc>", "<Esc>")
	h.run(start)
	if h.top().name() != "configuration" || len(h.a.stack) != 2 {
		t.Errorf("view %q", h.a.viewPath())
	}
}

func TestFailedStartOpenWithKeysViewAboveLeavesNoPlaceholder(t *testing.T) {
	t.Parallel()
	h, _ := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	h.keys("?")
	h.send(loaded[diffResolved]{key: keyDiffOpen, seq: h.a.seqs[keyDiffOpen], err: errors.New("boom")})
	for _, f := range h.a.stack {
		if d, ok := f.scr.(*diffScreen); ok && d.placeholder {
			t.Errorf("the placeholder stays: %q", h.a.viewPath())
		}
	}
	if h.top().name() != "output" || len(h.a.stack) != 2 {
		t.Errorf("view %q", h.a.viewPath())
	}
	h.keys("<Esc>", "<Esc>", "j", "?")
}

func TestKeysActOnTheKeysViewDuringStart(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	h.keys("?")
	h.keys("j", "j")
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v, want empty", h.a.ahead)
	}
	h.run(start)
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v after the start result", h.a.ahead)
	}
}

func TestKeysMoveTheTableAfterBranchesDuringStart(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, branchRepo(t), 120, 36, testConfig())
	h.keys(":")
	h.typeText("branches")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("j", "j")
	h.run(start)
	h.run(cmd)
	h.settle()
	want := typedAfterLoad(t, branchRepo(t), "branches", "j", "j")
	if h.screen() != want.screen() {
		t.Errorf("keys before the load:\n%s\nkeys after the load:\n%s", h.screen(), want.screen())
	}
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v", h.a.ahead)
	}
}

func TestStaleStartResultClearsTheQueue(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, branchRepo(t), 120, 36, testConfig())
	h.keys("j")
	h.command("branches")
	h.run(start)
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v", h.a.ahead)
	}
}

func TestQueueDoesNotMoveAViewUnderTheStartView(t *testing.T) {
	t.Parallel()
	h, start := newHarnessDetail(t, dirtyRepo(t), 120, 36, testConfig(), nil, "line1\nline2\nline3")
	h.keys("J", "J")
	h.run(start)
	h.settle()
	if h.top().name() != "configuration" {
		t.Fatalf("view %q", h.a.viewPath())
	}
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v stays", h.a.ahead)
	}
	if got := h.a.stack[0].scr.(*diffScreen).path; got != "a.go" {
		t.Errorf("the hidden diff moved to %q", got)
	}
}

func TestQueueIsClearedWhenTheFirstLoadFails(t *testing.T) {
	t.Parallel()
	h, _ := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	h.keys("j", "j")
	h.send(loaded[diffResolved]{key: keyDiffOpen, seq: h.a.seqs[keyDiffOpen], err: errors.New("boom")})
	if len(h.a.ahead) != 0 || h.a.aheadFor != nil {
		t.Errorf("queue %v stays", h.a.ahead)
	}
}

func TestQueueDoesNotRunUnderAnOverlay(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	h.keys(":")
	h.typeText("branches")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("j", "j", "y")
	if h.a.input == nil {
		t.Fatal("no menu is open")
	}
	h.run(cmd)
	h.settle()
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v stays", h.a.ahead)
	}
	if got, want := h.cursorID(), typedAfterLoad(t, branchRepo(t), "branches").cursorID(); got != want {
		t.Errorf("the cursor moved to %q under the menu", got)
	}
}

func TestOpenKeepsAMarkThatTheUserMovedMeanwhile(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	h.command("commits feature")
	h.keys("G", "b", "k")
	first := h.a.tables.mark
	cmd := h.hold(keyMsg("<CR>"))
	if h.a.opening == nil || !h.a.opening.clearMark {
		t.Fatal("the open does not use the mark")
	}
	h.keys("k", "b")
	moved := h.a.tables.mark
	if moved == first || !moved.set() {
		t.Fatalf("mark %v, first %v", moved, first)
	}
	h.run(cmd)
	if h.a.tables.mark != moved {
		t.Errorf("mark %v, want %v", h.a.tables.mark, moved)
	}
}

func TestOpenClearsTheMarkItUsed(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	h.command("commits feature")
	h.keys("G", "b", "k", "<CR>")
	if h.a.tables.mark.set() {
		t.Errorf("mark %v stays", h.a.tables.mark)
	}
}
