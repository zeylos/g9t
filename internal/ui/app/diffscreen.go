package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/diffview"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/tree"
)

const (
	keyDiffOpen      = "diff.open"
	highlightTimeout = 2 * time.Second
)

type openMode int

const (
	modeReset openMode = iota
	modePush
	// modeReplace puts the new view in the place of the top view.
	modeReplace
)

type diffOpen struct {
	pair                    git.Pair
	baseLabel, compareLabel string
	mode                    openMode
	want                    *diffWant
	gen                     int
	clearMark               bool
	mark                    tableMark
	pr                      *prContext
	headBase                bool
	from                    *diffScreen
	start                   bool
}

// diffWant is the file, the card and the line that a new diff screen shows first.
type diffWant struct {
	path string
	card string
	line int
	// index tells that line is a line number of the index. Else it is a line number of the working tree.
	index bool
}

type diffResolved struct {
	rp      git.Resolved
	head    git.Head
	fullRef string
	label   string
	clean   bool
	rev     review.Review
}

type fileResult struct {
	change git.FileChange
	file   diff.File
	msg    string
	err    error
	mark   string
	ctxArg int
	// merged and stamp are set for a file of the changes screen that has merged lines.
	merged *diff.Merged
	stamp  *changeStamp
}

type hlResult struct {
	path     string
	old, new [][]highlight.Span
}

type landing int

const (
	landFirst landing = iota
	landLast
	landFirstCard
	landLastCard
)

type diffScreen struct {
	app *Model
	id  int

	pair                    git.Pair
	baseLabel, compareLabel string
	headBase                bool

	rp       git.Resolved
	head     git.Head
	resolved bool

	// files has one entry for each path. The changes screen fills it from chg, so that the code that walks files works for both.
	files   []git.FileChange
	chg     git.Changes
	merged  *diff.Merged
	stamp   *changeStamp
	listed  bool
	tr      *tree.Model
	dv      *diffview.Model
	path    string
	hasFile bool
	opened  bool

	firstLoading bool
	fileBusy     bool
	placeholder  bool
	ageSig       string

	extra       []string
	wantPath    string
	wantLine    int
	wantIndex   bool
	wantCard    string
	haveWant    bool
	land        landing
	refreshing  bool
	dirty       bool
	bodyFocused bool
	neighbors   []string
	// neighborsBefore holds the part of neighbors that lies before the acted files, for S and U.
	neighborsBefore []string
	// acted holds the files of the last write of the changes screen. A tree cursor leaves its place only when none of them stays listed.
	acted []string
	// treeTitle replaces the title of the file tree, for example the number of a pull request.
	treeTitle string

	settling bool
	pin      diffview.Side
	after    *changeGoal
	chain    uint64
}

func newDiffScreen(a *Model, pair git.Pair, baseLabel, compareLabel string) *diffScreen {
	a.screenID++
	dv := diffview.New(a.th)
	dv.SetWrap(a.cfg.Diff.Wrap)
	return &diffScreen{
		app:          a,
		id:           a.screenID,
		pair:         pair,
		baseLabel:    baseLabel,
		compareLabel: compareLabel,
		tr:           tree.New(a.th),
		dv:           dv,
		bodyFocused:  true,
		firstLoading: true,
	}
}

// startPlaceholder is the changes view that shows Loading... until the first open result replaces it.
func (a *Model) startPlaceholder() *diffScreen {
	s := newDiffScreen(a, changesPair(), "", "")
	s.placeholder = true
	s.showLoading()
	return s
}

// showStart picks the first view from the state of the repository: the changes view when the repository has a change, else the commits.
func (a *Model) showStart() tea.Cmd {
	a.opening = &diffOpen{pair: changesPair(), mode: modeReset, gen: a.stackGen, start: true}
	store := a.rv.store
	return load(a, keyDiffOpen, func(ctx context.Context) (diffResolved, error) { return a.resolveStart(ctx, store) })
}

func (a *Model) resolveStart(ctx context.Context, store *review.Store) (diffResolved, error) {
	if unstaged, staged, err := a.repo.PendingChanges(ctx); err == nil && !unstaged && !staged {
		return a.resolveClean(ctx, store)
	}
	return a.resolvePair(ctx, changesPair())
}

// resolveClean also resolves the changes pair and loads the draft file, so that onDiffOpen can look for comments of the changes view.
func (a *Model) resolveClean(ctx context.Context, store *review.Store) (diffResolved, error) {
	var rev review.Review
	if store != nil {
		rev, _ = store.Load()
	}
	if len(rev.Comments) > 0 {
		if res, err := a.resolvePair(ctx, changesPair()); err == nil {
			res.clean, res.rev = true, rev
			return res, nil
		}
	}
	head, err := a.repo.Head(ctx)
	return diffResolved{clean: true, head: head}, err
}

// hasStartComments reports whether a comment of the draft file shows in the changes view.
func (a *Model) hasStartComments(res diffResolved) bool {
	return slices.ContainsFunc(res.rev.Comments, func(c review.Comment) bool { return a.commentShown(res.rp, c) })
}

// showDiff resolves the pair first. When it fails, the stack stays as it was.
func (a *Model) showDiff(pair git.Pair, baseLabel, compareLabel string, mode openMode) tea.Cmd {
	return a.showDiffAt(pair, baseLabel, compareLabel, mode, nil)
}

// showDiffAt is showDiff with the file, the card and the line to show first.
func (a *Model) showDiffAt(pair git.Pair, baseLabel, compareLabel string, mode openMode, want *diffWant) tea.Cmd {
	if a.opening != nil {
		a.clearAhead()
	}
	a.opening = &diffOpen{pair: pair, baseLabel: baseLabel, compareLabel: compareLabel, mode: mode, want: want, gen: a.stackGen}
	return load(a, keyDiffOpen, func(ctx context.Context) (diffResolved, error) {
		res, err := a.resolvePair(ctx, pair)
		if err == nil && compareLabel == "" && pair.Kind == git.PairCommit && res.rp.CompareRev != "" {
			if cs, cerr := a.repo.Commits(ctx, res.rp.CompareRev, 0, 1); cerr == nil && len(cs) == 1 {
				res.label = commitLabel(cs[0])
			}
		}
		return res, err
	})
}

func (a *Model) resolvePair(ctx context.Context, pair git.Pair) (diffResolved, error) {
	rp, err := a.repo.Resolve(ctx, pair)
	if err != nil {
		if head, herr := a.repo.Head(ctx); herr == nil {
			return diffResolved{head: head}, err
		}
		return diffResolved{}, err
	}
	head, err := a.repo.Head(ctx)
	if err != nil {
		return diffResolved{}, err
	}
	return diffResolved{rp: rp, head: head, fullRef: fullBranch(ctx, a.repo, pair.Compare)}, nil
}

func (a *Model) onDiffOpen(m loaded[diffResolved]) tea.Cmd {
	if !a.current(m.key, m.seq) || a.opening == nil {
		return nil
	}
	o := a.opening
	a.opening = nil
	late := o.gen != a.stackGen
	if late && !(o.mode == modeReset && a.placeholderBelow()) {
		a.clearFutureAhead()
		return nil
	}
	if !late && a.stackLocked() {
		a.clearAhead()
		if o.mode == modeReplace {
			return a.cancelledByInput("Switch")
		}
		return nil
	}
	if o.mode == modeReplace && a.top() != screen(o.from) {
		a.clearAhead()
		return nil
	}
	if m.err != nil {
		a.clearAhead()
		a.dropPlaceholder()
		baseLabel := o.baseLabel
		if o.headBase {
			baseLabel = headDisplay(m.value.head)
		}
		return tea.Batch(a.resolveFailure(m.err, o.pair, baseLabel, o.compareLabel), a.refreshAfterNotFound(m.err))
	}
	if o.start && m.value.clean && !a.hasStartComments(m.value) {
		return a.startClean(m.value.head, late)
	}
	if o.compareLabel == "" {
		o.compareLabel = m.value.label
	}
	s := newDiffScreen(a, o.pair, o.baseLabel, o.compareLabel)
	s.headBase = o.headBase
	if o.pr != nil {
		s.treeTitle = o.pr.number()
	}
	s.rp, s.head, s.resolved = m.value.rp, m.value.head, true
	a.noteResolved(s.rp, s.head, m.value.fullRef)
	if w := o.want; w != nil {
		s.wantPath, s.wantCard, s.wantLine, s.wantIndex, s.haveWant = w.path, w.card, w.line, w.index, true
	}
	if o.mode == modeReplace {
		s.dv.SetWrap(o.from.dv.Wrap())
		return a.replaceTop(s)
	}
	if o.mode == modePush {
		cmd := a.pushPR(s, o.pr)
		if o.pr != nil {
			cmd = tea.Batch(cmd, a.loadThreads(o.pr))
		}
		a.adopt(s)
		if o.clearMark && a.tables.mark == o.mark {
			cmd = tea.Batch(cmd, a.setMark(tableMark{}))
		}
		return cmd
	}
	return a.placeStart(s, late)
}

func (a *Model) startClean(head git.Head, late bool) tea.Cmd {
	a.noteResolved(git.Resolved{}, head, "")
	cmd := a.placeStart(newTableScreen(a, kindCommits, "", ""), late)
	if a.msg.text == "" {
		return tea.Batch(cmd, a.info("Working tree is clean"))
	}
	return cmd
}

// placeStart shows the first view. A late first view goes under the views that the user opened.
func (a *Model) placeStart(s screen, late bool) tea.Cmd {
	if late {
		return a.replaceStart(s)
	}
	cmd := a.reset(s)
	a.adopt(s)
	return tea.Batch(cmd, a.showStartView())
}

// replaceStart puts the first view in the place of the start placeholder and keeps the views above it.
func (a *Model) replaceStart(s screen) tea.Cmd {
	a.forgetScreen(a.stack[0].scr)
	a.stack[0].scr = s
	cmd := s.init(a)
	if len(a.stack) > 1 {
		a.clearAhead()
	} else {
		a.adopt(s)
	}
	return tea.Batch(cmd, a.showStartView())
}

// showStartView pushes the start view when the first diff view is on top. Else it shows the first line as a warning.
func (a *Model) showStartView() tea.Cmd {
	v := a.startView
	if v == nil {
		return nil
	}
	a.startView = nil
	if len(a.stack) == 1 {
		return a.push(v)
	}
	if t, ok := v.(*textScreen); ok {
		first, _, _ := strings.Cut(strings.TrimSpace(t.content), "\n")
		return a.warn(text.Clean(first))
	}
	return nil
}

func (a *Model) placeholderBelow() bool {
	if len(a.stack) == 0 {
		return false
	}
	s, ok := a.stack[0].scr.(*diffScreen)
	return ok && s.placeholder
}

// dropPlaceholder removes the start placeholder. Views above it stay.
func (a *Model) dropPlaceholder() {
	if !a.placeholderBelow() {
		return
	}
	if len(a.stack) == 1 {
		a.stackChanged()
		a.stack = nil
		return
	}
	a.stack = a.stack[1:]
}

func (a *Model) resolveFailure(err error, pair git.Pair, baseLabel, compareLabel string) tea.Cmd {
	var nf *git.RefNotFoundError
	switch {
	case errors.Is(err, git.ErrSameCommit):
		compare, base := cmp.Or(compareLabel, pair.Compare.Ref), cmp.Or(baseLabel, pair.Base.Ref)
		if compare == base {
			return a.warn("Base and compare are the same side")
		}
		return a.warn(compare + " and " + base + " are at the same commit")
	case errors.Is(err, git.ErrSameSides):
		return a.warn("Base and compare are the same side")
	case errors.Is(err, git.ErrNoMergeBase):
		return a.warn("No common ancestor")
	case errors.As(err, &nf):
		return a.warn("Not found: " + shortRef(nf.Name))
	}
	return a.fail("Diff", err)
}

func (a *Model) refreshAfterNotFound(err error) tea.Cmd {
	var nf *git.RefNotFoundError
	if errors.As(err, &nf) {
		return a.refreshAll(refreshRefs)
	}
	return nil
}

func (s *diffScreen) keyPrefix() string { return "diff." + strconv.Itoa(s.id) + "." }

func (s *diffScreen) key(stage string) string { return s.keyPrefix() + stage }

func (s *diffScreen) name() string {
	if s.inChanges() {
		return changesName
	}
	return "diff"
}

func (s *diffScreen) title() string {
	name := "diff"
	if s.inChanges() {
		name = "changes"
	}
	if !s.listed {
		return name
	}
	return name + "(" + strconv.Itoa(len(s.files)+len(s.extra)) + ")"
}

func (s *diffScreen) firstPending() bool { return s.firstLoading }

func (s *diffScreen) loadingFile() bool { return s.fileBusy }

func (s *diffScreen) showLoading() {
	s.tr.SetEmptyText(loadingText)
	s.tr.SetLoading(true)
	s.dv.SetMessage(loadingText)
	s.updateTreeTitle()
}

func (s *diffScreen) init(a *Model) tea.Cmd {
	s.showLoading()
	if s.resolved {
		s.stampChain(a)
		return s.loadFiles(a)
	}
	return s.loadResolve(a)
}

// stampChain marks a load chain with the last action that ended before it started. A chain that starts during an action reads the old state.
func (s *diffScreen) stampChain(a *Model) {
	s.chain = a.opSeq
	if a.op != nil {
		s.chain--
	}
}

func (s *diffScreen) loadResolve(a *Model) tea.Cmd {
	s.stampChain(a)
	return load(a, s.key("resolve"), func(ctx context.Context) (diffResolved, error) {
		return a.resolvePair(ctx, s.pair)
	})
}

func (s *diffScreen) loadFiles(a *Model) tea.Cmd {
	if s.inChanges() {
		return load(a, s.key("files"), func(ctx context.Context) (git.Changes, error) { return a.repo.Changes(ctx) })
	}
	rp := s.rp
	return load(a, s.key("files"), func(ctx context.Context) ([]git.FileChange, error) {
		return a.readFiles(ctx, rp)
	})
}

func (s *diffScreen) update(a *Model, msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case loaded[diffResolved]:
		if m.key == s.key("resolve") && a.current(m.key, m.seq) {
			return s.onResolved(a, m)
		}
	case loaded[[]git.FileChange]:
		if m.key == s.key("files") && a.current(m.key, m.seq) {
			return s.onFiles(a, m)
		}
	case loaded[git.Changes]:
		if m.key == s.key("files") && a.current(m.key, m.seq) {
			return s.onChanges(a, m)
		}
	case loaded[fileResult]:
		if m.key == s.key("file") && a.current(m.key, m.seq) {
			return s.onFile(a, m)
		}
	case loaded[discardPrep]:
		if m.key == s.keyDiscard() && a.current(m.key, m.seq) {
			return s.onDiscardPrep(a, m)
		}
	case loaded[hlResult]:
		if m.key == s.key("hl") && a.current(m.key, m.seq) && m.err == nil && m.value.path == s.path {
			s.dv.SetHighlight(m.value.old, m.value.new)
		}
	}
	return nil
}

func (s *diffScreen) loadFailed(a *Model, what string, err error) tea.Cmd {
	s.after = nil
	if s.firstLoading {
		a.clearAhead()
	}
	s.stopLoading()
	quiet := s.refreshing || s.listed
	cmd := s.endRefresh(a)
	if quiet {
		return tea.Batch(a.warn(what+": "+firstLine(err)), cmd)
	}
	return tea.Batch(a.fail(what, err), cmd)
}

const (
	loadingText = "Loading..."
	noChanges   = "No changes"
)

func (s *diffScreen) stopLoading() {
	s.firstLoading, s.fileBusy = false, false
	s.tr.SetLoading(false)
	s.tr.SetEmptyText(noChanges)
	if !s.hasFile {
		s.dv.SetMessage("")
	}
}

func firstLine(err error) string {
	var ge *git.Error
	if errors.As(err, &ge) {
		return ge.FirstLine()
	}
	first, _, _ := strings.Cut(err.Error(), "\n")
	return first
}

func (s *diffScreen) onResolved(a *Model, m loaded[diffResolved]) tea.Cmd {
	if m.err != nil {
		s.after = nil
		s.stopLoading()
		base := s.baseText()
		if s.headBase && m.value.head != (git.Head{}) {
			base = headDisplay(m.value.head)
		}
		return tea.Batch(a.resolveFailure(m.err, s.pair, base, s.compareText()), s.endRefresh(a))
	}
	s.rp, s.head, s.resolved = m.value.rp, m.value.head, true
	a.noteResolved(s.rp, s.head, m.value.fullRef)
	s.updateTreeTitle()
	return s.loadFiles(a)
}

func (s *diffScreen) onFiles(a *Model, m loaded[[]git.FileChange]) tea.Cmd {
	if m.err != nil {
		return s.loadFailed(a, "Files", m.err)
	}
	return s.showFiles(a, m.value)
}

func (s *diffScreen) onChanges(a *Model, m loaded[git.Changes]) tea.Cmd {
	if m.err != nil {
		return s.loadFailed(a, "Files", m.err)
	}
	s.chg = m.value
	s.setHead(m.value.Head())
	return s.showFiles(a, changeFiles(m.value))
}

// setHead makes the HEAD commit of the screen the commit that the list resolved, so that the rows and the comments use one HEAD.
func (s *diffScreen) setHead(head string) {
	s.rp.BaseRev, s.rp.Args = head, []string{head}
}

func (s *diffScreen) showFiles(a *Model, files []git.FileChange) tea.Cmd {
	wasEmpty := !s.listed || len(s.files) == 0
	s.files, s.listed = files, true
	if pc := a.prOfDiff(s.pair); pc != nil {
		pc.th.files = make(map[string]bool, len(s.files))
		for _, f := range s.files {
			pc.th.files[treePath(f)] = true
		}
	}
	s.extra = a.extraFiles(s)
	s.tr.SetLoading(false)
	s.tr.SetEmptyText(noChanges)
	s.tr.SetItems(s.items())
	s.updateTreeTitle()
	if len(s.files)+len(s.extra) == 0 {
		s.path, s.hasFile, s.after = "", false, nil
		s.firstLoading = false
		s.merged, s.stamp = nil, nil
		s.fileBusy = false
		a.invalidate(s.key("file"))
		s.dv.SetFile(diff.File{}, false)
		s.dv.SetMessage(noChanges)
		s.tr.SetCurrent("")
		var cmds []tea.Cmd
		if wasEmpty && a.msg.text == "" && s.inChanges() {
			cmds = append(cmds, a.info("Working tree is clean"))
		}
		cmds = append(cmds, s.endRefresh(a))
		return tea.Batch(cmds...)
	}
	path := ""
	next := s.takeNeighbors(a)
	switch {
	case s.haveWant && s.hasChange(s.wantPath):
		path = s.wantPath
	case s.hasFile && s.hasChange(s.path):
		path = s.path
		if g := s.goalFile(); g != "" {
			path = g
		}
	default:
		if g := s.goalFile(); g != "" {
			path = g
			break
		}
		path = s.firstListed(next)
		if len(next) > 0 && slices.Contains(s.neighborsBefore, path) {
			s.land = landLast
		}
	}
	if cmd := s.openFile(a, path); cmd != nil {
		return cmd
	}
	s.firstLoading, s.fileBusy, s.after = false, false, nil
	return s.endRefresh(a)
}

// goalFile returns the file of the goal of the last action when the goal is valid and the list holds the file.
func (s *diffScreen) goalFile() string {
	if g := s.anchor(); g != nil && s.hasChange(g.path) {
		return g.path
	}
	return ""
}

// firstChanged returns the first file of the tree that has a change. A file with only comments comes last.
func (s *diffScreen) firstChanged() string {
	files := s.tr.Files()
	for _, p := range files {
		if slices.ContainsFunc(s.files, func(f git.FileChange) bool { return treePath(f) == p }) {
			return p
		}
	}
	path, _ := s.tr.First()
	return path
}

// endRefresh starts the refresh that a request during the load asked for.
func (s *diffScreen) endRefresh(a *Model) tea.Cmd {
	if !s.refreshing {
		return nil
	}
	s.refreshing = false
	if s.dirty {
		s.dirty = false
		return s.refresh(a, refreshFull)
	}
	return nil
}

func (s *diffScreen) items() []tree.Item {
	var items []tree.Item
	if s.inChanges() {
		items = s.changeItems()
	} else {
		items = make([]tree.Item, 0, len(s.files)+len(s.extra))
		for _, f := range s.files {
			items = append(items, tree.Item{Path: treePath(f), Status: f.Status})
		}
	}
	for _, p := range s.extra {
		items = append(items, tree.Item{Path: p})
	}
	return items
}

// reviewChanged shows the new comments: the cards, and the files that have a comment and no change.
func (s *diffScreen) reviewChanged(a *Model) tea.Cmd {
	if !s.listed {
		return nil
	}
	var cmd tea.Cmd
	if extra := a.extraFiles(s); !slices.Equal(extra, s.extra) {
		s.extra = extra
		s.tr.SetItems(s.items())
		s.updateTreeTitle()
		if len(s.files) == 0 && !s.hasFile && !s.haveWant && len(extra) > 0 {
			path, _ := s.tr.First()
			cmd = s.openFile(a, path)
		}
	}
	s.setCards()
	return cmd
}

func treePath(f git.FileChange) string { return strings.TrimSuffix(f.Path, "/") }

func (s *diffScreen) changeFor(path string) (git.FileChange, bool) {
	for _, f := range s.files {
		if treePath(f) == path {
			return f, true
		}
	}
	if slices.Contains(s.extra, path) {
		return git.FileChange{Path: path}, true
	}
	return git.FileChange{}, false
}

func (s *diffScreen) hasChange(path string) bool {
	_, ok := s.changeFor(path)
	return ok
}

// openFile loads the diff of the file. The tree shows it as the current file at once.
func (s *diffScreen) openFile(a *Model, path string) tea.Cmd {
	change, ok := s.changeFor(path)
	if !ok {
		return nil
	}
	s.tr.SetCurrent(path)
	s.fileBusy = true
	rp := s.rp
	extra := slices.Contains(s.extra, path) && change.Status == 0
	read := s.fileReader(a)
	return load(a, s.key("file"), func(ctx context.Context) (fileResult, error) {
		if extra {
			return a.readUnchanged(ctx, rp, change), nil
		}
		return read(ctx, change), nil
	})
}

func (a *Model) readFile(ctx context.Context, rp git.Resolved, change git.FileChange, contextLines int) fileResult {
	res := fileResult{change: change}
	size := sideSize(ctx, a.repo, rp, change)
	if size > a.maxFileBytes {
		return largeFile(res, size)
	}
	partial := size > highlight.MaxBytes
	ctxArg := -1
	if partial {
		ctxArg = contextLines
	}
	raw, err := a.repo.FileDiff(ctx, rp, change, ctxArg)
	if err == nil && !partial {
		var f diff.File
		if f, err = diff.Parse(raw); err == nil && len(f.Lines) > highlight.MaxLines {
			partial = true
			ctxArg = contextLines
			raw, err = a.repo.FileDiff(ctx, rp, change, contextLines)
		}
	}
	if err != nil {
		return readFailure(res, err, size)
	}
	f, err := diff.Parse(raw)
	if err != nil {
		res.err = err
		return res
	}
	f.Partial = partial
	res.mark, res.ctxArg = diffMark(raw), ctxArg
	f.Status, f.Path, f.OldPath = change.Status, change.Path, change.OldPath
	switch {
	case f.Binary:
		res.msg = "Binary file"
	case len(f.Lines) == 0 && change.Status == 'R' && change.OldPath != "":
		res.msg = "Renamed from " + change.OldPath
	case len(f.Lines) == 0 && f.OldMode != "" && f.NewMode != "":
		res.msg = "Mode change: " + f.OldMode + " to " + f.NewMode
	case len(f.Lines) == 0:
		res.msg = "No changes"
	}
	res.file = f
	return res
}

// readFailure maps the error of a diff read to a message of the body, or keeps it as an error.
func readFailure(res fileResult, err error, size int64) fileResult {
	switch {
	case errors.Is(err, git.ErrTooLarge):
		return largeFile(res, size)
	case errors.Is(err, git.ErrUnmerged):
		res.msg = "Unmerged file"
	case errors.Is(err, git.ErrNestedRepository):
		res.msg = "Nested repository"
	case errors.Is(err, git.ErrNotRegular):
		res.msg = "Not a regular file"
	default:
		res.err = err
	}
	return res
}

// largeFile gives the result for a file that is too large to diff. A size of 0 means the size is not known.
func largeFile(res fileResult, size int64) fileResult {
	res.msg = "Large file"
	if size > 0 {
		res.msg += " (" + formatSize(size) + ")"
	}
	res.file = diff.File{Status: res.change.Status, Path: res.change.Path, OldPath: res.change.OldPath}
	return res
}

func formatSize(n int64) string {
	const unit = 1 << 10
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 3; m /= unit {
		div *= unit
		exp++
	}
	return strconv.FormatInt(n/div, 10) + " " + string("KMGT"[exp]) + "B"
}

// sideSize returns the size of the larger side of the file. It is 0 for a side that is not known.
func sideSize(ctx context.Context, repo *git.Repo, rp git.Resolved, c git.FileChange) int64 {
	side, rev := rp.Pair.Compare, rp.CompareRev
	if rev != "" {
		side = git.Side{Kind: git.SideRef}
	}
	size, _ := repo.BlobSize(ctx, side, rev, c.Path)
	side, rev = rp.Pair.Base, rp.BaseRev
	if rev != "" {
		side = git.Side{Kind: git.SideRef}
	}
	path := c.OldPath
	if path == "" {
		path = c.Path
	}
	if n, _ := repo.BlobSize(ctx, side, rev, path); n > size {
		size = n
	}
	return size
}

func (s *diffScreen) onFile(a *Model, m loaded[fileResult]) tea.Cmd {
	if m.err != nil {
		s.haveWant, s.wantCard, s.land, s.after = false, "", landFirst, nil
		return s.loadFailed(a, "File", m.err)
	}
	r := m.value
	path := treePath(r.change)
	if r.err != nil {
		s.haveWant, s.wantCard, s.land, s.after = false, "", landFirst, nil
		s.stopLoading()
		return tea.Batch(a.warn(plainError(r.err)), s.endRefresh(a))
	}
	keep := s.hasFile && s.path == path
	s.firstLoading, s.fileBusy = false, false
	s.path, s.hasFile = path, true
	s.merged, s.stamp = r.merged, r.stamp
	s.tr.SetCurrent(path)
	if s.pin != 0 && a.op == nil {
		if keep {
			s.dv.KeepSide(s.pin)
		}
		s.pin = 0
	}
	s.dv.SetFile(r.file, keep)
	s.dv.SetMessage(r.msg)
	if !s.opened {
		s.opened = true
		s.dv.SetFullFile(a.cfg.Diff.FullFile, a.cfg.Diff.Context)
	}
	s.setCards()
	noCard := false
	switch {
	case s.haveWant && s.wantPath == path && s.wantCard != "" && s.dv.GoToCard(s.wantCard):
	case s.haveWant && s.wantPath == path && s.wantLine > 0:
		s.goToWantedLine()
	case !keep && s.land == landLast:
		s.dv.GoToLastHunk()
	case !keep && s.land == landFirstCard:
		noCard = !s.dv.GoToFirstCard()
	case !keep && s.land == landLastCard:
		noCard = !s.dv.GoToLastCard()
	}
	var move tea.Cmd
	if g := s.anchor(); g != nil {
		s.after = nil
		if next := s.landGoal(g, path); next != "" {
			move = s.openFile(a, next)
		}
	}
	s.haveWant, s.wantCard, s.land = false, "", landFirst
	cmds := tea.Batch(s.endRefresh(a), s.loadHighlight(a, r), move)
	if noCard {
		return tea.Batch(cmds, a.warn("No comment card in this file"))
	}
	return cmds
}

// goToWantedLine puts the cursor on the row that has the wanted line number, in the numbering that the want names.
func (s *diffScreen) goToWantedLine() {
	if !s.wantIndex {
		s.dv.GoToNewLine(s.wantLine)
		return
	}
	num := indexNumber(s.origins())
	for i, l := range s.dv.File().Lines {
		if l.Kind != diff.Gap && num(i, l) == s.wantLine {
			s.dv.GoToIndex(i)
			return
		}
	}
}

func (s *diffScreen) loadHighlight(a *Model, r fileResult) tea.Cmd {
	a.invalidate(s.key("hl"))
	if r.msg != "" || r.file.Partial {
		return nil
	}
	f, path, file := r.file, r.change.Path, treePath(r.change)
	return load(a, s.key("hl"), func(ctx context.Context) (hlResult, error) {
		res := hlResult{path: file}
		var oldErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			res.old, oldErr = a.colour(ctx, path, diff.OldText(f))
		}()
		var newErr error
		res.new, newErr = a.colour(ctx, path, diff.NewText(f))
		<-done
		if oldErr != nil && newErr != nil {
			return res, newErr
		}
		return res, nil
	})
}

func (a *Model) colour(ctx context.Context, path, content string) ([][]highlight.Span, error) {
	ctx, cancel := context.WithTimeout(ctx, a.hlTimeout)
	defer cancel()
	if content == "" || highlight.TooLarge(int64(len(content)), strings.Count(content, "\n")+1) {
		return nil, nil
	}
	key := highlight.Key(path, content)
	if lines, ok := a.hl.Get(key); ok {
		return lines, nil
	}
	lines, err := a.hlLines(ctx, path, content)
	if err != nil {
		return nil, err
	}
	a.hl.Put(key, lines)
	return lines, nil
}

func (s *diffScreen) setCards() {
	if !s.hasFile {
		return
	}
	cards := s.app.cardsWith(s.rp, s.dv.File(), s.origins(), s.path)
	s.ageSig = cardAges(cards)
	s.dv.SetCards(cards)
}

func cardAges(cards []diffview.Card) string {
	var b strings.Builder
	for _, c := range cards {
		b.WriteString(c.Age)
		b.WriteByte(' ')
	}
	return b.String()
}

// refreshAges draws the cards again when the age of one of them changed.
func (s *diffScreen) refreshAges() {
	if !s.hasFile {
		return
	}
	cards := s.app.cardsWith(s.rp, s.dv.File(), s.origins(), s.path)
	if sig := cardAges(cards); sig != s.ageSig {
		s.ageSig = sig
		s.dv.SetCards(cards)
	}
}

func (s *diffScreen) openPath(a *Model, path string, newLine int) tea.Cmd {
	s.wantPath, s.wantLine, s.wantIndex, s.haveWant = path, newLine, false, true
	if !s.listed || !s.hasChange(path) {
		return nil
	}
	return s.openFile(a, path)
}

func (s *diffScreen) file() (git.Resolved, diff.File, bool) { return s.rp, s.dv.File(), s.hasFile }

func (s *diffScreen) contexts(a *Model) []keys.Context {
	var ctxs []keys.Context
	switch _, onCard := s.dv.CursorCard(); {
	case !s.bodyFocused:
		ctxs = []keys.Context{keys.Tree, keys.TreeDiff}
	case onCard:
		ctxs = []keys.Context{keys.Card, keys.DiffBody}
	default:
		ctxs = []keys.Context{keys.DiffBody}
	}
	if a.pushKeysAllowed() {
		ctxs = append(ctxs, keys.PushKeys)
	}
	return ctxs
}

func (s *diffScreen) handle(a *Model, act keys.Action) (bool, tea.Cmd) {
	switch act {
	case keys.Comment, keys.EditComment, keys.ResolveComment, keys.DeleteComment, keys.Submit:
		return a.reviewAction(act)
	case keys.Yank:
		return true, a.openYank()
	case keys.ToggleContext, keys.ToggleWrap, keys.NextMatch, keys.PreviousMatch:
		return s.dv.Handle(act), nil
	case keys.NextComment, keys.PreviousComment:
		return true, s.crossComment(a, act == keys.NextComment)
	case keys.Stage, keys.Unstage, keys.StageBack, keys.UnstageBack, keys.Discard:
		return true, s.stageKey(a, act)
	case keys.Search:
		return true, a.openSearch()
	case keys.Filter:
		return true, a.openSearch()
	}
	if s.bodyFocused {
		switch act {
		case keys.NextHunk, keys.PreviousHunk:
			return true, s.crossHunk(a, act == keys.NextHunk)
		}
		return s.dv.Handle(act), nil
	}
	switch act {
	case keys.Open:
		if path, ok := s.tr.Open(); ok {
			a.setFocusBody(true)
			return true, s.openFile(a, path)
		}
		return true, nil
	case keys.NextFile, keys.PreviousFile:
		return true, s.stepFile(a, act == keys.NextFile, landFirst)
	}
	return s.tr.Handle(act), nil
}

func (s *diffScreen) crossHunk(a *Model, next bool) tea.Cmd {
	act := keys.NextHunk
	if !next {
		act = keys.PreviousHunk
	}
	if s.dv.Handle(act) {
		return nil
	}
	land := landFirst
	if !next {
		land = landLast
	}
	return s.stepFile(a, next, land)
}

func (s *diffScreen) crossComment(a *Model, next bool) tea.Cmd {
	act := keys.NextComment
	if !next {
		act = keys.PreviousComment
	}
	if s.dv.Handle(act) {
		return nil
	}
	files := s.tr.Files()
	i := slices.Index(files, s.tr.Current())
	var rest []string
	switch {
	case i < 0:
		rest = files
	case next:
		rest = files[i+1:]
	default:
		rest = files[:i]
	}
	for j := range rest {
		path := rest[j]
		if !next {
			path = rest[len(rest)-1-j]
		}
		if !a.pathHasComment(s.rp, path) {
			continue
		}
		s.land = landFirstCard
		if !next {
			s.land = landLastCard
		}
		return s.openFile(a, path)
	}
	if next {
		return a.warn("Last comment")
	}
	return a.warn("First comment")
}

func (s *diffScreen) stepFile(a *Model, next bool, land landing) tea.Cmd {
	delta := 1
	if !next {
		delta = -1
	}
	path, ok := s.tr.Step(delta)
	if !ok {
		if next {
			return a.warn("Last file")
		}
		return a.warn("First file")
	}
	s.land = land
	return s.openFile(a, path)
}

func (s *diffScreen) back(a *Model) bool {
	if s.bodyFocused {
		if s.dv.ClearSelection() || s.dv.ClearSearch() {
			return true
		}
		if s.tr.Filter() != "" {
			s.tr.SetFilter("")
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

func (s *diffScreen) refresh(a *Model, why refreshReason) tea.Cmd {
	if !s.reloadsOn(why) {
		return nil
	}
	if s.refreshing {
		s.dirty = true
		return nil
	}
	s.refreshing = true
	s.tr.SetLoading(true)
	return s.loadResolve(a)
}

func (s *diffScreen) reloadsOn(why refreshReason) bool {
	switch why {
	case refreshStatus:
		return pairHasStatusSide(s.pair)
	case refreshRefs:
		return s.hasMovingRef()
	}
	return true
}

// hasMovingRef reports whether a side can point to another commit. A hash never moves.
func (s *diffScreen) hasMovingRef() bool {
	sides := pairSides(s.pair)
	for i, side := range sides {
		rev := s.rp.CompareRev
		if i == 0 && len(sides) == 2 {
			rev = s.rp.BaseRev
		}
		if side.Kind == git.SideRef && !isHashOf(side.Ref, rev) {
			return true
		}
	}
	return false
}

func pairSides(p git.Pair) []git.Side {
	switch {
	case p.Kind == git.PairStash:
		return []git.Side{p.Compare}
	case p.Kind == git.PairCommit && p.Base.Kind == git.SideRef && p.Base.Ref != "":
		return []git.Side{p.Base, p.Compare}
	case p.Kind == git.PairCommit:
		return []git.Side{p.Compare}
	}
	return []git.Side{p.Base, p.Compare}
}

func pairHasStatusSide(p git.Pair) bool {
	for _, side := range pairSides(p) {
		if side.Kind != git.SideRef {
			return true
		}
	}
	return false
}

// pairHasHead reports whether a side is HEAD, which moves with each checkout and commit.
func pairHasHead(p git.Pair) bool {
	for _, side := range pairSides(p) {
		if side.Kind == git.SideRef && side.Ref == "HEAD" {
			return true
		}
	}
	return false
}

func isHashOf(ref, rev string) bool {
	if len(ref) < 4 || rev == "" || !strings.HasPrefix(rev, ref) {
		return false
	}
	for _, c := range ref {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (s *diffScreen) sides() (string, string, bool) {
	return s.baseText(), s.compareText(), false
}

func (s *diffScreen) branchName() string { return headDisplay(s.head) }

func headDisplay(h git.Head) string {
	if h.Detached || h.Branch == "" {
		if h.Short != "" {
			return h.Short
		}
		return "HEAD"
	}
	return h.Branch
}

func (s *diffScreen) baseText() string {
	if s.inChanges() {
		return "HEAD"
	}
	if s.headBase {
		return s.branchName()
	}
	if s.baseLabel != "" {
		return s.baseLabel
	}
	b := s.pair.Base
	switch {
	case b.Kind == git.SideIndex:
		return "index"
	case b.Kind == git.SideWorktree && s.pair.Kind == git.PairSides:
		return "working tree"
	case b.Kind == git.SideRef:
		return b.Ref
	case s.rp.BaseRev != "":
		return shortHash(s.rp.BaseRev)
	}
	return ""
}

func (s *diffScreen) compareText() string {
	if s.compareLabel != "" {
		return s.compareLabel
	}
	c := s.pair.Compare
	switch {
	case c.Kind == git.SideWorktree && !s.resolved:
		return "working tree"
	case c.Kind == git.SideWorktree:
		return "working tree (" + s.branchName() + ")"
	case c.Kind == git.SideIndex && !s.resolved:
		return "index"
	case c.Kind == git.SideIndex:
		return "index (" + s.branchName() + ")"
	}
	return c.Ref
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func (s *diffScreen) updateTreeTitle() {
	p := s.pair
	title := ""
	switch {
	case s.treeTitle != "":
		title = s.treeTitle
	case s.inChanges():
		title = changesTitle
	case p.Kind == git.PairCommit && p.Base.Kind == git.SideRef && p.Base.Ref != "":
		title = "Commits"
		if s.rp.CompareRev != "" {
			title += " " + s.rangeBase() + ".." + shortHash(s.rp.CompareRev)
		}
	case p.Kind == git.PairCommit || p.Kind == git.PairStash:
		title = "Commit"
		if s.rp.CompareRev != "" {
			title += " " + shortHash(s.rp.CompareRev)
		}
	default:
		title = "Base " + s.baseText()
	}
	s.tr.SetTitle(title)
}

// rangeBase names the parent of the oldest commit of a range, the base of the diff.
func (s *diffScreen) rangeBase() string {
	if s.baseLabel == "root" {
		return "root"
	}
	return shortHash(s.rp.BaseRev)
}

func (s *diffScreen) legendSpecs(*Model) [][]hintSpec {
	yank, submit := hintOf(keys.Yank, ""), hintOf(keys.Submit, "")
	tree := hintOf(keys.ToggleTree, "")
	card := s.bodyFocused && s.onCard()
	var read, search, extra []hintSpec
	switch {
	case !s.bodyFocused:
		read = []hintSpec{hintOf(keys.Open, ""), hintOf(keys.NextFile, ""), hintOf(keys.PreviousFile, ""), yank}
		search = []hintSpec{hintOf(keys.Filter, ""), {}, {}, tree}
		extra = []hintSpec{{}, {}, {}, submit}
	case card:
		read = []hintSpec{hintOf(keys.NextHunk, ""), hintOf(keys.PreviousHunk, ""), hintOf(keys.ToggleContext, ""), yank}
		search = []hintSpec{hintOf(keys.Search, ""), hintOf(keys.NextMatch, ""), hintOf(keys.PreviousMatch, ""), tree}
		extra = []hintSpec{hintOf(keys.EditComment, ""), hintOf(keys.ResolveComment, ""), hintOf(keys.DeleteComment, ""), submit}
	default:
		read = []hintSpec{hintOf(keys.NextHunk, ""), hintOf(keys.PreviousHunk, ""), hintOf(keys.ToggleContext, ""), yank}
		search = []hintSpec{hintOf(keys.Search, ""), hintOf(keys.NextMatch, ""), hintOf(keys.PreviousMatch, ""), tree}
		extra = []hintSpec{hintOf(keys.Comment, ""), hintOf(keys.NextComment, ""), hintOf(keys.PreviousComment, ""), submit}
	}
	var write []hintSpec
	switch {
	case s.inChanges():
		write = []hintSpec{hintOf(keys.Commit, ""), hintOf(keys.Push, "")}
		if !card {
			write = append(write, hintOf(keys.Stage, ""), hintOf(keys.Unstage, ""))
		}
	case s.inStagedView():
		write = []hintSpec{hintOf(keys.Commit, ""), hintOf(keys.Push, ""), hintOf(keys.Fetch, "")}
	default:
		write = []hintSpec{{}, hintOf(keys.Push, ""), hintOf(keys.Fetch, "")}
	}
	return [][]hintSpec{read, search, extra, write}
}

func (s *diffScreen) onCard() bool {
	_, ok := s.dv.CursorCard()
	return ok
}

func (s *diffScreen) body(width, height int) string { return s.dv.View() }

func (s *diffScreen) tree() *tree.Model { return s.tr }

func (s *diffScreen) setSize(bodyW, bodyH, treeW, treeH int) {
	s.dv.SetSize(bodyW, bodyH)
	s.tr.SetSize(treeW, treeH)
}

func (s *diffScreen) setTheme(th *theme.Theme) {
	s.dv.SetTheme(th)
	s.tr.SetTheme(th)
}

func (s *diffScreen) setFocus(body bool, active bool) {
	s.bodyFocused = body
	s.dv.SetFocused(body && active)
	s.tr.SetFocused(!body && active)
}

func (s *diffScreen) search(a *Model, q string, final bool) tea.Cmd {
	if !s.bodyFocused {
		s.tr.SetFilter(q)
		return nil
	}
	n := s.dv.SetSearch(q)
	if !final || q == "" {
		return nil
	}
	if n == 0 {
		return a.warn("No match")
	}
	return a.info(matchText(n))
}

func (s *diffScreen) searchLabel() string {
	if s.bodyFocused {
		if q := s.dv.Search(); q != "" {
			return q
		}
		return s.tr.Filter()
	}
	if q := s.tr.Filter(); q != "" {
		return q
	}
	return s.dv.Search()
}
