package app

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

// refusalOf returns the text of an error that is a refusal and not a failure. The message row shows it as a warning, with no output view.
func refusalOf(err error) string {
	var noTracking *git.NoTrackingError
	var refusal stepRefusal
	var badFetch *git.BadFetchRemoteNameError
	var invalidBranch *git.InvalidBranchError
	switch {
	case errors.As(err, &refusal):
		return string(refusal)
	case errors.As(err, &noTracking):
		return noTracking.Error()
	case errors.Is(err, errFileChanged):
		return fileChangedText
	case errors.Is(err, git.ErrSpecialMode), errors.Is(err, git.ErrConversion):
		return err.Error()
	case errors.Is(err, git.ErrPushTargetChanged):
		return git.ErrPushTargetChanged.Error()
	case firstPushRefused(err):
		return err.Error()
	case errors.Is(err, git.ErrStagedChanges):
		return stagedChangesText
	case errors.Is(err, git.ErrHistoryChanged):
		return "The history changed. Try again."
	case errors.Is(err, git.ErrNoUpstream):
		return "The branch has no upstream"
	case errors.Is(err, git.ErrDetachedHead):
		return "HEAD is detached"
	case errors.Is(err, git.ErrOperationRunning):
		return "A rebase or a merge is in progress"
	case errors.Is(err, git.ErrStagedDiffers), errors.Is(err, git.ErrSparse):
		return err.Error()
	case errors.Is(err, git.ErrNotAncestor):
		return "The commit is not in the history of HEAD"
	case errors.Is(err, git.ErrAlreadyOnBranch), errors.Is(err, git.ErrRebaseOntoSelf), errors.Is(err, git.ErrInteractivePull),
		errors.As(err, &invalidBranch):
		return err.Error()
	case addRefused(err), tagRefused(err):
		return err.Error()
	case errors.Is(err, git.ErrNothingStaged), errors.Is(err, git.ErrNoCommitToAmend), errors.Is(err, git.ErrAmendMerge),
		errors.Is(err, git.ErrNoRemoteSelected), errors.As(err, &badFetch):
		return err.Error()
	}
	if t := tagPushRefusal(err); t != "" {
		return t
	}
	return deleteRefusalOf(err)
}

func firstPushRefused(err error) bool {
	var notFound *git.RemoteNotFoundError
	var noURL *git.PushNoURLError
	var refspec *git.PushRefspecError
	var mirror *git.PushMirrorError
	var mirrorValue *git.PushMirrorValueError
	var helper *git.PushHelperError
	var hasUpstream *git.HasUpstreamError
	var badName *git.BadPushNameError
	return errors.Is(err, git.ErrPushRemoteChanged) || errors.As(err, &notFound) || errors.As(err, &noURL) ||
		errors.As(err, &refspec) || errors.As(err, &mirror) || errors.As(err, &mirrorValue) || errors.As(err, &helper) || errors.As(err, &hasUpstream) || errors.As(err, &badName)
}

const stagedChangesText = "Staged changes exist. Commit or unstage them first."

const (
	opBusyText = "A git command runs"
	// opStopWait is longer than the kill delay and the wait delay of the write layer (2 s and 3 s).
	opStopWait = 5 * time.Second
	heldMax    = 5
)

// op describes one write action.
// summary is optional. It gives the line that the message row shows after a failure. It gets the cleaned output and the error, and it runs outside Update.
// queue is true for an action of the diff view: the keys of the view wait until the refresh after the action has landed.
// note is optional. It is the last line of the output view after a failure.
type op struct {
	label   string
	run     func(ctx context.Context) (string, error)
	refresh refreshReason
	success func(a *Model, out string) tea.Cmd
	failure func(a *Model, out string, err error) tea.Cmd
	summary func(out string, err error) string
	queue   bool
	note    string
	// stopNote is optional. It is one more line of the question that asks to stop the action or to quit.
	stopNote string
	// stopped is optional. It runs after a stop of the action. out is the output of the action up to the stop.
	stopped func(a *Model, out string) tea.Cmd
	// stopText is optional. It gives the message after a stop of the action, with no label, in place of "stopped".
	stopText func(err error) string
	// endOnStop makes a stop that came after the action ended still count as a stop, so that a chain of actions ends.
	endOnStop bool
}

// opRun is the state of the running action.
type opRun struct {
	seq      uint64
	op       op
	cancel   context.CancelFunc
	done     chan struct{}
	quit     bool
	stopping bool
	declined bool
	ask      *confirmState

	mu     sync.Mutex
	asking chan struct{}
}

type opGateKey struct{}

// opGate returns the function that an action calls between its steps. It waits while the stop question is open and returns the context error after a stop.
func opGate(ctx context.Context) func(ctx context.Context) error {
	g, _ := ctx.Value(opGateKey{}).(func(ctx context.Context) error)
	return g
}

func (r *opRun) holdWhileAsked(ctx context.Context) error {
	for {
		r.mu.Lock()
		ch := r.asking
		r.mu.Unlock()
		if ch == nil {
			return ctx.Err()
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (r *opRun) setAsking(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case on && r.asking == nil:
		r.asking = make(chan struct{})
	case !on && r.asking != nil:
		close(r.asking)
		r.asking = nil
	}
}

// syncGate lets a held action go on only after an explicit n. A question that closes in any other way stops the action.
func (a *Model) syncGate() {
	r := a.op
	if r == nil || r.ask == nil || a.input == inputState(r.ask) {
		return
	}
	if !r.declined && !r.stopping && !r.quit {
		r.stopping = true
		r.cancel()
	}
	r.ask, r.declined = nil, false
	r.setAsking(false)
}

// opDone is the result of a write action. After a failure, out is the cleaned and cut output, and fail has the texts.
type opDone struct {
	seq  uint64
	out  string
	err  error
	fail *opFailure
}

type opFailure struct {
	out     string
	view    string
	summary string
}

// heldOutput is an output view that waits for the input state or a pending open to end.
type heldOutput struct {
	label string
	view  *textScreen
}

// opBusy reports whether a write action or a raw git command in its window runs.
func (a *Model) opBusy() bool {
	if a.op != nil && !a.op.quit {
		return true
	}
	s, ok := a.input.(*rawWinState)
	return ok && s.running
}

// startOp runs the action, or warns when another write action runs.
func (a *Model) startOp(o op) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	a.opSeq++
	ctx, cancel := context.WithCancel(context.Background())
	r := &opRun{seq: a.opSeq, op: o, cancel: cancel, done: make(chan struct{})}
	ctx = context.WithValue(ctx, opGateKey{}, r.holdWhileAsked)
	a.op = r
	a.msg = message{id: a.msg.id + 1}
	cmd := func() tea.Msg {
		defer close(r.done)
		out, err := o.run(ctx)
		m := opDone{seq: r.seq, out: out, err: err}
		if err != nil && ctx.Err() == nil {
			m.fail = prepareFailure(o, out, err)
			m.out = m.fail.out
		}
		return m
	}
	if a.opSpawn != nil {
		return a.opSpawn(cmd)
	}
	return cmd
}

// confirmOp asks the user and starts the action on the answer Yes. yesLabel is the label of its button. It warns at once when an action runs.
// It never replaces an open input state: it returns false and opens nothing. The caller of an asynchronous result must tell the user.
func (a *Model) confirmOp(title string, lines []string, yesLabel string, o op) bool {
	return a.confirmOpOver(nil, title, lines, yesLabel, o)
}

// confirmOpOver is confirmOp for a box that the confirmation replaces: over is the open input state.
func (a *Model) confirmOpOver(over inputState, title string, lines []string, yesLabel string, o op, opts ...confirmOpt) bool {
	if !a.inputFree(over) {
		return false
	}
	if a.opBusy() {
		a.queueCmd(a.warn(opBusyText))
		return false
	}
	clean := make([]string, len(lines))
	for i, l := range lines {
		clean[i] = cleanLabel(l)
	}
	if !a.askConfirmOver(over, cleanLabel(title), clean, yesLabel, func() tea.Cmd { return a.startOp(o) }) {
		return false
	}
	if cs, ok := a.input.(*confirmState); ok {
		for _, opt := range opts {
			opt(cs)
		}
	}
	return true
}

type confirmOpt func(*confirmState)

// answerAfterGrace makes the keys that answer wait for dialogGrace, the letter keys too.
func answerAfterGrace(cs *confirmState) { cs.slow = true }

// confirmOpBox is confirmOp for a box that the caller made. The box cleans its own text.
func (a *Model) confirmOpBox(c *overlay.Confirm, o op) { a.confirmOpBoxOver(nil, c, o) }

// confirmOpBoxOver is confirmOpBox for a box that the confirmation replaces: over is the open input state.
func (a *Model) confirmOpBoxOver(over inputState, c *overlay.Confirm, o op, opts ...confirmOpt) bool {
	if a.opBusy() {
		a.queueCmd(a.warn(opBusyText))
		return false
	}
	if !a.askBoxOver(over, c, func() tea.Cmd { return a.startOp(o) }) {
		return false
	}
	if cs, ok := a.input.(*confirmState); ok {
		for _, opt := range opts {
			opt(cs)
		}
	}
	return true
}

func cleanLabel(s string) string { return text.Clean(ansi.Strip(s)) }

func (a *Model) opProgress() string {
	r := a.op
	if r == nil || r.quit {
		return ""
	}
	if r.stopping {
		return cleanLabel(r.op.label) + ": stopping..."
	}
	return cleanLabel(r.op.label) + "..."
}

// askStop opens the stop confirmation of the running action. It returns false when there is nothing to stop.
func (a *Model) askStop() bool {
	r := a.op
	if r == nil || r.quit || r.stopping {
		return false
	}
	over := a.savingBox()
	if a.input != nil && over == nil {
		return false
	}
	a.askStopBox("Stop "+cleanLabel(r.op.label)+"?", "", false, func() tea.Cmd {
		if a.op == r && !r.quit && !r.stopping {
			r.stopping = true
			r.cancel()
		}
		return nil
	})
	return true
}

// askStopBox opens the question about the running action over the saving box, when there is one. The box stays open after the answer.
func (a *Model) askStopBox(title, yesLabel string, focusNo bool, stop func() tea.Cmd) bool {
	r := a.op
	var over inputState
	if tb := a.savingBox(); tb != nil {
		over = tb
	}
	var cs *confirmState
	box := overlay.NewConfirm(a.th, title, r.op.stopLines()).AsStop().WithLabels(yesLabel, "")
	if focusNo {
		box.FocusNo()
	}
	if !a.askBoxOver(over, box, func() tea.Cmd {
		a.input = cs.prev
		return stop()
	}) {
		return false
	}
	cs = a.input.(*confirmState)
	cs.prev = over
	cs.no = func() { r.declined = true }
	r.ask = cs
	r.setAsking(true)
	return true
}

func (o op) stopLines() []string {
	if o.stopNote == "" {
		return nil
	}
	return []string{cleanLabel(o.stopNote)}
}

// quitCommand quits at once, or asks first when a write action runs.
func (a *Model) quitCommand() tea.Cmd {
	r := a.op
	if r == nil || r.quit || r.stopping {
		return a.exit()
	}
	a.askStopBox("Stop "+cleanLabel(r.op.label)+" and quit?", "Stop and quit", true, func() tea.Cmd {
		a.stopOp()
		return a.exit()
	})
	return nil
}

func (a *Model) onOpDone(m opDone) tea.Cmd {
	cmd := a.finishOp(m)
	if a.noteDue && a.op == nil {
		return tea.Batch(cmd, a.noteDrop())
	}
	return cmd
}

func (a *Model) finishOp(m opDone) tea.Cmd {
	r := a.op
	if r == nil || r.quit || r.seq != m.seq {
		return nil
	}
	a.op = nil
	r.cancel()
	r.setAsking(false)
	a.askEnded = false
	if r.ask != nil && a.input == inputState(r.ask) {
		if r.ask.prev != nil {
			a.input = r.ask.prev
		} else {
			a.closeInput()
			a.askEnded = true
		}
	}
	o := r.op
	why := o.refresh
	if why == 0 {
		why = refreshFull
	}
	a.tagStore().forgetAbsent(a.repo.Root())
	refresh := a.refreshAll(why)
	if m.err == nil && r.stopping && o.endOnStop {
		m.err = context.Canceled
	}
	if m.err == nil {
		a.dropHeld(o.label)
		if o.success != nil {
			return tea.Batch(o.success(a, m.out), refresh)
		}
		return tea.Batch(a.info(o.label+": done"), refresh)
	}
	if r.stopping {
		stopText := "stopped"
		if o.stopText != nil {
			stopText = o.stopText(m.err)
		}
		cmds := []tea.Cmd{a.warn(joinNote(o.label+": "+stopText, a.droppedNote())), refresh}
		if o.stopped != nil {
			cmds = append(cmds, o.stopped(a, m.out))
		}
		return tea.Batch(cmds...)
	}
	if t := refusalOf(m.err); t != "" {
		cmds := []tea.Cmd{a.warn(joinNote(t, a.droppedNote())), refresh}
		if o.failure != nil {
			cmds = append(cmds, o.failure(a, m.out, m.err))
		}
		return tea.Batch(cmds...)
	}
	f := m.fail
	if f == nil {
		f = prepareFailure(o, m.out, m.err)
		m.out = f.out
	}
	f.summary = joinNote(f.summary, a.droppedNote())
	cmds := []tea.Cmd{a.opFailed(o.label, f), refresh}
	if o.failure != nil {
		cmds = append(cmds, o.failure(a, m.out, m.err))
	}
	return tea.Batch(cmds...)
}

func joinNote(text, note string) string {
	switch {
	case note == "":
		return text
	case strings.HasSuffix(text, "."):
		return text + " " + note
	}
	return text + ". " + note
}

// opFailed shows the summary in the message row. The output view waits in a.held while the input or a pending open holds the stack.
func (a *Model) opFailed(label string, f *opFailure) tea.Cmd {
	cmd := a.setMessage(chrome.Failure, label+": "+f.summary)
	if strings.Count(f.view, "\n") == 0 {
		return cmd
	}
	return tea.Batch(cmd, a.holdOutput(label, label+": failed", f.view))
}

// holdOutput queues an output view. It shows at once when nothing holds the stack.
func (a *Model) holdOutput(label, title, content string) tea.Cmd {
	if len(a.held) == heldMax {
		a.held = a.held[1:]
	}
	a.held = append(a.held, heldOutput{label: label, view: newTextScreen(a, "output", cleanLabel(title), content)})
	return a.releaseHeld()
}

// holdsOutput reports whether the user is in the middle of an input or a navigation that an output view must not cut.
func (a *Model) holdsOutput() bool {
	if a.input != nil || a.opening != nil || a.matcher.Pending() {
		return true
	}
	if _, ok := a.inflight[keyTableOpen]; ok {
		return true
	}
	_, loading := a.waiting()
	return loading
}

// releaseHeld pushes the held outputs in order, so that the newest is on top.
func (a *Model) releaseHeld() tea.Cmd {
	if len(a.held) == 0 || a.holdsOutput() {
		return nil
	}
	cmds := make([]tea.Cmd, 0, len(a.held))
	for _, h := range a.held {
		cmds = append(cmds, a.push(h.view))
	}
	a.held = nil
	return tea.Batch(cmds...)
}

// dropHeld removes the held outputs of the label. An action with that label succeeded, so they are out of date.
func (a *Model) dropHeld(label string) {
	a.held = slices.DeleteFunc(a.held, func(h heldOutput) bool { return h.label == label })
}

// cancelOp cancels the running action. It does not wait.
func (a *Model) cancelOp() {
	if r := a.op; r != nil && !r.quit {
		r.quit = true
		r.cancel()
	}
}

// stopOp cancels the running action and waits briefly for it.
func (a *Model) stopOp() {
	r := a.op
	if r == nil {
		return
	}
	a.cancelOp()
	select {
	case <-r.done:
	case <-time.After(opStopWait):
	}
}

// outLine is one cleaned line of an output. progress is true when a carriage return rewrote the line.
type outLine struct {
	text     string
	progress bool
}

// outputLines cleans an output and keeps its end within the limits of the raw window. cut is true when the start is lost.
func outputLines(out string) (lines []outLine, cut bool) {
	if len(out) > 2*rawMaxBytes {
		out = out[len(out)-2*rawMaxBytes:]
		if i := strings.IndexByte(out, '\n'); i >= 0 {
			out = out[i+1:]
		} else {
			for len(out) > 0 && !utf8.RuneStart(out[0]) {
				out = out[1:]
			}
		}
		cut = true
	}
	out = strings.ReplaceAll(out, "\r\n", "\n")
	for l := range strings.SplitSeq(out, "\n") {
		progress := strings.Contains(l, "\r")
		for _, c := range rawLines(l) {
			lines = append(lines, outLine{text: c, progress: progress})
		}
	}
	blank := func(l outLine) bool { return strings.TrimSpace(l.text) == "" }
	trim := func() {
		for len(lines) > 0 && blank(lines[0]) {
			lines = lines[1:]
		}
		for len(lines) > 0 && blank(lines[len(lines)-1]) {
			lines = lines[:len(lines)-1]
		}
	}
	trim()
	n, size, start := 0, 0, len(lines)
	for start > 0 {
		add := len(lines[start-1].text) + 1
		if n+1 > rawMaxLines || (n > 0 && size+add > rawMaxBytes) {
			break
		}
		n, size, start = n+1, size+add, start-1
	}
	if start > 0 {
		lines, cut = lines[start:], true
		trim()
	}
	return lines, cut
}

// prepareFailure builds the texts of a failure. It runs in the goroutine of the action.
func prepareFailure(o op, out string, err error) *opFailure {
	lines, cut := outputLines(out)
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	plain := strings.Join(texts, "\n")
	f := &opFailure{out: plain}
	if cut {
		f.out = rawCutNotice + "\n" + plain
	}
	errText := strings.TrimSpace(text.CleanKeepNewlines(ansi.Strip(err.Error())))
	f.view = f.out
	switch {
	case plain == "":
		f.view = errText
	case !bareError(err) && !strings.Contains(plain, errText):
		f.view += "\n" + errText
	}
	if o.note != "" {
		f.view += "\n" + o.note
	}
	if o.summary != nil {
		f.summary = oneSpace(cleanLabel(o.summary(plain, err)))
	}
	if f.summary == "" {
		f.summary = defaultSummary(lines, err)
	}
	return f
}

// bareError reports whether err only says that a process ended with a bad status. The output has the reason then.
func bareError(err error) bool {
	var ee *exec.ExitError
	var ge *git.Error
	if errors.As(err, &ee) || errors.As(err, &ge) {
		return true
	}
	s := err.Error()
	return strings.HasPrefix(s, "exit status ") || strings.HasPrefix(s, "signal: ")
}

var nothingPrefixes = []string{"nothing to commit", "nothing added to commit", "no changes added to commit", "rien à valider", "aucune modification"}

// defaultSummary picks the line of a failed output that tells most. It does not trust the language of the output.
func defaultSummary(lines []outLine, err error) string {
	if err != nil && !bareError(err) {
		if l := firstLineOf(err.Error()); l != "" {
			return l
		}
	}
	var keep []string
	for _, l := range lines {
		if t := oneSpace(l.text); t != "" && !l.progress && !skippedLine(t) {
			keep = append(keep, t)
		}
	}
	for _, match := range []func(string) bool{isErrorLine, isNothingLine} {
		if i := slices.IndexFunc(keep, match); i >= 0 {
			return keep[i]
		}
	}
	if len(keep) > 0 {
		return keep[0]
	}
	for _, l := range lines {
		if t := oneSpace(l.text); t != "" {
			return t
		}
	}
	if err != nil {
		if l := firstLineOf(err.Error()); l != "" {
			return l
		}
	}
	return "failed"
}

func skippedLine(t string) bool {
	low := strings.ToLower(t)
	if strings.HasPrefix(low, "hint:") || strings.HasPrefix(low, "astuce :") {
		return true
	}
	for _, p := range []string{"To ", "Vers "} {
		if rest, ok := strings.CutPrefix(t, p); ok && strings.ContainsAny(rest, "/:@") {
			return true
		}
	}
	return false
}

func isErrorLine(t string) bool {
	if strings.Contains(t, " ! [") || strings.HasPrefix(t, "! [") {
		return true
	}
	low := strings.ToLower(t)
	for _, p := range []string{"error:", "fatal:", "erreur :", "fatal :"} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

func isNothingLine(t string) bool {
	low := strings.ToLower(t)
	return slices.ContainsFunc(nothingPrefixes, func(p string) bool { return strings.HasPrefix(low, p) })
}

func oneSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// firstLineOf returns the first non-empty line of s, cleaned, or an empty string.
func firstLineOf(s string) string {
	for l := range strings.SplitSeq(s, "\n") {
		if l = oneSpace(cleanLabel(l)); l != "" {
			return l
		}
	}
	return ""
}

// firstTextLine returns the first non-empty line of s, cleaned. The name differs from firstLine, which takes an error.
func firstTextLine(s string) string {
	if l := firstLineOf(s); l != "" {
		return l
	}
	return "failed"
}
