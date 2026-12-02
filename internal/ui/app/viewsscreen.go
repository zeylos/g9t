package app

import (
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

type viewRow struct {
	name string
	desc string
}

func toolOnPath(tool string) bool {
	_, err := exec.LookPath(tool)
	return err == nil
}

// viewRows builds the rows of the views table from the command table, in the order of the table.
// A row of a command with a tool shows only when onPath finds the tool.
func viewRows(onPath func(tool string) bool) []viewRow {
	var rows []viewRow
	for _, c := range commandTable() {
		if c.desc == "" || (c.tool != "" && !onPath(c.tool)) {
			continue
		}
		rows = append(rows, viewRow{name: c.name, desc: c.desc})
	}
	return rows
}

type viewsScreen struct {
	tb *table.Model
}

func (a *Model) pushViews() tea.Cmd {
	if _, ok := a.top().(*viewsScreen); ok {
		return nil
	}
	return a.push(newViewsScreen(a, viewRows(a.onPath)))
}

func newViewsScreen(a *Model, rows []viewRow) *viewsScreen {
	s := &viewsScreen{tb: table.New(a.th)}
	tr := make([]table.Row, len(rows))
	for i, r := range rows {
		tr[i] = table.Row{ID: r.name, Cells: []string{":" + r.name, r.desc}}
	}
	s.tb.SetColumns(s.columns(a.th))
	s.tb.SetRows(tr)
	if cur := a.top(); cur != nil {
		s.tb.SelectID(cur.name())
	}
	return s
}

func (s *viewsScreen) columns(th *theme.Theme) []table.Column {
	return []table.Column{{Title: "VIEW", Style: th.TableName}, {Title: "DESCRIPTION", Flex: true, MinFlex: 20}}
}

func (s *viewsScreen) name() string  { return "views" }
func (s *viewsScreen) title() string { return "views" }

func (s *viewsScreen) init(*Model) tea.Cmd { return nil }

func (s *viewsScreen) update(*Model, tea.Msg) tea.Cmd { return nil }

func (s *viewsScreen) contexts(*Model) []keys.Context { return []keys.Context{keys.Table} }

func (s *viewsScreen) helpContexts() []keys.Context { return s.contexts(nil) }

func (s *viewsScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	switch act {
	case keys.Filter, keys.Search:
		return true, a.openSearch()
	case keys.Open:
		return true, s.open(a)
	}
	return s.tb.Handle(act), nil
}

// open runs the command of the row with no argument, as the prompt does.
func (s *viewsScreen) open(a *Model) tea.Cmd {
	r, ok := s.tb.Cursor()
	if !ok {
		return nil
	}
	for _, c := range commandTable() {
		if c.name == r.ID {
			return c.run(a, nil)
		}
	}
	return nil
}

func (s *viewsScreen) back(*Model) bool {
	if s.tb.ClearSelection() {
		return true
	}
	if s.tb.Filter() != "" {
		s.tb.SetFilter("")
		return true
	}
	return false
}

func (s *viewsScreen) refresh(*Model, refreshReason) tea.Cmd { return nil }

func (s *viewsScreen) sides() (string, string, bool) { return "", "", false }

func (s *viewsScreen) legendSpecs(*Model) [][]hintSpec {
	return [][]hintSpec{{hintOf(keys.Open, "")}, {hintOf(keys.Filter, "")}}
}

func (s *viewsScreen) body(int, int) string { return s.tb.View() }

func (s *viewsScreen) tree() *tree.Model { return nil }

func (s *viewsScreen) setSize(bodyW, bodyH, _, _ int) { s.tb.SetSize(bodyW, bodyH) }

func (s *viewsScreen) setTheme(th *theme.Theme) {
	s.tb.SetTheme(th)
	s.tb.SetColumns(s.columns(th))
}

func (s *viewsScreen) setFocus(body bool, active bool) { s.tb.SetFocused(body && active) }

func (s *viewsScreen) search(_ *Model, q string, _ bool) tea.Cmd {
	s.tb.SetFilter(q)
	return nil
}

func (s *viewsScreen) searchLabel() string { return s.tb.Filter() }

func (s *viewsScreen) wheel(_ *Model, pane string, delta int) {
	if pane == paneBody {
		s.tb.Scroll(delta)
	}
}

func (s *viewsScreen) click(a *Model, pane string, y int, double bool) tea.Cmd {
	if pane != paneBody || !s.tb.Click(y) {
		return nil
	}
	if double {
		return s.open(a)
	}
	return nil
}
