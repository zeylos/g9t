package app

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	resetScopeText = "Reset works in the commit table of the current branch (:commits)"
	resetManyText  = "Reset works on one commit"
)

func (s *tableScreen) startResetMixed(a *Model) tea.Cmd {
	if s.kind != kindCommits {
		return nil
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	if !s.data.signs {
		return a.warn(resetScopeText)
	}
	rows := s.selectedInfos()
	if len(rows) == 0 {
		return nil
	}
	if len(rows) > 1 {
		return a.warn(resetManyText)
	}
	hash := rows[0].hash
	repo := a.repo
	return load(a, s.key("reset"), func(ctx context.Context) (git.ResetInfo, error) {
		return repo.ResetCheck(ctx, hash)
	})
}

func (s *tableScreen) onResetCheck(a *Model, m loaded[git.ResetInfo]) tea.Cmd {
	if a.top() != screen(s) {
		return nil
	}
	if a.input != nil {
		return a.cancelledByInput("Reset")
	}
	if m.err != nil {
		return a.warn(refusalText(m.err))
	}
	return s.confirmResetMixed(a, m.value)
}

func (s *tableScreen) confirmResetMixed(a *Model, info git.ResetInfo) tea.Cmd {
	branch := strings.TrimPrefix(info.Branch, "refs/heads/")
	title := "Reset " + plural(len(info.Removed), "commit", "commits") + "?"
	tail := []string{"The changes go to the unstaged changes."}
	if info.Root {
		tail = append(tail, "The branch will have no commit.")
	}
	if info.OnUpstream {
		tail = append(tail, upstreamWarning)
	}
	if info.Dirty {
		tail = append(tail, "Your current changes will mix with the changes of these commits.")
	}
	items := make([]string, len(info.Labels))
	for i, l := range info.Labels {
		items[i] = "  " + text.Clean(l)
	}
	box := overlay.NewConfirmList(a.th, title, []string{"Branch: " + branch}, items, tail, maxListedCommits).WithLabels("Reset", cancelLabel)
	repo := a.repo
	a.confirmOpBox(box, op{
		label:   "Reset",
		refresh: refreshFull,
		run: func(ctx context.Context) (string, error) {
			return repo.ResetRun(ctx, info)
		},
		success: func(a *Model, short string) tea.Cmd {
			s.placeAt = 1
			if short == "" {
				return a.info("Reset " + branch + " to no commit (was " + info.HeadShort + ")")
			}
			return a.info("Reset " + branch + " to " + short)
		},
	})
	return nil
}
