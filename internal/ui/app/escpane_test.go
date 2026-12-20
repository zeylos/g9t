package app

import "testing"

// <Esc> never changes the pane of the view that it lands on: a view that the user left with the tree focused comes back with the tree focused, and a new view opens on the body.
func TestEscNeverChangesThePane(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	if !h.a.bodyFocus() {
		t.Fatal("a pull request view must open with the body focused")
	}
	h.keys("<Tab>")
	if h.a.bodyFocus() {
		t.Fatal("<Tab> must focus the tree")
	}
	for _, open := range [][]string{{"?"}, {"<C-s>"}, {"y"}, {":"}, {"/"}} {
		h.keys(open...)
		h.keys("<Esc>")
		if open[0] == "?" {
			h.keys("<Esc>")
		}
		if h.a.top().name() != "diff" || h.a.bodyFocus() {
			t.Fatalf("after %v and <Esc>: %s body=%v", open, h.a.top().name(), h.a.bodyFocus())
		}
	}
	h.keys("<Esc>")
	if h.a.top().name() != "pr" {
		t.Fatalf("top = %s", h.a.top().name())
	}
	h.keys("<CR>")
	h.finishOps()
	if h.a.top().name() != "diff" || !h.a.bodyFocus() {
		t.Fatalf("the new pull request view must open on the body: %s body=%v", h.a.top().name(), h.a.bodyFocus())
	}
	h.command("review")
	if !h.a.bodyFocus() {
		t.Error("the review table must open on the body")
	}
	h.keys("<Esc>")
	if !h.a.bodyFocus() {
		t.Error("<Esc> in the review table changed the pane")
	}
}
