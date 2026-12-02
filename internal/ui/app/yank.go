package app

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/tree"
)

const (
	nothingToCopy   = "Nothing to copy"
	reviewNotLoaded = "The review is not loaded yet"
)

// yankFocus is the yank entries of one pane or card of a view, for the help view.
type yankFocus struct {
	name  string
	items []overlay.MenuItem
}

// yankFocuser is an optional method of a screen: the yank entries of each focus, taken from the same lists as the real menus.
type yankFocuser interface {
	yankFocuses() []yankFocus
}

// yanker is an optional method of a screen: the yank menu of the pane that has focus.
type yanker interface {
	yank(a *Model) (overlay.Menu, func(id string) tea.Cmd)
}

func (a *Model) openYank() tea.Cmd {
	y, ok := a.top().(yanker)
	if !ok {
		return a.warn("Nothing to yank here")
	}
	menu, pick := a.withReviewURL(y.yank(a))
	if len(menu.Items) == 0 {
		return a.warn("Nothing to yank here")
	}
	a.openMenu(menu, pick)
	return nil
}

// withReviewURL adds the entry u to the yank menu of a pull request view that has a sent review with a URL.
func (a *Model) withReviewURL(menu overlay.Menu, pick func(id string) tea.Cmd) (overlay.Menu, func(id string) tea.Cmd) {
	pc := a.stackPR()
	switch a.top().(type) {
	case *diffScreen, *reviewScreen:
	default:
		return menu, pick
	}
	if pc == nil {
		return menu, pick
	}
	url := a.fg.reviewURL(pc.target)
	if url == "" {
		return menu, pick
	}
	if menu.Title == "" {
		menu.Title = "Yank"
	}
	menu.Items = append(slices.Clone(menu.Items), overlay.MenuItem{Key: "u", Desc: "URL of the last sent review", ID: "review-url"})
	return menu, func(id string) tea.Cmd {
		if id == "review-url" {
			return a.copy(text.Clean(url))
		}
		if pick == nil {
			return nil
		}
		return pick(id)
	}
}

func (a *Model) fileRef(path string) string { return diff.Reference(a.cfg.Copy, path, 0, 0) }

// treeYank is the yank menu of a file tree. patch adds the entry p; it gets the files that the entry covers.
func (a *Model) treeYank(tr *tree.Model, patch func(paths []string) tea.Cmd) (overlay.Menu, func(id string) tea.Cmd) {
	cursor, isDir, ok := tr.CursorPath()
	if !ok {
		return overlay.Menu{}, nil
	}
	paths := []string{cursor}
	selected := tr.HasSelection()
	if selected {
		paths = tr.Selected()
	}
	return overlay.Menu{Title: "Yank", Items: treeYankItems(patch != nil)}, func(id string) tea.Cmd {
		switch id {
		case "path":
			if len(paths) == 0 {
				return a.warn(nothingToCopy)
			}
			refs := make([]string, len(paths))
			for i, p := range paths {
				refs[i] = a.fileRef(p)
			}
			return a.copy(strings.Join(refs, "\n"))
		case "patch":
			if isDir && !selected {
				return a.warn("No patch of a directory")
			}
			return patch(paths)
		}
		return nil
	}
}

func treeYankItems(withPatch bool) []overlay.MenuItem {
	items := []overlay.MenuItem{
		{Key: "y", Desc: "path", ID: "path"},
		{Key: "f", Desc: "file path", ID: "path"},
	}
	if withPatch {
		items = append(items, overlay.MenuItem{Key: "p", Desc: "patch", ID: "patch"})
	}
	return items
}

func textYankItems() []overlay.MenuItem {
	return []overlay.MenuItem{{Key: "y", Desc: "all text", ID: "text"}}
}

func (s *textScreen) yankFocuses() []yankFocus {
	return []yankFocus{{"text view", textYankItems()}}
}

func (s *textScreen) yank(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	menu := overlay.Menu{Title: "Yank", Items: textYankItems()}
	return menu, func(id string) tea.Cmd {
		if id != "text" {
			return nil
		}
		return a.copy(s.tv.Text())
	}
}

func countLines(s string) int {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return 1
	}
	return strings.Count(s, "\n") + 1
}
