package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
)

const switchCancelledText = "Switch was cancelled: " + textInputOpen

func TestSwitchResultUnderABoxIsDroppedWithAWarningAndNoTypedAhead(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"switch", "reset"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, changesRepo(t), 140, 36)
			h.openBody("f.txt")
			var cmd tea.Cmd
			if name == "switch" {
				cmd = h.hold(keyMsg("2"))
			} else {
				h.keys(":")
				h.typeText("diff HEAD INDEX")
				cmd = h.hold(keyMsg("<CR>"))
			}
			h.keys("J")
			h.keys("c")
			if h.boxOpen() == nil {
				t.Fatalf("no comment box: %T", h.a.input)
			}
			h.run(cmd)
			if len(h.a.ahead) != 0 || h.a.aheadFor != nil || h.a.opening != nil {
				t.Errorf("ahead %d for %v, opening %v", len(h.a.ahead), h.a.aheadFor, h.a.opening)
			}
			if name == "switch" {
				h.wantExactMessage(switchCancelledText)
			}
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

func TestCommitBoxOpenedBeforeTheSwitchResultCancelsTheSwitch(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("f.txt")
	commit := h.hold(keyMsg("C"))
	sw := h.hold(keyMsg("2"))
	h.run(commit)
	if h.boxOpen() == nil {
		t.Fatal("no commit box")
	}
	h.run(sw)
	if h.boxOpen() == nil || !h.diff().inUnstagedView() {
		t.Errorf("box %v, unstaged view %v", h.boxOpen() != nil, h.diff().inUnstagedView())
	}
	h.wantExactMessage(switchCancelledText)
	if h.a.opening != nil || len(h.a.ahead) != 0 {
		t.Error("an open or kept keys stay")
	}
	h.keys("<Esc>")
	if h.boxOpen() != nil {
		h.keys("n")
	}
	h.keys("2")
	h.wantView(true)
}

func TestCommitKeyIsRefusedWhileTheSwitchOrTheFirstLoadWaits(t *testing.T) {
	t.Parallel()
	t.Run("switch pending", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		sw := h.hold(keyMsg("2"))
		h.keys("C")
		h.wantExactMessage(viewLoadingText)
		if h.boxOpen() != nil {
			t.Error("the commit box opened")
		}
		h.run(sw)
		h.wantView(true)
	})
	t.Run("first load", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.keys(":")
		h.typeText("diff")
		cmd := h.hold(keyMsg("<CR>"))
		h.keys("C")
		h.wantExactMessage(viewLoadingText)
		h.run(cmd)
		if h.boxOpen() != nil {
			t.Error("the commit box opened")
		}
	})
	t.Run("other view first", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.command("branches")
		h.keys("C")
		h.wantExactMessage(commitViewText)
	})
}

func TestSwitchKeysAreNeverReplayedInAnyTypedState(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	for _, why := range []typedWhy{typedSaving, typedWait, typedReady} {
		for _, k := range []string{"1", "2"} {
			if ok, _ := h.a.replayOK(why, keyMsg(k), nil, nil); ok {
				t.Errorf("state %d: the key %s can replay", why, k)
			}
		}
	}
}

func TestMotionKeysHeldDuringTheSwitchMoveTheNewView(t *testing.T) {
	t.Parallel()
	t.Run("G", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, sixHunks(t), 140, 36)
		h.openBody("f.txt")
		sw := h.hold(keyMsg("2"))
		h.keys("G")
		h.run(sw)
		h.settle()
		d := h.diff()
		if !d.inStagedView() || len(h.a.ahead) != 0 {
			t.Errorf("staged %v, ahead %d", d.inStagedView(), len(h.a.ahead))
		}
	})
	t.Run("J J", func(t *testing.T) {
		t.Parallel()
		repo := func(t *testing.T) *harness {
			r := sixHunks(t)
			r.Git("add", "-A")
			r.Write("f.txt", "first\n"+r.Git("show", ":f.txt"))
			h := newHarness(t, r, 140, 36)
			h.openBody("f.txt")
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
		plain.keys("2")
		start := cursor(plain)
		plain.keys("J", "J")
		want := cursor(plain)
		if want <= start {
			t.Fatalf("the baseline does not move: %d %d", start, want)
		}
		h := repo(t)
		sw := h.hold(keyMsg("2"))
		h.keys("J", "J")
		h.run(sw)
		d := h.diff()
		if !d.inStagedView() || len(h.a.ahead) != 0 || d.fileBusy {
			t.Fatalf("staged %v, ahead %d, busy %v", d.inStagedView(), len(h.a.ahead), d.fileBusy)
		}
		if got := cursor(h); got != want {
			t.Errorf("the cursor is on line %d, want %d", got, want)
		}
	})
	t.Run("a key that is not a motion", func(t *testing.T) {
		t.Parallel()
		r := sixHunks(t)
		h := newHarness(t, r, 140, 36)
		h.openBody("f.txt")
		sw := h.hold(keyMsg("2"))
		h.keys("z")
		h.run(sw)
		if len(h.a.ahead) != 0 || len(h.ops) != 0 {
			t.Errorf("ahead %d, ops %d", len(h.a.ahead), len(h.ops))
		}
	})
}

func TestDigitsInInputStatesDoNotSwitch(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, h *harness, want string) {
		t.Helper()
		if h.a.opening != nil || !h.diff().inUnstagedView() {
			t.Errorf("%s: the switch started", want)
		}
		if m := h.message(); m == showChangesText || m == viewLoadingText {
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
		t.Errorf("unstaged view on a card: %d, want %d", got, legendCardWidth)
	}
	r2 := stageRepo(t)
	r2.Git("add", "g.txt")
	h2 := newHarness(t, r2, 140, 36)
	h2.keys("2")
	h2.openBody("g.txt")
	h2.comment(diff.Added, "G3", "check")
	h2.keys("]")
	if !h2.diff().inStagedView() || !h2.diff().onCard() {
		t.Fatal("not on the card of the staged view")
	}
	if got := least(h2); got != legendStagedCardWidth {
		t.Errorf("staged view on a card: %d, want %d", got, legendStagedCardWidth)
	}
}

const (
	legendCardWidth       = 96
	legendStagedCardWidth = 98
)
