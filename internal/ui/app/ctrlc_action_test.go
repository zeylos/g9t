package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

// <C-c> in any input state while an action runs must not quit and must not stop the action without a question.
func TestCtrlCWhileActionRuns(t *testing.T) {
	states := map[string][]string{
		"none":        nil,
		"comment box": {"c", "Hi"},
		"prompt":      {":"},
		"git prompt":  {"!"},
		"search":      {"/"},
		"menu":        {"<C-s>"},
	}
	for name, open := range states {
		t.Run(name, func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			h := e.openSubmit(t)
			h.goLine(diff.Added, "TWO")
			for _, k := range open {
				if k == "Hi" {
					h.typeText(k)
					continue
				}
				h.keys(k)
			}
			cancelled := false
			h.a.op = &opRun{seq: 99, op: op{label: "Push"}, cancel: func() { cancelled = true }, done: make(chan struct{})}
			h.keys("<C-c>")
			if h.quitRequested() || cancelled {
				t.Errorf("quit=%v cancelled=%v after <C-c>", h.quitRequested(), cancelled)
			}
			h.keys("<C-c>")
			if h.quitRequested() || cancelled {
				t.Errorf("quit=%v cancelled=%v after a second <C-c>", h.quitRequested(), cancelled)
			}
		})
	}
}
