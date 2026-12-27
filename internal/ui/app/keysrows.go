package app

import (
	"slices"
	"strings"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

// keyRow is one row of the keys view.
type keyRow struct {
	key, action, where string
}

const (
	whereGlobal  = "global"
	whereMotion  = "motion"
	whereText    = "text-view"
	whereCommand = "command"
	whereGit     = "git prompt"
	whereMouse   = "mouse"
)

// viewKeys lists what the keys view shows for one view.
type viewKeys struct {
	where string
	ctxs  []keys.Context
	// skip lists the actions of the contexts that the view does not use.
	skip  []keys.Action
	yank  yankFocuser
	extra []keyRow
}

func tableCtxs(kind keys.Context) []keys.Context {
	return []keys.Context{keys.Table, kind, keys.Tree}
}

func pushTableCtxs(kind keys.Context) []keys.Context {
	return append(tableCtxs(kind), keys.PushKeys)
}

var diffCtxs = []keys.Context{keys.DiffBody, keys.Card, keys.Tree, keys.TreeDiff, keys.PushKeys}

// stageActions work in the changes view only.
var stageActions = []keys.Action{keys.Stage, keys.Unstage, keys.StageBack, keys.UnstageBack, keys.Discard}

var markRows = []keyRow{
	{"Marks", "● staged  ○ unstaged  ◐ staged, then changed", ""},
}

var viewKeysTable = []viewKeys{
	{where: ":diff", ctxs: diffCtxs, skip: stageActions, yank: &diffScreen{}, extra: threadDiffRows},
	{where: ":branches", ctxs: pushTableCtxs(keys.TableBranches), yank: &tableScreen{kind: kindBranches}},
	{where: ":tags", ctxs: pushTableCtxs(keys.TableTags), yank: &tableScreen{kind: kindTags}},
	{where: ":commits", ctxs: pushTableCtxs(keys.TableCommits), yank: &tableScreen{kind: kindCommits}},
	{where: ":changes", ctxs: diffCtxs, yank: &diffScreen{}, extra: append(slices.Clone(markRows), threadDiffRows...)},
	{where: ":stash", ctxs: tableCtxs(keys.TableStash), yank: &tableScreen{kind: kindStash}},
	{where: ":pr", ctxs: []keys.Context{keys.Table, keys.TablePR}, yank: &prScreen{}},
	{where: ":mr", ctxs: []keys.Context{keys.Table, keys.TablePR}, yank: &prScreen{}},
	{where: ":review", ctxs: []keys.Context{keys.Table, keys.TableReview, keys.Tree}, yank: &reviewScreen{}, extra: threadReviewRows},
	{where: ":remotes", ctxs: []keys.Context{keys.Table, keys.TableRemotes}, yank: &remotesScreen{}},
	{where: ":views", ctxs: []keys.Context{keys.Table}},
	{where: ":keys", ctxs: []keys.Context{keys.Table}, skip: []keys.Action{keys.Open}},
	{where: whereText, ctxs: []keys.Context{keys.TextView}, yank: &textScreen{}},
}

var threadDiffRows = []keyRow{
	{"e, r, <C-x>", "On a thread card: show a warning. g9t does not change a thread.", ""},
	{"c", "On a thread card: write a new draft comment on the lines of the thread.", ""},
}

var threadReviewRows = []keyRow{
	{"<CR>", "On a thread row: open the diff on the thread. An outdated thread or a file thread opens its file.", ""},
	{"e, r, <C-x>", "On a thread row: show a warning. g9t does not change a thread.", ""},
}

func whereOf(s screen) string {
	switch s.(type) {
	case nil:
		return ""
	case *textScreen:
		return whereText
	}
	return ":" + s.name()
}

func (a *Model) keyRows() []keyRow {
	rows := a.bindingRows(whereGlobal, keys.Global, nil)
	rows = append(rows, a.bindingRows(whereMotion, keys.Motion, nil)...)
	for _, v := range viewKeysTable {
		rows = append(rows, a.viewKeyRows(v)...)
	}
	rows = append(rows, inputRows...)
	rows = append(rows, mouseRows...)
	rows = append(rows, commandRows()...)
	rows = append(rows, a.variableRows()...)
	return mergeRows(rows)
}

// withoutPushRows drops the push rows of one place, the place of the view below the keys view.
func (a *Model) withoutPushRows(rows []keyRow, where string) []keyRow {
	var push []keyRow
	for _, bd := range a.matcher.Bindings(keys.PushKeys) {
		push = append(push, keyRow{strings.Join(bd.Keys, ", "), bd.Hint, where})
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r keyRow) bool { return slices.Contains(push, r) })
}

func mergeRows(rows []keyRow) []keyRow {
	seen := map[keyRow]bool{}
	var out []keyRow
	for _, r := range rows {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

func (a *Model) bindingRows(where string, c keys.Context, skip []keys.Action) []keyRow {
	var rows []keyRow
	for _, bd := range a.matcher.Bindings(c) {
		if !slices.Contains(skip, bd.Action) {
			rows = append(rows, keyRow{strings.Join(bd.Keys, ", "), bd.Hint, where})
		}
	}
	return rows
}

func (a *Model) viewKeyRows(v viewKeys) []keyRow {
	var rows []keyRow
	for _, c := range v.ctxs {
		rows = append(rows, a.bindingRows(v.where, c, v.skip)...)
	}
	for _, r := range v.extra {
		r.where = v.where
		rows = append(rows, r)
	}
	if v.yank != nil {
		rows = append(rows, a.yankRows(v)...)
	}
	return append(rows, a.submitRows(v)...)
}

func (a *Model) yankRows(v viewKeys) []keyRow {
	rows := a.yankKeyRows(v.where)
	for i, f := range v.yank.yankFocuses() {
		for _, it := range f.items {
			desc := "yank menu: " + it.Desc
			if i > 0 {
				desc += " (" + f.name + ")"
			}
			rows = append(rows, keyRow{"y" + it.Key, desc, v.where})
		}
	}
	return rows
}

func (a *Model) yankKeyRows(where string) []keyRow {
	var rows []keyRow
	for _, bd := range a.matcher.Bindings(keys.Global) {
		if bd.Action == keys.Yank {
			rows = append(rows, keyRow{strings.Join(bd.Keys, ", "), bd.Hint, where})
		}
	}
	return rows
}

func allSubmitItems() []overlay.MenuItem {
	return append(slices.Clone(submitItems), submitForgeItems...)
}

func (a *Model) submitRows(v viewKeys) []keyRow {
	var key string
	for _, c := range v.ctxs {
		for _, bd := range a.matcher.Bindings(c) {
			if bd.Action == keys.Submit && key == "" {
				key = bd.Keys[0]
			}
		}
	}
	if key == "" {
		return nil
	}
	var rows []keyRow
	for _, it := range allSubmitItems() {
		rows = append(rows, keyRow{key + it.Key, "submit menu: " + it.Desc, v.where})
	}
	return rows
}

func commandRows() []keyRow {
	var rows []keyRow
	for _, c := range commandTable() {
		action := c.note
		if action == "" {
			action = c.desc
		}
		rows = append(rows, keyRow{":" + c.usage, action, whereCommand})
	}
	return rows
}

func (a *Model) variableRows() []keyRow {
	rows := []keyRow{
		{"!<text>", "Run git <text> in a floating window. No terminal.", whereGit},
		{"!!<text>", "Run git <text> with the terminal: editor, pager, prompt.", whereGit},
	}
	vars := a.rawVars()
	for _, n := range rawVarNames {
		v, ok := vars[n]
		if !ok {
			v = "(no value)"
		}
		v = text.Truncate(text.Clean(strings.ReplaceAll(v, "\n", " ")), 60)
		rows = append(rows, keyRow{"$" + n, v, whereGit})
	}
	return rows
}

var mouseRows = []keyRow{
	{"Wheel", "Scroll the pane under the pointer.", whereMouse},
	{"Shift and wheel, horizontal wheel", "Move the body pane to the left or to the right by 8 cells. The tree does not move.", whereMouse},
	{"Click", "Move the focus to the pane and the cursor to the row or line.", whereMouse},
	{"Double click", "Same as <CR>.", whereMouse},
	{"Drag", "Select free text in one pane. The release of the button copies the text.", whereMouse},
	{"Shift and drag", "The selection of the terminal itself.", whereMouse},
}

var inputRows = []keyRow{
	{"<CR>", "Run the text.", "prompt"},
	{"<Tab>", "Accept the ghost completion.", "prompt"},
	{"<Up>, <Down>", "Move in the history of the prompt.", "prompt"},
	{"<Esc>, <C-c>", "Cancel.", "prompt"},

	{"Text keys", "Change the text.", "filter input"},
	{"<CR>", "Close the input and keep the result.", "filter input"},
	{"<Esc>, <C-c>", "Close the input and remove the filter or the search.", "filter input"},

	{"<C-s>", "Save the text.", "text box"},
	{"<C-a>", "In the commit box: amend the last commit with the staged changes and keep its message. No confirmation.", "text box"},
	{"<C-a>", "In the other boxes: move to the start of the line.", "text box"},
	{"<Esc>", "Cancel. When the text changed, ask for a confirmation first.", "text box"},
	{"<C-e>", "Move the text to $VISUAL or $EDITOR, then take the result back.", "text box"},
	{"<CR>", "Add a line.", "text box"},

	{"y", "Run the action.", "confirmation"},
	{"n, <Esc>", "Cancel.", "confirmation"},
	{"<Tab>, <S-Tab>, <Left>, <Right>, h, l", "Move the focus to the other button.", "confirmation"},
	{"<CR>", "Press the focused button. The focus starts on Cancel.", "confirmation"},
	{"Stop question", "<Esc> does nothing. The focus starts on Stop, but on Continue for the quit question.", "confirmation"},

	{"j, k, <Down>, <Up>, <C-n>, <C-p>", "Move the cursor. The theme under the cursor shows at once.", "theme picker"},
	{"g, G, <Home>, <End>", "Go to the first or the last theme.", "theme picker"},
	{"<CR>", "Keep the theme.", "theme picker"},
	{"<Esc>, q", "Cancel. The theme from before comes back.", "theme picker"},

	{"j, k, <Down>, <Up>, <C-n>, <C-p>", "Move the cursor.", "remote picker"},
	{"g, G, <Home>, <End>", "Go to the first or the last remote.", "remote picker"},
	{"<CR>", "Select the remote and open the confirmation. A remote with a problem gives a warning and the picker stays open.", "remote picker"},
	{"<Esc>, q", "Cancel. Nothing is pushed.", "remote picker"},

	{"Text", "Type text to filter the rows.", "directory picker"},
	{"<Up>, <Down>, <C-n>, <C-p>", "Move the cursor.", "directory picker"},
	{"<PageUp>, <PageDown>", "Move the cursor by one page.", "directory picker"},
	{"<Home>, <End>", "Go to the first or the last row.", "directory picker"},
	{"<Tab>, <Right>", "Enter the directory under the cursor.", "directory picker"},
	{"<BS>, <Left>", "On an empty filter, <BS> goes to the parent. <Left> always goes to the parent.", "directory picker"},
	{"<CR>", "Open the repository under the cursor, or enter a plain directory.", "directory picker"},
	{"<C-o>", "Open the directory shown.", "directory picker"},
	{"<Esc>, <C-c>", "Cancel.", "directory picker"},

	{"j, k, <Down>, <Up>", "Scroll one line.", "git output"},
	{"<C-d>, <C-u>, gg, G", "Scroll half a page, go to the start, go to the end.", "git output"},
	{"y", "Copy the output.", "git output"},
	{"<C-c>", "Stop the command. It does not quit g9t.", "git output"},
	{"<Esc>, q", "Close the window after the command ends.", "git output"},
	{"Wheel", "Scroll the window.", "git output"},
}
