package app

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	rawMaxLines  = 10000
	rawMaxBytes  = 2 << 20
	rawMaxLine   = 32 << 10
	rawCutNotice = "(the start of the output is cut)"
	rawNeedsTerm = "This command needs the terminal. Run it with !!"
	rawStillRuns = "The command still runs. <C-c> stops it."
)

// rawTermSigns are the signs in the output that the command wanted a terminal or an editor.
var rawTermSigns = []string{
	"terminal prompts disabled",
	"problem with the editor",
	"not a terminal",
	"could not read username",
	"could not read password",
	"no tty present",
	"inappropriate ioctl for device",
	"gpg failed to sign the data",
	"host key verification failed",
	"permission denied (publickey",
}

type rawStarted struct {
	id   int
	proc rawProc
	err  error
}

type rawOut struct {
	id   int
	data string
}

type rawEnd struct {
	id  int
	err error
}

// rawWinState is the floating window with the output of a raw git command.
type rawWinState struct {
	id       int
	text     string
	th       *theme.Theme
	tv       *overlay.TextView
	proc     rawProc
	kept     []string
	bytes    int
	partial  string
	running  bool
	stopping bool
	stopped  bool
	follow   bool
	err      error
}

func (a *Model) openRawWindow(line string, vars map[string]string) tea.Cmd {
	a.rawSeq++
	id := a.rawSeq
	c := rawBackgroundCommand(a.shell, "git", a.repo.Root(), line, os.Environ(), vars)
	tv := overlay.NewTextView(a.th)
	tv.SetBare(true)
	tv.SetSurface(theme.SurfaceDialog)
	a.input = &rawWinState{id: id, text: line, th: a.th, tv: tv, running: true, follow: true}
	start := a.rawStart
	return func() tea.Msg {
		p, err := start(c)
		return rawStarted{id: id, proc: p, err: err}
	}
}

func (a *Model) rawWin(id int) *rawWinState {
	if s, ok := a.input.(*rawWinState); ok && s.id == id {
		return s
	}
	return nil
}

func (s *rawWinState) wait() tea.Cmd {
	p, id := s.proc, s.id
	return func() tea.Msg {
		out, done, err := p.read()
		switch {
		case done:
			return rawEnd{id: id, err: err}
		case out != "":
			return rawOut{id: id, data: out}
		}
		return nil
	}
}

func (a *Model) onRawStarted(m rawStarted) tea.Cmd {
	s := a.rawWin(m.id)
	if s == nil {
		if m.proc == nil {
			return nil
		}
		return func() tea.Msg { m.proc.shutdown(); return nil }
	}
	if m.err != nil {
		return a.rawFinished(s, m.err)
	}
	s.proc = m.proc
	if s.stopping {
		s.stopped = s.proc.stop()
	}
	return s.wait()
}

func (a *Model) onRawOut(m rawOut) tea.Cmd {
	s := a.rawWin(m.id)
	if s == nil || !s.running {
		return nil
	}
	s.feed(m.data)
	return s.wait()
}

func (a *Model) onRawEnd(m rawEnd) tea.Cmd {
	s := a.rawWin(m.id)
	if s == nil || !s.running {
		return nil
	}
	return a.rawFinished(s, m.err)
}

func (a *Model) rawFinished(s *rawWinState, err error) tea.Cmd {
	s.running, s.err = false, err
	if s.partial != "" {
		s.addLines(rawLines(s.partial))
		s.partial = ""
		s.tv.SetTail("")
	}
	if err != nil && !s.stopped && s.wantsTerminal() {
		s.tv.AppendLines([]string{rawNeedsTerm})
	}
	if s.follow {
		s.tv.ToBottom()
	}
	kind, result := rawResult(err, s.stopped)
	return tea.Batch(a.setMessage(kind, "git "+s.text+": "+result), a.refreshAll(refreshFull))
}

func (s *rawWinState) wantsTerminal() bool {
	out := strings.ToLower(strings.Join(s.kept, "\n"))
	return slices.ContainsFunc(rawTermSigns, func(sign string) bool { return strings.Contains(out, sign) })
}

// rawResult describes how a raw command ended. A command that the user stopped counts as stopped, whatever its exit code.
func rawResult(err error, stopped bool) (chrome.MessageKind, string) {
	var ee *exec.ExitError
	switch {
	case stopped:
		return chrome.Warning, "stopped"
	case err == nil:
		return chrome.Info, "exit code 0"
	case errors.As(err, &ee) && ee.ExitCode() < 0:
		return chrome.Warning, "stopped by a signal"
	case errors.As(err, &ee):
		return chrome.Warning, "exit code " + strconv.Itoa(ee.ExitCode())
	}
	return chrome.Warning, "failed: " + text.Clean(firstLine(err))
}

// rawLines turns one raw line into display lines. It removes the escape sequences first. A carriage return rewrites the line, so only the last non-empty part stays.
func rawLines(p string) []string {
	p = ansi.Strip(p)
	if strings.Contains(p, "\r") {
		parts := strings.Split(p, "\r")
		p = ""
		for _, part := range slices.Backward(parts) {
			if part != "" {
				p = part
				break
			}
		}
	}
	var out []string
	for len(p) > rawMaxLine {
		cut := rawMaxLine
		for cut > 0 && !utf8.RuneStart(p[cut]) {
			cut--
		}
		out = append(out, overlay.CleanLine(p[:cut]))
		p = p[cut:]
	}
	return append(out, overlay.CleanLine(p))
}

func (s *rawWinState) feed(data string) {
	data = strings.ReplaceAll(s.partial+data, "\r\n", "\n")
	parts := strings.Split(data, "\n")
	s.partial = parts[len(parts)-1]
	var lines []string
	for _, p := range parts[:len(parts)-1] {
		lines = append(lines, rawLines(p)...)
	}
	if len(s.partial) > rawMaxLine {
		lines = append(lines, rawLines(s.partial)...)
		s.partial = ""
	}
	s.addLines(lines)
	tail := rawLines(s.partial)
	s.tv.SetTail(tail[len(tail)-1])
	if s.follow {
		s.tv.ToBottom()
	}
}

func (s *rawWinState) addLines(lines []string) {
	s.kept = append(s.kept, lines...)
	s.tv.AppendLines(lines)
	for _, l := range lines {
		s.bytes += len(l) + 1
	}
	drop := 0
	for drop < len(s.kept)-1 && (len(s.kept)-drop > rawMaxLines || s.bytes > rawMaxBytes) {
		s.bytes -= len(s.kept[drop]) + 1
		drop++
	}
	if drop > 0 {
		s.kept = slices.Delete(s.kept, 0, drop)
		s.tv.Pin(rawCutNotice)
		s.tv.DropFront(drop)
	}
}

func (s *rawWinState) output() string {
	if len(s.kept) == 0 {
		return ""
	}
	return strings.Join(s.kept, "\n") + "\n"
}

func (s *rawWinState) update(a *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	name := keys.Name(k)
	switch name {
	case "<C-c>", "<Esc>", "q", "y":
		a.matcher.Reset()
	}
	switch name {
	case "<C-c>":
		if s.running && !s.stopping {
			s.stopping = true
			if s.proc != nil {
				s.stopped = s.proc.stop()
			}
		}
	case "<Esc>", "q":
		if s.running {
			return a.info(rawStillRuns)
		}
		a.closeInput()
	case "y":
		out := s.output()
		if out == "" {
			return a.warn("No output to copy")
		}
		return a.copy(out)
	default:
		act, pending := a.matcher.Feed(name, keys.Motion)
		if !pending && act != "" && s.tv.Handle(act) {
			s.follow = s.tv.AtBottom()
		}
	}
	return nil
}

func (s *rawWinState) wheel(delta int) {
	s.tv.Scroll(delta)
	s.follow = s.tv.AtBottom()
}

func (s *rawWinState) footer(width int) string {
	th := s.th
	var status, keyHints string
	st := th.MenuText
	switch {
	case s.stopping && s.running:
		status, keyHints = "stopping", ""
	case s.running:
		status, keyHints = "running", "<C-c> stop"
	default:
		_, status = rawResult(s.err, s.stopped)
		if status != "exit code 0" {
			st = th.Warning
		}
		keyHints = "<Esc> close   <y> copy"
	}
	row := th.Dialog(st).Render(status)
	if keyHints != "" {
		row += th.Dialog(th.TableDim).Render("   " + keyHints)
	}
	return text.FitStyle(row, width, th.Fill(theme.SurfaceDialog))
}

// compact is the one row that stands in for the window on a terminal that is too small to draw it.
func (s *rawWinState) compact(width int) string {
	head := "git " + text.Clean(s.text) + ": "
	st := s.th.MenuText
	var row string
	switch {
	case s.stopping && s.running:
		row = head + "stopping"
	case s.running:
		row = head + "running, <C-c> stops it"
	default:
		_, result := rawResult(s.err, s.stopped)
		row = head + result + ", <Esc> closes"
		if result != "exit code 0" {
			st = s.th.Warning
		}
	}
	return text.FitStyle(s.th.Panel(st).Render(row), width, s.th.Fill(theme.SurfacePanel))
}

func (s *rawWinState) view(w, h int) string {
	if w < 6 || h < 4 {
		return ""
	}
	th := s.th
	border := th.Dialog(th.DialogBorder)
	gap := th.Dialog(lipgloss.NewStyle()).Render(" ")
	inner := w - 4
	s.tv.SetSize(inner, h-3)
	if s.follow {
		s.tv.ToBottom()
	}
	rows := make([]string, 0, h)
	rows = append(rows, overlay.BorderRow(th, theme.SurfaceDialog, border, th.MenuKey, "╭", "╮", w, "git "+s.text))
	for _, l := range strings.Split(s.tv.View(), "\n") {
		rows = append(rows, overlay.SideRow(th, theme.SurfaceDialog, border, gap+l+gap))
	}
	rows = append(rows, overlay.SideRow(th, theme.SurfaceDialog, border, gap+s.footer(inner)+gap))
	rows = append(rows, overlay.BorderRow(th, theme.SurfaceDialog, border, lipgloss.NewStyle(), "╰", "╯", w, ""))
	return strings.Join(rows, "\n")
}

// rawRect returns the window in screen cells. A small terminal gives the window the whole body.
func (a *Model) rawRect() (x, y, w, h int) {
	y0, bh := a.geo.bodyY, a.geo.bodyH
	if bh < 4 {
		y0, bh = 0, a.height
	}
	if a.width < 70 || bh < 14 {
		return 0, y0, a.width, bh
	}
	w = min(a.width, max(a.width*8/10, 56))
	h = min(bh, max(bh*7/10, 10))
	return (a.width - w) / 2, y0 + (bh-h)/2, w, h
}

func (a *Model) rawLayers(s *rawWinState) []layer {
	x, y, w, h := a.rawRect()
	v := s.view(w, h)
	if v == "" {
		if a.height < 1 || a.width < 1 {
			return nil
		}
		return []layer{{s.compact(a.width), 0, a.height - 1}}
	}
	return []layer{{v, x, y}}
}

// stopRaw stops a running window command and waits for it. g9t calls it before it exits.
func (a *Model) stopRaw() {
	if s, ok := a.input.(*rawWinState); ok && s.running && s.proc != nil {
		p := s.proc
		s.proc = nil
		p.shutdown()
	}
}

// Shutdown stops the command of the git window and the running write action, if any. The program calls it after the loop ends.
func (a *Model) Shutdown() {
	a.stopRaw()
	a.stopOp()
	a.drainEntryRead()
}
