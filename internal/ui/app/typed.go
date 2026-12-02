package app

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/keys"
)

const (
	typedKeyLimit  = 256
	typedByteLimit = 4096

	textTypedDropped = "The typed keys were dropped."
)

type typedWhy int

const (
	typedSaving typedWhy = iota + 1
	typedWait
	typedReady
)

// typedKeys holds the keys that the user types while g9t is in a short busy state that g9t opened itself.
// The keys are delivered in order to the receiver that the busy state leads to, never to another one.
type typedKeys struct {
	why  typedWhy
	msgs []tea.Msg
	size int
	over bool
	cut  bool
	view screen
}

func msgBytes(m tea.Msg) int {
	switch m := m.(type) {
	case tea.KeyPressMsg:
		return max(len(m.Text), 1)
	case tea.PasteMsg:
		return len(m.Content)
	}
	return 1
}

// keep adds a key to the typed keys. A key above the limit is lost, and the user is told when the keys are delivered.
func (a *Model) keep(why typedWhy, m tea.Msg) {
	t := &a.typed
	if len(t.msgs) == 0 && !t.over {
		*t = typedKeys{why: why, view: a.top()}
	}
	if t.cut {
		t.over = true
		return
	}
	n := msgBytes(m)
	if (why == typedWait && t.size+n > typedByteLimit) || (why != typedWait && len(t.msgs) >= typedKeyLimit) {
		t.over = true
		return
	}
	t.msgs = append(t.msgs, m)
	t.size += n
}

// cutTyped ends the kept keys of the wait: a key that is not text is lost, and so are the keys after it.
func (a *Model) cutTyped() {
	t := &a.typed
	if len(t.msgs) == 0 && !t.over {
		*t = typedKeys{why: typedWait, view: a.top()}
	}
	t.over, t.cut = true, true
}

// dropTyped forgets the typed keys. It reports whether there were some.
func (a *Model) dropTyped() bool {
	had := len(a.typed.msgs) > 0 || a.typed.over
	a.typed = typedKeys{}
	return had
}

// noteTyped adds the note about the lost keys to the message that shows now, or shows it alone.
func (a *Model) noteTyped() tea.Cmd {
	if a.msg.text == "" {
		return a.warn(textTypedDropped)
	}
	a.msg.text = joinNote(a.msg.text, textTypedDropped)
	a.msg.kind = chrome.Warning
	return nil
}

// dropTypedNote drops the typed keys and tells the user, when there were some.
func (a *Model) dropTypedNote() tea.Cmd {
	if !a.dropTyped() {
		return nil
	}
	return a.noteTyped()
}

func (a *Model) savingBox() *textBoxState {
	if tb, ok := a.input.(*textBoxState); ok && tb.saving {
		return tb
	}
	return nil
}

func (a *Model) checkWait() *checkWaitState {
	w, _ := a.input.(*checkWaitState)
	return w
}

// reviewNotReady reports whether a review key has nothing to act on yet: the first diff view loads, or the draft file is not read.
func (a *Model) reviewNotReady() bool {
	if d, ok := a.top().(*diffScreen); ok && d.firstLoading {
		return true
	}
	rv := a.rv
	return rv != nil && rv.store != nil && !rv.loaded && rv.err == nil
}

func opensReviewInput(act keys.Action) bool {
	switch act {
	case keys.Comment, keys.EditComment, keys.ResolveComment, keys.DeleteComment, keys.Submit:
		return true
	}
	return false
}

// typedBusy reports whether the state that the typed keys wait for still lasts.
func (a *Model) typedBusy() bool {
	switch a.typed.why {
	case typedSaving:
		return a.savingBox() != nil
	case typedWait:
		return a.checkWait() != nil
	case typedReady:
		return a.top() == a.typed.view && (a.reviewNotReady() || len(a.ahead) > 0)
	}
	return false
}

// replayTyped delivers the typed keys when the busy state ends. It drops them when no receiver can take them.
func (a *Model) replayTyped() tea.Cmd {
	t := a.typed
	if len(t.msgs) == 0 && !t.over {
		return nil
	}
	if a.typedBusy() {
		return nil
	}
	a.typed = typedKeys{}
	cmd := a.deliverTyped(t)
	if t.over {
		return tea.Batch(cmd, a.noteTyped())
	}
	return cmd
}

func (a *Model) deliverTyped(t typedKeys) tea.Cmd {
	if len(t.msgs) == 0 {
		return nil
	}
	var own *textBoxState
	switch in := a.input.(type) {
	case nil:
		if t.why == typedWait || (t.why == typedReady && a.top() != t.view) {
			return a.noteTyped()
		}
	case *textBoxState:
		if t.why != typedWait {
			return a.noteTyped()
		}
		own = in
	default:
		return a.noteTyped()
	}
	a.userAction = true
	a.replaying = true
	defer func() { a.replaying = false }()
	async := a.asyncBusy()
	var cmds []tea.Cmd
	second := false
	for i, m := range t.msgs {
		if second && a.input == nil {
			second = false
		} else {
			var next tea.Msg
			if i+1 < len(t.msgs) {
				next = t.msgs[i+1]
			}
			ok, pair := a.replayOK(t.why, m, next, own)
			if !ok {
				cmds = append(cmds, a.noteTyped())
				break
			}
			second = pair
		}
		expect := a.expectsInput(m)
		before := a.input
		cmds = append(cmds, a.deliverOne(m))
		if tb, ok := a.input.(*textBoxState); ok && a.input != before {
			own = tb
		}
		if i+1 == len(t.msgs) || a.checkWait() != nil {
			continue
		}
		if (expect && a.input == nil) || (!async && a.asyncBusy()) {
			a.dropTyped()
			cmds = append(cmds, a.noteTyped())
			break
		}
	}
	return tea.Batch(cmds...)
}

// replayOK reports whether a kept key can go to the open input state; pair is true when next completes a two-key sequence.
func (a *Model) replayOK(why typedWhy, m, next tea.Msg, own *textBoxState) (ok, pair bool) {
	switch in := a.input.(type) {
	case nil:
		if why != typedSaving {
			return !a.viewsKey(m), false
		}
		return a.replayAction(m, next)
	case *menuState:
		k, isKey := m.(tea.KeyPressMsg)
		if !isKey || !in.submit {
			return false, false
		}
		id, found := in.menu.Lookup(keys.Name(k))
		return found && (id == "comment" || id == "approve" || id == "changes"), false
	case *textBoxState:
		return in == own && textKey(m), false
	case *checkWaitState:
		return true, false
	}
	return false, false
}

// replayAction reports whether the key, or the sequence of the key and next, is an allowed replay action.
func (a *Model) replayAction(m, next tea.Msg) (ok, pair bool) {
	k, isKey := m.(tea.KeyPressMsg)
	if !isKey {
		return false, false
	}
	name := keys.Name(k)
	if name == "y" || name == "n" {
		return false, false
	}
	ctxs := a.keyContexts()
	act, prefix := a.matcher.Lookup(ctxs, name)
	if !prefix {
		if act == keys.Submit && next != nil && !submitVerdictKey(next) {
			return false, false
		}
		return replayable(act), false
	}
	nk, isKey := next.(tea.KeyPressMsg)
	if !isKey {
		return false, false
	}
	act, _ = a.matcher.Lookup(ctxs, name, keys.Name(nk))
	return replayable(act), true
}

// viewsKey reports whether the key opens the views table or switches the changes view. A replay never does it.
func (a *Model) viewsKey(m tea.Msg) bool {
	k, ok := m.(tea.KeyPressMsg)
	if !ok {
		return false
	}
	switch a.actionOf(keys.Name(k)) {
	case keys.Views, keys.ShowUnstaged, keys.ShowStaged:
		return true
	}
	return false
}

func submitVerdictKey(m tea.Msg) bool {
	k, ok := m.(tea.KeyPressMsg)
	if !ok {
		return false
	}
	switch keys.Name(k) {
	case "c", "p", "x":
		return true
	}
	return false
}

func replayable(act keys.Action) bool {
	switch act {
	case keys.NextMatch, keys.PreviousMatch, keys.CollapseOrParent, keys.ToggleDirectory,
		keys.Comment, keys.EditComment, keys.Submit:
		return true
	}
	return isMotion(act)
}

func (a *Model) keyContexts() []keys.Context {
	var ctxs []keys.Context
	if s := a.top(); s != nil {
		ctxs = s.contexts(a)
	}
	return append(ctxs, keys.Motion, keys.Global)
}

// actionOf returns the action that a single key runs on the top screen, or an empty action.
func (a *Model) actionOf(name string) keys.Action {
	var ctxs []keys.Context
	if s := a.top(); s != nil {
		ctxs = s.contexts(a)
	}
	for _, c := range append(ctxs, keys.Motion, keys.Global) {
		for _, b := range a.matcher.Bindings(c) {
			if slices.Contains(b.Keys, name) {
				return b.Action
			}
		}
	}
	return ""
}

// textKey reports whether the message is printable text or an editing key.
func textKey(m tea.Msg) bool {
	switch m := m.(type) {
	case tea.PasteMsg:
		return true
	case tea.KeyPressMsg:
		switch keys.Name(m) {
		case "<CR>", "<BS>", "<Del>", "<Left>", "<Right>", "<Up>", "<Down>", "<Home>", "<End>", "<Space>":
			return true
		}
		return m.Text != "" && m.Mod&(tea.ModCtrl|tea.ModAlt) == 0
	}
	return false
}

// asyncBusy reports whether a write action, a diff open, or a table open runs.
func (a *Model) asyncBusy() bool {
	_, table := a.inflight[keyTableOpen]
	return a.opBusy() || a.opening != nil || table
}

func (a *Model) deliverOne(m tea.Msg) tea.Cmd {
	switch m := m.(type) {
	case tea.KeyPressMsg:
		return a.key(m)
	case tea.PasteMsg:
		if a.input != nil {
			return a.input.update(a, m)
		}
	}
	return nil
}

// expectsInput reports whether the key asks for an input state that the user types into next: a review key of the view, or a verdict key of the submit menu.
func (a *Model) expectsInput(m tea.Msg) bool {
	k, ok := m.(tea.KeyPressMsg)
	if !ok {
		return false
	}
	name := keys.Name(k)
	if ms, ok := a.input.(*menuState); ok {
		id, found := ms.menu.Lookup(name)
		return found && (id == "comment" || id == "approve" || id == "changes")
	}
	if a.input != nil {
		return false
	}
	switch a.actionOf(name) {
	case keys.Comment, keys.EditComment, keys.Submit:
		return true
	}
	return false
}

// checkWaitState is the input state of a short wait that g9t opened: it keeps the typed keys for the box that opens next.
type checkWaitState struct{}

func (s *checkWaitState) update(a *Model, msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		if n := keys.Name(m); n == "<Esc>" || n == "<C-c>" {
			return a.cancelCheck()
		}
		if !textKey(m) {
			a.cutTyped()
			return nil
		}
		a.keep(typedWait, m)
	case tea.PasteMsg:
		a.keep(typedWait, m)
	}
	return nil
}

func (a *Model) cancelCheck() tea.Cmd {
	a.invalidate(keyPrViewer)
	a.closeInput()
	a.clearStatus(textChecking)
	msg := "The login check was cancelled."
	if a.dropTyped() {
		msg = joinNote(msg, textTypedDropped)
	}
	return a.info(msg)
}
