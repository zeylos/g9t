package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
)

type viewState struct {
	line int
	wrap bool
	full bool
}

func stateOf(h *harness) viewState {
	h.t.Helper()
	d := h.diff()
	i, _ := d.dv.CursorLine()
	return viewState{i, d.dv.Wrap(), d.dv.FullFile()}
}

// switchRepo has a staged and an unstaged change in f.txt, so that :diff HEAD INDEX opens a view with many long lines.
func switchRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := altRepo(t)
	r.Git("add", "f.txt")
	r.Write("f.txt", r.Git("show", ":f.txt")+"tail\n")
	return r
}

// openStaged starts :diff HEAD INDEX from the open file of the changes view and returns the command of the load.
func openStaged(h *harness) tea.Cmd {
	h.t.Helper()
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	return h.hold(keyMsg("<CR>"))
}

// switchTyped opens the staged pair and then presses the keys. With fast, the keys come before the files of the new view load.
func switchTyped(t *testing.T, fast bool, ks ...string) viewState {
	t.Helper()
	h := newWrapHarness(t, switchRepo(t), 100, 30)
	h.openBody("f.txt")
	cmd := openStaged(h)
	if fast {
		cmd = h.hold(cmd())
		h.keys(ks...)
		h.run(cmd)
	} else {
		h.run(cmd)
		h.keys(ks...)
	}
	h.settle()
	if !h.diff().inStagedView() {
		t.Fatal("the staged pair is not open")
	}
	return stateOf(h)
}

// The keys that wait while :diff HEAD INDEX opens give the same view as slow keys.
func TestWrapKeptKeysAfterTheSwitchGiveTheSameViewAsSlowKeys(t *testing.T) {
	t.Parallel()
	for _, ks := range [][]string{{"<C-d>", "w"}, {"<C-d>", "z"}, {"j", "j", "w", "<C-d>"}, {"w", "<C-d>", "z", "j"}} {
		slow, fast := switchTyped(t, false, ks...), switchTyped(t, true, ks...)
		if slow != fast {
			t.Errorf("%v: slow %+v, fast %+v", ks, slow, fast)
		}
	}
}

// A w that waits while :diff HEAD INDEX opens toggles the new view one time.
func TestWrapSwitchWithAKeptWTogglesOneTime(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, switchRepo(t), 100, 30)
	h.openBody("f.txt")
	old := h.diff()
	cmd := openStaged(h)
	h.keys("w")
	if len(h.a.ahead) != 1 {
		t.Errorf("%d kept keys while the switch is pending, want 1", len(h.a.ahead))
	}
	if !old.dv.Wrap() {
		t.Error("the key w changed the old view while the new view loads")
	}
	h.run(cmd)
	h.settle()
	if h.diff() == old || !h.diff().inStagedView() || h.wrapped() {
		t.Errorf("new view %v, wrap %v: the new view must have the toggle one time", h.diff() != old, h.wrapped())
	}
}

func TestWrapKeptKeysAtTheStartGiveTheSameViewAsSlowKeys(t *testing.T) {
	t.Parallel()
	run := func(fast bool, ks ...string) viewState {
		h, start := newHarnessLazy(t, altRepo(t), 100, 30, wrapConfig())
		if fast {
			h.keys(ks...)
			h.run(start)
		} else {
			h.run(start)
			h.settle()
			h.keys(ks...)
		}
		h.settle()
		return stateOf(h)
	}
	for _, ks := range [][]string{{"<C-d>", "w"}, {"<C-d>", "z"}} {
		if slow, fast := run(false, ks...), run(true, ks...); slow != fast {
			t.Errorf("%v: slow %+v, fast %+v", ks, slow, fast)
		}
	}
}

func TestWrapKeptKeysForAViewFromACommandGiveTheSameView(t *testing.T) {
	t.Parallel()
	run := func(fast bool, ks ...string) viewState {
		h := newWrapHarness(t, altRepo(t), 100, 30)
		h.keys(":")
		h.typeText("diff")
		cmd := h.hold(keyMsg("<CR>"))
		if fast {
			h.keys(ks...)
			h.run(cmd)
		} else {
			h.run(cmd)
			h.settle()
			h.keys(ks...)
		}
		h.settle()
		return stateOf(h)
	}
	for _, ks := range [][]string{{"<C-d>", "w"}, {"<C-d>", "z"}} {
		if slow, fast := run(false, ks...), run(true, ks...); slow != fast {
			t.Errorf("%v: slow %+v, fast %+v", ks, slow, fast)
		}
	}
}

func TestWrapKeptKeysOfATableRowAreIgnoredWhileTheViewOpens(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, branchRepo(t), 100, 30)
	h.command("commits")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("w", "z")
	h.run(cmd)
	h.settle()
	d, ok := h.a.top().(*diffScreen)
	if !ok || !d.dv.Wrap() || len(h.a.ahead) != 0 {
		t.Errorf("top %T: the keys typed for the table changed the new view", h.a.top())
	}
}

func TestWrapKeptWIsDroppedWhenTheOpenFails(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, altRepo(t), 100, 30)
	h.openBody("f.txt")
	old := h.diff()
	before := stateOf(h)
	h.keys(":")
	h.typeText("diff nosuch1 nosuch2")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("w", "z")
	h.run(cmd)
	h.settle()
	if h.diff() != old || stateOf(h) != before || len(h.a.ahead) != 0 {
		t.Errorf("state %+v, want %+v, ahead %d", stateOf(h), before, len(h.a.ahead))
	}
}

func TestWrapKeptWIsDroppedByEsc(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, switchRepo(t), 100, 30)
	h.openBody("f.txt")
	cmd := openStaged(h)
	cmd = h.hold(cmd())
	h.keys("w", "<Esc>")
	h.run(cmd)
	h.settle()
	if len(h.a.ahead) != 0 || !h.wrapped() {
		t.Errorf("ahead %d, wrap %v: the kept w must be dropped by Esc", len(h.a.ahead), h.wrapped())
	}
}

func viewsReplace(t *testing.T, fast bool, k string) (viewState, *harness) {
	t.Helper()
	h := newWrapHarness(t, switchRepo(t), 100, 30)
	h.openBody("f.txt")
	cmd := openStaged(h)
	if !fast {
		h.run(cmd)
		h.settle()
	}
	h.keys(k, "<C-a>")
	vs, ok := h.a.top().(*viewsScreen)
	if !ok {
		t.Fatalf("top %T", h.a.top())
	}
	// The table is on the row of the view that shows: diff for the staged pair, changes for the changes view.
	if r, _ := vs.tb.Cursor(); r.ID != "diff" && r.ID != "changes" {
		t.Fatalf("the views table is on %q", r.ID)
	}
	h.keys("<CR>")
	if fast {
		h.run(cmd)
	}
	h.settle()
	if d, ok := h.a.top().(*diffScreen); !ok || !d.inChanges() {
		t.Fatalf("top %T: the second open must show the changes view", h.a.top())
	}
	return stateOf(h), h
}

func TestWrapSecondOpenDropsTheKeysKeptForTheFirst(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"w", "z", "j"} {
		slow, _ := viewsReplace(t, false, k)
		fast, h := viewsReplace(t, true, k)
		if slow != fast {
			t.Errorf("%s: slow %+v, fast %+v", k, slow, fast)
		}
		h.keys("s")
		if len(h.a.ahead) != 0 || h.message() == viewLoadingText {
			t.Errorf("%s: ahead %d, message %q", k, len(h.a.ahead), h.message())
		}
	}
}

func TestWrapKeptKeysForADiffTypedFromATableOrTheTree(t *testing.T) {
	t.Parallel()
	run := func(from, k string, fast bool) viewState {
		h := newWrapHarness(t, switchRepo(t), 100, 30)
		if from == "table" {
			h.command("branches")
		} else {
			h.openBody("f.txt")
			h.keys("<Tab>")
		}
		h.keys(":")
		h.typeText("diff HEAD INDEX")
		cmd := h.hold(keyMsg("<CR>"))
		if !fast {
			h.run(cmd)
			h.settle()
		}
		h.keys(k)
		if fast {
			h.run(cmd)
		}
		h.settle()
		return stateOf(h)
	}
	for _, from := range []string{"table", "tree"} {
		for _, k := range []string{"w", "z"} {
			if from == "tree" && k == "z" {
				continue // z starts a key sequence of the tree (za), so it waits for a second key
			}
			if slow, fast := run(from, k, false), run(from, k, true); slow != fast {
				t.Errorf("%s %s: slow %+v, fast %+v", from, k, slow, fast)
			}
		}
	}
}
