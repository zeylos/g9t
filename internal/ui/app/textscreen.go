package app

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

// textScreen shows a text view: the help, the output of a failure, a message.
type textScreen struct {
	id      string
	label   string
	content string
	tv      *overlay.TextView
	query   string
}

func newTextScreen(a *Model, name, title, content string) *textScreen {
	title = text.Clean(ansi.Strip(title))
	s := &textScreen{id: name, label: title, content: text.CleanKeepNewlines(content)}
	s.tv = overlay.NewTextView(theme.Default(true))
	s.tv.SetWrap(a.cfg.Diff.Wrap)
	s.tv.SetText(title, content)
	return s
}

func (s *textScreen) name() string  { return s.id }
func (s *textScreen) title() string { return s.label }

func (s *textScreen) init(a *Model) tea.Cmd {
	s.tv.SetTheme(a.th)
	return nil
}

func (s *textScreen) update(*Model, tea.Msg) tea.Cmd { return nil }

func (s *textScreen) contexts(*Model) []keys.Context { return []keys.Context{keys.TextView} }

func (s *textScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	if act == keys.Search {
		return true, a.openSearch()
	}
	return s.tv.Handle(act), nil
}

func (s *textScreen) back(*Model) bool {
	if s.query == "" {
		return false
	}
	s.query = ""
	s.tv.ClearSearch()
	return true
}

func (s *textScreen) refresh(*Model, refreshReason) tea.Cmd { return nil }

func (s *textScreen) sides() (string, string, bool) { return "", "", false }

func (s *textScreen) legendSpecs(*Model) [][]hintSpec {
	return [][]hintSpec{
		{{}, {}, {}, hintOf(keys.Yank, "")},
		{hintOf(keys.Search, ""), hintOf(keys.NextMatch, ""), hintOf(keys.PreviousMatch, "")},
	}
}

func (s *textScreen) body(width, height int) string {
	s.tv.SetSize(width, height)
	return s.tv.View()
}

func (s *textScreen) tree() *tree.Model { return nil }

func (s *textScreen) setSize(bodyW, bodyH, _, _ int) { s.tv.SetSize(bodyW, bodyH) }

func (s *textScreen) setTheme(th *theme.Theme) { s.tv.SetTheme(th) }

func (s *textScreen) setFocus(bool, bool) {}

func (s *textScreen) search(a *Model, q string, final bool) tea.Cmd {
	s.query = q
	n := s.tv.SetSearch(q)
	if !final || q == "" {
		return nil
	}
	if n == 0 {
		return a.warn("No match")
	}
	return a.info(matchText(n))
}

func (s *textScreen) searchLabel() string { return s.query }

func matchText(n int) string {
	if n == 1 {
		return "1 line matches"
	}
	return strconv.Itoa(n) + " lines match"
}
