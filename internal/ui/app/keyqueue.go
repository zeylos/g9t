package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/keys"
)

const (
	keyQueueLimit   = 64
	viewLoadingText = "The view is loading."
	keysDroppedText = "The next keys were dropped."
	tooSmallDialog  = "The terminal is too small for this dialog."
)

// stale reports whether the view still waits for the refresh that follows a stage, unstage or discard action.
func (s *diffScreen) stale(a *Model) bool {
	if !s.settling {
		return false
	}
	if a.op != nil || s.refreshing || s.fileBusy || s.dirty {
		return true
	}
	s.settling = false
	return false
}

func queueable(act keys.Action) bool {
	if isMotion(act) {
		return true
	}
	switch act {
	case keys.Stage, keys.Unstage, keys.StageBack, keys.UnstageBack, keys.Select, keys.SwitchPane, keys.ToggleContext, keys.ToggleWrap,
		keys.NextMatch, keys.PreviousMatch, keys.NextComment, keys.PreviousComment:
		return true
	}
	return false
}

// readsView reports whether the action reads the state of the diff view that a refresh is about to replace.
func readsView(act keys.Action) bool {
	switch act {
	case keys.Discard, keys.Open, keys.Yank, keys.Comment, keys.EditComment, keys.ResolveComment, keys.DeleteComment,
		keys.ShowUnstaged, keys.ShowStaged:
		return true
	}
	return false
}

func (a *Model) clearKeys() { a.kq, a.kqFor, a.kqPath, a.kqBody, a.kqFull = nil, nil, "", false, false }

// noteDrop adds the dropped-keys note to the message that shows now, or shows it alone.
// While an action runs, the note comes back with the message that ends the action.
func (a *Model) noteDrop() tea.Cmd {
	a.noteDue = a.op != nil
	switch {
	case a.msg.text == "":
		return a.warn(keysDroppedText)
	case strings.HasSuffix(a.msg.text, keysDroppedText):
	default:
		a.msg.text = joinNote(a.msg.text, keysDroppedText)
		a.msg.kind = chrome.Warning
	}
	return nil
}

// dropKeys clears the queue. It returns the command that shows the note when keys were waiting.
func (a *Model) dropKeys() tea.Cmd {
	if len(a.kq) == 0 && !a.kqFull {
		return nil
	}
	a.clearKeys()
	return a.noteDrop()
}

// staleView returns the diff view on top when it waits for its refresh.
func (a *Model) staleView() *diffScreen {
	if s, ok := a.top().(*diffScreen); ok && a.input == nil && s.stale(a) {
		return s
	}
	return nil
}

// queueKey keeps a view key until the refresh of the last action has landed. It returns false when the key must run now.
// The key after the 64th drops the whole queue, and the keys that follow are lost until the view is ready.
func (a *Model) queueKey(act keys.Action) (tea.Cmd, bool) {
	s := a.staleView()
	if s == nil {
		a.kqFull = false
		return nil, false
	}
	if !queueable(act) {
		return nil, false
	}
	if a.kqFor != s {
		a.clearKeys()
	}
	if a.kqFull {
		return a.noteDrop(), true
	}
	if len(a.kq) == 0 {
		a.kqFor, a.kqPath, a.kqBody = s, s.path, s.bodyFocused
	}
	if len(a.kq) >= keyQueueLimit {
		a.clearKeys()
		a.kqFor, a.kqFull = s, true
		return a.noteDrop(), true
	}
	a.kq = append(a.kq, act)
	return nil, true
}

// shown reports whether the view still shows what the queue was made for. In the tree the next file changes after each action by design, so only the pane counts there.
func (a *Model) shown(s *diffScreen) bool {
	return s.bodyFocused == a.kqBody && (!s.bodyFocused || s.path == a.kqPath)
}

// guardKey refuses a key that would act on a view that is not ready.
func (a *Model) guardKey(act keys.Action) (tea.Cmd, bool) {
	switch act {
	case keys.Stage, keys.Unstage, keys.StageBack, keys.UnstageBack, keys.Discard, keys.Reword, keys.ResetAuthors, keys.ResetMixed, keys.RebaseInteractive, keys.DropStash, keys.DeleteBranch, keys.Pull, keys.SwitchBranch, keys.RebaseBranch, keys.DeleteTag, keys.RemoveRemote,
		keys.ShowUnstaged, keys.ShowStaged:
		if _, loading := a.waiting(); loading || len(a.ahead) > 0 {
			return a.warn(viewLoadingText), true
		}
	}
	if readsView(act) && a.staleView() != nil {
		if a.opBusy() {
			return a.warn(opBusyText), true
		}
		return a.warn(viewLoadingText), true
	}
	return nil, false
}

// droppedNote clears the key queue. It returns the sentence that tells the user about the lost keys.
func (a *Model) droppedNote() string {
	if len(a.kq) == 0 {
		return ""
	}
	a.clearKeys()
	return keysDroppedText
}

// replayKeys runs the kept keys in order once the view shows the new state. A key that starts an action makes the rest wait again.
// A key that starts the load of another file, or that switches the pane, ends the replay and drops the rest.
func (a *Model) replayKeys() tea.Cmd {
	if len(a.kq) == 0 && !a.kqFull {
		return nil
	}
	s := a.kqFor
	if s == nil || !a.inStack(s) || a.top() != screen(s) || a.input != nil {
		return a.dropKeys()
	}
	if s.stale(a) {
		return nil
	}
	if len(a.kq) == 0 {
		a.clearKeys()
		return nil
	}
	if !a.shown(s) {
		return a.dropKeys()
	}
	acts := a.kq
	a.clearKeys()
	cmds := make([]tea.Cmd, 0, len(acts)+1)
	for i, act := range acts {
		cmds = append(cmds, a.replayAct(s, act))
		rest := acts[i+1:]
		if len(rest) == 0 {
			break
		}
		if act == keys.SwitchPane || a.top() != screen(s) || a.input != nil || (s.fileBusy && !s.settling) {
			cmds = append(cmds, a.noteDrop())
			break
		}
		if s.stale(a) {
			a.kq, a.kqFor, a.kqPath, a.kqBody = rest, s, s.path, s.bodyFocused
			break
		}
	}
	return tea.Batch(cmds...)
}

func (a *Model) replayAct(s *diffScreen, act keys.Action) tea.Cmd {
	if act == keys.SwitchPane {
		if a.treeFocusable() {
			a.setFocusBody(!a.bodyFocus())
		}
		return nil
	}
	_, cmd := s.handle(a, act)
	return cmd
}
