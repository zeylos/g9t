package app

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

const keyYankPatch = "yank.patch"

type patchResult struct {
	text   string
	reason string
}

func (a *Model) copyPrompt(id string) tea.Cmd {
	prompt, ok := a.commentPrompt(id)
	if !ok {
		if a.rv != nil && !a.rv.headOK {
			return a.warn(reviewNotLoaded)
		}
		return a.warn("No comment to copy")
	}
	return a.copy(prompt)
}

func (s *diffScreen) yank(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	if a.bodyFocus() {
		return s.yankBody(a)
	}
	return s.yankTree(a)
}

func cardYankItems() []overlay.MenuItem {
	return []overlay.MenuItem{
		{Key: "t", Desc: "comment as prompt", ID: "prompt"},
		{Key: "f", Desc: "file path", ID: "file"},
	}
}

func lineYankItems() []overlay.MenuItem {
	return []overlay.MenuItem{
		{Key: "y", Desc: "text", ID: "text"},
		{Key: "r", Desc: "reference", ID: "reference"},
		{Key: "p", Desc: "patch", ID: "patch"},
		{Key: "f", Desc: "file path", ID: "file"},
	}
}

func (s *diffScreen) yankFocuses() []yankFocus {
	return []yankFocus{
		{"diff body", lineYankItems()},
		{"comment card", cardYankItems()},
		{"thread card", threadYankItems()},
		{"file tree", treeYankItems(true)},
	}
}

func (s *diffScreen) yankBody(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	none := overlay.Menu{}
	if !s.hasFile {
		return none, nil
	}
	file, path, merged := s.dv.File(), s.path, s.merged
	fileItem := overlay.MenuItem{Key: "f", Desc: "file path", ID: "file"}
	fileRef := a.fileRef(path)
	if id, ok := s.dv.CursorCard(); ok {
		if t, ok := a.threadByID(id); ok {
			return overlay.Menu{Title: "Yank", Items: threadYankItems()}, func(pick string) tea.Cmd {
				return a.copyThreads([]forge.Thread{t}, pick)
			}
		}
		menu := overlay.Menu{Title: "Yank", Items: cardYankItems()}
		return menu, func(pick string) tea.Cmd {
			if pick == "prompt" {
				return a.copyPrompt(id)
			}
			return a.copy(fileRef)
		}
	}
	if _, ok := s.dv.CursorLine(); !ok {
		items := []overlay.MenuItem{
			{Key: "y", Desc: "text", ID: "notext"},
			{Key: "r", Desc: "reference", ID: "file"}, fileItem,
			{Key: "p", Desc: "patch", ID: "nopatch"},
		}
		return overlay.Menu{Title: "Yank", Items: items}, func(pick string) tea.Cmd {
			switch pick {
			case "notext":
				return a.warn(nothingToCopy)
			case "nopatch":
				return a.warn("No patch for this file")
			}
			return a.copy(fileRef)
		}
	}
	rng, _ := s.dv.Selection()
	selected := s.dv.HasSelection()
	hunk, inHunk := s.cursorHunk(a)
	menu := overlay.Menu{Title: "Yank", Items: lineYankItems()}
	return menu, func(pick string) tea.Cmd {
		switch pick {
		case "text":
			return a.copy(diff.Text(file, rng))
		case "reference":
			start, end, ok := diff.CompareRange(file, rng)
			if !ok {
				start, end = 0, 0
			}
			return a.copy(diff.Reference(a.cfg.Copy, path, start, end))
		case "patch":
			var p string
			var err error
			switch {
			case merged != nil && (selected || inHunk):
				p, err = plainPatch(merged, rng, selected, hunk)
			case selected:
				p, err = diff.Patch(file, rng, diff.Forward)
			case inHunk:
				p, err = diff.HunkPatch(file, hunk, diff.Forward)
			default:
				return a.warn("No hunk under the cursor")
			}
			if err != nil {
				return a.warn(plainError(err))
			}
			return a.copy(p)
		case "file":
			return a.copy(fileRef)
		}
		return nil
	}
}

func (s *diffScreen) yankTree(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	return a.treeYank(s.tr, func(paths []string) tea.Cmd { return s.yankPatches(a, paths) })
}

// plainPatch returns the patch of HEAD against the working tree for the rows of the selection, or of the hunk.
// It never builds a patch from a merged file: a row that only the index has is not in the patch.
func plainPatch(m *diff.Merged, rng diff.Range, selected bool, hunk int) (string, error) {
	plain, pos := m.Plain()
	if !selected {
		h := m.File.Hunks[hunk]
		rng = diff.Range{Start: h.Start, End: h.End}
	}
	var out diff.Range
	first := true
	for i := rng.Start; i < rng.End && i < len(pos); i++ {
		if pos[i] < 0 {
			continue
		}
		if first {
			out.Start, first = pos[i], false
		}
		out.End = pos[i] + 1
	}
	return diff.Patch(plain, out, diff.Forward)
}

// patchText returns the patch of a file, or the reason why it has none.
func patchText(f diff.File, msg string) (patch, reason string) {
	if msg != "" {
		return "", msg
	}
	p, err := diff.FilePatch(f)
	switch {
	case err != nil:
		return "", plainError(err)
	case p == "":
		return "", "No changes"
	}
	return p, ""
}

func plainError(err error) string {
	s := firstLine(err)
	if rest, ok := strings.CutPrefix(s, "diff: "); ok && rest != "" {
		return strings.ToUpper(rest[:1]) + rest[1:]
	}
	return s
}

// yankPatches copies the patches of the files, one after the other. It reads the files that the body does not show.
func (s *diffScreen) yankPatches(a *Model, paths []string) tea.Cmd {
	cur, curPath := s.plainFile(), s.path
	haveCur := s.hasFile && (len(cur.Lines) > 0 || cur.Binary)
	if len(paths) == 1 && haveCur && paths[0] == curPath {
		p, reason := patchText(cur, "")
		return a.copyPatches(patchResult{text: p, reason: reason})
	}
	changes := make([]git.FileChange, 0, len(paths))
	for _, p := range paths {
		if c, ok := s.changeFor(p); ok {
			changes = append(changes, c)
		}
	}
	if len(changes) == 0 {
		return a.warn("No changes")
	}
	read := s.fileReader(a)
	return load(a, keyYankPatch, func(ctx context.Context) (patchResult, error) {
		var res patchResult
		var parts []string
		for _, c := range changes {
			if haveCur && treePath(c) == curPath {
				p, reason := patchText(cur, "")
				if p != "" {
					parts = append(parts, p)
				} else if res.reason == "" {
					res.reason = reason
				}
				continue
			}
			r := read(ctx, c)
			if r.err != nil {
				return res, r.err
			}
			p, reason := patchText(r.plainFile(), r.msg)
			if p != "" {
				parts = append(parts, p)
			} else if res.reason == "" {
				res.reason = reason
			}
		}
		res.text = strings.Join(parts, "")
		return res, nil
	})
}

func (a *Model) onYankPatch(m loaded[patchResult]) tea.Cmd {
	if !a.current(m.key, m.seq) {
		return nil
	}
	if m.err != nil {
		return a.warn(plainError(m.err))
	}
	return a.copyPatches(m.value)
}

func (a *Model) copyPatches(r patchResult) tea.Cmd {
	if r.text == "" {
		return a.warn(r.reason)
	}
	return a.copy(r.text)
}
