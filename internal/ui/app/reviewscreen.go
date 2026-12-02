package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

// reviewScreen is the :review table.
type reviewScreen struct {
	tbl         *table.Model
	tr          *tree.Model
	bodyFocused bool
	count       int
	app         *Model
}

func newReviewScreen(a *Model) *reviewScreen {
	return &reviewScreen{tbl: table.New(a.th), tr: tree.New(a.th), bodyFocused: true, app: a}
}

func (s *reviewScreen) name() string { return "review" }

func (s *reviewScreen) title() string {
	return "review(" + strconv.Itoa(len(s.app.rv.rev.Comments)+s.app.threadCount()) + ")"
}

func (s *reviewScreen) init(a *Model) tea.Cmd {
	s.tbl.SetColumns([]table.Column{
		{Title: "STATE", Style: lipgloss.NewStyle()},
		{Title: "WHERE", Style: lipgloss.NewStyle()},
		{Title: "AGE", Style: lipgloss.NewStyle()},
		{Title: "COMMENT", Style: lipgloss.NewStyle()},
	})
	s.tbl.SetEmptyText("No comments")
	s.tr.SetEmptyText("No comments")
	s.tr.SetTitle("Comments")
	s.rebuild(a)
	return a.reviewRefresh(refreshFull)
}

func (s *reviewScreen) sorted(a *Model) []review.Comment {
	cs := append([]review.Comment(nil), a.rv.rev.Comments...)
	review.Sort(cs)
	return cs
}

func (s *reviewScreen) rebuild(a *Model) {
	cs := s.sorted(a)
	s.count = len(cs)
	now := a.now()
	rows := make([]table.Row, len(cs))
	var items []tree.Item
	seen := map[string]bool{}
	for i, c := range cs {
		state := string(c.State)
		if a.rv.stale[c.ID] {
			state += " stale"
		}
		if a.notInDiff(c.ID) {
			state += " not in diff"
		}
		first, _, _ := strings.Cut(strings.TrimSpace(c.Body), "\n")
		rows[i] = table.Row{
			ID:    c.ID,
			Cells: []string{state, a.commentRef(c), age(now, c.CreatedAt), text.Clean(first)},
			Dim:   c.State == review.Sent,
		}
		if !seen[c.Path] {
			seen[c.Path] = true
			items = append(items, tree.Item{Path: c.Path})
		}
	}
	if pc := a.stackPR(); pc != nil {
		rows = append(rows, a.threadRows(now)...)
		for _, e := range pc.sortedThreads() {
			if e.t.Path != "" && !seen[e.t.Path] {
				seen[e.t.Path] = true
				items = append(items, tree.Item{Path: e.t.Path})
			}
		}
	}
	s.tbl.SetRows(rows)
	s.tr.SetItems(items)
	s.syncTree(a)
}

func (s *reviewScreen) syncTree(a *Model) {
	if c, ok := s.cursorComment(a); ok {
		s.tr.SetCurrent(c.Path)
	} else if e, ok := a.cursorThread(); ok && e.t.Path != "" {
		s.tr.SetCurrent(e.t.Path)
	}
}

func (s *reviewScreen) cursorID() (string, bool) {
	row, ok := s.tbl.Cursor()
	return row.ID, ok
}

func (s *reviewScreen) cursorComment(a *Model) (review.Comment, bool) {
	id, ok := s.cursorID()
	if !ok {
		return review.Comment{}, false
	}
	return a.rv.rev.Find(id)
}

func (s *reviewScreen) selectedIDs() []string {
	var ids []string
	for _, r := range s.tbl.Selected() {
		if !isThreadID(r.ID) {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

func (s *reviewScreen) selectedThreads(a *Model) []forge.Thread {
	var out []forge.Thread
	for _, r := range s.tbl.Selected() {
		if t, ok := a.threadByID(r.ID); ok {
			out = append(out, t)
		}
	}
	return out
}

func (s *reviewScreen) update(*Model, tea.Msg) tea.Cmd { return nil }

func (s *reviewScreen) contexts(*Model) []keys.Context {
	if s.bodyFocused {
		return []keys.Context{keys.TableReview, keys.Table}
	}
	return []keys.Context{keys.Tree}
}

func (s *reviewScreen) helpContexts() []keys.Context {
	return []keys.Context{keys.TableReview, keys.Table, keys.Tree}
}

func (s *reviewScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	switch act {
	case keys.Filter:
		return true, a.openSearch()
	case keys.Yank:
		return false, nil
	case keys.EditComment, keys.ResolveComment, keys.DeleteComment, keys.Submit:
		return a.reviewAction(act)
	case keys.Open:
		return true, s.open(a)
	case keys.ShowMessage:
		if !s.bodyFocused {
			return false, nil
		}
		if e, ok := a.cursorThread(); ok {
			return true, a.showThread(e.t)
		}
		return true, a.warn("No thread under the cursor")
	}
	if !s.bodyFocused {
		return s.tr.Handle(act), nil
	}
	handled := s.tbl.Handle(act)
	s.syncTree(a)
	return handled, nil
}

func (s *reviewScreen) open(a *Model) tea.Cmd {
	if !s.bodyFocused {
		return s.openTree(a)
	}
	if e, ok := a.cursorThread(); ok {
		return a.openThread(e)
	}
	c, ok := s.cursorComment(a)
	if !ok {
		return nil
	}
	return a.openComment(c)
}

func (s *reviewScreen) openTree(a *Model) tea.Cmd {
	path, ok := s.tr.Open()
	if !ok {
		return nil
	}
	return s.openPath(a, path)
}

func (s *reviewScreen) openPath(a *Model, path string) tea.Cmd {
	for _, c := range s.sorted(a) {
		if c.Path == path {
			return a.openComment(c)
		}
	}
	if pc := a.stackPR(); pc != nil {
		for _, e := range pc.sortedThreads() {
			if e.t.Path == path {
				return a.openThread(e)
			}
		}
	}
	return nil
}

func (s *reviewScreen) back(a *Model) bool {
	if s.bodyFocused {
		if s.tbl.ClearSelection() {
			return true
		}
		if s.tbl.Filter() != "" {
			s.tbl.SetFilter("")
			return true
		}
		return false
	}
	if s.tr.ClearSelection() {
		return true
	}
	if s.tr.Filter() != "" {
		s.tr.SetFilter("")
		return true
	}
	return false
}

func (s *reviewScreen) refresh(*Model, refreshReason) tea.Cmd { return nil }

func (s *reviewScreen) sides() (string, string, bool) {
	c, ok := s.cursorComment(s.app)
	if !ok {
		if _, isThread := s.app.cursorThread(); isThread {
			base, compare := s.app.stackPR().labels()
			return base, compare, false
		}
		return "", "", false
	}
	if pc := s.app.stackPR(); pc != nil && c.Source.Kind == review.SourceCommit {
		base, compare := pc.labels()
		return base, compare, false
	}
	head := s.app.rv.head
	name := "HEAD"
	switch {
	case head.Detached && head.Short != "":
		name = head.Short
	case !head.Detached && head.Branch != "":
		name = head.Branch
	}
	switch c.Source.Kind {
	case review.SourceWorktree:
		return "HEAD", "working tree (" + name + ")", false
	case review.SourceIndex:
		return "HEAD", "index (" + name + ")", false
	case review.SourceCommit:
		compare := shortHash(c.Source.Hash)
		if c.Source.Ref != "" {
			compare = shortRef(c.Source.Ref)
		}
		return shortHash(c.Source.Hash) + "^", compare, false
	}
	return "", "", false
}

func (s *reviewScreen) legendSpecs(*Model) [][]hintSpec {
	return [][]hintSpec{
		{hintOf(keys.Open, ""), hintOf(keys.ShowMessage, "show"), hintOf(keys.Yank, ""), hintOf(keys.ToggleTree, "")},
		{hintOf(keys.Filter, "")},
		{hintOf(keys.EditComment, ""), hintOf(keys.ResolveComment, ""), hintOf(keys.Submit, ""), hintOf(keys.DeleteComment, "")},
	}
}

func (s *reviewScreen) body(width, height int) string { return s.tbl.View() }

func (s *reviewScreen) tree() *tree.Model { return s.tr }

func (s *reviewScreen) setSize(bodyW, bodyH, treeW, treeH int) {
	s.tbl.SetSize(bodyW, bodyH)
	s.tr.SetSize(treeW, treeH)
}

func (s *reviewScreen) setTheme(th *theme.Theme) {
	s.tbl.SetTheme(th)
	s.tr.SetTheme(th)
}

func (s *reviewScreen) setFocus(body bool, active bool) {
	s.bodyFocused = body
	s.tbl.SetFocused(body && active)
	s.tr.SetFocused(!body && active)
}

func (s *reviewScreen) search(a *Model, q string, final bool) tea.Cmd {
	if s.bodyFocused {
		s.tbl.SetFilter(q)
		s.syncTree(a)
	} else {
		s.tr.SetFilter(q)
	}
	return nil
}

func (s *reviewScreen) searchLabel() string {
	if s.bodyFocused {
		return s.tbl.Filter()
	}
	return s.tr.Filter()
}

func (s *reviewScreen) wheel(a *Model, pane string, delta int) {
	if pane == paneTree {
		s.tr.Scroll(delta)
		return
	}
	s.tbl.Scroll(delta)
	s.syncTree(a)
}

func (s *reviewScreen) click(a *Model, pane string, y int, double bool) tea.Cmd {
	if pane == paneTree {
		s.tr.Click(y)
		a.setFocusBody(false)
		if double {
			return s.openTree(a)
		}
		return nil
	}
	s.tbl.Click(y)
	a.setFocusBody(true)
	s.syncTree(a)
	if double {
		return s.open(a)
	}
	return nil
}

func reviewYankItems() []overlay.MenuItem {
	return []overlay.MenuItem{
		{Key: "y", Desc: "comment", ID: "text"},
		{Key: "r", Desc: "reference", ID: "ref"},
		{Key: "t", Desc: "agent prompt", ID: "prompt"},
	}
}

func (s *reviewScreen) yankFocuses() []yankFocus {
	return []yankFocus{{"table", reviewYankItems()}, {"thread row", threadYankItems()}, {"file tree", treeYankItems(false)}}
}

func (s *reviewScreen) yank(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	if !s.bodyFocused {
		return a.treeYank(s.tr, nil)
	}
	if _, ok := a.cursorThread(); ok {
		return overlay.Menu{Title: "Yank", Items: threadYankItems()}, func(id string) tea.Cmd {
			return a.copyThreads(s.selectedThreads(a), id)
		}
	}
	menu := overlay.Menu{Title: "Yank", Items: reviewYankItems()}
	return menu, func(id string) tea.Cmd {
		var cs []review.Comment
		for _, rid := range s.selectedIDs() {
			if c, ok := a.rv.rev.Find(rid); ok {
				cs = append(cs, c)
			}
		}
		if len(cs) == 0 {
			return nil
		}
		var parts []string
		switch id {
		case "text":
			for _, c := range cs {
				parts = append(parts, c.Body)
			}
			return a.copy(strings.Join(parts, "\n\n"))
		case "ref":
			for _, c := range cs {
				parts = append(parts, review.Reference(a.cfg.Copy, c))
			}
			return a.copy(strings.Join(parts, "\n"))
		case "prompt":
			header, ok := a.promptHeader()
			if !ok {
				return a.warn(reviewNotLoaded)
			}
			return a.copy(review.Prompt(header, cs, a.rv.stale, a.cfg.Copy))
		}
		return nil
	}
}

// openComment pushes the diff view on the file and the card of a comment.
func (a *Model) openComment(c review.Comment) tea.Cmd {
	var pair git.Pair
	label, baseLabel := "", ""
	if pc := a.stackPR(); pc != nil && c.Source.Kind == review.SourceCommit {
		pair = pc.pair()
		baseLabel, label = pc.labels()
		return a.showDiffAt(pair, baseLabel, label, modePush, &diffWant{path: c.Path, card: c.ID, line: c.StartLine})
	}
	switch c.Source.Kind {
	case review.SourceWorktree:
		pair = git.Pair{Kind: git.PairSides, Base: git.Ref("HEAD"), Compare: git.Worktree()}
	case review.SourceIndex:
		pair = git.Pair{Kind: git.PairSides, Base: git.Ref("HEAD"), Compare: git.Index()}
	case review.SourceCommit:
		ref := c.Source.Hash
		if c.Source.Ref != "" {
			ref = c.Source.Ref
			label = shortRef(ref)
		}
		pair = git.Pair{Kind: git.PairCommit, Compare: git.Ref(ref)}
	default:
		return a.warn("Unknown source of the comment")
	}
	return a.showDiffAt(pair, "", label, modePush, &diffWant{path: c.Path, card: c.ID, line: c.StartLine})
}
