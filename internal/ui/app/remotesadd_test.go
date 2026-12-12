package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const addURL = "https://user:secret@example.invalid/z.git"

func addState(h *harness) *remoteAddState {
	h.t.Helper()
	s, ok := h.a.input.(*remoteAddState)
	if !ok {
		h.t.Fatalf("input %T, want the add prompt", h.a.input)
	}
	return s
}

func addPrompt(h *harness) (label string, value string) {
	h.t.Helper()
	s := addState(h)
	if s.naming {
		return "name", s.in.Value()
	}
	return "url", s.in.Value()
}

func remoteConfig(r *testutil.Repo) string {
	cfg, _ := r.GitErr("config", "--get-regexp", `^remote\.`)
	return cfg
}

func wantPrompt(t *testing.T, h *harness, label, value string) {
	t.Helper()
	if l, v := addPrompt(h); l != label || v != value {
		t.Errorf("prompt %s %q, want %s %q", l, v, label, value)
	}
}

func addRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git", "main")
	return r
}

func TestAddRemoteFlow(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	h := remotesAt(t, r, 120)
	h.keys("a")
	wantPrompt(t, h, "url", "")
	h.has("URL:")
	h.typeText(addURL)
	h.keys("<CR>")
	wantPrompt(t, h, "name", "")
	h.has("Name:")
	h.typeText("zeta")
	h.keys("<CR>")
	if h.a.input != nil {
		t.Fatalf("input %T", h.a.input)
	}
	h.finishAllOps()
	if got, _ := r.GitErr("config", "remote.zeta.url"); strings.TrimSpace(got) != addURL {
		t.Errorf("url %q", got)
	}
	h.wantExactMessage("Added remote zeta")
	if h.remoteCursor() != "zeta" {
		t.Errorf("cursor on %q", h.remoteCursor())
	}
	if strings.Contains(h.message(), "secret") {
		t.Error("the message has the URL")
	}
}

func TestAddRemoteProposesOriginWithNoRemote(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText(addURL)
	h.keys("<CR>")
	wantPrompt(t, h, "name", "origin")
	h.keys("<CR>")
	h.finishAllOps()
	if got, _ := r.GitErr("config", "remote.origin.url"); strings.TrimSpace(got) != addURL {
		t.Errorf("url %q", got)
	}
	h.wantExactMessage("Added remote origin")
}

func TestAddRemoteEscInNameGoesBackToURL(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	before := remoteConfig(r)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText(addURL)
	h.keys("<CR>")
	h.typeText("zeta")
	h.keys("<Esc>")
	wantPrompt(t, h, "url", addURL)
	h.keys("<CR>")
	wantPrompt(t, h, "name", "")
	h.keys("<Esc>", "<Esc>")
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
	h.noOp()
	if remoteConfig(r) != before {
		t.Error("the configuration changed")
	}
}

func TestAddRemoteEscInURLCancels(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	before := remoteConfig(r)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText("https://example.invalid/q.git")
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
	h.noOp()
	if remoteConfig(r) != before {
		t.Error("the configuration changed")
	}
}

func TestAddRemoteRefusalsKeepThePrompt(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	before := remoteConfig(r)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText("   ")
	h.keys("<CR>")
	h.wantExactMessage("The URL is empty.")
	wantPrompt(t, h, "url", "   ")
	h.keys("<C-u>")
	h.typeText(addURL)
	h.keys("<CR>")
	for _, c := range []struct{ name, msg string }{
		{"origin", "The remote origin already exists."},
		{"a b", `The remote name "a b" is not valid.`},
		{"a..b", `The remote name "a..b" is not valid.`},
		{"-x", `The remote name "-x" is not valid.`},
		{"ORIGIN", "The remote ORIGIN already exists."},
		{"origin/x", `The remote name "origin/x" overlaps the remote origin.`},
		{"", `The remote name "" is not valid.`},
	} {
		h.keys("<C-u>")
		h.typeText(c.name)
		h.keys("<CR>")
		h.wantExactMessage(c.msg)
		wantPrompt(t, h, "name", c.name)
	}
	h.noOp()
	if remoteConfig(r) != before {
		t.Error("the configuration changed")
	}
}

func TestAddRemoteOpensThePromptWhenAGitCommandRuns(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	h := remotesAt(t, r, 120)
	h.startOp(okOp("Push"))
	h.keys("a")
	wantPrompt(t, h, "url", "")
	h.typeText(addURL)
	h.keys("<CR>")
	wantPrompt(t, h, "name", "")
	h.finishAllOps()
}

func TestAddRemoteNameSubmitWhileAGitCommandRuns(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	before := remoteConfig(r)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText(addURL)
	h.keys("<CR>")
	h.typeText("zeta")
	h.startOp(okOp("Push"))
	h.keys("<CR>")
	h.wantExactMessage("A git command runs")
	wantPrompt(t, h, "name", "zeta")
	h.finishAllOps()
	if remoteConfig(r) != before {
		t.Error("the configuration changed")
	}
}

func TestAddRemoteChecksTheLoadAtEnter(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	h := newTableHarness(t, r, 120, 40)
	h.keys(":")
	h.typeText("remotes")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("a")
	wantPrompt(t, h, "url", "")
	h.typeText(addURL)
	h.keys("<CR>")
	h.wantExactMessage("The view is loading.")
	wantPrompt(t, h, "url", addURL)
	h.run(cmd)
	h.keys("<CR>")
	wantPrompt(t, h, "name", "")
	h.typeText("zeta")
	h.keys("<CR>")
	h.finishAllOps()
	if got, _ := r.GitErr("config", "remote.zeta.url"); strings.TrimSpace(got) != addURL {
		t.Errorf("url %q", got)
	}
}

func TestAddRemoteNameChecksTheLoadFirst(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	h := newTableHarness(t, r, 120, 40)
	h.keys(":")
	h.typeText("remotes")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("a")
	h.typeText(addURL)
	s := addState(h)
	s.naming, s.url = true, addURL
	s.askName(h.a, "origin")
	h.keys("<CR>")
	h.wantExactMessage("The view is loading.")
	wantPrompt(t, h, "name", "origin")
	h.run(cmd)
	h.keys("<CR>")
	h.wantExactMessage("The remote origin already exists.")
	h.noOp()
}

func TestAddRemoteKeysTypedAtOnce(t *testing.T) {
	t.Parallel()
	for _, hold := range []string{"nothing", "load", "op"} {
		t.Run(hold, func(t *testing.T) {
			t.Parallel()
			r := addRepo(t)
			var h *harness
			var cmd tea.Cmd
			switch hold {
			case "load":
				h, cmd = holdRemotesLoad(t, r)
			default:
				h = remotesAt(t, r, 120)
			}
			if hold == "op" {
				h.startOp(okOp("Push"))
			}
			h.keysAtOnce("a")
			for _, c := range "https://example.invalid/fast.git" {
				h.keysAtOnce(string(c))
			}
			h.keysAtOnce("<CR>")
			if cmd != nil {
				h.wantExactMessage("The view is loading.")
				h.run(cmd)
				h.keysAtOnce("<CR>")
			}
			h.keysAtOnce("f", "a", "s", "t")
			if hold == "op" {
				h.keysAtOnce("<CR>")
				h.wantExactMessage("A git command runs")
				h.finishAllOps()
			}
			h.keysAtOnce("<CR>")
			h.finishAllOps()
			if got, _ := r.GitErr("config", "remote.fast.url"); strings.TrimSpace(got) != "https://example.invalid/fast.git" {
				t.Errorf("url %q", got)
			}
			h.wantExactMessage("Added remote fast")
		})
	}
}

func holdRemotesLoad(t *testing.T, r *testutil.Repo) (*harness, tea.Cmd) {
	t.Helper()
	h := newTableHarness(t, r, 120, 40)
	h.keys(":")
	h.typeText("remotes")
	return h, h.hold(keyMsg("<CR>"))
}

func TestAddRemoteTypedTextGoesToThePromptWhileBusy(t *testing.T) {
	t.Parallel()
	for _, hold := range []string{"load", "op"} {
		for _, fast := range []bool{true, false} {
			for _, url := range []string{"https://u:tok3n@h.invalid/x.git", "Proj/x"} {
				t.Run(fmt.Sprintf("%s fast=%v %s", hold, fast, url), func(t *testing.T) {
					t.Parallel()
					r, bare := remoteRepo(t, true)
					r.Write("b.txt", "two\n")
					r.Commit("second")
					before := r.Git("--git-dir", bare, "rev-parse", "main")
					cfg := remoteConfig(r)
					var history []string
					var h *harness
					var cmd tea.Cmd
					wantOps := 0
					if hold == "load" {
						h, cmd = holdRemotesLoad(t, r)
					} else {
						h = remotesAt(t, r, 120)
						h.startOp(okOp("Push"))
						wantOps = 1
					}
					history = slices.Clone(h.a.history)
					send := h.keys
					if fast {
						send = h.keysAtOnce
					}
					send("a")
					for _, c := range url {
						send(string(c))
					}
					wantPrompt(t, h, "url", url)
					if !slices.Equal(h.a.history, history) || len(h.ops) != wantOps || strings.Contains(h.message(), "Unknown") {
						t.Errorf("history %q, ops %d, message %q", h.a.history, len(h.ops), h.message())
					}
					if _, ok := h.a.input.(*remoteAddState); !ok {
						t.Fatalf("input %T", h.a.input)
					}
					if cmd != nil {
						h.run(cmd)
					}
					h.finishAllOps()
					if remoteConfig(r) != cfg || r.Git("--git-dir", bare, "rev-parse", "main") != before {
						t.Error("the repository changed")
					}
					wantPrompt(t, h, "url", url)
				})
			}
		}
	}
}

func TestAddRemoteWorksWithNoRowAndKeepsTheSelection(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	h := remotesAt(t, r, 120)
	h.keys("a")
	wantPrompt(t, h, "url", "")
	h.typeText(addURL)
	h.keys("<CR>")
	h.keys("<CR>")
	h.finishAllOps()
	if got, _ := r.GitErr("config", "remote.origin.url"); strings.TrimSpace(got) != addURL {
		t.Errorf("url %q", got)
	}

	r2 := addRepo(t)
	fakeRemote(r2, "two", "https://example.invalid/t.git")
	h = remotesAt(t, r2, 120)
	h.keys("V")
	if !h.remotes().tb.HasSelection() {
		t.Fatal("no selection")
	}
	h.keys("a")
	h.typeText(addURL)
	h.keys("<CR>")
	h.typeText("zeta")
	h.keys("<CR>")
	h.finishAllOps()
	if !h.remotes().tb.HasSelection() {
		t.Error("the selection is gone")
	}
	if got, _ := r2.GitErr("config", "remote.zeta.url"); strings.TrimSpace(got) != addURL {
		t.Errorf("url %q", got)
	}
}

func lateRefusalStart(t *testing.T) (*harness, *testutil.Repo) {
	t.Helper()
	r := addRepo(t)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText(addURL)
	h.keys("<CR>")
	h.typeText("late")
	r.Git("remote", "add", "late", "https://example.invalid/late.git")
	h.keys("<CR>")
	return h, r
}

func wantNoLateRemote(t *testing.T, r *testutil.Repo) {
	t.Helper()
	cfg := remoteConfig(r)
	for _, bad := range []string{"latey", "lateg"} {
		if strings.Contains(cfg, bad) {
			t.Errorf("the remote %s was added:\n%s", bad, cfg)
		}
	}
}

func TestAddRemoteLateRefusalOnlyWarns(t *testing.T) {
	t.Parallel()
	h, r := lateRefusalStart(t)
	h.finishAllOps()
	h.wantExactMessage("The remote late already exists.")
	if h.a.input != nil {
		t.Errorf("input %T, want none", h.a.input)
	}
	if h.a.top().name() != "remotes" {
		t.Errorf("top %q", h.a.top().name())
	}
	if got, _ := r.GitErr("config", "remote.late.url"); strings.TrimSpace(got) != "https://example.invalid/late.git" {
		t.Errorf("url %q", got)
	}
}

func TestAddRemoteLateRefusalKeepsLaterKeysAway(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ before, after string }{
		"j before the refusal": {"j", "y"},
		"g before the refusal": {"g", "g"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, r := lateRefusalStart(t)
			h.keys(c.before)
			h.finishAllOps()
			if _, ok := h.a.input.(*remoteAddState); ok {
				t.Fatal("the prompt reopened")
			}
			h.keys(c.after)
			if _, ok := h.a.input.(*remoteAddState); ok {
				t.Fatal("the prompt reopened")
			}
			h.keys("<CR>")
			h.finishAllOps()
			wantNoLateRemote(t, r)
		})
	}
}

func TestAddRemoteStopWhileAddRunsThenAnswerGoesToTheDialog(t *testing.T) {
	t.Parallel()
	h, r := lateRefusalStart(t)
	h.keys("<C-c>")
	h.finishAllOps()
	if _, ok := h.a.input.(*remoteAddState); ok {
		t.Fatal("the prompt reopened")
	}
	h.keys("y")
	if _, ok := h.a.input.(*remoteAddState); ok {
		t.Fatal("the prompt took the key")
	}
	h.keys("<CR>")
	h.finishAllOps()
	wantNoLateRemote(t, r)
}

func TestAddRemoteLegendAndKeysView(t *testing.T) {
	t.Parallel()
	h := remotesAt(t, addRepo(t), 140)
	h.legendHas("add")
	h.keys("?")
	if !hasRow(allKeys(keysView(t, h)), "a", "add", ":remotes") {
		t.Error("no row a add of :remotes")
	}
}

func TestAddRemoteCursorStaysWhenTheFilterHidesTheRow(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	fakeRemote(r, "two", "https://example.invalid/t.git")
	h := remotesAt(t, r, 120)
	h.keys("/")
	h.typeText("two")
	h.keys("<CR>")
	h.keys("a")
	h.typeText(addURL)
	h.keys("<CR>")
	h.typeText("zeta")
	h.keys("<CR>")
	h.finishAllOps()
	if got, _ := r.GitErr("config", "remote.zeta.url"); strings.TrimSpace(got) != addURL {
		t.Errorf("url %q", got)
	}
	if h.remoteCursor() != "two" {
		t.Errorf("cursor on %q", h.remoteCursor())
	}
	if h.remotes().tb.Filter() != "two" {
		t.Errorf("filter %q", h.remotes().tb.Filter())
	}
}

func TestAddRemoteGitFailureHidesThePassword(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText("https://u:tok3n@h.invalid/x.git")
	h.keys("<CR>")
	h.typeText("zeta")
	r.Write(".git/config.lock", "")
	h.keys("<CR>")
	h.finishAllOps()
	if h.a.top().name() != "output" {
		t.Fatalf("the output view did not open:\n%s", h.screen())
	}
	h.has("fatal")
	h.hasNot("tok3n")
	if strings.Contains(h.message(), "tok3n") || strings.Contains(strings.Join(h.a.history, "\n"), "tok3n") {
		t.Errorf("the password leaks: %q", h.message())
	}
}

func TestHideAddURLInTheOutputAndTheError(t *testing.T) {
	t.Parallel()
	const url = "https://u:tok3n@h.invalid/x.git"
	const shown = "https://h.invalid/x.git"
	fatal := "fatal: could not set 'remote.zeta.url' to '" + url + "'"
	for name, c := range map[string]struct {
		out string
		err error
	}{
		"fatal only":  {fatal, &git.Error{Args: []string{"remote", "add", "zeta", url}, Stderr: fatal, ExitCode: 128}},
		"no output":   {"", &git.Error{Args: []string{"remote", "add", "zeta", url}, Stderr: fatal, ExitCode: 128}},
		"plain error": {"", errors.New("failed for " + url)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := hideAddURL(c.out, c.err, url)
			f := prepareFailure(op{label: addRemoteFlow}, out, err)
			for _, text := range []string{out, err.Error(), f.out, f.view, f.summary} {
				if strings.Contains(text, "tok3n") {
					t.Errorf("the password stays in %q", text)
				}
			}
			if c.out != "" && !strings.Contains(out, shown) {
				t.Errorf("no display form in %q", out)
			}
		})
	}
	plain := &git.RemoteNameTakenError{Name: "x"}
	if _, err := hideAddURL("", plain, url); !errors.Is(err, error(plain)) {
		t.Errorf("a typed error changed: %v", err)
	}
}

func TestAddRemoteStackChangeClosesThePrompt(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.typeText(addURL)
	h.keys("<CR>")
	if _, ok := h.a.input.(*remoteAddState); !ok {
		t.Fatalf("input %T", h.a.input)
	}
	h.a.stackChanged()
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

func TestAddRemoteCheckURLRefusesControlCharacters(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"https://a.invalid/x\ny", "a\x07b", "a\x00b", "a\x7fb", "a\rb", "a\tb"} {
		if err := checkAddURL(u); !errors.Is(err, git.ErrControlInRemoteURL) {
			t.Errorf("%q: %v", u, err)
		}
	}
	if err := checkAddURL("  "); !errors.Is(err, git.ErrEmptyRemoteURL) {
		t.Errorf("blank: %v", err)
	}
	if err := checkAddURL("https://a.invalid/x"); err != nil {
		t.Errorf("clean: %v", err)
	}
}

func TestAddRemotePasteWithANewline(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	h := remotesAt(t, r, 120)
	h.keys("a")
	h.send(tea.PasteMsg{Content: "https://a.invalid/x\nb\x07c\r\n"})
	got := addState(h).in.Value()
	t.Logf("stored %q", got)
	if strings.ContainsFunc(got, unicode.IsControl) {
		t.Errorf("the input stores a control character: %q", got)
	}
	if got != "https://a.invalid/x b?c " {
		t.Errorf("stored %q", got)
	}
}

func rowsOf(names ...string) loaded[remotesData] {
	var rows []git.RemoteInfo
	for _, n := range names {
		rows = append(rows, git.RemoteInfo{Name: n, URLs: []string{"https://example.invalid/" + n}})
	}
	return loaded[remotesData]{value: remotesData{remotes: rows}}
}

func (h *harness) sendRows(names ...string) {
	h.t.Helper()
	s := h.remotes()
	m := rowsOf(names...)
	m.key = s.key("rows")
	m.seq = h.a.seqs[m.key]
	h.send(m)
}

func TestAddRemoteCursorWaitsForTheLoadThatHasTheRow(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	fakeRemote(r, "two", "https://example.invalid/t.git")
	h := remotesAt(t, r, 120)
	h.remotes().focusAfterLoad = "zeta"
	h.sendRows("origin", "two")
	if h.remoteCursor() == "zeta" {
		t.Fatal("no zeta row yet")
	}
	h.sendRows("origin", "two", "zeta")
	if h.remoteCursor() != "zeta" {
		t.Errorf("cursor on %q", h.remoteCursor())
	}
	if h.remotes().focusAfterLoad != "" {
		t.Errorf("target %q stays", h.remotes().focusAfterLoad)
	}
}

func TestAddRemoteCursorTargetGoesWhenTheUserMoves(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	fakeRemote(r, "two", "https://example.invalid/t.git")
	h := remotesAt(t, r, 120)
	h.remotes().focusAfterLoad = "zeta"
	h.keys("j")
	moved := h.remoteCursor()
	h.sendRows("origin", "two", "zeta")
	if h.remoteCursor() != moved {
		t.Errorf("cursor on %q, want %q", h.remoteCursor(), moved)
	}
}

func TestAddRemoteOpensWithMotionsQueuedAhead(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	fakeRemote(r, "two", "https://example.invalid/t.git")
	h, cmd := holdRemotesLoad(t, r)
	h.keysAtOnce("j", "j", "a")
	h.typeText("jjx")
	wantPrompt(t, h, "url", "jjx")
	h.run(cmd)
	wantPrompt(t, h, "url", "jjx")
	if len(h.a.ahead) != 0 {
		t.Errorf("%d keys stay ahead", len(h.a.ahead))
	}
	if h.remoteCursor() != "origin" {
		t.Errorf("cursor on %q", h.remoteCursor())
	}
}

func TestAddRemoteCursorTargetGoesWhenTheUserClicks(t *testing.T) {
	t.Parallel()
	r := addRepo(t)
	fakeRemote(r, "two", "https://example.invalid/t.git")
	h := remotesAt(t, r, 120)
	h.remotes().focusAfterLoad = "zeta"
	m := tea.Mouse{X: 5, Y: h.a.rects.body.Y + 2, Button: tea.MouseLeft}
	h.send(tea.MouseClickMsg(m))
	h.send(tea.MouseReleaseMsg(m))
	clicked := h.remoteCursor()
	if clicked != "two" {
		t.Fatalf("the click put the cursor on %q, want two", clicked)
	}
	h.sendRows("origin", "two", "zeta")
	if h.remoteCursor() != clicked {
		t.Errorf("cursor on %q, want %q", h.remoteCursor(), clicked)
	}
}

func TestAddRemotePromptTakesANewTheme(t *testing.T) {
	t.Parallel()
	h := remotesAt(t, addRepo(t), 120)
	h.keys("a")
	h.typeText("abc")
	old := addState(h).in.View(40)
	th := theme.New("opencode", true, h.a.profile)
	if th == h.a.th {
		t.Fatal("the test needs another theme")
	}
	want := chrome.NewInput(th, "URL: ")
	want.SetValue("abc")
	if want.View(40) == old {
		t.Fatal("the two themes draw the prompt the same")
	}
	h.a.setTheme(th)
	if got := addState(h).in.View(40); got != want.View(40) {
		t.Errorf("the prompt keeps the old theme:\n%q\nwant\n%q", got, want.View(40))
	}
}
