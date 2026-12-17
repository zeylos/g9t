package app

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

// screen is one view of the view stack.
type screen interface {
	name() string
	title() string
	init(a *Model) tea.Cmd
	update(a *Model, msg tea.Msg) tea.Cmd
	contexts(a *Model) []keys.Context
	handle(a *Model, act keys.Action) (bool, tea.Cmd)
	back(a *Model) bool
	refresh(a *Model, why refreshReason) tea.Cmd
	sides() (base, compare string, marked bool)
	legendSpecs(a *Model) [][]hintSpec
	body(width, height int) string
	tree() *tree.Model
	setSize(bodyW, bodyH, treeW, treeH int)
	setTheme(th *theme.Theme)
	setFocus(body bool, active bool)
	search(a *Model, text string, final bool) tea.Cmd
	searchLabel() string
}

// loadingNamer is an optional method of a screen: the words after "Loading" in the message row. The default is the name of the screen.
type loadingNamer interface{ loadingName() string }

type keyPrefixer interface{ keyPrefix() string }

// treeCover is a marker method of a screen that uses the full width. The file tree of a view below it does not show.
type treeCover interface{ coversTree() }

// searchSeeder is an optional method of a screen: the text that the filter input starts with.
type searchSeeder interface{ searchSeed() string }

type frame struct {
	scr  screen
	body bool
	// pr is set on the first view of a pull request. The views above it belong to the same pull request.
	pr *prContext
}

func (a *Model) top() screen {
	if len(a.stack) == 0 {
		return nil
	}
	return a.stack[len(a.stack)-1].scr
}

func (a *Model) topFrame() *frame {
	if len(a.stack) == 0 {
		return nil
	}
	return a.stack[len(a.stack)-1]
}

func (a *Model) push(s screen) tea.Cmd { return a.pushPR(s, nil) }

func (a *Model) pushPR(s screen, pr *prContext) tea.Cmd {
	a.stackChanged()
	a.stack = append(a.stack, &frame{scr: s, body: true, pr: pr})
	return tea.Batch(a.syncTarget(), s.init(a))
}

func (a *Model) pop() {
	if len(a.stack) > 1 {
		a.stackChanged()
		a.clearAhead()
		a.forgetScreen(a.stack[len(a.stack)-1].scr)
		a.stack = a.stack[:len(a.stack)-1]
		a.queueCmd(a.syncTarget())
	}
}

func (a *Model) reset(s screen) tea.Cmd { return a.resetPR(s, nil) }

func (a *Model) resetPR(s screen, pr *prContext) tea.Cmd {
	a.stackChanged()
	for _, f := range a.stack {
		a.forgetScreen(f.scr)
	}
	a.stack = []*frame{{scr: s, body: true, pr: pr}}
	return tea.Batch(a.syncTarget(), s.init(a))
}

// replaceTop puts s in the top frame. The focus of the pane stays. The loads of the old screen end.
func (a *Model) replaceTop(s screen) tea.Cmd {
	f := a.topFrame()
	a.stackChanged()
	a.forgetScreen(f.scr)
	f.scr = s
	a.adopt(s)
	return tea.Batch(a.syncTarget(), s.init(a))
}

func (a *Model) forgetScreen(s screen) {
	if k, ok := s.(keyPrefixer); ok {
		a.forgetKeys(k.keyPrefix())
	}
}

// stackChanged closes the input states that belong to the top screen.
func (a *Model) stackChanged() {
	a.stackGen++
	a.matcher.Reset()
	switch s := a.input.(type) {
	case *menuState, *searchState, *remoteAddState, *remotePickState, *tagAddState:
		a.input = nil
	case *textBoxState:
		if s.closeOnStack {
			a.input = nil
		}
	}
}

// stackLocked reports whether a text box holds text of the user, a confirmation waits for an answer, or the wait for a box keeps typed keys. A load result must not change the stack then.
func (a *Model) stackLocked() bool {
	_, confirm := a.input.(*confirmState)
	return confirm || a.textBox() != nil || a.checkWait() != nil
}

func (a *Model) textBox() *textBoxState {
	switch s := a.input.(type) {
	case *textBoxState:
		return s
	case *confirmState:
		tb, _ := s.prev.(*textBoxState)
		return tb
	}
	return nil
}

func (a *Model) inStack(s screen) bool {
	for _, f := range a.stack {
		if f.scr == s {
			return true
		}
	}
	return false
}

func (a *Model) treeOwner() *tree.Model {
	for i := len(a.stack) - 1; i >= 0; i-- {
		if _, ok := a.stack[i].scr.(treeCover); ok {
			return nil
		}
		if t := a.stack[i].scr.tree(); t != nil {
			return t
		}
	}
	return nil
}

// treeFocusable reports whether the top screen has its own tree and the tree shows.
func (a *Model) treeFocusable() bool {
	s := a.top()
	return s != nil && s.tree() != nil && a.geo.hasTree
}

func (a *Model) bodyFocus() bool {
	f := a.topFrame()
	return f == nil || f.body || !a.treeFocusable()
}

func (a *Model) setFocusBody(body bool) {
	if f := a.topFrame(); f != nil {
		f.body = body
	}
}

// hintSpec names the action of a legend hint. An empty desc takes the short text of the action, else the text of the binding.
// The zero value is an empty row.
type hintSpec struct {
	act  keys.Action
	desc string
}

func hintOf(act keys.Action, desc string) hintSpec { return hintSpec{act, desc} }

// legendShort holds the short texts that keep the legend narrow. The keys view keeps the text of the binding.
var legendShort = map[keys.Action]string{
	keys.Filter:          "filter",
	keys.Search:          "search",
	keys.SwitchPane:      "pane",
	keys.ToggleTree:      "tree",
	keys.ToggleContext:   "context",
	keys.PreviousHunk:    "prev hunk",
	keys.PreviousFile:    "prev file",
	keys.PreviousMatch:   "prev match",
	keys.PreviousComment: "prev comment",
	keys.ShowUnstaged:    "unstaged",
	keys.ShowStaged:      "staged",
}

func legendDesc(sp hintSpec, b keys.Binding) string {
	if sp.desc != "" {
		return sp.desc
	}
	if d, ok := legendShort[sp.act]; ok {
		return d
	}
	return b.Hint
}

// hintFor builds the hint of the binding of the action in the contexts, then in the global context. The key shown is the key that works.
func (a *Model) hintFor(ctxs []keys.Context, sp hintSpec) (chrome.Hint, bool) {
	if sp.act == "" {
		return chrome.Hint{}, false
	}
	for _, c := range append(slices.Clone(ctxs), keys.Global) {
		for _, b := range a.matcher.Bindings(c) {
			if b.Action == sp.act && len(b.Keys) > 0 {
				return chrome.Hint{Key: b.Keys[0], Desc: legendDesc(sp, b)}, true
			}
		}
	}
	return chrome.Hint{}, false
}

// hintColumn builds one legend column. Each spec keeps its row: an action with no binding in the contexts leaves an empty row.
func (a *Model) hintColumn(ctxs []keys.Context, specs []hintSpec) []chrome.Hint {
	out := make([]chrome.Hint, len(specs))
	for i, sp := range specs {
		out[i], _ = a.hintFor(ctxs, sp)
	}
	for len(out) > 0 && out[len(out)-1].Key == "" {
		out = out[:len(out)-1]
	}
	return out
}

// navColumn is the first legend column of each screen: prompt, git, pane switch, keys. The pane row stays empty while the tree cannot take the focus.
func (a *Model) navColumn() []chrome.Hint {
	prompt, _ := a.hintFor(nil, hintOf(keys.TUICommand, ""))
	git, _ := a.hintFor(nil, hintOf(keys.GitCommand, ""))
	showKeys, _ := a.hintFor(nil, hintOf(keys.ShowKeys, ""))
	var pane chrome.Hint
	if a.treeFocusable() {
		pane, _ = a.hintFor(nil, hintOf(keys.SwitchPane, ""))
	}
	return []chrome.Hint{prompt, git, pane, showKeys}
}

// legendColumns returns the columns of the legend: column 1, then one column for each role of the screen in the same order.
// An empty column in the middle stays, so that a later column keeps its role. Empty columns at the end go.
func (a *Model) legendColumns() [][]chrome.Hint {
	if m, ok := a.input.(*menuState); ok {
		return chunkHints(m.hints(), chrome.LegendRows)
	}
	cols := [][]chrome.Hint{a.navColumn()}
	if s := a.top(); s != nil {
		for _, specs := range s.legendSpecs(a) {
			cols = append(cols, a.hintColumn(s.contexts(a), specs))
		}
	}
	for len(cols) > 1 && len(cols[len(cols)-1]) == 0 {
		cols = cols[:len(cols)-1]
	}
	return cols
}

func chunkHints(hs []chrome.Hint, n int) [][]chrome.Hint {
	var out [][]chrome.Hint
	for i := 0; i < len(hs); i += n {
		out = append(out, hs[i:min(i+n, len(hs))])
	}
	return out
}

func (a *Model) viewPath() string {
	titles := make([]string, len(a.stack))
	for i, f := range a.stack {
		titles[i] = f.scr.title()
	}
	return strings.Join(titles, " > ")
}
