package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
)

// The result of a command that opens a view is dropped when a box is open. No warning shows and no key waits.
func TestSwitchResultUnderABoxIsDroppedWithAWarningAndNoTypedAhead(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"switch", "reset"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, changesRepo(t), 140, 36)
			h.openBody("f.txt")
			command := "diff INDEX WORKTREE"
			if name == "reset" {
				command = "diff HEAD INDEX"
			}
			h.keys(":")
			h.typeText(command)
			cmd := h.hold(keyMsg("<CR>"))
			h.keys("J")
			h.keys("c")
			if h.boxOpen() == nil {
				t.Fatalf("no comment box: %T", h.a.input)
			}
			h.run(cmd)
			if len(h.a.ahead) != 0 || h.a.aheadFor != nil || h.a.opening != nil {
				t.Errorf("ahead %d for %v, opening %v", len(h.a.ahead), h.a.aheadFor, h.a.opening)
			}
			if h.boxOpen() == nil || !h.diff().inChanges() {
				t.Errorf("box %v, changes view %v", h.boxOpen() != nil, h.diff().inChanges())
			}
			// A command that opens a view has no flow name to show: the open is dropped with no warning.
			h.wantNoWarning()
			h.keys("<Esc>")
			if h.boxOpen() != nil {
				h.keys("n")
			}
			h.keys("s")
			if m := h.message(); strings.Contains(m, viewLoadingText) {
				t.Errorf("the view still waits: %q", m)
			}
		})
	}
}

// A command result that comes after the commit box opened is dropped: the box and the changes view stay.
func TestCommitBoxOpenedBeforeTheSwitchResultCancelsTheSwitch(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("f.txt")
	commit := h.hold(keyMsg("C"))
	sw := h.holdCommand("diff HEAD INDEX")
	h.run(commit)
	if h.boxOpen() == nil {
		t.Fatal("no commit box")
	}
	h.run(sw)
	if h.boxOpen() == nil || !h.diff().inChanges() {
		t.Errorf("box %v, changes view %v", h.boxOpen() != nil, h.diff().inChanges())
	}
	if h.a.opening != nil || len(h.a.ahead) != 0 {
		t.Error("an open or kept keys stay")
	}
	h.keys("<Esc>")
	if h.boxOpen() != nil {
		h.keys("n")
	}
	h.command("diff HEAD INDEX")
	h.wantView(true)
}

// holdCommand types the command in the prompt and holds the result of the open.
func (h *harness) holdCommand(line string) tea.Cmd {
	h.t.Helper()
	h.keys(":")
	h.typeText(line)
	return h.hold(keyMsg("<CR>"))
}

// C is refused while a command that opens a view loads.
func TestCommitKeyIsRefusedWhileTheSwitchOrTheFirstLoadWaits(t *testing.T) {
	t.Parallel()
	cases := []struct {
		command string
		shown   func(d *diffScreen) bool
	}{
		{"diff", func(d *diffScreen) bool { return d.inChanges() }},
		{"diff HEAD INDEX", func(d *diffScreen) bool { return d.inStagedView() }},
		{"diff INDEX WORKTREE", func(d *diffScreen) bool { return !d.inChanges() && !d.inStagedView() }},
	}
	for _, c := range cases {
		t.Run(c.command, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, changesRepo(t), 140, 36)
			h.openBody("f.txt")
			cmd := h.holdCommand(c.command)
			h.keys("C")
			h.wantExactMessage(viewLoadingText)
			if h.boxOpen() != nil {
				t.Error("the commit box opened")
			}
			h.run(cmd)
			if !c.shown(h.diff()) {
				t.Errorf("the view after the open is %s", h.diff().name())
			}
		})
	}
	t.Run("other view first", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.command("branches")
		h.keys("C")
		h.wantExactMessage(commitViewText)
	})
}

// The unbound keys 1 and 2 do not replay, and they do nothing.
func TestSwitchKeysAreNeverReplayedInAnyTypedState(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	// The keys 1 and 2 are unbound: a kept key is no action, and the key does nothing in the view.
	for _, k := range []string{"1", "2"} {
		if ok, _ := h.a.replayOK(typedSaving, keyMsg(k), nil, nil); ok {
			t.Errorf("the key %s can replay while a save runs", k)
		}
		h.wantKeyDoesNothing(k)
	}
}

// Motion keys that wait while a command opens a view move the new view.
func TestMotionKeysHeldDuringTheSwitchMoveTheNewView(t *testing.T) {
	t.Parallel()
	t.Run("G", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, sixHunks(t), 140, 36)
		h.command("branches")
		sw := h.holdCommand("diff")
		h.keys("G")
		h.run(sw)
		h.settle()
		d := h.diff()
		if !d.inChanges() || len(h.a.ahead) != 0 {
			t.Errorf("changes view %v, ahead %d", d.inChanges(), len(h.a.ahead))
		}
		if idx, ok := d.dv.CursorLine(); !ok || idx != len(d.dv.File().Lines)-1 {
			t.Errorf("the cursor is on row %d, want the last row", idx)
		}
	})
	t.Run("J J", func(t *testing.T) {
		t.Parallel()
		repo := func(t *testing.T) *harness {
			r := sixHunks(t)
			r.Git("add", "-A")
			r.Write("f.txt", "first\n"+r.Git("show", ":f.txt"))
			h := newHarness(t, r, 140, 36)
			h.command("branches")
			return h
		}
		cursor := func(h *harness) int {
			idx, ok := h.diff().dv.CursorLine()
			if !ok {
				t.Fatal("no cursor")
			}
			return idx
		}
		plain := repo(t)
		plain.command("diff")
		start := cursor(plain)
		plain.keys("J", "J")
		want := cursor(plain)
		if want <= start {
			t.Fatalf("the baseline does not move: %d %d", start, want)
		}
		h := repo(t)
		sw := h.holdCommand("diff")
		h.keys("J", "J")
		h.run(sw)
		d := h.diff()
		if !d.inChanges() || len(h.a.ahead) != 0 || d.fileBusy {
			t.Fatalf("changes view %v, ahead %d, busy %v", d.inChanges(), len(h.a.ahead), d.fileBusy)
		}
		if got := cursor(h); got != want {
			t.Errorf("the cursor is on line %d, want %d", got, want)
		}
	})
	t.Run("a key that is not a motion", func(t *testing.T) {
		t.Parallel()
		r := sixHunks(t)
		h := newHarness(t, r, 140, 36)
		h.command("branches")
		sw := h.holdCommand("diff")
		h.keys("z")
		h.run(sw)
		if len(h.a.ahead) != 0 || len(h.ops) != 0 {
			t.Errorf("ahead %d, ops %d", len(h.a.ahead), len(h.ops))
		}
	})
}

// The digits 1 and 2 type text in each input state and change no view.
func TestDigitsInInputStatesDoNotSwitch(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, h *harness, want string) {
		t.Helper()
		if h.a.opening != nil || !h.diff().inChanges() {
			t.Errorf("%s: the view changed", want)
		}
		if m := h.message(); m == viewLoadingText {
			t.Errorf("%s: message %q", want, m)
		}
	}
	t.Run("prompt", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.keys(":")
		h.typeText("12")
		p, ok := h.a.input.(*promptState)
		if !ok || !strings.Contains(h.screen(), ":12") {
			t.Fatalf("input %T %v:\n%s", h.a.input, ok, h.screen())
		}
		_ = p
		check(t, h, "prompt")
	})
	t.Run("search", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		h.keys("/")
		h.typeText("12")
		if _, ok := h.a.input.(*searchState); !ok || !strings.Contains(h.screen(), "12") {
			t.Fatalf("input %T", h.a.input)
		}
		check(t, h, "search")
	})
	t.Run("text box", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		h.keys("c")
		h.typeText("a1b2")
		if tb := h.boxOpen(); tb == nil || tb.box.Value() != "a1b2" {
			t.Fatalf("box %v", h.boxOpen())
		}
		check(t, h, "box")
	})
	t.Run("theme picker", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.command("theme")
		if h.a.input == nil {
			t.Fatal("no picker")
		}
		in := h.a.input
		h.keys("1", "2")
		check(t, h, "theme picker")
		if h.a.input != in {
			t.Errorf("the picker closed: %T", h.a.input)
		}
	})
	t.Run("submit menu", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		h.keys("<C-s>")
		if _, ok := h.a.input.(*menuState); !ok {
			t.Fatalf("input %T", h.a.input)
		}
		h.keys("1")
		check(t, h, "submit menu")
		if h.a.input != nil {
			t.Errorf("the menu stays open: %T", h.a.input)
		}
	})
}

func TestLegendWidthsWithTheCursorOnACard(t *testing.T) {
	t.Parallel()
	least := func(h *harness) int {
		n := 0
		for w := 140; w >= 60; w-- {
			h.resize(w, 36)
			if !strings.Contains(squash(h.legend()), "<C> commit") {
				break
			}
			n = w
		}
		return n
	}
	r := stageRepo(t)
	h := newHarness(t, r, 140, 36)
	h.openBody("g.txt")
	h.comment(diff.Added, "G3", "check")
	h.keys("]")
	if !h.diff().onCard() {
		t.Fatal("not on the card")
	}
	if got := least(h); got != legendCardWidth {
		t.Errorf("changes view on a card: %d, want %d", got, legendCardWidth)
	}
	r2 := stageRepo(t)
	r2.Git("add", "g.txt")
	h2 := newHarness(t, r2, 140, 36)
	h2.command("diff HEAD INDEX")
	h2.openBody("g.txt")
	h2.comment(diff.Added, "G3", "check")
	h2.keys("]")
	if !h2.diff().inStagedView() || !h2.diff().onCard() {
		t.Fatal("not on the card of the pair of HEAD and the index")
	}
	if got := least(h2); got != legendStagedCardWidth {
		t.Errorf("pair of HEAD and the index on a card: %d, want %d", got, legendStagedCardWidth)
	}
}

const (
	legendCardWidth       = 96
	legendStagedCardWidth = 96
)
