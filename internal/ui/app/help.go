package app

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
)

type helpSection struct {
	title string
	rows  [][]string
}

func (a *Model) pushHelp() tea.Cmd {
	if s := a.top(); s != nil && s.name() == "help" {
		return nil
	}
	return a.push(newTextScreen(a, "help", "help", a.helpText()))
}

func (a *Model) helpText() string {
	var sections []helpSection
	if s := a.top(); s != nil {
		sections = append(sections, a.viewHelp(s)...)
		sections = append(sections, a.yankHelp(s)...)
		sections = append(sections, a.threadHelp(s)...)
		sections = append(sections, a.submitHelp(s)...)
		if _, isText := s.(*textScreen); !isText {
			sections = append(sections, a.keysHelp("Keys of the help view ("+contextName(keys.TextView)+")", keys.TextView))
		}
	}
	sections = append(sections,
		a.keysHelp("Motion keys", keys.Motion),
		a.keysHelp("Global keys", keys.Global),
		a.rawGitHelp(),
	)
	sections = append(sections, inputHelp()...)
	sections = append(sections, commandHelp())

	var b strings.Builder
	for _, sec := range sections {
		if len(sec.rows) == 0 {
			continue
		}
		b.WriteString(sec.title + "\n")
		writeRows(&b, sec.rows)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func (a *Model) viewHelp(s screen) []helpSection {
	var out []helpSection
	for _, c := range a.helpCtxs(s) {
		name := contextName(c)
		if ps, ok := s.(*prScreen); ok && c == keys.TablePR {
			name = ps.kind.Noun() + " table"
		}
		out = append(out, a.keysHelp("Keys of the view "+s.name()+" ("+name+")", c))
	}
	if t, ok := s.(*tableScreen); ok && t.kind == kindCommits && t.data.signs {
		out = append(out, helpSection{title: "Colours of the commit table", rows: [][]string{
			{"green hash", "on the upstream"},
			{"other hash", "not on the upstream, or no upstream"},
		}})
	}
	return out
}

func contextName(c keys.Context) string {
	switch c {
	case keys.DiffBody:
		return "diff body"
	case keys.Card:
		return "comment card"
	case keys.Tree:
		return "file tree"
	case keys.TreeDiff:
		return "file tree of a diff"
	case keys.TextView:
		return "text view"
	case keys.Table:
		return "table"
	case keys.TableBranches:
		return "branches table"
	case keys.TableTags:
		return "tags table"
	case keys.TableCommits:
		return "commits table"
	case keys.TableStash:
		return "stash table"
	case keys.TableReview:
		return "review table"
	case keys.TablePR:
		return "pull request table"
	case keys.TableRemotes:
		return "remotes table"
	}
	return string(c)
}

// helpCtxs lists the contexts that are active now first, then the other contexts of the view.
func (a *Model) helpCtxs(s screen) []keys.Context {
	ctxs := slices.Clone(s.contexts(a))
	if h, ok := s.(helpContexter); ok {
		for _, c := range h.helpContexts() {
			if !containsContext(ctxs, c) {
				ctxs = append(ctxs, c)
			}
		}
	}
	if _, ok := s.(*tableScreen); ok {
		ctxs = slices.DeleteFunc(ctxs, func(c keys.Context) bool { return c == keys.TreeDiff })
	}
	return ctxs
}

func containsContext(list []keys.Context, c keys.Context) bool {
	for _, x := range list {
		if x == c {
			return true
		}
	}
	return false
}

func (a *Model) keysHelp(title string, c keys.Context) helpSection {
	sec := helpSection{title: title}
	for _, bd := range a.matcher.Bindings(c) {
		sec.rows = append(sec.rows, []string{strings.Join(bd.Keys, ", "), string(bd.Action), bd.Hint})
	}
	return sec
}

func (a *Model) yankHelp(s screen) []helpSection {
	f, ok := s.(yankFocuser)
	if !ok {
		return nil
	}
	var out []helpSection
	for _, focus := range f.yankFocuses() {
		sec := helpSection{title: "Yank menu of the view " + s.name() + " (" + focus.name + ")"}
		for _, it := range focus.items {
			sec.rows = append(sec.rows, []string{"y" + it.Key, "yank", it.Desc})
		}
		out = append(out, sec)
	}
	return out
}

func (a *Model) submitHelp(s screen) []helpSection {
	sec := helpSection{title: "Submit menu of the view " + s.name()}
	for _, c := range a.helpCtxs(s) {
		for _, bd := range a.matcher.Bindings(c) {
			if bd.Action != keys.Submit || len(sec.rows) > 0 {
				continue
			}
			for _, it := range a.submitMenuItems() {
				sec.rows = append(sec.rows, []string{strings.Join(bd.Keys, ", ") + it.Key, "submit", it.Desc})
			}
		}
	}
	return []helpSection{sec}
}

func inputHelp() []helpSection {
	return []helpSection{
		{"Prompt keys", [][]string{
			{"<CR>", "Run the text."},
			{"<Tab>", "Accept the ghost completion."},
			{"<Up>, <Down>", "Move in the history of the prompt."},
			{"<Esc>, <C-c>", "Cancel."},
		}},
		{"Filter input and search input keys", [][]string{
			{"Text keys", "Change the text."},
			{"<CR>", "Close the input and keep the result."},
			{"<Esc>, <C-c>", "Close the input and remove the filter or the search."},
		}},
		{"Text box keys", [][]string{
			{"<C-s>", "Save the text."},
			{"<C-a>", "In the commit box: amend the last commit with the staged changes and keep its message. No confirmation. In the first 0.3 seconds after the box opens, it does nothing. In the other boxes: move to the start of the line."},
			{"<Esc>", "Cancel. When the text changed, ask for a confirmation first."},
			{"<C-e>", "Move the text to $VISUAL or $EDITOR, then take the result back."},
			{"<CR>", "Add a line."},
		}},
		{"Confirmation keys", [][]string{
			{"y", "Run the action."},
			{"n, <Esc>", "Cancel."},
			{"<Tab>, <S-Tab>, <Left>, <Right>, h, l", "Move the focus to the other button."},
			{"<CR>", "Press the focused button. The focus starts on Cancel. In the first 0.3 seconds after a confirmation opens, <CR> and the focus keys do nothing."},
			{"Stop question", "<Esc> does nothing. The focus starts on Stop, but on Continue for the quit question. <CR> there stops the action. n or <CR> on Continue lets it go on."},
		}},
		{"Theme picker keys", [][]string{
			{"j, k, <Down>, <Up>, <C-n>, <C-p>", "Move the cursor. The theme under the cursor shows at once."},
			{"g, G, <Home>, <End>", "Go to the first or the last theme."},
			{"<CR>", "Keep the theme."},
			{"<Esc>, q", "Cancel. The theme from before comes back."},
		}},
		{"Directory picker keys", [][]string{
			{"Text", "Type text to filter the rows."},
			{"<Up>, <Down>, <C-n>, <C-p>", "Move the cursor."},
			{"<PageUp>, <PageDown>", "Move the cursor by one page."},
			{"<Home>, <End>", "Go to the first or the last row."},
			{"<Tab>, <Right>", "Enter the directory under the cursor."},
			{"<BS>, <Left>", "On an empty filter, <BS> goes to the parent. <Left> always goes to the parent."},
			{"<CR>", "Open the repository under the cursor, or enter a plain directory."},
			{"<C-o>", "Open the directory shown."},
			{"<Esc>, <C-c>", "Cancel."},
		}},
		{"Write actions", [][]string{
			{"<C-c>", "While a write action runs, ask to stop it. Else quit g9t."},
		}},
		{"Git output window keys (!)", [][]string{
			{"j, k, <Down>, <Up>", "Scroll one line."},
			{"<C-d>, <C-u>, gg, G", "Scroll half a page, go to the start, go to the end."},
			{"y", "Copy the output."},
			{"<C-c>", "Stop the command. It does not quit g9t."},
			{"<Esc>, q", "Close the window after the command ends."},
			{"Wheel", "Scroll the window."},
		}},
		{"Mouse", [][]string{
			{"Wheel", "Scroll the pane under the pointer."},
			{"Shift and wheel, horizontal wheel", "Move the body pane to the left or to the right by 8 cells. The tree does not move."},
			{"Click", "Move the focus to the pane and the cursor to the row or line."},
			{"Double click", "Same as <CR>."},
			{"Drag", "Select free text in one pane. The release of the button copies the text."},
			{"Shift and drag", "The selection of the terminal itself."},
		}},
	}
}

func commandHelp() helpSection {
	sec := helpSection{title: "TUI commands"}
	for _, c := range commandTable() {
		sec.rows = append(sec.rows, []string{":" + c.usage})
		if c.note != "" {
			sec.rows = append(sec.rows, []string{"  " + c.note})
		}
	}
	return sec
}

// writeRows aligns the columns of rows with two spaces between columns.
func writeRows(b *strings.Builder, rows [][]string) {
	var widths []int
	for _, r := range rows {
		for i, c := range r {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], len([]rune(c)))
		}
	}
	for _, r := range rows {
		line := "  "
		for i, c := range r {
			if i == len(r)-1 {
				line += c
				break
			}
			line += c + strings.Repeat(" ", widths[i]-len([]rune(c))+2)
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
}
