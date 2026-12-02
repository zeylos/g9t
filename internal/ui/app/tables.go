package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
)

const (
	keyTableOpen = "table.open"

	kindBranches = "branches"
	kindTags     = "tags"
	kindCommits  = "commits"
	kindStash    = "stash"

	commitPage = 100
)

// tableMark is the row that the user marked with `b`. It belongs to the application, so it stays when the table changes.
type tableMark struct{ id, ref, label string }

func (m tableMark) set() bool { return m.id != "" }

type tableState struct {
	mark    tableMark
	openGen int
}

type tableOpen struct{ kind, ref, label string }

// takeDeferred returns the commands that code without a return value (back, wheel) queued.
func (a *Model) takeDeferred() tea.Cmd {
	if len(a.deferred) == 0 {
		return nil
	}
	cmd := tea.Batch(a.deferred...)
	a.deferred = nil
	return cmd
}

func (a *Model) queueCmd(cmd tea.Cmd) {
	if cmd != nil {
		a.deferred = append(a.deferred, cmd)
	}
}

func (a *Model) openTable(kind string, args []string) tea.Cmd {
	if kind != kindCommits || len(args) == 0 || args[0] == "HEAD" {
		return a.reset(newTableScreen(a, kind, "", ""))
	}
	ref := args[0]
	if _, pending := a.inflight[keyTableOpen]; pending || a.opening != nil {
		a.clearAhead()
	}
	a.tables.openGen = a.stackGen
	return load(a, keyTableOpen, func(ctx context.Context) (tableOpen, error) {
		if _, err := a.repo.ResolveRef(ctx, ref); err != nil {
			return tableOpen{}, err
		}
		return tableOpen{kind: kind, ref: ref, label: ref}, nil
	})
}

func (a *Model) onTableOpen(m loaded[tableOpen]) tea.Cmd {
	if !a.current(m.key, m.seq) {
		return nil
	}
	if a.tables.openGen != a.stackGen || a.stackLocked() {
		a.clearFutureAhead()
		return nil
	}
	var nf *git.RefNotFoundError
	switch {
	case errors.As(m.err, &nf):
		a.clearAhead()
		return a.warn("Not found: " + shortRef(nf.Name))
	case m.err != nil:
		a.clearAhead()
		return a.fail("Commits", m.err)
	}
	s := newTableScreen(a, m.value.kind, m.value.ref, m.value.label)
	cmd := a.reset(s)
	a.adopt(s)
	return cmd
}

// setMark changes the mark and starts the previews that the new mark changes.
func (a *Model) setMark(m tableMark) tea.Cmd {
	a.tables.mark = m
	var cmds []tea.Cmd
	for _, f := range a.stack {
		if s, ok := f.scr.(*tableScreen); ok {
			s.tb.SetMarked(m.id)
			cmds = append(cmds, s.syncPreview(a, false))
		}
	}
	return tea.Batch(cmds...)
}

func shortRef(name string) string {
	for _, p := range []string{"refs/heads/", "refs/remotes/", "refs/tags/"} {
		if s, ok := strings.CutPrefix(name, p); ok {
			return s
		}
	}
	return name
}

func age(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	const day = 24 * 60 * 60
	secs := max(int64(now.Sub(t)/time.Second), 0)
	switch {
	case secs < 60:
		return itoa(secs) + "s"
	case secs < 3600:
		return itoa(secs/60) + "m"
	case secs < day:
		return itoa(secs/3600) + "h"
	case secs < 14*day:
		return itoa(secs/day) + "d"
	case secs < 365*day:
		return itoa(secs/(7*day)) + "w"
	}
	return itoa(secs/(365*day)) + "y"
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
