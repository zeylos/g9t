package app

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

const keyActRebaseI = "act.rebasei"

const interactiveRebaseScope = "Rebase -i works in the commit table of the current branch (:commits)"

type interactiveRebaseDone struct {
	era     uint64
	err     error
	stopped bool
}

func (s *tableScreen) startInteractiveRebase(a *Model) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	if !s.data.signs {
		return a.warn(interactiveRebaseScope)
	}
	rows := s.selectedInfos()
	if len(rows) == 0 {
		return nil
	}
	oldest := rows[len(rows)-1]
	if oldest.kind != rowCommit {
		return nil
	}
	return a.readThen(keyActRebaseI, "Rebase -i", func(ctx context.Context) (step, error) {
		args, err := a.repo.InteractiveRebaseArgs(ctx, oldest.hash)
		if errors.Is(err, git.ErrUnknownCommit) {
			return nil, stepRefusal("The commit is unknown")
		}
		if err != nil {
			return nil, err
		}
		return func(a *Model) tea.Cmd {
			if a.top() != screen(s) {
				return nil
			}
			if a.opBusy() {
				return a.warn(opBusyText)
			}
			repo := a.repo
			c := rawGitCommand(a.shell, "git", repo.Root(), strings.Join(args, " "), git.TerminalEnv(), nil)
			a.execBusy = true
			era := a.seqFloor
			return a.exec(c, func(err error) tea.Msg {
				return interactiveRebaseDone{era: era, err: err, stopped: repo.RebaseInProgress()}
			})
		}, nil
	})
}

func (a *Model) onInteractiveRebaseDone(m interactiveRebaseDone) tea.Cmd {
	if m.era != a.seqFloor {
		return nil
	}
	a.execBusy = false
	var msg tea.Cmd
	switch {
	case m.stopped:
		msg = a.warn("The rebase stopped. Run !!rebase --continue or !!rebase --abort")
	case m.err != nil:
		_, result := rawResult(m.err, false)
		msg = a.warn("git rebase -i: " + result)
	default:
		msg = a.setMessage(chrome.Info, "The interactive rebase is complete")
	}
	return tea.Batch(msg, a.refreshAll(refreshFull), a.startPoll())
}
