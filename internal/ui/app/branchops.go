package app

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
)

const (
	keyActPull   = "act.pull"
	keyActSwitch = "act.switch"
	keyActRebase = "act.rebase"
)

func (s *tableScreen) startPull(a *Model) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	return a.readThen(keyActPull, "Pull", func(ctx context.Context) (step, error) {
		branch, err := a.repo.PullCheck(ctx)
		if err != nil {
			return nil, err
		}
		return func(a *Model) tea.Cmd {
			return a.startOp(op{
				label:   "Pull",
				refresh: refreshFull,
				run:     func(ctx context.Context) (string, error) { return a.repo.Pull(ctx, branch) },
				success: func(a *Model, _ string) tea.Cmd { return a.info("Pulled " + branch) },
			})
		}, nil
	})
}

// branchRow returns the branch of the row under the cursor, or a warning.
func (s *tableScreen) branchRow(a *Model) (git.Branch, tea.Cmd) {
	r, ok := s.cursorInfo()
	if !ok {
		return git.Branch{}, a.warn(noRowText(s.kind))
	}
	if r.kind != rowBranch {
		return git.Branch{}, a.warn(r.name + " is not a branch")
	}
	for _, b := range s.data.branches {
		if b.Ref == r.ref {
			return b, nil
		}
	}
	return git.Branch{}, a.warn(noRowText(s.kind))
}

func (s *tableScreen) startSwitch(a *Model) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	b, warn := s.branchRow(a)
	if warn != nil {
		return warn
	}
	return a.readThen(keyActSwitch, "Switch", func(ctx context.Context) (step, error) {
		target, err := a.repo.SwitchCheck(ctx, b)
		if err != nil {
			return nil, err
		}
		return func(a *Model) tea.Cmd {
			return a.startOp(op{
				label:   "Switch",
				refresh: refreshFull,
				run:     func(ctx context.Context) (string, error) { return a.repo.Switch(ctx, b) },
				success: func(a *Model, _ string) tea.Cmd { return a.info("Switched to " + target) },
			})
		}, nil
	})
}

func (s *tableScreen) startRebase(a *Model) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	b, warn := s.branchRow(a)
	if warn != nil {
		return warn
	}
	return a.readThen(keyActRebase, "Rebase", func(ctx context.Context) (step, error) {
		current, err := a.repo.RebaseOntoCheck(ctx, b)
		if err != nil {
			return nil, err
		}
		return func(a *Model) tea.Cmd {
			a.confirmOp("Rebase "+current+" onto "+b.Name+"?", nil, "Rebase", op{
				label:   "Rebase",
				refresh: refreshFull,
				run:     func(ctx context.Context) (string, error) { return a.repo.RebaseOnto(ctx, b, current) },
				success: func(a *Model, _ string) tea.Cmd { return a.info("Rebased " + current + " onto " + b.Name) },
			})
			return nil
		}, nil
	})
}
