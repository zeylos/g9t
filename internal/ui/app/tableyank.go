package app

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

func (s *tableScreen) yank(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	if !s.bodyFocused {
		return a.treeYank(s.tr, nil)
	}
	rows := slices.Clone(s.selectedInfos())
	return overlay.Menu{Title: "Yank", Items: s.yankItems()}, func(id string) tea.Cmd { return s.yankRows(a, id, rows) }
}

func (s *tableScreen) yankFocuses() []yankFocus {
	return []yankFocus{{"table", s.yankItems()}, {"file tree", treeYankItems(false)}}
}

func (s *tableScreen) yankItems() []overlay.MenuItem {
	switch s.kind {
	case kindBranches:
		return []overlay.MenuItem{
			{Key: "y", Desc: "branch name", ID: "name"},
			{Key: "h", Desc: "full hash", ID: "hash"},
		}
	case kindTags:
		return []overlay.MenuItem{
			{Key: "y", Desc: "tag name", ID: "name"},
			{Key: "h", Desc: "full hash", ID: "hash"},
		}
	case kindCommits:
		return []overlay.MenuItem{
			{Key: "y", Desc: "short hash", ID: "name"},
			{Key: "h", Desc: "full hash", ID: "hash"},
			{Key: "s", Desc: "subject", ID: "subject"},
			{Key: "m", Desc: "message", ID: "message"},
			{Key: "p", Desc: "patch", ID: "patch"},
		}
	}
	return []overlay.MenuItem{{Key: "y", Desc: "stash name", ID: "name"}}
}

// yankRows acts on the rows that the menu showed: a reload can remove them while the menu is open.
func (s *tableScreen) yankRows(a *Model, id string, rows []*rowInfo) tea.Cmd {
	if id == "message" || id == "patch" {
		return s.yankGit(a, id, rows)
	}
	var lines []string
	for _, r := range rows {
		if r.ref == "" {
			continue
		}
		switch id {
		case "name":
			lines = append(lines, r.name)
		case "hash":
			lines = append(lines, r.hash)
		case "subject":
			lines = append(lines, r.subject)
		}
	}
	if len(lines) == 0 {
		return a.warn("No ref on this row")
	}
	return a.copy(strings.Join(lines, "\n"))
}

// yankGit copies the message or the patch of the commits. Rows are newest first.
func (s *tableScreen) yankGit(a *Model, id string, rows []*rowInfo) tea.Cmd {
	if len(rows) == 0 {
		return nil
	}
	hashes := make([]string, len(rows))
	for i, r := range rows {
		hashes[i] = r.hash
	}
	repo := a.repo
	return load(a, s.key("yank"), func(ctx context.Context) (yankResult, error) {
		if id == "patch" {
			pair := git.Pair{Kind: git.PairCommit, Base: git.Ref(hashes[len(hashes)-1]), Compare: git.Ref(hashes[0])}
			rp, err := repo.Resolve(ctx, pair)
			if err != nil {
				return yankResult{}, err
			}
			out, err := repo.PairPatch(ctx, rp)
			return yankResult{text: out}, err
		}
		parts := make([]string, 0, len(hashes))
		for _, h := range hashes {
			body, err := repo.CommitBody(ctx, h)
			if err != nil {
				return yankResult{}, err
			}
			parts = append(parts, body)
		}
		return yankResult{text: strings.Join(parts, "\n\n")}, nil
	})
}

func (s *tableScreen) wheel(a *Model, pane string, delta int) {
	if pane == paneTree {
		s.tr.Scroll(delta)
		return
	}
	s.tb.Scroll(delta)
	a.queueCmd(s.afterMove(a))
}

func (s *tableScreen) click(a *Model, pane string, y int, double bool) tea.Cmd {
	if pane == paneTree {
		a.setFocusBody(false)
		moved := s.tr.Click(y)
		if double && moved {
			return s.openTreeFile(a)
		}
		return nil
	}
	a.setFocusBody(true)
	if !s.tb.Click(y) {
		return nil
	}
	s.focusAfterLoad = ""
	cmd := s.afterMove(a)
	if double {
		return tea.Batch(cmd, s.open(a))
	}
	return cmd
}
