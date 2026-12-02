package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
)

const aheadLimit = 64

// firstLoader is an optional method of a screen: true while the screen waits for its first data.
type firstLoader interface{ firstPending() bool }

func isMotion(act keys.Action) bool {
	switch act {
	case keys.Up, keys.Down, keys.Top, keys.Bottom,
		keys.HalfPageUp, keys.HalfPageDown, keys.PageUp, keys.PageDown,
		keys.NextHunk, keys.PreviousHunk, keys.NextFile, keys.PreviousFile:
		return true
	}
	return false
}

// waiting reports whether a view is loading for the first time. The screen is nil when the view is not on the stack yet.
// A push open does not count: the keys keep their effect on the screen that stays on the stack.
func (a *Model) waiting() (screen, bool) {
	if a.resetOpenFor() || a.tableOpenFor() || a.switchOpenFor() {
		return nil, true
	}
	if s := a.top(); s != nil {
		if p, ok := s.(firstLoader); ok && p.firstPending() {
			return s, true
		}
	}
	return nil, false
}

// resetOpenFor reports whether a pending reset open will replace the view that the user looks at.
// The start open also counts when only the placeholder is left in the stack.
func (a *Model) resetOpenFor() bool {
	o := a.opening
	if o == nil || o.mode != modeReset {
		return false
	}
	return o.gen == a.stackGen || (len(a.stack) == 1 && a.placeholderBelow())
}

// switchOpenFor reports whether a pending switch of the changes view will replace the view that the user looks at.
func (a *Model) switchOpenFor() bool {
	o := a.opening
	return o != nil && o.mode == modeReplace && o.gen == a.stackGen
}

func (a *Model) tableOpenFor() bool {
	_, ok := a.inflight[keyTableOpen]
	return ok && a.tables.openGen == a.stackGen
}

// futureContexts are the contexts of the diff view that a pending open will show. They give the keys of the new view a meaning before it exists.
func (a *Model) futureContexts() []keys.Context {
	if a.resetOpenFor() {
		return []keys.Context{keys.DiffBody}
	}
	return nil
}

func (a *Model) knows(act keys.Action, ctxs []keys.Context) bool {
	for _, c := range ctxs {
		for _, b := range a.matcher.Bindings(c) {
			if b.Action == act {
				return true
			}
		}
	}
	return false
}

// keptAhead reports whether the action is kept for a view that loads, with the motions and in their order.
// The keys w and z change the rows of the view, so a motion that follows them must see their effect.
func keptAhead(act keys.Action) bool {
	return isMotion(act) || act == keys.ToggleWrap || act == keys.ToggleContext
}

// typeAhead keeps a motion action, or the key w or z, for the view that loads. It returns false when the action must run now.
func (a *Model) typeAhead(act keys.Action) bool {
	if !keptAhead(act) {
		return false
	}
	target, ok := a.waiting()
	if !ok {
		return false
	}
	if len(a.ahead) > 0 && a.aheadFor != target {
		a.ahead = nil
	}
	a.aheadFor = target
	if len(a.ahead) < aheadLimit {
		a.ahead = append(a.ahead, act)
	}
	return true
}

func (a *Model) clearAhead() { a.ahead, a.aheadFor = nil, nil }

// clearFutureAhead drops the kept actions of a view that no open will produce now.
func (a *Model) clearFutureAhead() {
	if a.aheadFor == nil && !a.resetOpenFor() && !a.tableOpenFor() {
		a.clearAhead()
	}
}

// adopt gives the kept actions to the screen that the open produced.
func (a *Model) adopt(s screen) {
	if len(a.ahead) > 0 && a.aheadFor == nil {
		a.aheadFor = s
	}
}

// fileLoader is an optional method of a screen: true while the screen loads a file after an action. The next kept action must wait for it.
type fileLoader interface{ loadingFile() bool }

// replayAhead runs the kept actions in order when the screen has its data.
func (a *Model) replayAhead() tea.Cmd {
	if len(a.ahead) == 0 || a.aheadFor == nil {
		return nil
	}
	s := a.aheadFor
	if !a.inStack(s) {
		a.clearAhead()
		return nil
	}
	if p, ok := s.(firstLoader); ok && p.firstPending() {
		return nil
	}
	if a.top() != s || a.input != nil {
		a.clearAhead()
		return nil
	}
	fl, _ := s.(fileLoader)
	if fl != nil && fl.loadingFile() {
		return nil
	}
	acts := a.ahead
	a.clearAhead()
	cmds := make([]tea.Cmd, 0, len(acts))
	for i, act := range acts {
		_, cmd := s.handle(a, act)
		cmds = append(cmds, cmd)
		if fl != nil && fl.loadingFile() && i+1 < len(acts) {
			a.ahead, a.aheadFor = acts[i+1:], s
			break
		}
	}
	return tea.Batch(cmds...)
}
