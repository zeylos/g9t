package app

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

// inputState is a state where the keys of the screens do not work.
type inputState interface {
	update(a *Model, msg tea.Msg) tea.Cmd
}

type layer struct {
	content string
	x, y    int
}

// inputFits is false for a picker that does not show.
func inputFits(in inputState, a *Model) bool {
	switch s := in.(type) {
	case *pickerState:
		return s.fits(a)
	case *remotePickState:
		return s.fits(a)
	case *dirPickerState:
		return s.fits(a)
	}
	return true
}

func (a *Model) closeInput() {
	a.input = nil
	a.cdCache = nil
	a.matcher.Reset()
}

type promptState struct {
	in  *chrome.Input
	git bool
}

func (a *Model) openPrompt() tea.Cmd {
	in := chrome.NewInput(a.th, ":")
	in.SetHistory(a.history)
	in.SetCompleter(a.complete)
	a.cdCache = nil
	a.input = &promptState{in: in}
	return nil
}

func (s *promptState) update(a *Model, msg tea.Msg) tea.Cmd {
	switch s.in.Update(msg) {
	case chrome.Cancelled:
		a.closeInput()
	case chrome.Submitted:
		line := strings.TrimSpace(s.in.Value())
		if s.git && line != "" && a.opBusy() {
			return a.warn(opBusyText)
		}
		a.closeInput()
		if line == "" {
			return nil
		}
		if s.git {
			return a.submitGit(line)
		}
		if n := len(a.history); n == 0 || a.history[n-1] != line {
			a.history = append(a.history, line)
		}
		return a.runCommand(line)
	}
	return nil
}

type searchState struct {
	in     *chrome.Input
	screen screen
}

func (a *Model) openSearch() tea.Cmd {
	s := a.top()
	if s == nil {
		return nil
	}
	in := chrome.NewInput(a.th, "/")
	if sd, ok := s.(searchSeeder); ok {
		in.SetValue(sd.searchSeed())
	}
	a.input = &searchState{in: in, screen: s}
	return nil
}

func (s *searchState) update(a *Model, msg tea.Msg) tea.Cmd {
	switch s.in.Update(msg) {
	case chrome.Changed:
		return s.screen.search(a, s.in.Value(), false)
	case chrome.Cancelled:
		a.closeInput()
		return s.screen.search(a, "", true)
	case chrome.Submitted:
		v := s.in.Value()
		a.closeInput()
		return s.screen.search(a, v, true)
	}
	return nil
}

type menuState struct {
	menu overlay.Menu
	pick func(id string) tea.Cmd
	// submit marks the submit menu: a replay of kept keys can pick a verdict in it.
	submit bool
}

func (a *Model) openMenu(m overlay.Menu, pick func(id string) tea.Cmd) {
	a.input = &menuState{menu: m, pick: pick}
}

func (s *menuState) hints() []chrome.Hint {
	out := make([]chrome.Hint, len(s.menu.Items))
	for i, it := range s.menu.Items {
		out[i] = chrome.Hint{Key: it.Key, Desc: it.Desc}
	}
	return out
}

func (s *menuState) update(a *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	a.closeInput()
	if id, found := s.menu.Lookup(keys.Name(k)); found && s.pick != nil {
		return s.pick(id)
	}
	return nil
}

// dialogW is the widest a confirmation can be. It can cover the tree when the body is narrow.
func (a *Model) dialogW() int { return max(a.width, a.geo.bodyW) }

type confirmState struct {
	c      *overlay.Confirm
	yes    func() tea.Cmd
	no     func()
	prev   inputState
	opened time.Time
	// slow makes each key that answers wait for dialogGrace, the letter keys too. A key that only cancels stays immediate.
	slow bool
}

// A key that the user typed before the dialog was visible must not move the focus or press a button.
const dialogGrace = 300 * time.Millisecond

// After a cursor move in the remote picker, <CR> waits this long: the user must see the new row before a push.
const pickMoveGrace = 100 * time.Millisecond

func focusKey(m tea.KeyPressMsg) bool {
	switch keys.Name(m) {
	case "<Left>", "<Right>", "<Tab>", "<S-Tab>", "h", "l":
		return true
	}
	return false
}

func graceKey(m tea.KeyPressMsg) bool { return focusKey(m) || keys.Name(m) == "<CR>" }

func (s *confirmState) waits(a *Model, m tea.KeyPressMsg) bool {
	if a.now().Sub(s.opened) >= dialogGrace {
		return false
	}
	return graceKey(m) || (s.slow && keys.Name(m) == "y")
}

// inputFree reports whether a new input state can open. An open input state is never replaced, except the one that over names.
func (a *Model) inputFree(over inputState) bool {
	return a.input == nil || (over != nil && a.input == over)
}

const cancelLabel = "Cancel"

// askConfirm opens the confirmation. The button of the action has the label yesLabel. It never replaces an open input state: it returns false and opens nothing.
// It also returns false and warns when the box cannot draw all its lines. The caller of an asynchronous result must tell the user about a refusal.
func (a *Model) askConfirm(title string, lines []string, yesLabel string, yes func() tea.Cmd) bool {
	return a.askConfirmOver(nil, title, lines, yesLabel, yes)
}

// askConfirmOver is askConfirm for a box that the confirmation replaces: over is the open input state.
func (a *Model) askConfirmOver(over inputState, title string, lines []string, yesLabel string, yes func() tea.Cmd) bool {
	return a.askBoxOver(over, overlay.NewConfirm(a.th, title, lines).WithLabels(yesLabel, cancelLabel), yes)
}

// askNotice opens a box with one button. It has no action.
func (a *Model) askNotice(title string, lines []string) bool {
	return a.askBoxOver(nil, overlay.NewConfirm(a.th, title, lines).AsNotice(), nil)
}

// askBox opens the box. A list in the box shrinks to the terminal. The box does not open when even its short form does not fit.
func (a *Model) askBox(c *overlay.Confirm, yes func() tea.Cmd) bool {
	return a.askBoxOver(nil, c, yes)
}

func (a *Model) askBoxOver(over inputState, c *overlay.Confirm, yes func() tea.Cmd) bool {
	if !a.inputFree(over) {
		return false
	}
	if !c.FitsAll(a.dialogW(), a.geo.bodyH) {
		a.queueCmd(a.warn(tooSmallDialog))
		return false
	}
	a.input = &confirmState{c: c, yes: yes, opened: a.now()}
	return true
}

const textInputOpen = "another input was open."

// cancelledByInput returns the warning for a flow that an open input state stopped, or nil when no input state is open.
func (a *Model) cancelledByInput(flow string) tea.Cmd {
	if a.input == nil {
		return nil
	}
	return a.warn(flow + " was cancelled: " + textInputOpen)
}

func (s *confirmState) update(a *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok && focusKey(k) && !s.c.FitsAll(a.dialogW(), a.geo.bodyH) {
		return a.warn(tooSmallDialog)
	}
	switch s.c.Update(msg) {
	case overlay.Yes:
		if !s.c.FitsAll(a.dialogW(), a.geo.bodyH) {
			return a.warn(tooSmallDialog)
		}
		a.closeInput()
		if s.yes != nil {
			return s.yes()
		}
	case overlay.No:
		a.closeInput()
		a.input = s.prev
		if s.no != nil {
			s.no()
		}
	}
	return nil
}

// rowSpan is a range of body rows, counted from the top of the body.
type rowSpan struct{ first, last int }

type textBoxState struct {
	anchor  func() (rowSpan, bool)
	box     *overlay.TextBox
	save    func(text string) tea.Cmd
	saving  bool
	refused bool
	key     string
	closed  func(text string)
	draft   bool
	pending bool
	// closeOnStack makes a change of the screen stack close the box.
	closeOnStack bool
	// askClose makes <Esc> ask the close question even when this box has no edit: an earlier box of a sequence holds a text.
	askClose bool
	// keepNote is optional. It is the line of the question for <Esc>: the text stays after the close.
	keepNote string
	// cancel is optional. It runs for <C-c> in the saving state, instead of the quit.
	cancel func(a *Model) tea.Cmd
	// action is optional. It runs for the second action key of the box.
	action func(a *Model, s *textBoxState) tea.Cmd
	opened time.Time
}

// openTextBox opens a box that stays open after <C-s> until boxResult reports the write.
// It never replaces an open input state: it returns false and opens nothing.
func (a *Model) openTextBox(title, initial string, save func(text string) tea.Cmd) bool {
	return a.openTextBoxAt(title, initial, nil, save)
}

// openTextBoxAt opens a text box next to the rows that anchor gives. With no anchor, or with no room, the box is in the centre.
// It returns false when an input state is open, or when the box does not fit.
func (a *Model) openTextBoxAt(title, initial string, anchor func() (rowSpan, bool), save func(text string) tea.Cmd) bool {
	if a.input != nil {
		return false
	}
	s := &textBoxState{box: overlay.NewTextBox(a.th, title, initial), save: save, anchor: anchor, opened: a.now()}
	if !a.boxFits(s) {
		a.queueCmd(a.warn(tooSmallDialog))
		return false
	}
	a.input = s
	return true
}

func (a *Model) boxFits(s *textBoxState) bool {
	var span *rowSpan
	if s.anchor != nil {
		if sp, ok := s.anchor(); ok {
			span = &sp
		}
	}
	_, _, w, h := boxRect(a.geo.bodyW, a.geo.bodyH, span)
	return overlay.TextBoxFits(w, h)
}

// boxFitsBelow reports whether a box of the least height fits in the body. A scroll that makes room for the box is useless when it does not.
func (a *Model) boxFitsBelow() bool {
	_, _, w, _ := boxRect(a.geo.bodyW, a.geo.bodyH, &rowSpan{})
	return overlay.TextBoxFits(w, min(boxMinRows, a.geo.bodyH))
}

const (
	boxMinRows    = 7
	boxPreferRows = 10
	boxCentreRows = 14
	boxCentreCols = 76
	boxMargin     = 2
)

// boxRect returns the box in body cells. A box that has an anchor goes below the span when it fits there, else above, else in the centre.
func boxRect(bodyW, bodyH int, span *rowSpan) (x, y, w, h int) {
	if span != nil {
		w = bodyW
		if bodyW >= overlayMinWidth+2*boxMargin {
			w = bodyW - 2*boxMargin
		}
		minH := min(boxMinRows, bodyH)
		first, last := max(span.first, 0), min(span.last, bodyH-1)
		if below := bodyH - (last + 1); below >= minH {
			h = min(boxPreferRows, below)
			return (bodyW - w) / 2, last + 1, w, h
		}
		if first >= minH {
			h = min(boxPreferRows, first)
			return (bodyW - w) / 2, first - h, w, h
		}
	}
	w, h = min(bodyW, boxCentreCols), min(bodyH, boxCentreRows)
	return (bodyW - w) / 2, (bodyH - h) / 2, w, h
}

const overlayMinWidth = 20

const savingText = "Saving..."

func (a *Model) boxRefuse(msg string) tea.Cmd {
	if tb := a.textBox(); tb != nil {
		tb.refused = true
	}
	return a.warn(msg)
}

// boxResult closes the box after a good write. After an error, the box keeps its text.
func (a *Model) boxResult(key string, err error) tea.Cmd {
	tb := a.textBox()
	if tb == nil || !tb.saving || tb.key != key {
		return nil
	}
	tb.saving, tb.key = false, ""
	if err != nil {
		return nil
	}
	if cs, ok := a.input.(*confirmState); ok {
		cs.prev = nil
	} else {
		a.closeInput()
	}
	if a.msg.text == savingText {
		a.msg = message{id: a.msg.id}
	}
	return nil
}

type editorFile struct {
	box  *overlay.TextBox
	path string
	err  error
}

type editorDone struct {
	box  *overlay.TextBox
	text string
	err  error
}

func (s *textBoxState) update(a *Model, msg tea.Msg) tea.Cmd {
	if s.saving {
		if _, ok := msg.(tea.PasteMsg); ok {
			a.keep(typedSaving, msg)
		}
		return nil
	}
	ev, cmd := s.box.Update(msg)
	if ev == overlay.BoxCancelled && s.askClose {
		ev = overlay.BoxCancelAsk
	}
	switch ev {
	case overlay.BoxSaved:
		if !a.boxFits(s) {
			return tea.Batch(cmd, a.warn(tooSmallDialog))
		}
		return tea.Batch(cmd, s.startSave(a))
	case overlay.BoxCancelled:
		s.close(a)
	case overlay.BoxCancelAsk:
		title, line := "Close the text box?", "The text is not saved."
		switch {
		case s.keepNote != "":
			title, line = "Close the box?", s.keepNote
		case s.draft:
			title, line = "Close the box?", "The text stays as a draft."
		}
		c := &confirmState{
			c:      overlay.NewConfirm(a.th, title, []string{line}).WithLabels("Close", cancelLabel),
			yes:    func() tea.Cmd { s.close(a); return nil },
			prev:   s,
			opened: a.now(),
		}
		a.input = c
	case overlay.BoxEditor:
		return tea.Batch(cmd, a.runEditor(s.box))
	case overlay.BoxAction:
		return tea.Batch(cmd, s.runAction(a))
	}
	return cmd
}

// runAction runs the second action of the box. Only a live key starts it, and not in the grace time of the box.
func (s *textBoxState) runAction(a *Model) tea.Cmd {
	switch {
	case a.replaying:
		return a.noteTyped()
	case s.action == nil || a.now().Sub(s.opened) < dialogGrace:
		return nil
	case !a.boxFits(s):
		return a.warn(tooSmallDialog)
	}
	return s.action(a, s)
}

// close closes the box. The owner of the box gets the last text.
func (s *textBoxState) close(a *Model) {
	a.closeInput()
	if s.closed != nil {
		s.closed(s.box.Value())
	}
}

func (s *textBoxState) startSave(a *Model) tea.Cmd {
	if s.save == nil {
		a.closeInput()
		return nil
	}
	before := a.rv.writes
	s.saving, s.refused = true, false
	cmd := s.save(s.box.Value())
	switch {
	case s.refused:
		s.saving, s.refused = false, false
	case a.rv.writes != before:
		s.key = keyRvWrite + strconv.Itoa(a.rv.writes)
		a.msg = message{kind: chrome.Info, text: savingText, id: a.msg.id + 1}
	case s.pending:
		s.pending = false
	default:
		a.closeInput()
	}
	return cmd
}

func (a *Model) runEditor(box *overlay.TextBox) tea.Cmd {
	value := box.Value()
	return func() tea.Msg {
		f, err := os.CreateTemp("", "g9t-*.txt")
		if err != nil {
			return editorFile{box: box, err: err}
		}
		_, werr := f.WriteString(value)
		cerr := f.Close()
		if err := errors.Join(werr, cerr); err != nil {
			os.Remove(f.Name())
			return editorFile{box: box, err: err}
		}
		return editorFile{box: box, path: f.Name()}
	}
}

func (a *Model) onEditorFile(m editorFile) tea.Cmd {
	if m.err != nil {
		return a.fail("Editor", m.err)
	}
	if tb, ok := a.input.(*textBoxState); !ok || tb.box != m.box {
		path := m.path
		return func() tea.Msg {
			os.Remove(path)
			return nil
		}
	}
	editor := a.getenv("VISUAL")
	if editor == "" {
		editor = a.getenv("EDITOR")
	}
	if strings.TrimSpace(editor) == "" {
		editor = "vi"
	}
	c := exec.Command(a.shell, "-c", `eval "$EDITOR \"\$1\""`, "g9t", m.path)
	c.Env = append(os.Environ(), "EDITOR="+editor)
	path, box := m.path, m.box
	return a.exec(c, func(err error) tea.Msg {
		data, rerr := os.ReadFile(path)
		os.Remove(path)
		if err == nil {
			err = rerr
		}
		return editorDone{box: box, text: string(data), err: err}
	})
}

func (a *Model) onEditorDone(m editorDone) tea.Cmd {
	if m.err != nil {
		return a.warn("Editor failed: " + firstLine(m.err))
	}
	m.box.SetValue(strings.TrimSuffix(m.text, "\n"))
	return nil
}

// inputLayers returns the boxes that the active input state draws over the screen, and the cursor.
func (a *Model) inputLayers() ([]layer, *tea.Cursor) {
	g, w, h := a.geo, a.width, a.height
	switch s := a.input.(type) {
	case *promptState:
		return a.inputBar(s.in, w, h)
	case *searchState:
		return a.inputBar(s.in, w, h)
	case *remoteAddState:
		return a.inputBar(s.in, w, h)
	case *tagAddState:
		return a.inputBar(s.in, w, h)
	case *confirmState:
		dw := a.dialogW()
		cw, ch := s.c.Size(dw, g.bodyH)
		if cw <= 0 || ch <= 0 {
			return nil, nil
		}
		return []layer{{s.c.View(dw, g.bodyH), a.centreX(cw), g.bodyY + (g.bodyH-ch)/2}}, nil
	case *pickerState:
		pw, ph := s.p.Size(a.dialogW(), g.bodyH)
		if pw <= 0 || ph <= 0 {
			return nil, nil
		}
		return []layer{{s.p.View(a.dialogW(), g.bodyH), a.centreX(pw), g.bodyY + (g.bodyH-ph)/2}}, nil
	case *remotePickState:
		pw, ph := s.p.Size(a.dialogW(), g.bodyH)
		if pw <= 0 || ph <= 0 {
			return nil, nil
		}
		return []layer{{s.p.View(a.dialogW(), g.bodyH), a.centreX(pw), g.bodyY + (g.bodyH-ph)/2}}, nil
	case *dirPickerState:
		pw, ph := s.p.Size(a.dialogW(), g.bodyH)
		if pw <= 0 || ph <= 0 {
			return nil, nil
		}
		return []layer{{s.p.View(a.dialogW(), g.bodyH), a.centreX(pw), g.bodyY + (g.bodyH-ph)/2}}, nil
	case *rawWinState:
		return a.rawLayers(s), nil
	case *textBoxState:
		var span *rowSpan
		if s.anchor != nil {
			if sp, ok := s.anchor(); ok {
				span = &sp
			}
		}
		bx, by, bw, bh := boxRect(g.bodyW, g.bodyH, span)
		s.box.SetSize(bw, bh)
		x, y := g.bodyX+bx, g.bodyY+by
		var cur *tea.Cursor
		if cx, cy, ok := s.box.Cursor(); ok {
			cur = tea.NewCursor(x+cx, y+cy)
		}
		return []layer{{s.box.View(), x, y}}, cur
	}
	return nil, nil
}

// centreX centres a dialog of width cw in the body. A dialog wider than the body centres in the terminal.
func (a *Model) centreX(cw int) int {
	if cw > a.geo.bodyW {
		return (a.width - cw) / 2
	}
	return a.geo.bodyX + (a.geo.bodyW-cw)/2
}

func (a *Model) inputBar(in *chrome.Input, w, h int) ([]layer, *tea.Cursor) {
	y := max(a.geo.legendRows-1, 0)
	if a.geo.barRows > 0 {
		y = a.geo.legendRows
	}
	rows := strings.Split(in.View(w), "\n")
	if y+len(rows) > h {
		rows = rows[:max(h-y, 0)]
	}
	if len(rows) == 0 {
		return nil, nil
	}
	var cur *tea.Cursor
	if cx, cy, ok := in.Cursor(w); ok {
		cur = tea.NewCursor(cx, y+cy)
	}
	return []layer{{strings.Join(rows, "\n"), 0, y}}, cur
}
