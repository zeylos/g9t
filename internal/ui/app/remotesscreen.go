package app

import (
	"context"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

const (
	noRemoteText     = "No remote under the cursor"
	emptyRemotesText = "No remotes"
)

type remotesData struct{ remotes []git.RemoteInfo }

// remotesScreen is the table of the remotes of the repository. It has no file tree.
type remotesScreen struct {
	app *Model
	id  int

	tb      *table.Model
	remotes []git.RemoteInfo
	index   map[string]int
	loaded  bool
	failed  bool
	// focusAfterLoad is the remote that the cursor goes to when rows with it come. A key or a click of the user clears it.
	focusAfterLoad string
}

func newRemotesScreen(a *Model) *remotesScreen {
	a.screenID++
	s := &remotesScreen{app: a, id: a.screenID, tb: table.New(a.th), index: map[string]int{}}
	s.tb.SetColumns(remotesColumns(a.th, false))
	s.tb.SetEmptyText(emptyRemotesText)
	return s
}

func newRemoteBranchesScreen(a *Model, remote string) *tableScreen {
	s := newTableScreen(a, kindBranches, "", "")
	s.remote = remote
	return s
}

func (s *remotesScreen) keyPrefix() string { return "remotes." + strconv.Itoa(s.id) + "." }

func (s *remotesScreen) key(stage string) string { return s.keyPrefix() + stage }

func (s *remotesScreen) name() string { return "remotes" }

func (s *remotesScreen) title() string {
	t := "remotes"
	if s.loaded {
		t += "(" + strconv.Itoa(s.tb.Total()) + ")"
	}
	return t
}

func (s *remotesScreen) firstPending() bool { return !s.loaded && !s.failed }

func (s *remotesScreen) init(a *Model) tea.Cmd {
	s.tb.SetLoading(true)
	return s.loadRows(a)
}

func (s *remotesScreen) loadRows(a *Model) tea.Cmd {
	repo := a.repo
	return load(a, s.key("rows"), func(ctx context.Context) (remotesData, error) {
		rows, err := repo.Remotes(ctx)
		return remotesData{remotes: rows}, err
	})
}

func (s *remotesScreen) update(a *Model, msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case loaded[remotesData]:
		if m.key == s.key("rows") && a.current(m.key, m.seq) {
			return s.onRows(a, m)
		}
	case loaded[remoteCheck]:
		if m.key == s.key("remove") && a.current(m.key, m.seq) {
			return s.onRemoveCheck(a, m)
		}
	}
	return nil
}

func (s *remotesScreen) onRows(a *Model, m loaded[remotesData]) tea.Cmd {
	s.tb.SetLoading(false)
	if m.err != nil {
		return s.loadFailed(a, m.err)
	}
	s.loaded, s.failed = true, false
	s.remotes = m.value.remotes
	s.tb.SetEmptyText(emptyRemotesText)
	s.apply()
	if _, ok := s.index[s.focusAfterLoad]; ok {
		s.tb.SelectID(s.focusAfterLoad)
		s.focusAfterLoad = ""
	}
	return nil
}

// loadFailed warns when the table has rows. A first load that fails shows the cause in place of the rows.
func (s *remotesScreen) loadFailed(a *Model, err error) tea.Cmd {
	if s.loaded {
		return a.warn("Remotes: " + firstLine(err))
	}
	s.failed = true
	a.clearAhead()
	s.tb.SetEmptyText(text.Clean(firstLine(err)))
	return a.fail("Remotes", err)
}

func remoteURLCell(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	cell := text.Clean(urls[0])
	if more := len(urls) - 1; more > 0 {
		cell += " (+" + strconv.Itoa(more) + ")"
	}
	return cell
}

func (s *remotesScreen) hasPushURL() bool {
	return slices.ContainsFunc(s.remotes, func(r git.RemoteInfo) bool { return len(r.PushURLs) > 0 })
}

func (s *remotesScreen) apply() {
	push := s.hasPushURL()
	s.index = make(map[string]int, len(s.remotes))
	rows := make([]table.Row, len(s.remotes))
	for i, r := range s.remotes {
		s.index[r.Name] = i
		cells := []string{text.Clean(r.Name), remoteURLCell(r.URLs)}
		if push {
			cells = append(cells, remoteURLCell(r.PushURLs))
		}
		rows[i] = table.Row{ID: r.Name, Cells: append(cells, strconv.Itoa(r.Branches))}
	}
	s.tb.SetColumns(remotesColumns(s.app.th, push))
	s.tb.SetRows(rows)
}

// remotesURLMin is the least width of the URL column. A narrower table hides PUSH URL.
const remotesURLMin = 20

func remotesColumns(th *theme.Theme, push bool) []table.Column {
	cols := []table.Column{
		{Title: "REMOTE", Max: 30, Style: th.TableName},
		{Title: "URL", Flex: true, MinFlex: remotesURLMin},
	}
	if push {
		cols = append(cols, table.Column{Title: "PUSH URL", Max: 40, Style: th.TableDim, Drop: 1})
	}
	return append(cols, table.Column{Title: "BRANCHES", Style: th.TableDim})
}

func (s *remotesScreen) cursorRemote() (git.RemoteInfo, bool) {
	r, ok := s.tb.Cursor()
	if !ok {
		return git.RemoteInfo{}, false
	}
	i, ok := s.index[r.ID]
	if !ok {
		return git.RemoteInfo{}, false
	}
	return s.remotes[i], true
}

func (s *remotesScreen) selectedRemotes() []git.RemoteInfo {
	var out []git.RemoteInfo
	for _, r := range s.tb.Selected() {
		if i, ok := s.index[r.ID]; ok {
			out = append(out, s.remotes[i])
		}
	}
	return out
}

func (s *remotesScreen) contexts(*Model) []keys.Context {
	return []keys.Context{keys.TableRemotes, keys.Table}
}

func (s *remotesScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	s.focusAfterLoad = ""
	switch act {
	case keys.Filter, keys.Search:
		return true, a.openSearch()
	case keys.Open:
		return true, s.open(a)
	case keys.AddRemote:
		return true, s.startAdd(a)
	case keys.RemoveRemote:
		return true, s.startRemove(a)
	}
	return s.tb.Handle(act), nil
}

func (s *remotesScreen) open(a *Model) tea.Cmd {
	r, ok := s.cursorRemote()
	if !ok {
		return nil
	}
	return a.push(newRemoteBranchesScreen(a, r.Name))
}

func (s *remotesScreen) back(a *Model) bool {
	if s.tb.ClearSelection() {
		return true
	}
	if s.tb.Filter() != "" {
		s.tb.SetFilter("")
		return true
	}
	return false
}

func (s *remotesScreen) refresh(a *Model, why refreshReason) tea.Cmd {
	if why == refreshStatus {
		return nil
	}
	s.tb.SetLoading(true)
	return s.loadRows(a)
}

func (s *remotesScreen) sides() (string, string, bool) { return "", "", false }

func (s *remotesScreen) legendSpecs(*Model) [][]hintSpec {
	return [][]hintSpec{
		{hintOf(keys.Open, "branches"), {}, {}, hintOf(keys.Yank, "")},
		{hintOf(keys.Filter, "")},
		{hintOf(keys.Fetch, ""), hintOf(keys.AddRemote, ""), {}, hintOf(keys.RemoveRemote, "")},
	}
}

func (s *remotesScreen) body(width, height int) string { return s.tb.View() }

func (s *remotesScreen) tree() *tree.Model { return nil }

func (s *remotesScreen) setSize(bodyW, bodyH, _, _ int) { s.tb.SetSize(bodyW, bodyH) }

func (s *remotesScreen) setTheme(th *theme.Theme) {
	s.tb.SetTheme(th)
	s.tb.SetColumns(remotesColumns(th, s.hasPushURL()))
}

func (s *remotesScreen) setFocus(body bool, active bool) { s.tb.SetFocused(body && active) }

func (s *remotesScreen) search(a *Model, q string, final bool) tea.Cmd {
	s.tb.SetFilter(q)
	return nil
}

func (s *remotesScreen) searchLabel() string { return s.tb.Filter() }

func (s *remotesScreen) wheel(_ *Model, pane string, delta int) {
	if pane == paneBody {
		s.tb.Scroll(delta)
	}
}

func (s *remotesScreen) click(a *Model, pane string, y int, double bool) tea.Cmd {
	if pane != paneBody || !s.tb.Click(y) {
		return nil
	}
	s.focusAfterLoad = ""
	if double {
		return s.open(a)
	}
	return nil
}

func remotesYankItems() []overlay.MenuItem {
	return []overlay.MenuItem{
		{Key: "y", Desc: "remote name", ID: "name"},
		{Key: "u", Desc: "URL", ID: "url"},
	}
}

func (s *remotesScreen) yankFocuses() []yankFocus { return []yankFocus{{"table", remotesYankItems()}} }

func (s *remotesScreen) yank(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	return overlay.Menu{Title: "Yank", Items: remotesYankItems()}, func(id string) tea.Cmd {
		var lines []string
		for _, r := range s.selectedRemotes() {
			switch {
			case id == "name":
				lines = append(lines, text.Clean(r.Name))
			case id == "url" && len(r.URLs) > 0:
				lines = append(lines, text.Clean(r.URLs[0]))
			}
		}
		if len(lines) == 0 {
			return a.warn(nothingToCopy)
		}
		return a.copy(strings.Join(lines, "\n"))
	}
}
