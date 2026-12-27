package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
)

func (h *harness) totalLoads() int {
	n := 0
	for k, v := range h.loads {
		if !strings.HasPrefix(k, "poll.") {
			n += v
		}
	}
	return n
}

func (h *harness) snapshotLoads() map[string]int {
	out := make(map[string]int, len(h.loads))
	for k, v := range h.loads {
		out[k] = v
	}
	return out
}

// startedSince returns the loads that started after the snapshot, for the keys that match.
func (h *harness) startedSince(snap map[string]int, match func(key string) bool) int {
	n := 0
	for k, v := range h.loads {
		if match(k) {
			n += v - snap[k]
		}
	}
	return n
}

func TestPreviewStartsOnceAfterManyMoves(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	many(t, r, 40)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	prefix := h.table().key("preview")
	before := h.loads[prefix]
	for i := 0; i < 30; i++ {
		h.keys("j")
	}
	if got := h.loads[prefix] - before; got != 0 {
		t.Fatalf("%d preview loads started before the timer fired", got)
	}
	h.settle()
	if got := h.loads[prefix] - before; got != 1 {
		t.Errorf("%d preview loads started after the timer, want 1", got)
	}
	if h.table().tr.Current() == "" && len(h.table().pvCache) == 0 {
		t.Error("the preview of the last row did not load")
	}
}

func TestCachedRowShowsItsPreviewAtOnce(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("commits")
	h.keys("j")
	h.settle()
	prefix := h.table().key("preview")
	before := h.loads[prefix]
	h.keys("k", "j", "k")
	if got := h.loads[prefix] - before; got != 0 {
		t.Errorf("%d preview loads for cached rows", got)
	}
	if len(h.timers) != 0 {
		var ticks int
		for _, m := range h.timers {
			if _, ok := m.(previewTick); ok {
				ticks++
			}
		}
		if ticks != 0 {
			t.Errorf("%d timers for cached rows", ticks)
		}
	}
}

func TestRefreshInFlightRunsOnceMore(t *testing.T) {
	t.Parallel()
	t.Run("diff", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, dirtyRepo(t), 120, 36)
		d := h.diff()
		before := h.loads[d.key("resolve")]
		first := d.refresh(h.a, refreshFull)
		if d.refresh(h.a, refreshFull) != nil || d.refresh(h.a, refreshFull) != nil {
			t.Error("a refresh started while the first one ran")
		}
		h.run(first)
		if got := h.loads[d.key("resolve")] - before; got != 2 {
			t.Errorf("%d runs, want 2", got)
		}
		if d.refreshing || d.dirty {
			t.Errorf("refreshing %v, dirty %v after the loads", d.refreshing, d.dirty)
		}
	})
	t.Run("table", func(t *testing.T) {
		t.Parallel()
		h := newTableHarness(t, branchRepo(t), 120, 24)
		h.command("branches")
		s := h.table()
		before := h.loads[s.key("rows")]
		first := s.refresh(h.a, refreshFull)
		if s.refresh(h.a, refreshFull) != nil || s.refresh(h.a, refreshRefs) != nil {
			t.Error("a refresh started while the first one ran")
		}
		h.run(first)
		if got := h.loads[s.key("rows")] - before; got != 2 {
			t.Errorf("%d runs, want 2", got)
		}
	})
	t.Run("review", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, dirtyRepo(t), 120, 36)
		before := h.loads[keyRvStale]
		first := h.a.reviewStale()
		if h.a.reviewStale() != nil || h.a.reviewStale() != nil {
			t.Error("a computation started while the first one ran")
		}
		h.run(first)
		if got := h.loads[keyRvStale] - before; got != 2 {
			t.Errorf("%d runs, want 2", got)
		}
	})
}

func TestIdleTickStartsNoLoad(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	before := h.totalLoads()
	h.poll()
	h.poll()
	if got := h.totalLoads() - before; got != 0 {
		t.Errorf("%d loads for idle ticks", got)
	}
}

func TestEditWithAStackOfFourReloadsLittle(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 140, 30)
	h.command("branches")
	h.keys("c")
	h.keys("<CR>")
	h.keys("?")
	names := []string{}
	for _, f := range h.a.stack {
		names = append(names, f.scr.name())
	}
	if !slices.Equal(names, []string{"branches", "commits", "diff", "keys"}) {
		t.Fatalf("stack %v", names)
	}
	commitDiff := h.a.stack[2].scr.(*diffScreen).keyPrefix()
	r.Write("a.txt", "edited outside\n")
	snap := h.snapshotLoads()
	h.poll()
	if got := h.startedSince(snap, func(k string) bool { return strings.HasPrefix(k, commitDiff) }); got != 0 {
		t.Errorf("%d loads of the diff of a commit", got)
	}
	if got := h.startedSince(snap, func(k string) bool { return strings.HasPrefix(k, "table.") && strings.HasSuffix(k, ".rows") }); got != 0 {
		t.Errorf("%d loads of table rows", got)
	}
	if got := h.startedSince(snap, func(k string) bool { return k == keyRvStale }); got != 1 {
		t.Errorf("%d computations of the stale flags, want 1", got)
	}
}

func TestNewCommitReloadsTablesAndNotAFixedDiff(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 140, 30)
	h.command("commits")
	older, newer := r.Git("rev-parse", "HEAD~2"), r.Git("rev-parse", "HEAD")
	h.run(h.a.showDiff(git.Pair{Kind: git.PairSides, Base: git.Ref(older), Compare: git.Ref(newer)}, "", "", modePush))
	if h.top().name() != "diff" {
		t.Fatalf("view %q", h.a.viewPath())
	}
	fixed := h.diff().keyPrefix()
	table := h.a.stack[0].scr.(*tableScreen)
	r.Write("n.txt", "new\n")
	r.Commit("made outside")
	snap := h.snapshotLoads()
	h.poll()
	if got := h.startedSince(snap, func(k string) bool { return k == table.key("rows") }); got != 1 {
		t.Errorf("%d loads of the table rows, want 1", got)
	}
	if got := h.startedSince(snap, func(k string) bool { return strings.HasPrefix(k, fixed) }); got != 0 {
		t.Errorf("%d loads of the diff of two commits", got)
	}
	if table.tb.Total() != 4 {
		t.Errorf("the table did not load the new commit: %d rows", table.tb.Total())
	}
}

func TestDiffReloadsOnlyWhenItsSidesChange(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newHarness(t, r, 120, 36)
	changes := h.diff()
	if !changes.inChanges() || !changes.reloadsOn(refreshRefs) || !changes.reloadsOn(refreshStatus) || !changes.reloadsOn(refreshFull) {
		t.Error("the changes view must reload on status, refs and full")
	}
	h.command("diff INDEX WORKTREE")
	unstaged := h.diff()
	if unstaged.reloadsOn(refreshRefs) || !unstaged.reloadsOn(refreshStatus) || !unstaged.reloadsOn(refreshFull) {
		t.Error("a diff of the index and the working tree must reload on status and full only")
	}
	h.command("diff HEAD")
	against := h.diff()
	snap := h.snapshotLoads()
	h.run(h.a.refreshAll(refreshRefs))
	if got := h.startedSince(snap, func(k string) bool { return k == against.key("resolve") }); got != 1 {
		t.Errorf("%d reloads of a diff against a ref on a ref change, want 1", got)
	}
	older, newer := r.Git("rev-parse", "HEAD~1"), r.Git("rev-parse", "HEAD")
	h.run(h.a.showDiff(git.Pair{Kind: git.PairSides, Base: git.Ref(older), Compare: git.Ref(newer)}, "", "", modeReset))
	fixed := h.diff()
	if fixed.pair.Base.Ref != older {
		t.Fatalf("pair %+v", fixed.pair)
	}
	for _, why := range []refreshReason{refreshStatus, refreshRefs} {
		if fixed.reloadsOn(why) {
			t.Errorf("a diff of two hashes reloads on reason %d", why)
		}
	}
	if !fixed.reloadsOn(refreshFull) {
		t.Error("a diff of two hashes must reload on a full refresh")
	}
}

func TestReloadOfCommitsKeepsTheRows(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	many(t, r, 150)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("G")
	h.keys("G")
	n := h.table().tb.Total()
	if n < 150 {
		t.Fatalf("%d rows", n)
	}
	h.run(h.a.refreshAll(refreshRefs))
	if got := h.table().tb.Total(); got != n {
		t.Errorf("%d rows after the reload, want %d", got, n)
	}
}

func TestStatusChangeDropsOnlyThePreviewsOfTheWorkingTree(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.keys("j", "j")
	h.settle()
	s := h.table()
	h.keys("gg")
	h.settle()
	if len(s.pvCache) < 2 {
		t.Fatalf("%d cached previews", len(s.pvCache))
	}
	var fixed int
	for _, e := range s.pvCache {
		if !e.volatile {
			fixed++
		}
	}
	cmd := s.refresh(h.a, refreshStatus)
	if len(s.pvCache) != fixed {
		t.Errorf("%d previews stay, want %d", len(s.pvCache), fixed)
	}
	if cmd == nil {
		t.Error("the preview of the cursor row, a working tree pair, did not load again")
	}
	h.run(cmd)
}

func TestStaleFlagsOnRefsOnlyWithARefComment(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	snap := h.snapshotLoads()
	h.run(h.a.refreshAll(refreshRefs))
	if got := h.startedSince(snap, func(k string) bool { return k == keyRvStale }); got != 0 {
		t.Errorf("%d computations with no ref comment", got)
	}
	c := wt("a.go", 10, "x", a1Text)
	c.Source = review.Source{Kind: review.SourceCommit, Hash: "abc", Ref: "main"}
	h.seed(c)
	snap = h.snapshotLoads()
	h.run(h.a.refreshAll(refreshRefs))
	if got := h.startedSince(snap, func(k string) bool { return k == keyRvStale }); got != 1 {
		t.Errorf("%d computations with a ref comment, want 1", got)
	}
}

func TestFileLoadErrorKeepsThePathOfTheShownFile(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	d := h.diff()
	if d.path != "a.go" {
		t.Fatalf("path %q", d.path)
	}
	key := d.key("file")
	h.send(loaded[fileResult]{key: key, seq: h.a.seqs[key], err: errors.New("boom")})
	h.send(loaded[fileResult]{key: key, seq: h.a.seqs[key], value: fileResult{
		change: git.FileChange{Path: "b.go", Status: 'M'}, err: errors.New("read failed"),
	}})
	if d.path != "a.go" || d.dv.File().Path != "a.go" {
		t.Errorf("path %q, shown file %q", d.path, d.dv.File().Path)
	}
	if !strings.Contains(h.message(), "read failed") {
		t.Errorf("message %q", h.message())
	}
	if d.refreshing {
		t.Error("the error left the refresh on")
	}
}

func TestLoadingTextOnlyForLoadsOfTheUser(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	_, cmd := h.a.Update(keyMsg("<C-l>"))
	if got := h.message(); !strings.HasPrefix(got, "Loading") {
		t.Errorf("message %q while the user refresh runs", got)
	}
	h.run(cmd)
	if got := h.message(); strings.HasPrefix(got, "Loading") {
		t.Errorf("message %q after the loads", got)
	}
	_, cmd = h.a.Update(statusPolled{gen: h.a.pollGen, sig: "other"})
	if got := h.message(); strings.HasPrefix(got, "Loading") {
		t.Errorf("message %q while a poll refresh runs", got)
	}
	h.run(cmd)
	_, cmd = h.a.Update(statusTick{gen: h.a.pollGen})
	h.run(cmd)
	if len(h.a.inflight) != 0 {
		t.Errorf("loads in flight: %v", h.a.inflight)
	}
}

func TestStatusChangeLoadsUpstreamWithoutRefsPoll(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.Refresh.RefsInterval = 0
	r := branchRepo(t)
	h := newHarnessConfig(t, r, 120, 36, cfg)
	h.send(statusPolled{gen: h.a.pollGen, sig: "first"})
	snap := h.snapshotLoads()
	r.Git("checkout", "-q", "-f", "feature")
	_, cmd := h.a.Update(statusPolled{gen: h.a.pollGen, sig: "second"})
	h.run(cmd)
	if got := h.startedSince(snap, func(k string) bool { return k == keyUpstream }); got == 0 {
		t.Error("no upstream load after a status change")
	}
	if got := h.a.rawVars()["BRANCH"]; got != "feature" {
		t.Errorf("BRANCH %q, want feature", got)
	}
}

func TestBlurAndFocusRunOnePoll(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	before := h.loads["poll.status"]
	oldGen := h.a.pollGen
	_, old := h.a.Update(statusTick{gen: oldGen})
	h.focus(false)
	_, fresh := h.a.Update(tea.FocusMsg{})
	if h.a.pollGen == oldGen {
		t.Fatal("the generation did not change")
	}
	h.send(statusTick{gen: oldGen})
	h.run(fresh)
	if got := h.loads["poll.status"] - before; got != 2 {
		t.Errorf("%d polls started, want 2 (the old one and the new one)", got)
	}
	m, ok := old().(statusPolled)
	if !ok || m.gen != oldGen || !errors.Is(m.err, context.Canceled) {
		t.Errorf("the old poll result is %+v", m)
	}
	busy := h.a.statusBusy
	h.send(m)
	if h.a.statusBusy != busy {
		t.Error("the result of the old poll changed the state of the new one")
	}
}

func TestEditorOfTheTextBox(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	dir := filepath.Join(t.TempDir(), "my editor")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "ed.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'from the editor' > \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.a.getenv = func(k string) string {
		if k == "EDITOR" {
			return `"` + script + `"`
		}
		return ""
	}
	startComment(t, h, "text")
	_, cmd := h.a.Update(keyMsg("<C-e>"))
	if len(h.execs) != 0 {
		t.Fatal("the editor started before the temporary file was ready")
	}
	h.run(cmd)
	if len(h.execs) != 1 {
		t.Fatal("no editor command")
	}
	if err := h.execs[0].Run(); err != nil {
		t.Fatalf("the editor with a quoted path does not run: %v", err)
	}
	h.send(h.editorDone[0](nil))
	if got := h.a.input.(*textBoxState).box.Value(); got != "from the editor" {
		t.Errorf("text %q", got)
	}
}

func TestEditorEnvironment(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		visual, editor, want string
	}{
		"none":   {"", "", "vi"},
		"editor": {"", "ed", "ed"},
		"visual": {"vis", "ed", "vis"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, dirtyRepo(t), 120, 36)
			h.a.getenv = func(k string) string {
				switch k {
				case "VISUAL":
					return c.visual
				case "EDITOR":
					return c.editor
				}
				return ""
			}
			startComment(t, h, "text")
			h.keys("<C-e>")
			if len(h.execs) != 1 || !slices.Contains(h.execs[0].Env, "EDITOR="+c.want) {
				t.Fatalf("execs %d", len(h.execs))
			}
		})
	}
}

func TestEditorThatFailsKeepsTheText(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	startComment(t, h, "my text")
	h.keys("<C-e>")
	if len(h.execs) != 1 {
		t.Fatal("no editor command")
	}
	h.send(h.editorDone[0](errors.New("exit status 127")))
	tb, ok := h.a.input.(*textBoxState)
	if !ok || tb.box.Value() != "my text" {
		t.Fatalf("input %T", h.a.input)
	}
	if !strings.Contains(h.message(), "Editor failed: exit status 127") {
		t.Errorf("message %q", h.message())
	}
}

func TestMouseDragEnds(t *testing.T) {
	t.Parallel()
	for name, event := range map[string]func(h *mouseHarness){
		"blur":  func(h *mouseHarness) { h.send(tea.BlurMsg{}) },
		"focus": func(h *mouseHarness) { h.send(tea.FocusMsg{}) },
		"wheel": func(h *mouseHarness) { h.wheel(20, 10, true) },
		"other button": func(h *mouseHarness) {
			h.mouse(tea.MouseClickMsg(tea.Mouse{X: 30, Y: 14, Button: tea.MouseRight}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newMouseHarness(t, dirtyRepo(t), 100, 24)
			h.hold(8, 9, 20, 11)
			if len(h.reverseCells()) == 0 {
				t.Fatal("no mouse selection")
			}
			event(h)
			if len(h.reverseCells()) != 0 || h.a.ms.down != nil {
				t.Errorf("the selection stays after the event")
			}
			h.release(20, 11)
			if c := h.copied(); len(c) != 0 {
				t.Errorf("copied %q", c)
			}
		})
	}
}

func TestWheelScrollsAfterAMissingRelease(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.hold(8, 9, 20, 11)
	before := h.diff().dv.View()
	h.wheel(20, 10, true)
	if h.diff().dv.View() == before {
		t.Error("the wheel did not scroll")
	}
}
