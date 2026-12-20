package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestKeptKeysNeverAnswerADialog(t *testing.T) {
	for _, kept := range [][]string{
		{"<C-s>", "c", "y", "<C-s>", "y"},
		{"c", "<C-s>", "y"},
		{"e", "<Esc>", "y"},
		{"<C-x>", "<Esc>", "y"},
		{"K", "<C-x>", "y"},
		{"j", "<C-s>", "<Esc>", "y"},
		{"<C-s>", "p", "y"},
		{"<C-s>", "x", "<C-s>", "y"},
		{"<Tab>", "<CR>"},
		{"l", "<CR>"},
		{"<CR>"},
		{"<Right>", "<CR>"},
		{"<S-Tab>", "<Left>", "<CR>"},
		{"h", "<CR>", "y"},
	} {
		t.Run(strings.Join(kept, " "), func(t *testing.T) {
			e, h, pending := savingPRComment(t, kept...)
			e.answerViewer("carol")
			h.run(pending)
			h.finishAllOps()
			if _, ok := h.a.input.(*confirmState); ok {
				t.Errorf("a dialog is open:\n%s", h.screen())
			}
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d", n)
			}
			if tb := h.a.textBox(); tb != nil && tb.saving {
				t.Errorf("a box saves: %q", tb.box.Value())
			}
			if n := len(e.prDraft().Comments); n != 1 {
				t.Errorf("comments = %d, want 1", n)
			}
		})
	}
}

func TestKeptPasteIsNotRun(t *testing.T) {
	_, h, pending := savingPRComment(t)
	_, c := h.a.Update(tea.PasteMsg{Content: "P"})
	h.run(tea.Batch(pending, c))
	h.finishAllOps()
	if h.a.input != nil || h.a.opBusy() {
		t.Errorf("input=%T busy=%v", h.a.input, h.a.opBusy())
	}
}

// The motions replay after a good save. gg is a motion.
func TestKeptTopMotionReplays(t *testing.T) {
	_, h, pending := savingPRComment(t, "G", "g", "g")
	h.run(pending)
	if idx, ok := h.diff().dv.CursorLine(); !ok || idx != 0 {
		t.Errorf("gg did not replay: cursor %d", idx)
	}
	if strings.Contains(h.a.msg.text, textTypedDropped) {
		t.Errorf("message = %q: a motion was dropped", h.a.msg.text)
	}
}

// Keys kept while the pull request view loads replay with no allow-list. They must still never answer a dialog.
func TestReadyKeysNeverAnswerADialog(t *testing.T) {
	for _, kept := range [][]string{
		{"<C-x>", "y"},
		{"<C-s>", "a", "y"},
		{"c", "x", "<C-s>", "y"},
		{"<Tab>", "<CR>"},
		{"l", "<CR>"},
		{"<Right>", "<CR>"},
	} {
		t.Run(strings.Join(kept, " "), func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			e.answerViewer("carol")
			h, rest := e.openPRPartway(t)
			h.seed(e.added())
			h.heldKeys(kept...)
			h.run(rest)
			h.finishAllOps()
			if _, ok := h.a.input.(*confirmState); ok {
				t.Errorf("a dialog is open:\n%s", h.screen())
			}
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d", n)
			}
		})
	}
}

// A commit box saves with a load. The keys after <C-s> must not push or confirm.
func TestKeptKeysAfterCommitDoNotPush(t *testing.T) {
	r := stageRepo(t)
	r.Git("add", "f.txt")
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	if h.a.textBox() == nil {
		t.Skipf("no commit box:\n%s", h.screen())
	}
	h.typeText("msg")
	pending := tea.Batch(h.heldKeys("<C-s>"), h.heldKeys("P", "y", "<C-p>", "y"))
	h.run(pending)
	h.finishAllOps()
	if _, ok := h.a.input.(*confirmState); ok {
		t.Errorf("a dialog is open:\n%s", h.screen())
	}
	if h.a.opBusy() {
		t.Error("an action runs")
	}
}
