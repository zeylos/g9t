package app

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

// keysScreen is the keys view: a table of the keys, the commands and the variables of g9t.
type keysScreen struct {
	tb *table.Model
}

// pushKeys opens the keys view. With filtered set, the filter starts as the place of the view below.
func (a *Model) pushKeys(filtered bool) tea.Cmd {
	if _, ok := a.top().(*keysScreen); ok {
		return nil
	}
	filter := ""
	if filtered {
		filter = whereOf(a.top())
	}
	rows := a.keyRows()
	if !a.pushKeysAllowed() {
		rows = a.withoutPushRows(rows, filter)
	}
	return a.push(newKeysScreen(a, rows, filter))
}

func newKeysScreen(a *Model, rows []keyRow, filter string) *keysScreen {
	s := &keysScreen{tb: table.New(a.th)}
	tr := make([]table.Row, len(rows))
	for i, r := range rows {
		tr[i] = table.Row{ID: strconv.Itoa(i), Cells: []string{r.key, r.action, r.where}}
	}
	s.tb.SetColumns(s.columns(a.th))
	s.tb.SetRows(tr)
	s.tb.SetFilter(filter)
	return s
}

func (s *keysScreen) columns(th *theme.Theme) []table.Column {
	return []table.Column{
		{Title: "KEY", Max: 14, Soft: true, Style: th.TableName},
		{Title: "ACTION", Flex: true, MinFlex: 20},
		{Title: "WHERE", Max: 12, Soft: true, Style: th.TableDim, Drop: 1},
	}
}

func (s *keysScreen) coversTree() {}

func (s *keysScreen) name() string  { return "keys" }
func (s *keysScreen) title() string { return "keys" }

func (s *keysScreen) init(*Model) tea.Cmd { return nil }

func (s *keysScreen) update(*Model, tea.Msg) tea.Cmd { return nil }

func (s *keysScreen) contexts(*Model) []keys.Context { return []keys.Context{keys.Table} }

func (s *keysScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	switch act {
	case keys.Filter, keys.Search:
		return true, a.openSearch()
	case keys.Open:
		return true, nil
	}
	return s.tb.Handle(act), nil
}

func (s *keysScreen) back(*Model) bool {
	if s.tb.ClearSelection() {
		return true
	}
	if s.tb.Filter() != "" {
		s.tb.SetFilter("")
		return true
	}
	return false
}

func (s *keysScreen) refresh(*Model, refreshReason) tea.Cmd { return nil }

func (s *keysScreen) sides() (string, string, bool) { return "", "", false }

func (s *keysScreen) legendSpecs(*Model) [][]hintSpec {
	return [][]hintSpec{{hintOf(keys.Filter, "")}}
}

func (s *keysScreen) body(int, int) string { return s.tb.View() }

func (s *keysScreen) tree() *tree.Model { return nil }

func (s *keysScreen) setSize(bodyW, bodyH, _, _ int) { s.tb.SetSize(bodyW, bodyH) }

func (s *keysScreen) setTheme(th *theme.Theme) {
	s.tb.SetTheme(th)
	s.tb.SetColumns(s.columns(th))
}

func (s *keysScreen) setFocus(body bool, active bool) { s.tb.SetFocused(body && active) }

func (s *keysScreen) search(_ *Model, q string, _ bool) tea.Cmd {
	s.tb.SetFilter(q)
	return nil
}

func (s *keysScreen) searchLabel() string { return s.tb.Filter() }

func (s *keysScreen) searchSeed() string { return s.tb.Filter() }

func (s *keysScreen) wheel(_ *Model, pane string, delta int) {
	if pane == paneBody {
		s.tb.Scroll(delta)
	}
}

func (s *keysScreen) click(_ *Model, pane string, y int, _ bool) tea.Cmd {
	if pane == paneBody {
		s.tb.Click(y)
	}
	return nil
}
