package app

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/text"
)

const keyUpstream = "refs.upstream"

var rawVarNames = []string{
	"HASH", "REF", "FILE", "RANGE", "BASE", "COMPARE", "BRANCH",
	"UPSTREAM", "REMOTE", "HASHES", "FIRST", "LAST", "FILES",
}

// rawGitScript runs the text of the user, then waits for one key. The trap keeps the wrapper alive after <C-c> or <C-\> in the command.
// A caught signal is not inherited by a child, so the command still stops.
const rawGitScript = `trap : INT QUIT
"$3" -c "$2 $1"
n=$?
printf '\ng9t: exit code %s. Press a key to return.\n' "$n"
old=$(stty -g 2>/dev/null) && stty -icanon -echo min 1 time 0 2>/dev/null
dd bs=1 count=1 >/dev/null 2>&1
if [ -n "$old" ]; then stty min 0 time 1; dd bs=64 count=1 >/dev/null 2>&1; stty "$old"; fi
exit "$n"
`

// upstreamInfo is the head and its upstream, read together so that they always agree.
type upstreamInfo struct {
	head         git.Head
	loaded       bool
	name, remote string
}

type shellFound struct{ path string }

// guardedCmd keeps g9t alive when <C-\> sends SIGQUIT to the foreground group while the child owns the terminal.
// A handled signal resets to the default in the child, so the child still stops.
type guardedCmd struct{ tea.ExecCommand }

func (g guardedCmd) Run() error {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGQUIT)
	defer signal.Stop(ch)
	return g.ExecCommand.Run()
}

func execGuarded(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
	return tea.Exec(guardedCmd{execCommand{c}}, fn)
}

type execCommand struct{ *exec.Cmd }

func (c execCommand) SetStdin(r io.Reader) {
	if c.Stdin == nil {
		c.Stdin = r
	}
}

func (c execCommand) SetStdout(w io.Writer) {
	if c.Stdout == nil {
		c.Stdout = w
	}
}

func (c execCommand) SetStderr(w io.Writer) {
	if c.Stderr == nil {
		c.Stderr = w
	}
}

func (a *Model) findShell() tea.Cmd {
	return func() tea.Msg {
		if _, err := os.Stat("/bin/sh"); err == nil {
			return shellFound{path: "/bin/sh"}
		}
		if p, err := exec.LookPath("sh"); err == nil {
			return shellFound{path: p}
		}
		return nil
	}
}

type rawGitDone struct {
	era  uint64
	text string
	err  error
}

func (a *Model) loadUpstream() tea.Cmd {
	return load(a, keyUpstream, func(ctx context.Context) (upstreamInfo, error) {
		h, err := a.repo.Head(ctx)
		if err != nil {
			return upstreamInfo{}, err
		}
		info := upstreamInfo{head: h, loaded: true}
		if h.Branch != "" && !h.Detached {
			info.name, info.remote, _ = a.repo.Upstream(ctx, h.Branch)
		}
		return info, nil
	})
}

func (a *Model) onUpstream(m loaded[upstreamInfo]) tea.Cmd {
	if a.current(m.key, m.seq) {
		a.upstream = m.value
		if m.err != nil {
			a.upstream = upstreamInfo{}
		}
	}
	return nil
}

func (a *Model) openGitPrompt() tea.Cmd {
	in := chrome.NewInput(a.th, "!")
	in.SetHistory(a.gitHistory)
	in.SetCompleter(a.completeGit)
	a.input = &promptState{in: in, git: true}
	return nil
}

func (a *Model) completeGit(line string) string {
	if line == "" {
		return ""
	}
	for _, h := range slices.Backward(a.gitHistory) {
		if rest, ok := strings.CutPrefix(h, line); ok && rest != "" {
			return rest
		}
	}
	return ""
}

func (a *Model) submitGit(line string) tea.Cmd {
	body, terminal := strings.CutPrefix(line, "!")
	if terminal {
		body = strings.TrimSpace(body)
	}
	if body == "" {
		return nil
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	if n := len(a.gitHistory); n == 0 || a.gitHistory[n-1] != line {
		a.gitHistory = append(a.gitHistory, line)
	}
	vars := a.rawVars()
	if missing := rawMissing(body, vars); len(missing) > 0 {
		for i, n := range missing {
			missing[i] = "$" + n
		}
		return a.warn("No value for " + strings.Join(missing, ", ") + " in this view")
	}
	if !terminal {
		return a.openRawWindow(body, vars)
	}
	c := rawGitCommand(a.shell, "git", a.repo.Root(), body, os.Environ(), vars)
	a.execBusy = true
	era := a.seqFloor
	return a.exec(c, func(err error) tea.Msg { return rawGitDone{era: era, text: body, err: err} })
}

func (a *Model) onRawGitDone(m rawGitDone) tea.Cmd {
	if m.era != a.seqFloor {
		return nil
	}
	a.execBusy = false
	kind, result := rawResult(m.err, false)
	return tea.Batch(a.setMessage(kind, "git "+m.text+": "+result), a.refreshAll(refreshFull), a.startPoll())
}

// rawEnviron returns base without the names that g9t sets, then the variables and the extra entries.
func rawEnviron(base []string, vars map[string]string, extra ...string) []string {
	var env []string
	for _, e := range base {
		name, _, _ := strings.Cut(e, "=")
		if !slices.Contains(rawVarNames, name) && !slices.ContainsFunc(extra, func(x string) bool { return strings.HasPrefix(x, name+"=") }) {
			env = append(env, e)
		}
	}
	for _, n := range rawVarNames {
		if v, ok := vars[n]; ok {
			env = append(env, n+"="+v)
		}
	}
	return append(env, extra...)
}

// rawGitCommand builds the command that gives the terminal to `program text`. The environment is base, without the raw git variables, plus vars.
func rawGitCommand(shell, program, dir, text string, base []string, vars map[string]string) *exec.Cmd {
	c := exec.Command(shell, "-c", rawGitScript, "g9t", text, program, shell)
	c.Dir = dir
	c.Env = rawEnviron(base, vars)
	return c
}

// rawBackgroundCommand builds the command that runs `program text` with no terminal. An editor, a pager or a prompt fails at once.
func rawBackgroundCommand(shell, program, dir, text string, base []string, vars map[string]string) *exec.Cmd {
	c := exec.Command(shell, "-c", program+" "+text)
	c.Dir = dir
	c.Env = rawEnviron(base, vars,
		"GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "PAGER=cat", "TERM=dumb",
		"GIT_EDITOR=false", "GIT_SEQUENCE_EDITOR=false")
	return c
}

var rawVarUse, rawVarBraced = func() (*regexp.Regexp, *regexp.Regexp) {
	names := slices.Clone(rawVarNames)
	slices.SortFunc(names, func(x, y string) int { return len(y) - len(x) })
	alt := strings.Join(names, "|")
	return regexp.MustCompile(`^\$(` + alt + `)\b`),
		regexp.MustCompile(`^\$\{(#?)(` + alt + `)([}:#%/^,+=?@\[-])`)
}()

// rawFrame is the quote state of one level of command substitution.
type rawFrame struct {
	quote byte
	tick  bool
	depth int
}

// rawMissing returns the variables that the text uses and that have no value, in the order of first use.
// It skips `\$X`, `$$X`, and `'$X'`, which the shell does not expand.
// Each `$(` and backtick starts a new quote state. A form `${X-w}`, `${X:-w}`, `${X=w}`, `${X:=w}`, `${X+w}` or `${X:+w}` is not a use: the shell handles an unset X.
func rawMissing(line string, vars map[string]string) []string {
	s := rawScan{line: line, vars: vars, stack: []rawFrame{{}}}
	for ; s.i < len(line); s.i++ {
		s.step()
	}
	return s.out
}

// rawScan is the state of one rawMissing scan. i is the index of the byte under scan.
type rawScan struct {
	line  string
	vars  map[string]string
	i     int
	stack []rawFrame
	out   []string
}

func (s *rawScan) use(name string) {
	if _, ok := s.vars[name]; !ok && !slices.Contains(s.out, name) {
		s.out = append(s.out, name)
	}
}

func (s *rawScan) step() {
	f := &s.stack[len(s.stack)-1]
	c := s.line[s.i]
	switch {
	case f.quote == '\'':
		if c == '\'' {
			f.quote = 0
		}
	case c == '\\':
		s.i++
	case c == '`':
		s.backtick(f)
	case c == '"':
		s.doubleQuote(f)
	case f.quote == '"' && c != '$':
	case c == '\'':
		f.quote = '\''
	case c == '(':
		f.depth++
	case c == ')':
		s.closeParen(f)
	case c == '$':
		s.dollar(f)
	}
}

func (s *rawScan) backtick(f *rawFrame) {
	if f.tick && f.quote == 0 {
		s.stack = s.stack[:len(s.stack)-1]
	} else {
		s.stack = append(s.stack, rawFrame{tick: true})
	}
}

func (s *rawScan) doubleQuote(f *rawFrame) {
	if f.quote == '"' {
		f.quote = 0
	} else {
		f.quote = '"'
	}
}

func (s *rawScan) closeParen(f *rawFrame) {
	if f.depth > 0 {
		f.depth--
	} else if len(s.stack) > 1 && !f.tick {
		s.stack = s.stack[:len(s.stack)-1]
	}
}

func (s *rawScan) dollar(f *rawFrame) {
	rest := s.line[s.i:]
	switch {
	case strings.HasPrefix(rest, "$$"):
		s.i++
	case strings.HasPrefix(rest, "$("):
		s.stack = append(s.stack, rawFrame{})
		s.i++
	case f.quote == 0 && strings.HasPrefix(rest, "$'"):
		s.skipAnsiC()
	case rawVarUse.MatchString(rest):
		s.use(rawVarUse.FindStringSubmatch(rest)[1])
	default:
		s.braced(rest)
	}
}

// skipAnsiC moves i to the closing quote of a $'...' string.
func (s *rawScan) skipAnsiC() {
	for s.i += 2; s.i < len(s.line) && s.line[s.i] != '\''; s.i++ {
		if s.line[s.i] == '\\' {
			s.i++
		}
	}
}

func (s *rawScan) braced(rest string) {
	m := rawVarBraced.FindStringSubmatch(rest)
	if m == nil || m[1] != "" && m[3] != "}" && m[3] != "[" {
		return
	}
	next := ""
	if len(rest) > len(m[0]) {
		next = rest[len(m[0]) : len(m[0])+1]
	}
	op := m[3]
	if op == ":" {
		op = next
	}
	if op != "-" && op != "=" && op != "+" {
		s.use(m[2])
	}
}

// rawVars returns the variables that have a value in the top view. It reads only the state in memory.
func (a *Model) rawVars() map[string]string {
	vars := map[string]string{}
	set := func(k, v string) {
		if v != "" {
			vars[k] = v
		}
	}
	if h := a.upstream.head; a.upstream.loaded && h.Branch != "" && !h.Detached {
		set("BRANCH", h.Branch)
		set("UPSTREAM", a.upstream.name)
		set("REMOTE", a.upstream.remote)
	}
	scr, body := a.rawScreen()
	switch s := scr.(type) {
	case *tableScreen:
		s.rawVars(body, set)
	case *diffScreen:
		s.rawVars(body, set)
	case *reviewScreen:
		s.rawVars(a, body, set)
	}
	return vars
}

// rawScreen returns the top view, or the nearest view below it that has values when the top view is a text view. It also tells whether that view has the body focus.
func (a *Model) rawScreen() (screen, bool) {
	for _, f := range slices.Backward(a.stack) {
		if _, isText := f.scr.(*textScreen); isText {
			continue
		}
		return f.scr, f.body || f.scr.tree() == nil || !a.geo.hasTree
	}
	return nil, true
}

func (s *tableScreen) rawVars(body bool, set func(k, v string)) {
	if info, ok := s.cursorInfo(); ok {
		switch info.kind {
		case rowBranch:
			ref := strings.TrimPrefix(info.ref, "refs/heads/")
			set("REF", strings.TrimPrefix(ref, "refs/remotes/"))
			set("HASH", info.hash)
		case rowTag:
			set("REF", info.tag.Name)
			set("HASH", info.hash)
		case rowStash:
			set("REF", info.name)
			set("HASH", info.hash)
		case rowCommit:
			set("HASH", info.hash)
		}
	}
	if s.kind == kindCommits {
		var hashes []string
		for _, r := range slices.Backward(s.selectedInfos()) {
			if r.kind == rowCommit {
				hashes = append(hashes, r.hash)
			}
		}
		if len(hashes) > 0 {
			set("HASHES", strings.Join(hashes, " "))
			set("FIRST", hashes[0])
			set("LAST", hashes[len(hashes)-1])
		}
	}
	if !body {
		rawTreeVars(s.tr.CursorPath, s.tr.Selected, set)
	}
}

func (s *diffScreen) rawVars(body bool, set func(k, v string)) {
	if s.pair.Base.Kind == git.SideRef {
		set("BASE", s.pair.Base.Ref)
	}
	if s.pair.Compare.Kind == git.SideRef {
		set("COMPARE", s.pair.Compare.Ref)
	}
	if !body {
		rawTreeVars(s.tr.CursorPath, s.tr.Selected, set)
		return
	}
	if !s.hasFile {
		return
	}
	set("FILE", s.path)
	if _, card := s.dv.CursorCard(); card {
		return
	}
	if _, ok := s.dv.CursorLine(); !ok {
		return
	}
	rng, _ := s.dv.Selection()
	if start, end, ok := diff.CompareRange(s.dv.File(), rng); ok {
		r := strconv.Itoa(start)
		if end != start {
			r += "-" + strconv.Itoa(end)
		}
		set("RANGE", r)
	}
}

func (s *reviewScreen) rawVars(a *Model, body bool, set func(k, v string)) {
	if !body {
		rawTreeVars(s.tr.CursorPath, s.tr.Selected, set)
		return
	}
	c, ok := s.cursorComment(a)
	if !ok {
		return
	}
	set("FILE", c.Path)
	r := strconv.Itoa(c.StartLine)
	if c.EndLine != c.StartLine {
		r += "-" + strconv.Itoa(c.EndLine)
	}
	set("RANGE", r)
}

func rawTreeVars(cursor func() (string, bool, bool), selected func() []string, set func(k, v string)) {
	if path, isDir, ok := cursor(); ok && !isDir {
		set("FILE", path)
	}
	set("FILES", strings.Join(selected(), "\n"))
}

func (a *Model) rawGitHelp() helpSection {
	sec := helpSection{title: "Variables of the git prompt (!)"}
	sec.rows = append(sec.rows,
		[]string{"!<text>", "Run git <text> in a floating window. No terminal."},
		[]string{"!!<text>", "Run git <text> with the terminal: editor, pager, prompt."},
	)
	vars := a.rawVars()
	for _, n := range rawVarNames {
		v, ok := vars[n]
		if !ok {
			v = "(no value)"
		}
		v = text.Truncate(text.Clean(strings.ReplaceAll(v, "\n", " ")), 60)
		sec.rows = append(sec.rows, []string{"$" + n, v})
	}
	return sec
}
