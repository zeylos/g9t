package app

import (
	"strings"
	"testing"
)

func TestKeptPrefixThenWriteKeyIsDropped(t *testing.T) {
	for _, kept := range [][]string{{"g", "P"}, {"g", "<C-p>"}, {"g", "<C-s>", "c"}, {"z", "<C-s>"}, {"g", "y", "y"}} {
		t.Run(strings.Join(kept, " "), func(t *testing.T) {
			h, e := keptAfterSave(t, kept...)
			h.finishAllOps()
			if h.a.opBusy() || h.a.input != nil {
				t.Errorf("busy=%v input=%T", h.a.opBusy(), h.a.input)
			}
			if h.a.matcher.Pending() {
				t.Error("a prefix key is pending")
			}
			h.wantDropNote()
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d", n)
			}
		})
	}
}

func TestKeptPrefixThenPushKeyIsDroppedInALocalDiff(t *testing.T) {
	for _, kept := range [][]string{{"g", "P"}, {"g", "<C-p>"}} {
		t.Run(strings.Join(kept, " "), func(t *testing.T) {
			r, remote, h, pending := savingLocalComment(t, kept...)
			h.run(pending)
			h.wantNoPush(r, remote)
			if h.a.matcher.Pending() {
				t.Error("a prefix key is pending")
			}
			h.wantDropNote()
		})
	}
}

// A dropped trailing prefix must not join a key that the user types later.
func TestTrailingPrefixDoesNotJoinARealKey(t *testing.T) {
	h, _ := keptAfterSave(t, "G", "g")
	before, _ := h.diff().dv.CursorLine()
	h.keys("g")
	if after, _ := h.diff().dv.CursorLine(); after != before {
		t.Errorf("cursor %d -> %d: the kept g and the real g made gg", before, after)
	}
	h.keys("g")
	if after, _ := h.diff().dv.CursorLine(); after != 0 {
		t.Errorf("a real gg after the replay did not go to the top: cursor %d", after)
	}
}

// In the diff body z is a key of its own (toggle context), so z a is not the za of the tree.
func TestKeptZAInBodyIsDropped(t *testing.T) {
	h, _ := keptAfterSave(t, "z", "a")
	if h.a.matcher.Pending() {
		t.Error("a prefix key is pending")
	}
	h.wantDropNote()
}

// Kept keys after a two-key motion keep their checks: a write key after gg ends the replay.
func TestWriteKeyAfterTopMotionIsDropped(t *testing.T) {
	h, e := keptAfterSave(t, "G", "g", "g", "<C-x>", "y")
	h.finishAllOps()
	if idx, _ := h.diff().dv.CursorLine(); idx != 0 {
		t.Errorf("gg did not run: cursor %d", idx)
	}
	if _, ok := h.a.input.(*confirmState); ok {
		t.Error("a dialog is open")
	}
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
	h.wantDropNote()
}

// Text with g and z goes into a box that a replayed key opened, and no motion runs.
func TestTextWithPrefixKeysGoesToTheBox(t *testing.T) {
	e, h, pending := savingPRComment(t, "j", "c", "g", "z", "g")
	h.run(pending)
	tb := h.a.textBox()
	if tb == nil {
		t.Fatalf("no box:\n%s", h.screen())
	}
	if got := tb.box.Value(); got != "gzg" {
		t.Errorf("box text = %q, want gzg", got)
	}
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d", n)
	}
}

// history.go keeps the reword draft when the box does not open, for example on a small terminal.
func TestRewordDraftStaysWhenTheBoxDoesNotFit(t *testing.T) {
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	h.a.rewrites = rewriteState{drafts: map[string]string{head: "kept text"}}
	h.resize(120, 6)
	h.keys("r")
	h.run(nil)
	if tb := h.a.textBox(); tb != nil {
		t.Skipf("the box opened at 120x6; the test needs a smaller terminal")
	}
	if got := h.a.rewrites; got.drafts[head] != "kept text" {
		t.Errorf("the draft was lost: %+v (message %q)", got, h.a.msg.text)
	}
	h.resize(120, 36)
	h.keys("r")
	h.run(nil)
	tb := h.a.textBox()
	if tb == nil {
		t.Fatalf("no box after the resize:\n%s", h.screen())
	}
	if got := tb.box.Value(); got != "kept text" {
		t.Errorf("box text = %q, want the kept draft", got)
	}
}

// Esc on a stop question over a saving box does nothing; the box and the question both stay.
func TestStopQuestionOverSavingBoxIgnoresEsc(t *testing.T) {
	_, h, pending, cancelled := savingWithOp(t)
	h.heldKeys("<C-c>")
	h.keys("<Esc>", "q", "<C-c>")
	if !strings.Contains(h.confirmText(), "Stop Push?") {
		t.Fatalf("the question closed:\n%s", h.screen())
	}
	if *cancelled || h.quitRequested() {
		t.Errorf("cancelled=%v quit=%v", *cancelled, h.quitRequested())
	}
	h.run(pending)
	h.keys("n")
	if h.a.input != nil {
		t.Errorf("input = %T after the save and n", h.a.input)
	}
}

// <C-s> then a: a is not a verdict key, so the replay drops both keys and nothing is sent.
func TestKeptKeysOverCommentDoNotTouchSubmitMenuWrite(t *testing.T) {
	e, h, pending := savingPRComment(t, "<C-s>", "a")
	h.run(pending)
	h.finishAllOps()
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d", n)
	}
	if _, ok := h.a.input.(*confirmState); ok {
		t.Error("a dialog is open")
	}
}
