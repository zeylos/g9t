package app

import (
	"context"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

const (
	checkPass    = "✓"
	checkFail    = "✗"
	checkPending = "…"
)

type prData struct {
	client *forgeClient
	prs    []forge.PR
}

type prBody struct{ pr forge.PR }

// prScreen is the table of the open pull requests or merge requests. It has no file tree.
type prScreen struct {
	app    *Model
	id     int
	kind   forge.Kind
	client *forgeClient

	tb     *table.Model
	prs    []forge.PR
	index  map[string]int
	loaded bool
	failed bool
}

func newPRScreen(a *Model, kind forge.Kind) *prScreen {
	a.screenID++
	a.fg.last = kind
	s := &prScreen{app: a, id: a.screenID, kind: kind, client: a.fg.clients[kind], tb: table.New(a.th), index: map[string]int{}}
	s.tb.SetColumns(prColumns(a.th))
	s.tb.SetEmptyText("No open " + s.nouns())
	return s
}

// kindWord is the command that opened the view: pr for GitHub, mr for GitLab.
func (s *prScreen) kindWord() string {
	if s.kind == forge.GitLab {
		return "mr"
	}
	return "pr"
}

func (s *prScreen) nouns() string { return s.kind.Noun() + "s" }

func (s *prScreen) keyPrefix() string { return "pr." + strconv.Itoa(s.id) + "." }

func (s *prScreen) key(stage string) string { return s.keyPrefix() + stage }

func (s *prScreen) name() string { return s.kindWord() }

func (s *prScreen) loadingName() string { return s.nouns() }

func (s *prScreen) title() string {
	t := s.kindWord()
	if s.loaded {
		t += "(" + strconv.Itoa(s.tb.Total()) + ")"
	}
	return t
}

func (s *prScreen) firstPending() bool { return !s.loaded && !s.failed }

func (s *prScreen) init(a *Model) tea.Cmd {
	s.tb.SetLoading(true)
	return s.loadRows(a)
}

func (s *prScreen) loadRows(a *Model) tea.Cmd {
	get := a.clientOr(s.kind)
	return load(a, s.key("rows"), func(ctx context.Context) (prData, error) {
		cl, err := get(ctx)
		if err != nil {
			return prData{}, err
		}
		d := prData{client: cl}
		if err := cl.f.Check(ctx); err != nil {
			return d, err
		}
		d.prs, err = cl.f.List(ctx)
		return d, err
	})
}

func (s *prScreen) update(a *Model, msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case loaded[prData]:
		if m.key == s.key("rows") && a.current(m.key, m.seq) {
			return s.onRows(a, m)
		}
	case loaded[prBody]:
		if m.key == s.key("body") && a.current(m.key, m.seq) {
			return s.onBody(a, m)
		}
	}
	return nil
}

func (s *prScreen) onRows(a *Model, m loaded[prData]) tea.Cmd {
	s.tb.SetLoading(false)
	if m.value.client != nil {
		a.fg.setClient(m.value.client)
		s.client = m.value.client
	}
	if m.err != nil {
		line, _ := forge.Describe(m.err)
		if !s.loaded {
			s.failed = true
			a.clearAhead()
			s.tb.SetEmptyText(text.Clean(line))
		}
		return a.forgeFail(strings.ToUpper(s.nouns()[:1])+s.nouns()[1:], m.err)
	}
	s.loaded, s.failed = true, false
	s.prs = m.value.prs
	s.tb.SetEmptyText("No open " + s.nouns())
	s.apply()
	return nil
}

func (s *prScreen) apply() {
	now := s.app.now()
	s.index = make(map[string]int, len(s.prs))
	rows := make([]table.Row, len(s.prs))
	for i, pr := range s.prs {
		id := strconv.Itoa(pr.Number)
		s.index[id] = i
		title := text.Clean(pr.Title)
		if pr.Draft && !strings.HasPrefix(strings.ToLower(title), "draft:") {
			title = "Draft: " + title
		}
		rows[i] = table.Row{ID: id, Cells: []string{
			s.client.repo.Ref(pr.Number), title, text.Clean(pr.Author), text.Clean(pr.HeadBranch), prState(pr), age(now, pr.Updated),
		}}
	}
	s.tb.SetRows(rows)
}

func prState(pr forge.PR) string {
	var review string
	switch pr.Review {
	case forge.ReviewApproved, forge.ReviewChanges, forge.ReviewPending:
		review = pr.Review
	}
	var checks string
	switch pr.Checks {
	case forge.ChecksPass:
		checks = checkPass
	case forge.ChecksFail:
		checks = checkFail
	case forge.ChecksPending:
		checks = checkPending
	}
	return strings.TrimSpace(review + " " + checks)
}

// prTitleMin is the least width of the TITLE column. A narrower table hides BRANCH first, then AUTHOR.
const prTitleMin = 30

func prColumns(th *theme.Theme) []table.Column {
	return []table.Column{
		{Title: "NUMBER", Style: th.TableID},
		{Title: "TITLE", Flex: true, MinFlex: prTitleMin},
		{Title: "AUTHOR", Max: 16, Style: th.TableName, Drop: 2},
		{Title: "BRANCH", Max: 24, Style: th.TableDim, Drop: 1},
		{Title: "STATE"},
		{Title: "AGE", Style: th.TableDim},
	}
}

func (s *prScreen) cursorPR() (forge.PR, bool) {
	r, ok := s.tb.Cursor()
	if !ok {
		return forge.PR{}, false
	}
	i, ok := s.index[r.ID]
	if !ok {
		return forge.PR{}, false
	}
	return s.prs[i], true
}

func (s *prScreen) selectedPRs() []forge.PR {
	var out []forge.PR
	for _, r := range s.tb.Selected() {
		if i, ok := s.index[r.ID]; ok {
			out = append(out, s.prs[i])
		}
	}
	return out
}

func (s *prScreen) contexts(*Model) []keys.Context {
	return []keys.Context{keys.TablePR, keys.Table}
}

func (s *prScreen) helpContexts() []keys.Context { return s.contexts(nil) }

func (s *prScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	switch act {
	case keys.Filter, keys.Search:
		return true, a.openSearch()
	case keys.Open:
		return true, s.openDiff(a)
	case keys.ShowCommits:
		return true, s.openCommits(a)
	case keys.ShowMessage:
		return true, s.showBody(a)
	}
	return s.tb.Handle(act), nil
}

func (s *prScreen) openDiff(a *Model) tea.Cmd {
	pr, ok := s.cursorPR()
	if !ok {
		return nil
	}
	return a.fetchPR(s, s.client, pr, func(a *Model, c *prContext) tea.Cmd { return a.showPRDiff(c) })
}

func (s *prScreen) openCommits(a *Model) tea.Cmd {
	pr, ok := s.cursorPR()
	if !ok {
		return nil
	}
	return a.fetchPR(s, s.client, pr, func(a *Model, c *prContext) tea.Cmd { return a.showPRCommits(c) })
}

func (s *prScreen) showBody(a *Model) tea.Cmd {
	pr, ok := s.cursorPR()
	if !ok {
		return nil
	}
	f := s.client.f
	return load(a, s.key("body"), func(ctx context.Context) (prBody, error) {
		full, err := f.Get(ctx, pr.Number)
		return prBody{pr: full}, err
	})
}

func (s *prScreen) onBody(a *Model, m loaded[prBody]) tea.Cmd {
	if m.err != nil {
		return a.forgeFail("Description", m.err)
	}
	if a.top() != screen(s) || a.stackLocked() {
		return nil
	}
	pr := m.value.pr
	body := strings.TrimSpace(text.CleanKeepNewlines(pr.Body))
	if body == "" {
		body = "No description"
	}
	title := s.client.repo.Ref(pr.Number) + " " + text.Clean(pr.Title)
	return a.push(newTextScreen(a, "description", title, body))
}

func (s *prScreen) back(a *Model) bool {
	if s.tb.ClearSelection() {
		return true
	}
	if s.tb.Filter() != "" {
		s.tb.SetFilter("")
		return true
	}
	return false
}

// refresh loads the list only for the refresh key, and only when the table is the top view. Each load is a request to the forge.
func (s *prScreen) refresh(a *Model, why refreshReason) tea.Cmd {
	if why != refreshManual || a.top() != screen(s) {
		return nil
	}
	a.fg.dropClient(s.kind)
	return s.reloadRows(a)
}

func (s *prScreen) reloadRows(a *Model) tea.Cmd {
	s.tb.SetLoading(true)
	return s.loadRows(a)
}

func (s *prScreen) sides() (string, string, bool) {
	pr, ok := s.cursorPR()
	if !ok {
		return "", "", false
	}
	return text.Clean(pr.BaseBranch), s.client.repo.Ref(pr.Number) + " " + text.Clean(pr.HeadBranch), false
}

func (s *prScreen) legendSpecs(*Model) [][]hintSpec {
	return [][]hintSpec{
		{hintOf(keys.Open, ""), hintOf(keys.ShowCommits, ""), hintOf(keys.ShowMessage, ""), hintOf(keys.Yank, "")},
		{hintOf(keys.Filter, "")},
	}
}

func (s *prScreen) body(width, height int) string { return s.tb.View() }

func (s *prScreen) tree() *tree.Model { return nil }

func (s *prScreen) setSize(bodyW, bodyH, _, _ int) { s.tb.SetSize(bodyW, bodyH) }

func (s *prScreen) setTheme(th *theme.Theme) {
	s.tb.SetTheme(th)
	s.tb.SetColumns(prColumns(th))
}

func (s *prScreen) setFocus(body bool, active bool) { s.tb.SetFocused(body && active) }

func (s *prScreen) search(a *Model, q string, final bool) tea.Cmd {
	s.tb.SetFilter(q)
	return nil
}

func (s *prScreen) searchLabel() string { return s.tb.Filter() }

func (s *prScreen) wheel(_ *Model, pane string, delta int) {
	if pane == paneBody {
		s.tb.Scroll(delta)
	}
}

func (s *prScreen) click(a *Model, pane string, y int, double bool) tea.Cmd {
	if pane != paneBody || !s.tb.Click(y) {
		return nil
	}
	if double {
		return s.openDiff(a)
	}
	return nil
}

func prYankItems() []overlay.MenuItem {
	return []overlay.MenuItem{
		{Key: "u", Desc: "URL", ID: "url"},
		{Key: "n", Desc: "number", ID: "number"},
		{Key: "b", Desc: "head branch", ID: "branch"},
	}
}

func (s *prScreen) yankFocuses() []yankFocus { return []yankFocus{{"table", prYankItems()}} }

func (s *prScreen) yank(a *Model) (overlay.Menu, func(id string) tea.Cmd) {
	return overlay.Menu{Title: "Yank", Items: prYankItems()}, func(id string) tea.Cmd {
		var lines []string
		for _, pr := range s.selectedPRs() {
			switch id {
			case "url":
				lines = append(lines, text.Clean(pr.URL))
			case "number":
				lines = append(lines, strconv.Itoa(pr.Number))
			case "branch":
				lines = append(lines, text.Clean(pr.HeadBranch))
			}
		}
		if len(lines) == 0 {
			return a.warn(nothingToCopy)
		}
		return a.copy(strings.Join(lines, "\n"))
	}
}
