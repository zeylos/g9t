package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
)

const (
	showChangesText = "<1> and <2> work in the views of the unstaged and the staged changes (:diff)"
	commitViewText  = "Commit works in the views of the unstaged and the staged changes (:diff)"
)

var changeTabs = [2]string{"Unstaged - 1", "Staged - 2"}

// inChangesView reports whether the view on top is the unstaged view or the staged view.
func (a *Model) inChangesView() bool {
	s, ok := a.top().(*diffScreen)
	return ok && (s.inUnstagedView() || s.inStagedView())
}

// showChanges replaces the top view with the other list of changes. The old view stays until the new one is resolved.
func (a *Model) showChanges(act keys.Action) tea.Cmd {
	if !a.inChangesView() {
		return a.warn(showChangesText)
	}
	s := a.top().(*diffScreen)
	toStaged := act == keys.ShowStaged
	if toStaged == s.inStagedView() {
		return nil
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	pair := sidesPair(git.Index(), git.Worktree())
	if toStaged {
		pair = sidesPair(git.Ref("HEAD"), git.Index())
	}
	var want *diffWant
	if path := s.pathToCarry(); path != "" {
		want = &diffWant{path: path}
	}
	cmd := a.showDiffAt(pair, "", "", modeReplace, want)
	a.opening.headBase = toStaged
	a.opening.from = s
	return cmd
}

// pathToCarry is the file that the other view opens first: the file under the tree cursor in the tree, else the open file.
func (s *diffScreen) pathToCarry() string {
	if !s.bodyFocused {
		if path, isDir, ok := s.tr.CursorPath(); ok && !isDir {
			return path
		}
		return ""
	}
	if s.hasFile {
		return s.path
	}
	return ""
}
