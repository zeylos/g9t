package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func headWorktree() git.Pair {
	return git.Pair{Kind: git.PairSides, Base: git.Ref("HEAD"), Compare: git.Worktree()}
}

func TestLateOpenDoesNotOverrideTheUser(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	cmd := h.a.showDiff(headWorktree(), "", "", modePush)
	h.command("branches")
	h.run(cmd)
	if _, ok := h.top().(*tableScreen); !ok || len(h.a.stack) != 1 {
		t.Errorf("view %q after the late open", h.a.viewPath())
	}
}

func TestOpenAtStartDoesNotReplaceTheViewOfTheUser(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	h.command("branches")
	h.run(start)
	if _, ok := h.top().(*tableScreen); !ok || len(h.a.stack) != 1 {
		t.Errorf("view %q after the first open", h.a.viewPath())
	}
}

func TestOpenResultClosesTheYankMenu(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	cmd := h.a.showDiff(headWorktree(), "", "", modeReset)
	h.keys("y")
	if _, ok := h.a.input.(*menuState); !ok {
		t.Fatalf("input %T, want a menu", h.a.input)
	}
	old := h.top()
	h.run(cmd)
	if h.a.input != nil {
		t.Errorf("input %T after the open result", h.a.input)
	}
	if h.top() == old || h.diff().pair.Base.Ref != "HEAD" {
		t.Errorf("the open result did not show: %q", h.a.viewPath())
	}
}

func TestOpenResultClosesTheSearchInput(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	cmd := h.a.showDiff(headWorktree(), "", "", modePush)
	h.keys("/")
	h.run(cmd)
	if h.a.input != nil || len(h.a.stack) != 2 {
		t.Errorf("input %T, view %q", h.a.input, h.a.viewPath())
	}
}

func TestLateOpenUnderTextBoxIsDropped(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	cmd := h.a.showDiff(headWorktree(), "", "", modePush)
	startComment(t, h, "my text")
	h.run(cmd)
	tb, ok := h.a.input.(*textBoxState)
	if !ok || tb.box.Value() != "my text" || len(h.a.stack) != 1 {
		t.Errorf("input %T, view %q", h.a.input, h.a.viewPath())
	}
}

func TestLateTableOpenDoesNotOverrideTheUser(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	cmd := h.a.runCommand("commits feature")
	h.keys("?")
	h.run(cmd)
	if h.top().name() != "keys" || len(h.a.stack) != 2 {
		t.Errorf("view %q", h.a.viewPath())
	}
}

func TestLateTableOpenUnderTextBoxIsDropped(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.a.repo.Root()
	cmd := h.a.runCommand("commits main")
	startComment(t, h, "keep me")
	h.run(cmd)
	if _, ok := h.a.input.(*textBoxState); !ok || len(h.a.stack) != 1 || h.top().name() != "changes" {
		t.Errorf("input %T, view %q", h.a.input, h.a.viewPath())
	}
}

func TestFailureUnderTextBoxDoesNotPushTheOutput(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	startComment(t, h, "keep me")
	h.run(h.a.fail("Diff", errors.New("boom")))
	if len(h.a.stack) != 1 || !strings.Contains(h.message(), "Diff: boom") {
		t.Errorf("view %q, message %q", h.a.viewPath(), h.message())
	}
}

func TestStaleMenuNeverActsOnAnotherScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	ran := 0
	h.a.openMenu(overlayMenu(), func(string) tea.Cmd { ran++; return nil })
	h.run(h.a.push(newTextScreen(h.a, "x", "x", "text")))
	if h.a.input != nil {
		t.Fatalf("input %T after a push", h.a.input)
	}
	h.keys("y")
	if ran != 0 {
		t.Error("a closed menu acted")
	}
	h.a.askConfirm("Sure", []string{"line"}, "Discard", func() tea.Cmd { ran++; return nil })
	h.a.pop()
	if h.a.input != nil {
		t.Errorf("input %T after a pop", h.a.input)
	}
}

func TestPendingKeyEndsWithTheStackAndTheFocus(t *testing.T) {
	t.Parallel()
	for name, event := range map[string]func(h *harness){
		"push":  func(h *harness) { h.run(h.a.push(newTextScreen(h.a, "x", "x", "text"))) },
		"pop":   func(h *harness) { h.a.pop() },
		"reset": func(h *harness) { h.command("branches") },
		"blur":  func(h *harness) { h.focus(false) },
		"click": func(h *harness) {
			h.send(tea.MouseClickMsg(tea.Mouse{X: 3, Y: 8, Button: tea.MouseLeft}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, dirtyRepo(t), 120, 36)
			if name == "pop" {
				h.run(h.a.push(newTextScreen(h.a, "x", "x", "text")))
			}
			if _, pending := h.a.matcher.Feed("g", keys.Motion); !pending {
				t.Fatal("g is not the first key of a sequence")
			}
			event(h)
			if act, pending := h.a.matcher.Feed("g", keys.Motion); !pending || act != "" {
				t.Errorf("the first key survived %s: action %q", name, act)
			}
		})
	}
}

func TestStaleHighlightResultDoesNotColourTheNextFile(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	r.Write("bin.dat", "a\x00b\x00c")
	h := newHarness(t, r, 120, 36)
	h.openFile("a.go")
	d := h.diff()
	key := d.key("hl")
	old := h.a.seqs[key]
	h.openFile("bin.dat")
	if d.path != "bin.dat" || !d.dv.File().Binary {
		t.Fatalf("path %q", d.path)
	}
	if h.a.current(key, old) {
		t.Error("a late highlight result of a.go is current after bin.dat opened")
	}
	h.send(loaded[hlResult]{key: key, seq: h.a.seqs[key], value: hlResult{path: "a.go"}})
	if h.a.current(key, old) {
		t.Error("the sequence went back")
	}
}

func TestLoadResultAfterPopIsDropped(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("commits")
	h.keys("<CR>")
	d := h.diff()
	prefix := d.keyPrefix()
	cmds := []tea.Cmd{d.openFile(h.a, d.path), d.refresh(h.a, refreshFull), d.loadHighlight(h.a, fileResult{})}
	h.a.pop()
	if h.top().name() != "commits" {
		t.Fatalf("view %q", h.a.viewPath())
	}
	for _, c := range cmds {
		h.run(c)
	}
	for k := range h.a.seqs {
		if strings.HasPrefix(k, prefix) {
			t.Errorf("the key %s stays after the pop", k)
		}
	}
	if len(h.a.stack) != 1 || h.top().name() != "commits" {
		t.Errorf("view %q", h.a.viewPath())
	}
}

func TestKeysOfAClosedScreenAreForgotten(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.keys("<CR>")
	d := h.diff()
	prefix := d.keyPrefix()
	if !hasPrefixKey(h.a.seqs, prefix) {
		t.Fatal("the diff view has no load key")
	}
	h.a.pop()
	if hasPrefixKey(h.a.seqs, prefix) || hasPrefixKey(h.a.inflight, prefix) {
		t.Error("a key of the closed diff view stays")
	}
	tb := h.table()
	h.command("tags")
	if hasPrefixKey(h.a.seqs, tb.keyPrefix()) {
		t.Error("a key of the replaced table stays")
	}
	for k := range h.a.cancels {
		if strings.HasPrefix(k, prefix) || strings.HasPrefix(k, tb.keyPrefix()) {
			t.Errorf("a cancel function of %s stays", k)
		}
	}
}

func hasPrefixKey[V any](m map[string]V, prefix string) bool {
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func TestNewLoadCancelsTheOlderOfTheSameKey(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 36)
	done := make(chan error, 1)
	first := load(h.a, "cancel.test", func(ctx context.Context) (int, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	})
	go func() { done <- first().(loaded[int]).err }()
	load(h.a, "cancel.test", func(context.Context) (int, error) { return 1, nil })
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the older load still runs")
	}
}

func TestGitCallEndsOnACancelledContext(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := h.a.repo.Commits(ctx, "", 0, 10); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("the git call did not end at once")
	}
}
