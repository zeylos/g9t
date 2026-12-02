package app

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

const keyRefNames = "refs.names"

// refreshReason tells a screen what changed, so that it reloads only what the change touches.
type refreshReason int

const (
	// refreshStatus: the working tree or the index changed.
	refreshStatus refreshReason = iota + 1
	// refreshRefs: a ref, HEAD or the stash changed.
	refreshRefs
	// refreshFull: the user asked, or the terminal got the focus.
	refreshFull
	// refreshManual: the user pressed the refresh key. Only a view that costs a request to a forge waits for it.
	refreshManual
)

type (
	statusTick   struct{ gen int }
	refsTick     struct{ gen int }
	statusPolled struct {
		gen int
		sig string
		err error
	}
	refsPolled struct {
		gen  int
		snap string
		err  error
	}
)

func (a *Model) stopPoll() {
	a.pollGen++
	if a.pollCancel != nil {
		a.pollCancel()
		a.pollCancel = nil
	}
	a.statusBusy, a.refsBusy = false, false
}

// startPoll begins a new poll generation. A result of an older generation is dropped, and its git calls stop.
func (a *Model) startPoll() tea.Cmd {
	a.stopPoll()
	ctx, cancel := context.WithCancel(context.Background())
	a.pollCancel = cancel
	a.pollCtx = ctx
	var cmds []tea.Cmd
	if a.cfg.Refresh.StatusInterval > 0 {
		cmds = append(cmds, a.onStatusTick(statusTick{gen: a.pollGen}))
	}
	if a.cfg.Refresh.RefsInterval > 0 {
		cmds = append(cmds, a.onRefsTick(refsTick{gen: a.pollGen}))
	}
	return tea.Batch(cmds...)
}

func (a *Model) onStatusTick(m statusTick) tea.Cmd {
	if m.gen != a.pollGen || !a.focused {
		return nil
	}
	a.refreshAges()
	if a.statusBusy {
		return nil
	}
	a.statusBusy = true
	a.traceKey("poll.status")
	gen, parent := m.gen, a.pollCtx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, loadTimeout)
		defer cancel()
		sig, err := a.repo.StatusSignature(ctx)
		return statusPolled{gen: gen, sig: sig, err: err}
	}
}

func (a *Model) refreshAges() {
	for _, f := range a.stack {
		if s, ok := f.scr.(*diffScreen); ok {
			s.refreshAges()
		}
	}
}

func (a *Model) onRefsTick(m refsTick) tea.Cmd {
	if m.gen != a.pollGen || !a.focused || a.refsBusy {
		return nil
	}
	a.refsBusy = true
	a.traceKey("poll.refs")
	gen, parent := m.gen, a.pollCtx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, loadTimeout)
		defer cancel()
		snap, err := a.repo.RefSnapshot(ctx)
		return refsPolled{gen: gen, snap: snap, err: err}
	}
}

func (a *Model) onStatusPolled(m statusPolled) tea.Cmd {
	if m.gen != a.pollGen {
		return nil
	}
	a.statusBusy = false
	var cmds []tea.Cmd
	changed := false
	if m.err == nil {
		changed = a.lastStatus != "" && m.sig != a.lastStatus
		a.lastStatus = m.sig
	}
	if changed {
		cmds = append(cmds, a.refreshAll(refreshStatus))
		if a.cfg.Refresh.RefsInterval <= 0 {
			cmds = append(cmds, a.loadUpstream())
		}
	} else {
		cmds = append(cmds, a.reviewCheck())
	}
	if d := a.cfg.Refresh.StatusInterval; d > 0 {
		cmds = append(cmds, a.after(d, statusTick{gen: m.gen}))
	}
	return tea.Batch(cmds...)
}

func (a *Model) onRefsPolled(m refsPolled) tea.Cmd {
	if m.gen != a.pollGen {
		return nil
	}
	a.refsBusy = false
	var cmds []tea.Cmd
	if m.err == nil {
		changed := a.lastRefs != "" && m.snap != a.lastRefs
		a.lastRefs = m.snap
		if changed {
			cmds = append(cmds, a.refreshAll(refreshRefs))
		}
	}
	if d := a.cfg.Refresh.RefsInterval; d > 0 {
		cmds = append(cmds, a.after(d, refsTick{gen: m.gen}))
	}
	return tea.Batch(cmds...)
}
