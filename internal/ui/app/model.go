// Package app holds the root model of g9t.
package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/clipboard"
	"github.com/zeylos/g9t/internal/config"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	treeMinTerminal = 60
	treeMinWidth    = 20
	treeMaxPercent  = 35
	bodyMinWidth    = 20
	messageTime     = 5 * time.Second
	themeHoldLimit  = 150 * time.Millisecond
	highlightCache  = 64
)

// Options are the inputs of New.
type Options struct {
	Dir            string
	Repo           *git.Repo
	Config         config.Config
	ConfigWarnings []string
	ConfigDetail   string
	Getenv         func(string) string
	Executable     string
	// ForgeRunner runs gh and glab. Nil means the real programs.
	ForgeRunner forge.Runner
}

// Rect is a rectangle of screen cells.
type Rect struct{ X, Y, W, H int }

// Contains reports whether the cell (x, y) is in the rectangle.
func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// paneRects are the panes of the last View, in screen cells. A pane that does not show has an empty rectangle.
type paneRects struct {
	body, tree, legend Rect
}

// barMinHeight is the least terminal height that keeps the idle bar: 1 message row, 4 legend rows, 3 bar rows and 8 body rows.
const (
	barMinHeight = 16
	barRows      = 3
)

type geometry struct {
	legendRows, sepRows, barRows, msgRows int
	bodyX, bodyY, bodyW, bodyH            int
	treeX, treeW                          int
	sepX                                  int
	hasTree                               bool
}

type messageKind = chrome.MessageKind

type message struct {
	kind messageKind
	text string
	id   int
}

// Model is the root model.
type Model struct {
	repo   *git.Repo
	dir    string
	cfg    config.Config
	getenv func(string) string

	// remoteTags holds the tags that the user read from the remotes. g9t never writes them to the repository.
	remoteTags *remoteTagStore

	th      *theme.Theme
	dark    bool
	profile colorprofile.Profile
	matcher *keys.Matcher

	// The first frame stays empty until the terminal answers or themeHoldLimit ends.
	holdTheme, holdProfile bool
	bgSeen                 bool

	width, height int
	geo           geometry
	rects         paneRects
	ms            mouseState

	stack      []*frame
	input      inputState
	treeHidden bool

	msg message

	seqs         map[string]uint64
	seqFloor     uint64
	inflight     map[string]uint64
	cancels      map[string]context.CancelFunc
	userAction   bool
	stackGen     int
	hl           *highlight.Cache
	maxFileBytes int64
	hlTimeout    time.Duration
	hlLines      func(ctx context.Context, path, content string) ([][]highlight.Span, error)
	refNames     []string
	history      []string
	gitHistory   []string
	upstream     upstreamInfo
	executable   string
	rewrites     rewriteState
	screenID     int
	opening      *diffOpen
	tables       tableState
	rv           *reviewState
	deferred     []tea.Cmd
	ahead        []keys.Action
	aheadFor     screen
	kq           []keys.Action
	kqFor        *diffScreen
	kqPath       string
	kqBody       bool
	kqFull       bool
	noteDue      bool
	title        string
	copies       map[int]func(error) tea.Cmd
	copySeq      int

	startWarnings []string
	startDetail   string
	startView     screen

	focused    bool
	pollGen    int
	pollCancel context.CancelFunc
	pollCtx    context.Context
	statusBusy bool
	refsBusy   bool
	lastStatus string
	lastRefs   string

	now       func() time.Time
	trace     func(key string)
	after     func(d time.Duration, msg tea.Msg) tea.Cmd
	requestBG tea.Cmd
	clip      func(s string) tea.Cmd
	native    func(s string) tea.Cmd
	quit      func() tea.Cmd
	exec      func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd
	dirLister overlay.DirLister
	readDir   overlay.DirLister
	cdCache   map[string][]string
	execBusy  bool
	shell     string
	rawStart  func(c *exec.Cmd) (rawProc, error)
	rawSeq    int

	op    *opRun
	opSeq uint64
	// userSeq counts the inputs that cancel the cursor move of a stage.
	userSeq uint64
	// keyCount counts the key messages, the mouse presses and the wheel events. A check that ends later asks if a key came in between.
	keyCount uint64
	opSpawn  func(c tea.Cmd) tea.Cmd
	// tagRead is the automatic read of the remote tags. tagReadSpawn and entryReadOff are for the tests.
	tagRead      *tagEntryRead
	tagReadEnded time.Time
	tagReadSpawn func(c tea.Cmd) tea.Cmd
	entryReadOff bool
	held         []heldOutput

	commitDraft string

	prevRoot string
	cdSeq    int

	typed     typedKeys
	replaying bool
	outcomes  []submitOutcome
	askEnded  bool

	fg          forgeState
	forgeRunner forge.Runner
	// onPath tells whether a program is on PATH. Tests replace it.
	onPath func(tool string) bool
}

// New returns the root model.
func New(opts Options) tea.Model {
	a := &Model{
		repo:         opts.Repo,
		dir:          opts.Dir,
		cfg:          opts.Config,
		getenv:       opts.Getenv,
		executable:   opts.Executable,
		forgeRunner:  opts.ForgeRunner,
		onPath:       toolOnPath,
		dark:         true,
		profile:      colorprofile.TrueColor,
		matcher:      keys.NewMatcher(1),
		seqs:         map[string]uint64{},
		inflight:     map[string]uint64{},
		cancels:      map[string]context.CancelFunc{},
		pollCtx:      context.Background(),
		copies:       map[int]func(error) tea.Cmd{},
		now:          time.Now,
		hl:           highlight.NewCache(highlightCache),
		maxFileBytes: git.MaxSideBytes,
		hlTimeout:    highlightTimeout,
		hlLines:      highlight.Lines,
		rv:           newReviewState(opts.Repo),
		focused:      true,
		after: func(d time.Duration, msg tea.Msg) tea.Cmd {
			return tea.Tick(d, func(time.Time) tea.Msg { return msg })
		},
		requestBG: tea.RequestBackgroundColor,
		clip:      tea.SetClipboard,
		quit:      func() tea.Cmd { return tea.Quit },
		exec:      execGuarded,
		shell:     "/bin/sh",
		rawStart:  startRawProc,
	}
	if !slices.Contains(theme.Names, a.cfg.Theme.Name) {
		a.cfg.Theme.Name = config.Default().Theme.Name
	}
	a.th = a.buildTheme()
	if a.getenv == nil {
		a.getenv = os.Getenv
	}
	a.native = nativeTool(a.getenv)
	a.title = "g9t " + text.Clean(a.repoName())
	a.startWarnings = opts.ConfigWarnings
	a.startDetail = opts.ConfigDetail
	return a
}

func (a *Model) Init() tea.Cmd {
	var warn tea.Cmd
	if ws := a.startWarnings; len(ws) > 0 {
		s := ws[0]
		if n := len(ws) - 1; n > 0 {
			s += " (and " + strconv.Itoa(n) + " more)"
			a.startView = newTextScreen(a, "configuration", "configuration", strings.Join(ws, "\n"))
		}
		warn = a.warn(s)
	}
	a.stack = []*frame{{scr: a.startPlaceholder(), body: true}}
	if a.startDetail != "" {
		a.startView = newTextScreen(a, "configuration", "configuration", a.startDetail)
	}
	requestBG := a.requestBG
	if !a.autoTheme() {
		requestBG = nil
	}
	var holdLimit tea.Cmd
	a.holdTheme, a.holdProfile = false, false
	if a.requestBG != nil {
		a.holdTheme, a.holdProfile = a.autoTheme(), true
		holdLimit = a.after(themeHoldLimit, themeHoldExpired{})
	}
	return tea.Batch(
		warn,
		requestBG,
		holdLimit,
		a.showStart(),
		a.startPoll(),
		a.loadRefNames(),
		a.loadUpstream(),
		a.findShell(),
		a.reviewCheck(),
	)
}

func (a *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m, ok := msg.(repoOpened); ok && m.seq == a.cdSeq {
		return a.switchRepo(m)
	}
	cmd := tea.Batch(a.update(msg), a.replayAhead(), a.replayTyped(), a.replayKeys(), a.releaseOutcomes(), a.releaseHeld())
	a.syncGate()
	a.sync()
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		if s, ok := a.input.(*remotePickState); ok {
			s.relabel(a)
		}
		if a.msg.text == "" && !inputFits(a.input, a) {
			cmd = tea.Batch(cmd, a.warn(tooSmallDialog))
		}
	}
	return a, tea.Batch(cmd, a.takeDeferred())
}

func (a *Model) update(msg tea.Msg) tea.Cmd {
	a.userAction = isUserMsg(msg)
	a.dropMouse(msg)
	if r, ok := msg.(loadResult); ok {
		a.finishLoad(r)
	}
	if cmd, ok := a.reviewUpdate(msg); ok {
		return cmd
	}
	for _, handle := range []func(tea.Msg) (tea.Cmd, bool){
		a.updateTerminal, a.updateInput, a.updatePolled, a.updateLoadedViews, a.updateLoadedChecks, a.updateRunning,
	} {
		if cmd, ok := handle(msg); ok {
			return cmd
		}
	}
	var cmds []tea.Cmd
	for _, f := range a.stack {
		cmds = append(cmds, f.scr.update(a, msg))
	}
	if tb, ok := a.input.(*textBoxState); ok {
		_, c := tb.box.Update(msg)
		cmds = append(cmds, c)
	}
	return tea.Batch(cmds...)
}

func (a *Model) updateTerminal(msg tea.Msg) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
		return nil, true
	case themeHoldExpired:
		a.holdTheme, a.holdProfile = false, false
		return nil, true
	case tea.BackgroundColorMsg:
		a.holdTheme, a.bgSeen = false, true
		a.dark = m.IsDark()
		if p, ok := a.input.(*pickerState); ok {
			p.was.dark = a.dark
		}
		if a.autoTheme() {
			a.setTheme(a.buildTheme())
		}
		return nil, true
	case tea.ColorProfileMsg:
		a.holdProfile = false
		a.profile = m.Profile
		a.setTheme(a.buildTheme())
		return nil, true
	case tea.FocusMsg:
		return a.onFocus(), true
	case tea.BlurMsg:
		a.focused = false
		a.stopPoll()
		a.matcher.Reset()
		return nil, true
	}
	return nil, false
}

func (a *Model) updateInput(msg tea.Msg) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		return a.key(m), true
	case tea.PasteMsg:
		if a.input != nil {
			return a.input.update(a, m), true
		}
		return nil, true
	case tea.MouseMsg:
		return a.mouse(m), true
	case messageExpired:
		if m.id == a.msg.id {
			a.msg = message{id: a.msg.id}
		}
		return nil, true
	case repoOpenFailed:
		if m.seq == a.cdSeq {
			return a.warn(m.text), true
		}
		return nil, true
	}
	return nil, false
}

func (a *Model) updatePolled(msg tea.Msg) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case statusTick:
		return a.onStatusTick(m), true
	case refsTick:
		return a.onRefsTick(m), true
	case statusPolled:
		return a.onStatusPolled(m), true
	case refsPolled:
		return a.onRefsPolled(m), true
	}
	return nil, false
}

func (a *Model) updateLoadedViews(msg tea.Msg) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case loaded[diffResolved]:
		if m.key == keyDiffOpen {
			return a.onDiffOpen(m), true
		}
	case loaded[threadsResult]:
		if m.key == keyPRThreads {
			return a.onThreads(m), true
		}
	case loaded[notInResult]:
		if m.key == keyPRNotIn {
			return a.onNotInDiff(m), true
		}
	case loaded[tableOpen]:
		if m.key == keyTableOpen {
			return a.onTableOpen(m), true
		}
	case loaded[patchResult]:
		if m.key == keyYankPatch {
			return a.onYankPatch(m), true
		}
	}
	return nil, false
}

func (a *Model) updateLoadedChecks(msg tea.Msg) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case loaded[[]string]:
		if m.key == keyRefNames {
			if a.current(m.key, m.seq) && m.err == nil {
				a.refNames = m.value
			}
			return nil, true
		}
	case loaded[step]:
		return a.onStep(m), true
	case loaded[commitCheck]:
		return a.onCommitCheck(m), true
	case loaded[tagSaveCheck]:
		return a.onTagSaveCheck(m), true
	case loaded[git.AmendInfo]:
		return a.onAmendCheck(m), true
	case loaded[upstreamInfo]:
		if m.key == keyUpstream {
			return a.onUpstream(m), true
		}
	}
	return nil, false
}

func (a *Model) updateRunning(msg tea.Msg) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case opDone:
		return a.onOpDone(m), true
	case tagEntryNames:
		return a.onTagEntryNames(m), true
	case tagEntryRemote:
		return a.onTagEntryRemote(m), true
	case interactiveRebaseDone:
		return a.onInteractiveRebaseDone(m), true
	case rawGitDone:
		return a.onRawGitDone(m), true
	case rawStarted:
		return a.onRawStarted(m), true
	case rawOut:
		return a.onRawOut(m), true
	case rawEnd:
		return a.onRawEnd(m), true
	case shellFound:
		a.shell = m.path
		return nil, true
	case editorFile:
		return a.onEditorFile(m), true
	case editorDone:
		return a.onEditorDone(m), true
	case nativeCopied:
		return a.onNativeCopied(m), true
	case previewTick:
		return a.onPreviewTick(m), true
	}
	return nil, false
}

func (a *Model) onFocus() tea.Cmd {
	a.focused = true
	return tea.Batch(a.startPoll(), a.refreshAll(refreshFull))
}

func (a *Model) autoTheme() bool { return a.cfg.Theme.Mode != "dark" && a.cfg.Theme.Mode != "light" }

func (a *Model) isDark() bool {
	if a.autoTheme() {
		return a.dark
	}
	return a.cfg.Theme.Mode == "dark"
}

func (a *Model) buildTheme() *theme.Theme {
	return theme.New(a.cfg.Theme.Name, a.isDark(), a.profile)
}

func (a *Model) setTheme(th *theme.Theme) {
	a.th = th
	for _, f := range a.stack {
		f.scr.setTheme(th)
	}
	switch s := a.input.(type) {
	case *promptState:
		s.in.SetTheme(th)
	case *searchState:
		s.in.SetTheme(th)
	case *remoteAddState:
		s.in.SetTheme(th)
	case *tagAddState:
		s.in.SetTheme(th)
	case *confirmState:
		s.c.SetTheme(th)
	case *pickerState:
		s.p.SetTheme(th)
	case *remotePickState:
		s.p.SetTheme(th)
	case *dirPickerState:
		s.p.SetTheme(th)
	case *textBoxState:
		s.box.SetTheme(th)
	case *rawWinState:
		s.th = th
		s.tv.SetTheme(th)
	}
}

func (a *Model) key(m tea.KeyPressMsg) tea.Cmd {
	a.keyCount++
	if cs, ok := a.input.(*confirmState); ok && cs.waits(a, m) {
		return nil
	}
	if tb := a.savingBox(); tb != nil {
		if keys.Name(m) == "<C-c>" {
			if tb.cancel != nil {
				return tb.cancel(a)
			}
			if a.askStop() {
				return nil
			}
			return a.exit()
		}
		a.keep(typedSaving, m)
		return nil
	}
	if w := a.checkWait(); w != nil {
		return w.update(a, m)
	}
	var dropped bool
	if a.typed.why == typedReady && len(a.typed.msgs) > 0 {
		switch keys.Name(m) {
		case "<C-c>":
		case "<Esc>":
			dropped = a.dropTyped()
		default:
			a.keep(typedReady, m)
			return nil
		}
	}
	cmd := a.keyIn(m)
	if dropped {
		return tea.Batch(cmd, a.noteTyped())
	}
	return cmd
}

func (a *Model) keyIn(m tea.KeyPressMsg) tea.Cmd {
	if !a.replaying {
		a.msg = message{id: a.msg.id}
	}
	if a.input != nil {
		return a.input.update(a, m)
	}
	own := []keys.Context{}
	if s := a.top(); s != nil {
		own = s.contexts(a)
	}
	rest := []keys.Context{keys.Motion, keys.Global}
	future := a.futureContexts()
	act, pending := a.matcher.Feed(keys.Name(m), slices.Concat(own, future, rest)...)
	if pending || act == "" {
		return nil
	}
	if len(future) > 0 && !keptAhead(act) && !a.knows(act, slices.Concat(own, rest)) {
		return nil
	}
	if opensReviewInput(act) && a.input == nil && a.reviewNotReady() && !a.replaying {
		a.keep(typedReady, m)
		return nil
	}
	return a.act(act)
}

// exit cancels every running git command and then quits.
func (a *Model) exit() tea.Cmd {
	a.stopPoll()
	a.stopRaw()
	a.cancelOp()
	a.cancelLoads()
	a.drainEntryRead()
	return a.quit()
}

func (a *Model) act(act keys.Action) tea.Cmd {
	dropped := !queueable(act) && !isScrollKey(act) && (len(a.kq) > 0 || a.kqFull)
	if dropped {
		a.clearKeys()
	}
	cmd := a.runAct(act)
	if dropped {
		return tea.Batch(cmd, a.noteDrop())
	}
	return cmd
}

func (a *Model) runAct(act keys.Action) tea.Cmd {
	switch act {
	case keys.Back, keys.TUICommand, keys.GitCommand:
		a.clearAhead()
	}
	if a.typeAhead(act) {
		return nil
	}
	if cmd, queued := a.queueKey(act); queued {
		return cmd
	}
	if cmd, refused := a.guardKey(act); refused {
		return cmd
	}
	switch act {
	case keys.ScrollLeft, keys.ScrollRight, keys.ScrollStart:
	default:
		a.dropAnchor()
	}
	switch act {
	case keys.Back:
		return a.escape()
	case keys.Quit:
		if a.askStop() {
			return nil
		}
		if cmd, handled := a.entryReadKey(); handled {
			return cmd
		}
		return a.exit()
	case keys.TUICommand:
		return a.openPrompt()
	case keys.GitCommand:
		return a.openGitPrompt()
	case keys.ShowKeys:
		return a.pushKeys(true)
	case keys.Views:
		if a.replaying {
			return nil
		}
		return a.pushViews()
	case keys.SwitchPane:
		if a.treeFocusable() {
			a.setFocusBody(!a.bodyFocus())
		}
		return nil
	case keys.ToggleTree:
		if a.treeOwner() == nil {
			return nil
		}
		a.treeHidden = !a.treeHidden
		if a.treeHidden {
			a.setFocusBody(true)
		}
		return nil
	case keys.Refresh:
		return tea.Batch(a.refreshAll(refreshManual), a.refreshThreads())
	case keys.ShowUnstaged, keys.ShowStaged:
		return a.showChanges(act)
	case keys.Commit:
		return a.commitStart()
	case keys.Push:
		return a.pushKey(false)
	case keys.ForcePush:
		return a.pushKey(true)
	case keys.Fetch:
		return a.fetchStart()
	case keys.ScrollLeft, keys.ScrollRight, keys.ScrollStart:
		return a.scrollKey(act)
	}
	if s := a.top(); s != nil {
		if ok, cmd := s.handle(a, act); ok {
			return cmd
		}
	}
	if act == keys.Yank {
		return a.openYank()
	}
	return nil
}

func (a *Model) escape() tea.Cmd {
	s := a.top()
	if s != nil && s.back(a) {
		return nil
	}
	if a.tables.mark.set() {
		cmd := a.setMark(tableMark{})
		if _, ok := s.(*tableScreen); !ok {
			cmd = tea.Batch(cmd, a.info("The mark is removed"))
		}
		return cmd
	}
	a.pop()
	return nil
}

func (a *Model) refreshAll(why refreshReason) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(a.stack)+2)
	for _, f := range a.stack {
		cmds = append(cmds, f.scr.refresh(a, why))
	}
	cmds = append(cmds, a.reviewRefresh(why))
	if why != refreshStatus {
		cmds = append(cmds, a.loadRefNames(), a.loadUpstream())
	}
	return tea.Batch(cmds...)
}

// sync gives the screens their size and focus after each change.
func (a *Model) sync() {
	a.relayout()
	for i, f := range a.stack {
		isTop := i == len(a.stack)-1
		f.scr.setSize(a.geo.bodyW, a.geo.bodyH, a.geo.treeW, a.geo.bodyH)
		f.scr.setFocus(!isTop || a.bodyFocus(), isTop && a.focused)
	}
	if f := a.topFrame(); f != nil && !a.geo.hasTree {
		f.body = true
	}
}

func (a *Model) relayout() {
	w, h := max(a.width, 0), max(a.height, 0)
	g := geometry{}
	switch {
	case h >= barMinHeight:
		g.msgRows, g.legendRows, g.barRows = 1, 4, barRows
	case h >= 7:
		g.msgRows, g.legendRows, g.sepRows = 1, 4, 1
	case h >= 2:
		g.legendRows, g.sepRows = min(h-2, 4), 1
	}
	g.bodyY = g.legendRows + g.sepRows + g.barRows
	g.bodyH = h - g.msgRows - g.bodyY
	g.bodyW = w
	g.hasTree = w >= treeMinTerminal && !a.treeHidden && a.treeOwner() != nil
	if g.hasTree {
		g.treeW = max(min(a.cfg.Tree.Width, w*treeMaxPercent/100, w-1-bodyMinWidth), treeMinWidth)
		g.bodyW = w - g.treeW - 1
		if a.cfg.Tree.Side == "left" {
			g.treeX, g.sepX, g.bodyX = 0, g.treeW, g.treeW+1
		} else {
			g.bodyX, g.sepX, g.treeX = 0, g.bodyW, g.bodyW+1
		}
	}
	a.geo = g
	a.rects = paneRects{
		body:   Rect{g.bodyX, g.bodyY, g.bodyW, g.bodyH},
		legend: Rect{0, 0, w, g.legendRows},
	}
	if g.hasTree {
		a.rects.tree = Rect{g.treeX, g.bodyY, g.treeW, g.bodyH}
	}
}

func (a *Model) View() tea.View {
	a.sync()
	if a.width <= 0 || a.height <= 0 || a.holdTheme || a.holdProfile {
		v := tea.NewView("")
		a.decorate(&v)
		return v
	}
	lines := a.baseLines()
	layers, cursor := a.inputLayers()
	if len(layers) > 0 {
		if a.th.Painted() && dimsPage(a.input) {
			lines = text.BlockStyle(lines, a.width, a.height, a.th.Fill(theme.SurfaceBody))
			for i, l := range lines {
				lines[i] = text.Dim(l, text.DimKeep)
			}
		}
		base := lipgloss.NewLayer(strings.Join(lines, "\n"))
		for _, l := range layers {
			base.AddLayers(lipgloss.NewLayer(l.content).X(l.x).Y(l.y).Z(1))
		}
		lines = strings.Split(lipgloss.NewCompositor(base).Render(), "\n")
	}
	lines = a.paintMouse(lines)
	v := tea.NewView(strings.Join(text.BlockStyle(lines, a.width, a.height, a.th.Fill(theme.SurfaceBody)), "\n"))
	a.decorate(&v)
	if cursor != nil && cursor.Position.X >= 0 && cursor.Position.X < a.width && cursor.Position.Y >= 0 && cursor.Position.Y < a.height {
		v.Cursor = cursor
	}
	return v
}

func dimsPage(in inputState) bool {
	_, ok := in.(*confirmState)
	return ok
}

func (a *Model) decorate(v *tea.View) {
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = a.title
}

func (a *Model) repoName() string {
	dir := a.dir
	if a.repo != nil {
		dir = a.repo.Root()
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Base(dir)
}

func (a *Model) branchRow() string {
	u := a.upstream
	switch {
	case !u.loaded:
		return ""
	case u.rebase != "":
		return u.rebase + " (rebase)"
	case u.head.Branch != "" && !u.head.Detached:
		return u.head.Branch
	case u.head.Short != "":
		return u.head.Short + " (detached)"
	}
	return ""
}

func (a *Model) baseLines() []string {
	g, w := a.geo, a.width
	lines := make([]string, 0, a.height)
	top := a.top()

	var base, compare string
	var marked bool
	var label string
	if top != nil {
		base, compare, marked = top.sides()
		label = top.searchLabel()
	}
	if marked {
		base += " (marked)"
	}
	if g.legendRows > 0 {
		ctx := []chrome.Context{
			{Label: "Base", Value: base, Marked: marked},
			{Label: "Compare", Value: compare},
			{Label: "View", Value: a.viewPath()},
			{Label: "Branch", Value: a.branchRow()},
		}
		legend := strings.Split(chrome.Legend(a.th, w, ctx, a.legendColumns()), "\n")
		lines = append(lines, legend[:min(g.legendRows, len(legend))]...)
	}
	if label != "" {
		label = "/" + label
	}
	if g.barRows > 0 {
		lines = append(lines, strings.Split(chrome.Bar(a.th, w, label), "\n")...)
	} else if g.sepRows > 0 {
		lines = append(lines, chrome.Separator(a.th, w, label))
	}

	var bodyLines, treeLines []string
	if top != nil {
		bodyLines = strings.Split(top.body(g.bodyW, g.bodyH), "\n")
	}
	pad := a.th.Fill(theme.SurfaceBody)
	bodyLines = text.BlockStyle(bodyLines, g.bodyW, g.bodyH, pad)
	if g.hasTree {
		treeLines = text.BlockStyle(strings.Split(a.treeOwner().View(), "\n"), g.treeW, g.bodyH, pad)
	}
	sep := a.th.Pane(a.th.Separator).Render("│")
	for i := 0; i < g.bodyH; i++ {
		switch {
		case !g.hasTree:
			lines = append(lines, bodyLines[i])
		case a.cfg.Tree.Side == "left":
			lines = append(lines, treeLines[i]+sep+bodyLines[i])
		default:
			lines = append(lines, bodyLines[i]+sep+treeLines[i])
		}
	}
	if g.msgRows > 0 {
		lines = append(lines, a.messageRow())
	}
	return lines
}

func (a *Model) messageRow() string {
	if a.msg.text != "" {
		return chrome.Message(a.th, a.width, a.msg.kind, a.msg.text)
	}
	row := a.opProgress()
	if _, loading := a.waiting(); loading || len(a.inflight) > 0 {
		name := ""
		if s := a.top(); s != nil {
			name = " " + s.name()
			if l, ok := s.(loadingNamer); ok {
				name = " " + l.loadingName()
			}
		}
		row = strings.TrimSpace(row + " Loading" + name + "...")
	}
	return chrome.Message(a.th, a.width, chrome.Info, row)
}

type messageExpired struct{ id int }

type themeHoldExpired struct{}

func (a *Model) setMessage(kind messageKind, s string) tea.Cmd {
	a.msg = message{kind: kind, text: text.Clean(ansi.Strip(s)), id: a.msg.id + 1}
	return a.after(messageTime, messageExpired{id: a.msg.id})
}

func (a *Model) info(s string) tea.Cmd { return a.setMessage(chrome.Info, s) }

func (a *Model) warn(s string) tea.Cmd { return a.setMessage(chrome.Warning, s) }

// fail shows the first line of err and pushes the output view with the full text.
func (a *Model) fail(what string, err error) tea.Cmd {
	first, full := err.Error(), err.Error()
	if ge, ok := err.(*git.Error); ok {
		first = ge.FirstLine()
		full = strings.TrimSpace(ge.Stderr)
		if full == "" {
			full = ge.Error()
		}
	}
	if first == "" {
		first = "failed"
	}
	cmd := a.setMessage(chrome.Failure, what+": "+first)
	if a.stackLocked() {
		return cmd
	}
	out := newTextScreen(a, "output", "output", what+"\n\n"+full)
	if t, ok := a.top().(*textScreen); ok && t.name() == "output" && t.content == out.content {
		return cmd
	}
	return tea.Batch(cmd, a.push(out))
}

func copyText(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	msg := "Copied " + text.Truncate(text.Clean(first), 40)
	if n := countLines(s); n > 1 {
		msg += " (" + strconv.Itoa(n) + " lines)"
	}
	return msg
}

// osc52Limit is the largest text that most terminals accept in one OSC 52 sequence, before base64.
const osc52Limit = 74994

func tooLargeForTerminal(s string) string {
	return "The text is too large for the terminal clipboard (" + formatSize(int64(len(s))) + "). Install xclip, wl-copy or pbcopy."
}

func (a *Model) copy(s string) tea.Cmd {
	if len(s) > osc52Limit && a.native(s) == nil {
		return a.warn(tooLargeForTerminal(s))
	}
	return tea.Batch(a.info(copyText(s)), a.copyThen(s, func(err error) tea.Cmd {
		if err != nil {
			return a.warn("Copy failed: " + firstLine(err))
		}
		return nil
	}))
}

// copyThen runs done with the result of the native tool. With no native tool, OSC 52 is the only path. It counts as done, but a text above osc52Limit is not sent.
func (a *Model) copyThen(s string, done func(err error) tea.Cmd) tea.Cmd {
	native := a.native(s)
	if native == nil {
		if len(s) > osc52Limit {
			return done(errors.New(tooLargeForTerminal(s)))
		}
		return tea.Batch(a.clip(s), done(nil))
	}
	a.copySeq++
	id := a.copySeq
	a.copies[id] = done
	return tea.Batch(a.clip(s), func() tea.Msg {
		m, _ := native().(nativeCopied)
		m.id = id
		return m
	})
}

func (a *Model) onNativeCopied(m nativeCopied) tea.Cmd {
	done := a.copies[m.id]
	delete(a.copies, m.id)
	if done == nil {
		return nil
	}
	return done(m.err)
}

type nativeCopied struct {
	id  int
	err error
}

// nativeTool returns a function that returns nil when this machine has no native clipboard tool.
func nativeTool(getenv func(string) string) func(s string) tea.Cmd {
	tool, ok := clipboard.Detect(runtime.GOOS, getenv, exec.LookPath)
	if !ok {
		return func(string) tea.Cmd { return nil }
	}
	return func(s string) tea.Cmd {
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return nativeCopied{err: tool.Copy(ctx, s)}
		}
	}
}

func isUserMsg(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseReleaseMsg:
		return true
	}
	return false
}
