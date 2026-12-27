package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

type moreResult struct {
	skip    int
	commits []git.Commit
	push    pushState
}

type previewResult struct {
	key      string
	volatile bool
	files    []git.FileChange
}

type pvEntry struct {
	files    []git.FileChange
	volatile bool
}

// previewTick fires when the cursor of a table rested for previewDelay.
type previewTick struct{ id, n int }

const previewDelay = 100 * time.Millisecond

type textResult struct{ text string }

type yankResult struct{ text string }

// tableScreen is the table view of branches, tags, commits or stash entries, with the preview tree.
type tableScreen struct {
	app      *Model
	id       int
	kind     string
	ref      string
	refLabel string
	// exclude limits the commit table to the commits that are not reachable from this ref.
	exclude string
	// remote limits the branch table to the remote branches that this remote owns.
	remote string

	tb          *table.Model
	tr          *tree.Model
	bodyFocused bool

	data     tableData
	rows     []rowInfo
	index    map[string]int
	loaded   bool
	failed   bool
	more     bool
	moreBusy bool
	rowsBusy bool
	dirty    bool
	placeAt  int

	// focusAfterLoad is the row id that the cursor goes to when rows with it come. A key or a click of the user clears it.
	focusAfterLoad string

	// afterCheck is the action that waits for the check of a commit. checkRow and checkMark are the row and the mark at the key.
	afterCheck func(a *Model) tea.Cmd
	checkRow   rowInfo
	checkMark  tableMark

	pvKey    string
	pvSet    bool
	pvStatus bool
	pvN      int
	pvCache  map[string]pvEntry
}

func newTableScreen(a *Model, kind, ref, label string) *tableScreen {
	a.screenID++
	s := &tableScreen{
		app:         a,
		id:          a.screenID,
		kind:        kind,
		ref:         ref,
		refLabel:    text.Clean(label),
		tb:          table.New(a.th),
		tr:          tree.New(a.th),
		bodyFocused: true,
		index:       map[string]int{},
		pvCache:     map[string]pvEntry{},
	}
	s.tb.SetColumns(tableColumns(kind, a.th))
	s.tb.SetEmptyText(emptyText(kind))
	s.tr.SetTitle("Preview")
	s.tr.SetEmptyText(loadingText)
	return s
}

func (s *tableScreen) keyPrefix() string { return "table." + strconv.Itoa(s.id) + "." }

func (s *tableScreen) key(stage string) string { return s.keyPrefix() + stage }

func (s *tableScreen) name() string { return s.kind }

func (s *tableScreen) title() string {
	t := s.kind
	if s.loaded {
		t += "(" + strconv.Itoa(s.tb.Total()) + ")"
	}
	if s.kind == kindCommits && s.refLabel != "" {
		t += " " + s.refLabel
	}
	if s.remote != "" {
		t += " " + text.Clean(s.remote)
	}
	if s.kind == kindTags {
		t += s.remoteTitle()
	}
	return t
}

func (s *tableScreen) remoteTitle() string {
	if s.app.tagRead != nil {
		return tagReadingTitle
	}
	if !s.loaded {
		return ""
	}
	names := make([]string, len(s.data.remoteUnread))
	for i, n := range s.data.remoteUnread {
		names[i] = text.Clean(n)
	}
	switch {
	case !s.data.remoteRead.IsZero():
		t := " · remote tags read " + s.readTime()
		if len(names) > 0 {
			t += ", not " + strings.Join(names, ", ")
		}
		return t
	case len(names) > 0 && s.app.tagStore().wasEntered(s.app.repo.Root()):
		return " · remote tags not read: " + strings.Join(names, ", ")
	}
	return ""
}

// readTime shows the date only when the read is not of today.
func (s *tableScreen) readTime() string {
	now := s.app.now()
	at := s.data.remoteRead.In(now.Location())
	ay, am, ad := at.Date()
	ny, nm, nd := now.Date()
	if ay != ny || am != nm || ad != nd {
		return at.Format("2006-01-02 15:04")
	}
	return at.Format("15:04")
}

func (s *tableScreen) firstPending() bool { return !s.loaded && !s.failed }

func (s *tableScreen) init(a *Model) tea.Cmd {
	s.tb.SetLoading(true)
	s.tr.SetLoading(true)
	if s.kind == kindTags {
		return tea.Batch(s.loadRows(a), a.startEntryRead())
	}
	return s.loadRows(a)
}

func (s *tableScreen) loadRows(a *Model) tea.Cmd {
	kind, ref, exclude, remote := s.kind, s.ref, s.exclude, s.remote
	n := max(len(s.data.commits), commitPage)
	s.rowsBusy = true
	store := a.tagStore()
	return load(a, s.key("rows"), func(ctx context.Context) (tableData, error) {
		return readTable(ctx, a.repo, store, kind, ref, exclude, remote, n)
	})
}

func readTable(ctx context.Context, repo *git.Repo, store *remoteTagStore, kind, ref, exclude, remote string, n int) (tableData, error) {
	d := tableData{limit: n}
	var err error
	if d.head, err = repo.Head(ctx); err != nil {
		return d, err
	}
	switch kind {
	case kindBranches:
		if remote != "" {
			d.branches, err = remoteBranches(ctx, repo, remote)
			d.scoped = true
		} else {
			d.branches, err = repo.Branches(ctx)
		}
	case kindTags:
		if d.tags, err = repo.Tags(ctx); err == nil {
			err = readRemoteTagData(ctx, repo, store, &d)
		}
	case kindCommits:
		d.commits, err = repo.CommitsRange(ctx, exclude, rowsRef(ref, exclude, d.head), 0, n)
		if err == nil {
			d.signs = showsHead(ref, d.head)
			d.push = readPushState(ctx, repo, d.signs, d.head.Hash, len(d.commits))
		}
	default:
		d.stashes, err = repo.Stashes(ctx)
	}
	return d, err
}

func remoteBranches(ctx context.Context, repo *git.Repo, remote string) ([]git.Branch, error) {
	owned, err := repo.RemoteBranches(ctx, remote)
	if err != nil || len(owned) == 0 {
		return nil, err
	}
	all, err := repo.Branches(ctx)
	if err != nil {
		return nil, err
	}
	keep := make(map[string]bool, len(owned))
	for _, ref := range owned {
		keep[ref] = true
	}
	return slices.DeleteFunc(all, func(b git.Branch) bool { return !keep[b.Ref] }), nil
}

func (s *tableScreen) update(a *Model, msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case loaded[tableData]:
		if m.key == s.key("rows") && a.current(m.key, m.seq) {
			return s.onRows(a, m)
		}
	case loaded[moreResult]:
		if m.key == s.key("more") && a.current(m.key, m.seq) {
			return s.onMore(a, m)
		}
	case loaded[previewResult]:
		if m.key == s.key("preview") && a.current(m.key, m.seq) {
			return s.onPreview(a, m)
		}
	case loaded[remoteCommitCheck]:
		if m.key == s.key("commit") && a.current(m.key, m.seq) {
			return s.onCommitCheck(a, m)
		}
	case loaded[textResult]:
		if m.key == s.key("text") && a.current(m.key, m.seq) {
			return s.onText(a, m)
		}
	case loaded[historyCheck]:
		if m.key == s.key("history") && a.current(m.key, m.seq) {
			return s.onHistoryCheck(a, m)
		}
	case loaded[git.ResetInfo]:
		if m.key == s.key("reset") && a.current(m.key, m.seq) {
			return s.onResetCheck(a, m)
		}
	case loaded[deleteCheck]:
		if m.key == s.key("delete") && a.current(m.key, m.seq) {
			return s.onDeleteCheck(a, m)
		}
	case loaded[yankResult]:
		if m.key == s.key("yank") && a.current(m.key, m.seq) {
			if m.err != nil {
				return a.warn("Yank: " + firstLine(m.err))
			}
			return a.copy(m.value.text)
		}
	}
	return nil
}

func (s *tableScreen) onRows(a *Model, m loaded[tableData]) tea.Cmd {
	s.rowsBusy = false
	cmd := s.applyRows(a, m)
	if s.dirty {
		s.dirty = false
		if a.inStack(s) {
			return tea.Batch(cmd, s.refresh(a, refreshFull))
		}
	}
	return cmd
}

func (s *tableScreen) applyRows(a *Model, m loaded[tableData]) tea.Cmd {
	s.tb.SetLoading(false)
	if m.err != nil {
		s.placeAt = 0
		s.failed = true
		s.treeReady()
		return s.loadFailed(a, m.err)
	}
	var wasID string
	if c, ok := s.tb.Cursor(); ok {
		wasID = c.ID
	}
	wasVisible := s.tb.VisibleIDs()
	s.loaded = true
	s.data = m.value
	s.more = s.kind == kindCommits && len(s.data.commits) >= s.data.limit
	s.pvCache = map[string]pvEntry{}
	s.apply()
	if s.placeAt > 0 && !s.dirty {
		s.placeCursor()
	}
	s.keepRemoteCursor(a, wasVisible, wasID)
	if _, ok := s.index[s.focusAfterLoad]; ok {
		s.tb.SelectID(s.focusAfterLoad)
		s.focusAfterLoad = ""
	}
	return tea.Batch(s.syncPreview(a, true), s.loadMore(a))
}

// keepRemoteCursor stops the table clamp from putting the cursor on an unrelated local tag when a read removes its remote row.
func (s *tableScreen) keepRemoteCursor(a *Model, was []string, id string) {
	if _, ok := s.index[id]; ok || !strings.HasPrefix(id, "remotetag:") {
		return
	}
	pos := slices.Index(was, id)
	if pos < 0 {
		return
	}
	now := s.tb.VisibleIDs()
	remains := func(x string) bool { return strings.HasPrefix(x, "remotetag:") && slices.Contains(now, x) }
	target := ""
	if i := slices.IndexFunc(was[pos+1:], remains); i >= 0 {
		target = was[pos+1+i]
	}
	for j := pos - 1; j >= 0 && target == ""; j-- {
		if remains(was[j]) {
			target = was[j]
		}
	}
	if target == "" && len(now) > 0 {
		target = now[0]
	}
	if target != "" {
		s.tb.SelectID(target)
	}
	a.clearAhead()
}

func (s *tableScreen) loadFailed(a *Model, err error) tea.Cmd {
	if !s.loaded {
		a.clearAhead()
	}
	var nf *git.RefNotFoundError
	switch {
	case errors.As(err, &nf):
		cmd := a.warn("Not found: " + shortRef(nf.Name))
		if !s.loaded && a.top() == screen(s) && len(a.stack) > 1 && !a.stackLocked() {
			a.pop()
		}
		return cmd
	case s.loaded:
		return a.warn(strings.ToUpper(s.kind[:1]) + s.kind[1:] + ": " + firstLine(err))
	}
	return a.fail(strings.ToUpper(s.kind[:1])+s.kind[1:], err)
}

// apply puts the data in the table. The table keeps the cursor on its row.
func (s *tableScreen) apply() {
	s.rows = buildRows(s.kind, s.data, s.app.now())
	s.index = make(map[string]int, len(s.rows))
	for i, r := range s.rows {
		s.index[r.id] = i
	}
	s.tb.SetColumns(tableColumns(s.kind, s.app.th))
	s.tb.SetRows(tableRows(s.rows, s.app.th))
	s.tb.SetMarked(s.app.tables.mark.id)
}

func (s *tableScreen) treeReady() {
	s.tr.SetLoading(false)
	s.tr.SetEmptyText(noChanges)
}

func (s *tableScreen) rowOf(id string) *rowInfo {
	if i, ok := s.index[id]; ok {
		return &s.rows[i]
	}
	return nil
}

func (s *tableScreen) cursorInfo() (*rowInfo, bool) {
	r, ok := s.tb.Cursor()
	if !ok {
		return nil, false
	}
	info := s.rowOf(r.ID)
	return info, info != nil
}

func (s *tableScreen) selectedInfos() []*rowInfo {
	var out []*rowInfo
	for _, r := range s.tb.Selected() {
		if info := s.rowOf(r.ID); info != nil {
			out = append(out, info)
		}
	}
	return out
}

func (s *tableScreen) loadMore(a *Model) tea.Cmd {
	if s.kind != kindCommits || !s.loaded || !s.more || s.moreBusy || s.rowsBusy || !s.tb.AtLastRow() {
		return nil
	}
	s.moreBusy = true
	skip, exclude, signs, head := len(s.data.commits), s.exclude, s.data.signs, s.data.head
	ref := rowsRef(s.ref, exclude, head)
	return load(a, s.key("more"), func(ctx context.Context) (moreResult, error) {
		cs, err := a.repo.CommitsRange(ctx, exclude, ref, skip, commitPage)
		if err != nil {
			return moreResult{}, err
		}
		return moreResult{skip: skip, commits: cs, push: readPushState(ctx, a.repo, signs, head.Hash, skip+len(cs))}, nil
	})
}

func (s *tableScreen) onMore(a *Model, m loaded[moreResult]) tea.Cmd {
	s.moreBusy = false
	if m.err != nil {
		return a.warn("Commits: " + firstLine(m.err))
	}
	if m.value.skip != len(s.data.commits) {
		return s.loadMore(a)
	}
	seen := make(map[string]bool, len(s.data.commits))
	for _, c := range s.data.commits {
		seen[c.Hash] = true
	}
	for _, c := range m.value.commits {
		if !seen[c.Hash] {
			s.data.commits = append(s.data.commits, c)
		}
	}
	s.more = len(m.value.commits) >= commitPage
	s.data.push = m.value.push
	s.apply()
	return nil
}

// afterMove starts the loads that a new cursor row needs. The preview of an uncached row starts after previewDelay.
func (s *tableScreen) afterMove(a *Model) tea.Cmd {
	return tea.Batch(s.schedulePreview(a), s.loadMore(a))
}

func (s *tableScreen) schedulePreview(a *Model) tea.Cmd {
	s.pvN++
	t, ok := s.previewTarget()
	if !ok {
		return s.syncPreview(a, false)
	}
	key := pairKey(t.pair)
	if _, hit := s.pvCache[key]; hit || (s.pvSet && key == s.pvKey) {
		return s.syncPreview(a, false)
	}
	return a.after(previewDelay, previewTick{id: s.id, n: s.pvN})
}

func (a *Model) onPreviewTick(m previewTick) tea.Cmd {
	for _, f := range a.stack {
		if s, ok := f.scr.(*tableScreen); ok && s.id == m.id && s.pvN == m.n {
			return s.syncPreview(a, false)
		}
	}
	return nil
}

func (s *tableScreen) previewTarget() (target, bool) {
	r, ok := s.cursorInfo()
	if !ok || r.missingText() != "" {
		return target{}, false
	}
	t := s.openTarget(r)
	t.check = s.remoteHashes(r)
	return t, true
}

// syncPreview starts the load of the preview when the pair of the cursor row changes.
func (s *tableScreen) syncPreview(a *Model, force bool) tea.Cmd {
	t, ok := s.previewTarget()
	key := ""
	if ok {
		key = pairKey(t.pair)
	}
	if !force && s.pvSet && key == s.pvKey {
		return nil
	}
	s.pvKey, s.pvSet = key, true
	loadKey := s.key("preview")
	if !ok {
		s.pvStatus = false
		a.invalidate(loadKey)
		s.tr.SetItems(nil)
		s.treeReady()
		return nil
	}
	volatile := pairHasStatusSide(t.pair) || pairHasHead(t.pair)
	s.pvStatus = volatile
	if e, hit := s.pvCache[key]; hit {
		a.invalidate(loadKey)
		s.setPreview(e.files)
		return nil
	}
	s.tr.SetLoading(true)
	pair, check, store := t.pair, t.check, a.tagStore()
	return load(a, loadKey, func(ctx context.Context) (previewResult, error) {
		res := previewResult{key: key, volatile: volatile}
		for _, h := range check {
			ok, err := a.repo.CommitExists(ctx, h)
			if err != nil {
				return res, err
			}
			store.noteCommit(a.repo.Root(), h, ok)
			if !ok {
				return res, &git.RefNotFoundError{Name: h}
			}
		}
		if pair.Kind == git.PairChanges {
			c, err := a.repo.Changes(ctx)
			res.files = changeFiles(c)
			return res, err
		}
		rp, err := a.repo.Resolve(ctx, pair)
		if err != nil {
			return res, err
		}
		res.files, err = a.readFiles(ctx, rp)
		return res, err
	})
}

func (s *tableScreen) setPreview(files []git.FileChange) {
	items := make([]tree.Item, len(files))
	for i, f := range files {
		items[i] = tree.Item{Path: treePath(f), Status: f.Status}
	}
	s.tr.SetItems(items)
	s.treeReady()
}

func (s *tableScreen) onPreview(a *Model, m loaded[previewResult]) tea.Cmd {
	if m.value.key != s.pvKey {
		return nil
	}
	var nf *git.RefNotFoundError
	switch {
	case m.err == nil:
	case errors.Is(m.err, git.ErrNoMergeBase), errors.Is(m.err, git.ErrSameSides), errors.As(m.err, &nf):
		m.value.files = nil
	default:
		s.tr.SetItems(nil)
		s.treeReady()
		return a.warn("Preview: " + firstLine(m.err))
	}
	s.pvCache[m.value.key] = pvEntry{files: m.value.files, volatile: m.value.volatile}
	s.setPreview(m.value.files)
	return nil
}

func (s *tableScreen) contexts(a *Model) []keys.Context {
	var ctxs []keys.Context
	if s.bodyFocused {
		ctxs = []keys.Context{keys.Table, s.kindContext()}
	} else {
		ctxs = []keys.Context{keys.Tree, keys.TreeDiff}
	}
	if (s.kind == kindBranches || s.kind == kindCommits || (s.kind == kindTags && s.bodyFocused)) && a.pushKeysAllowed() {
		ctxs = append(ctxs, keys.PushKeys)
	}
	return ctxs
}

func (s *tableScreen) kindContext() keys.Context {
	switch s.kind {
	case kindBranches:
		return keys.TableBranches
	case kindTags:
		return keys.TableTags
	case kindCommits:
		return keys.TableCommits
	}
	return keys.TableStash
}

func (s *tableScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	s.focusAfterLoad = ""
	if act == keys.Filter || act == keys.Search {
		return true, a.openSearch()
	}
	if !s.bodyFocused {
		switch act {
		case keys.Open:
			return true, s.openTreeFile(a)
		case keys.Submit, keys.Stage, keys.Unstage, keys.Discard:
			return true, a.warn("Not available in the preview")
		case keys.NextFile, keys.PreviousFile:
			return true, nil
		}
		return s.tr.Handle(act), nil
	}
	switch act {
	case keys.Open:
		return true, s.open(a)
	case keys.MarkBase:
		return true, s.markRow(a)
	case keys.ShowCommits:
		return true, s.showCommits(a)
	case keys.ShowMessage:
		return true, s.showMessage(a)
	case keys.Reword:
		return true, s.startRewrite(a, git.RebaseReword)
	case keys.ResetAuthors:
		return true, s.startRewrite(a, git.RebaseResetAuthors)
	case keys.ResetMixed:
		return true, s.startResetMixed(a)
	case keys.RebaseInteractive:
		if s.kind == kindCommits {
			return true, s.startInteractiveRebase(a)
		}
	case keys.DropStash, keys.DeleteBranch, keys.DeleteTag:
		return true, s.startDelete(a, act)
	case keys.AddTag:
		if s.kind == kindTags {
			return true, s.startAddTag(a)
		}
	case keys.Pull:
		if s.kind == kindBranches {
			return true, s.startPull(a)
		}
	case keys.SwitchBranch:
		if s.kind == kindBranches {
			return true, s.startSwitch(a)
		}
	case keys.RebaseBranch:
		if s.kind == kindBranches {
			return true, s.startRebase(a)
		}
	}
	if s.tb.Handle(act) {
		return true, s.afterMove(a)
	}
	return false, nil
}

func (s *tableScreen) markRow(a *Model) tea.Cmd {
	r, ok := s.cursorInfo()
	if !ok {
		return nil
	}
	if r.ref == "" {
		return a.warn("No ref on this row")
	}
	if a.tables.mark.id == r.id {
		return a.setMark(tableMark{})
	}
	row := *r
	return s.afterCommitCheck(a, r, func(a *Model) tea.Cmd {
		return a.setMark(tableMark{id: row.id, ref: row.ref, label: row.markLabel()})
	})
}

func (r *rowInfo) markLabel() string { return r.name }

func (s *tableScreen) openTarget(r *rowInfo) target {
	if s.kind == kindCommits && s.tb.HasSelection() {
		if rows := s.selectedInfos(); len(rows) > 0 {
			return rangeTarget(rows)
		}
	}
	return rowTarget(r, s.app.tables.mark)
}

func (s *tableScreen) open(a *Model) tea.Cmd {
	r, ok := s.cursorInfo()
	if !ok {
		return nil
	}
	row := *r
	return s.afterCommitCheck(a, r, func(a *Model) tea.Cmd { return s.openDiff(a, s.openTarget(&row), "") })
}

func (s *tableScreen) openTreeFile(a *Model) tea.Cmd {
	path, ok := s.tr.Open()
	if !ok {
		return nil
	}
	t, ok := s.previewTarget()
	if !ok {
		return nil
	}
	return s.openDiff(a, t, path)
}

func (s *tableScreen) openDiff(a *Model, t target, path string) tea.Cmd {
	var want *diffWant
	if path != "" {
		want = &diffWant{path: path}
	}
	cmd := a.showDiffAt(t.pair, t.bl, t.cl, modePush, want)
	if t.usesMark && a.opening != nil {
		a.opening.clearMark = true
		a.opening.mark = a.tables.mark
	}
	if a.opening != nil {
		a.opening.headBase = t.headBase
	}
	return cmd
}

func (s *tableScreen) showCommits(a *Model) tea.Cmd {
	r, ok := s.cursorInfo()
	if !ok || (r.kind != rowBranch && r.kind != rowTag && r.kind != rowRemoteTag && r.kind != rowChanges) {
		return nil
	}
	row := *r
	return s.afterCommitCheck(a, r, func(a *Model) tea.Cmd {
		if row.ref == "" {
			return a.push(newTableScreen(a, kindCommits, "", ""))
		}
		return a.push(newTableScreen(a, kindCommits, row.ref, row.name))
	})
}

func (s *tableScreen) showMessage(a *Model) tea.Cmd {
	r, ok := s.cursorInfo()
	if !ok || (r.kind != rowCommit && r.kind != rowTag && r.kind != rowRemoteTag) {
		return nil
	}
	hash, tag, isTag := r.hash, r.tag, r.kind == rowTag
	return s.afterCommitCheck(a, r, func(a *Model) tea.Cmd {
		return load(a, s.key("text"), func(ctx context.Context) (textResult, error) {
			var out string
			var err error
			if isTag {
				out, err = a.repo.TagMessage(ctx, tag)
			} else {
				out, err = a.repo.CommitMessage(ctx, hash)
			}
			return textResult{text: out}, err
		})
	})
}

func (s *tableScreen) onText(a *Model, m loaded[textResult]) tea.Cmd {
	switch {
	case errors.Is(m.err, git.ErrNoTagMessage):
		return a.warn("No tag message")
	case m.err != nil:
		return a.warn("Message: " + firstLine(m.err))
	case a.top() != screen(s) || a.stackLocked():
		return nil
	}
	return a.push(newTextScreen(a, "message", "message", m.value.text))
}

func (s *tableScreen) back(a *Model) bool {
	if s.bodyFocused {
		if s.clearTableSelection(a) || s.tr.ClearSelection() {
			return true
		}
		if s.clearFilter(s.tb.Filter, s.tb.SetFilter) || s.clearFilter(s.tr.Filter, s.tr.SetFilter) {
			return true
		}
	} else {
		if s.tr.ClearSelection() || s.clearTableSelection(a) {
			return true
		}
		if s.clearFilter(s.tr.Filter, s.tr.SetFilter) || s.clearFilter(s.tb.Filter, s.tb.SetFilter) {
			return true
		}
	}
	return false
}

// clearTableSelection removes the selection of the rows. The selection decides the target of <CR>, so the preview changes with it.
func (s *tableScreen) clearTableSelection(a *Model) bool {
	if !s.tb.ClearSelection() {
		return false
	}
	a.queueCmd(s.schedulePreview(a))
	return true
}

func (s *tableScreen) clearFilter(get func() string, set func(string)) bool {
	if get() == "" {
		return false
	}
	set("")
	return true
}

func (s *tableScreen) refresh(a *Model, why refreshReason) tea.Cmd {
	if why == refreshStatus {
		return s.dropStatusPreviews(a)
	}
	if s.rowsBusy {
		s.dirty = true
		return nil
	}
	if why == refreshManual {
		a.tagStore().forgetCommits(a.repo.Root())
	}
	s.moreBusy = false
	a.invalidate(s.key("more"))
	s.pvCache = map[string]pvEntry{}
	s.tb.SetLoading(true)
	return s.loadRows(a)
}

// dropStatusPreviews forgets the previews of working tree pairs, and reloads the one of the cursor row.
func (s *tableScreen) dropStatusPreviews(a *Model) tea.Cmd {
	for k, e := range s.pvCache {
		if e.volatile {
			delete(s.pvCache, k)
		}
	}
	if s.pvSet && s.pvStatus {
		return s.syncPreview(a, true)
	}
	return nil
}

func (s *tableScreen) headName() string { return headDisplay(s.data.head) }

func (s *tableScreen) sides() (string, string, bool) {
	r, ok := s.cursorInfo()
	var t target
	if ok {
		t = s.openTarget(r)
	}
	marked := s.app.tables.mark.set() && (!ok || t.usesMark)
	if !ok {
		if marked {
			return s.app.tables.mark.label, "", true
		}
		return "", "", false
	}
	base, compare := t.bl, t.cl
	if marked {
		base = s.app.tables.mark.label
	} else if t.headBase {
		base = s.headName()
	}
	if base == "" && t.pair.Base.Kind == git.SideIndex {
		base = "index"
	}
	if compare == "" {
		switch t.pair.Compare.Kind {
		case git.SideWorktree:
			compare = "working tree (" + s.headName() + ")"
		case git.SideIndex:
			compare = "index (" + s.headName() + ")"
		}
	}
	return base, compare, marked
}

func (s *tableScreen) legendSpecs(*Model) [][]hintSpec {
	open, yank := hintOf(keys.Open, ""), hintOf(keys.Yank, "")
	mark, show := hintOf(keys.MarkBase, ""), hintOf(keys.ShowMessage, "show")
	var read, extra []hintSpec
	switch s.kind {
	case kindBranches:
		read = []hintSpec{open, hintOf(keys.ShowCommits, ""), mark, yank}
		extra = []hintSpec{hintOf(keys.Pull, ""), hintOf(keys.SwitchBranch, ""), hintOf(keys.RebaseBranch, ""), hintOf(keys.DeleteBranch, "")}
	case kindTags:
		read = []hintSpec{open, show, mark, yank}
		extra = []hintSpec{hintOf(keys.AddTag, ""), hintOf(keys.Push, ""), {}, hintOf(keys.DeleteTag, "")}
	case kindCommits:
		read = []hintSpec{open, show, mark, yank}
		extra = []hintSpec{hintOf(keys.Reword, ""), hintOf(keys.ResetAuthors, ""), hintOf(keys.RebaseInteractive, ""), hintOf(keys.ResetMixed, "")}
	default:
		read = []hintSpec{open, {}, mark, yank}
		extra = []hintSpec{{}, {}, {}, hintOf(keys.DropStash, "")}
	}
	return [][]hintSpec{read, {hintOf(keys.Filter, ""), hintOf(keys.ToggleTree, "")}, extra}
}

func (s *tableScreen) body(width, height int) string {
	s.tb.SetMarked(s.app.tables.mark.id)
	return s.tb.View()
}

func (s *tableScreen) tree() *tree.Model { return s.tr }

func (s *tableScreen) setSize(bodyW, bodyH, treeW, treeH int) {
	s.tb.SetSize(bodyW, bodyH)
	s.tr.SetSize(treeW, treeH)
}

func (s *tableScreen) setTheme(th *theme.Theme) {
	s.tb.SetTheme(th)
	s.tr.SetTheme(th)
	s.tb.SetColumns(tableColumns(s.kind, th))
	s.tb.SetRows(tableRows(s.rows, th))
}

func (s *tableScreen) setFocus(body bool, active bool) {
	s.bodyFocused = body
	s.tb.SetFocused(body && active)
	s.tr.SetFocused(!body && active)
}

func (s *tableScreen) search(a *Model, q string, final bool) tea.Cmd {
	if !s.bodyFocused {
		s.tr.SetFilter(q)
		return nil
	}
	s.tb.SetFilter(q)
	return s.schedulePreview(a)
}

func (s *tableScreen) searchLabel() string {
	if s.bodyFocused {
		if q := s.tb.Filter(); q != "" {
			return q
		}
		return s.tr.Filter()
	}
	if q := s.tr.Filter(); q != "" {
		return q
	}
	return s.tb.Filter()
}
