package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// keptFocusSequences are the keys that move the focus of a dialog or press its focused button.
var keptFocusSequences = [][]string{
	{"<Tab>", "<CR>"},
	{"<S-Tab>", "<CR>"},
	{"l", "<CR>"},
	{"h", "<CR>"},
	{"<Right>", "<CR>"},
	{"<Left>", "<CR>"},
	{"<CR>"},
	{"<Tab>"},
	{"<Tab>", "<Tab>", "<CR>"},
}

// A key that the user types while a box saves must neither move the focus of a later dialog nor answer it.
func TestKeptFocusKeysDoNotTouchALaterDeleteOrSubmitDialog(t *testing.T) {
	for _, seq := range keptFocusSequences {
		t.Run(strings.Join(seq, " "), func(t *testing.T) {
			e, h, pending := savingPRComment(t, seq...)
			h.run(pending)
			h.finishAllOps()
			if _, ok := h.a.input.(*confirmState); ok {
				t.Fatalf("a kept key opened a dialog:\n%s", h.screen())
			}
			if n := len(e.writes()); n != 0 {
				t.Fatalf("writes = %d", n)
			}

			h.keys("<C-x>")
			h.wantDialog("Delete the comment")
			h.keys("<CR>")
			if h.a.input != nil || len(e.prDraft().Comments) != 1 {
				t.Errorf("<CR> on the new dialog did not cancel: input %T, comments %d", h.a.input, len(e.prDraft().Comments))
			}

			h.submitKeys("c", "Text")
			h.wantDialog("Submit the review?")
			h.keys("<CR>")
			if h.a.input != nil || len(e.writes()) != 0 {
				t.Errorf("<CR> on the submit dialog did not cancel: input %T, writes %d", h.a.input, len(e.writes()))
			}
		})
	}
}

// Keys that the user types while an action runs must neither move the focus of a later dialog nor answer it.
func TestBusyFocusKeysDoNotTouchALaterDiscardOrPushDialog(t *testing.T) {
	dialogs := []struct {
		name  string
		repo  func(t *testing.T) *testutil.Repo
		open  func(h *harness)
		title string
	}{
		{"discard", stageRepo, func(h *harness) { h.openBody("f.txt"); h.keys("<C-x>") }, "Discard?"},
		{"force push", func(t *testing.T) *testutil.Repo { r, _ := remoteRepo(t, true); return r }, func(h *harness) { h.keys("<C-p>") }, "Force push?"},
		{"drop stash", func(t *testing.T) *testutil.Repo { return stashEntries(t, 2) }, func(h *harness) { h.command("stash"); h.keys("<C-x>") }, "Drop the stash entry?"},
		{"delete tag", tagRepo, func(h *harness) { h.command("tags"); h.moveTo("refs/tags/v1"); h.keys("<C-x>") }, "Delete the tag?"},
		{"first push", func(t *testing.T) *testutil.Repo { r, _ := remoteRepo(t, false); return r }, func(h *harness) { h.keys("P") }, "set the upstream?"},
	}
	for _, d := range dialogs {
		for _, seq := range keptFocusSequences {
			t.Run(d.name+" "+strings.Join(seq, " "), func(t *testing.T) {
				t.Parallel()
				r := d.repo(t)
				h := newHarness(t, r, 120, 36)
				before := r.Git("status", "--porcelain")
				h.startOp(okOp("Fetch"))
				h.keys(seq...)
				if _, ok := h.a.input.(*confirmState); ok {
					t.Fatalf("a key opened a dialog:\n%s", h.screen())
				}
				h.finishAllOps()
				if h.a.input != nil {
					t.Fatalf("input = %T after the keys", h.a.input)
				}

				d.open(h)
				h.wantDialog(d.title)
				h.keys("<CR>")
				if h.a.input != nil {
					t.Errorf("<CR> on the new dialog did not close it: %T", h.a.input)
				}
				h.noOp()
				if got := r.Git("status", "--porcelain"); got != before {
					t.Errorf("a file changed:\n%s", got)
				}
			})
		}
	}
}

// A kept key must not reach a dialog that is open when the keys are delivered.
func TestKeptFocusKeysAreDroppedByAnOpenDialog(t *testing.T) {
	for _, why := range []typedWhy{typedSaving, typedWait, typedReady} {
		for _, seq := range keptFocusSequences {
			t.Run(strings.Join(seq, " "), func(t *testing.T) {
				t.Parallel()
				h := newHarness(t, stageRepo(t), 120, 36)
				h.openBody("f.txt")
				h.keys("<C-x>")
				h.wantDialog("Discard?")
				cs := h.a.input.(*confirmState)
				var msgs []any
				for _, k := range seq {
					msgs = append(msgs, keyMsg(k))
				}
				kept := typedKeys{why: why, view: h.a.top()}
				for _, m := range msgs {
					kept.msgs = append(kept.msgs, m)
				}
				h.pastGrace()
				h.run(h.a.deliverTyped(kept))
				if h.a.input != inputState(cs) {
					t.Fatalf("a kept key closed the dialog: %T", h.a.input)
				}
				h.noOp()
				h.keys("<CR>")
				if h.a.input != nil {
					t.Errorf("the focus moved: <CR> did not cancel (%T)", h.a.input)
				}
				h.noOp()
			})
		}
	}
}
