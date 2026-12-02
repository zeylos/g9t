package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

// countGitProcesses sets a trace file for the git commands of the process. It returns a function that gives the number of commands since the last call.
func countGitProcesses(t *testing.T) func() int {
	t.Helper()
	path := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", path)
	return func() int {
		b, _ := os.ReadFile(path)
		if err := os.Truncate(path, 0); err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), "built-in: git")
	}
}

func TestRemoveCheckRunsTheSameGitProcessesForEachSelectionSize(t *testing.T) {
	r := plainRepo(t)
	for _, n := range []string{"a", "b", "c"} {
		fakeRemote(r, n, "https://example.invalid/"+n+".git", "main")
	}
	count := countGitProcesses(t)
	h := remotesAt(t, r, 120)
	count()
	h.keys("<C-x>")
	h.wantDialog("Remove the remote?")
	one := count()
	h.keys("n")
	count()
	h.keys("V", "j", "j", "<C-x>")
	h.wantDialog("Remove 3 remotes?")
	three := count()
	if one == 0 || one != three {
		t.Errorf("the check runs %d git processes for 1 remote and %d for 3", one, three)
	}
}

func mouseMsgs(h *harness) map[string]tea.Msg {
	x, y := 5, h.a.geo.bodyY+1
	return map[string]tea.Msg{
		"click": tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}),
		"wheel": tea.MouseWheelMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseWheelDown}),
	}
}

func TestMouseBetweenTheKeyAndTheCheckCancelsTheRemove(t *testing.T) {
	for _, name := range []string{"click", "wheel"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := removeRepo(t)
			h := removeAt(t, r, "up")
			cmd := h.heldKeys("<C-x>")
			h.hold(mouseMsgs(h)[name])
			h.run(cmd)
			h.wantExactMessage("Remove was cancelled: a key came before the confirmation.")
			if h.a.input != nil {
				t.Errorf("input %T", h.a.input)
			}
		})
	}
}

func TestMouseBetweenTheKeyAndTheCheckCancelsTheDelete(t *testing.T) {
	for _, name := range []string{"click", "wheel"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := tableAt(t, stashEntries(t, 2), "stash", 120, "")
			cmd := h.heldKeys("<C-x>")
			h.hold(mouseMsgs(h)[name])
			h.run(cmd)
			h.wantExactMessage("Drop was cancelled: a key came before the confirmation.")
			if h.a.input != nil {
				t.Errorf("input %T", h.a.input)
			}
		})
	}
}

func TestMouseMotionAndReleaseDoNotCancelTheRemove(t *testing.T) {
	t.Parallel()
	h := removeAt(t, removeRepo(t), "up")
	cmd := h.heldKeys("<C-x>")
	h.hold(tea.MouseMotionMsg(tea.Mouse{X: 5, Y: 5, Button: tea.MouseLeft}))
	h.hold(tea.MouseReleaseMsg(tea.Mouse{X: 5, Y: 5, Button: tea.MouseLeft}))
	h.run(cmd)
	h.wantDialog("Remove the remote?")
}

func TestRemoveCheckErrorThatIsNotARefusalIsAWarning(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "up")
	corruptConfig(t, r)
	h.keys("<C-x>")
	if got := h.message(); !strings.HasPrefix(got, "Remotes: ") {
		t.Errorf("message %q", got)
	}
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("message kind %v, want a warning", h.a.msg.kind)
	}
	if h.top().name() != "remotes" || h.a.input != nil {
		t.Errorf("top %s, input %T: a warning opens no view", h.top().name(), h.a.input)
	}
}

func corruptConfig(t *testing.T, r *testutil.Repo) []byte {
	t.Helper()
	path := filepath.Join(r.Dir, ".git", "config")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(append([]byte{}, good...), "this is not a config line\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	return good
}

func TestRemotesFirstLoadFailureShowsTheCauseAndNotNoRemotes(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	h := newTableHarness(t, r, 120, 40)
	good := corruptConfig(t, r)
	h.command("remotes")
	s := h.a.stack[0].scr.(*remotesScreen)
	view := squash(s.tb.View())
	if !strings.Contains(view, "bad config") || strings.Contains(view, emptyRemotesText) {
		t.Errorf("table after a failed first load:\n%s", view)
	}
	if got := h.message(); !strings.HasPrefix(got, "Remotes: ") {
		t.Errorf("message %q", got)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, ".git", "config"), good, 0o644); err != nil {
		t.Fatal(err)
	}
	h.a.stack = h.a.stack[:1]
	h.keys("<C-l>")
	if view := squash(s.tb.View()); !strings.Contains(view, emptyRemotesText) || strings.Contains(view, "bad config") {
		t.Errorf("table after a good load:\n%s", view)
	}
}

func TestRemotesFailedRefreshKeepsTheRowsAndWarns(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git")
	h := remotesAt(t, r, 120)
	corruptConfig(t, r)
	h.keys("<C-l>")
	h.has("origin", "https://example.invalid/o.git")
	h.hasNot(emptyRemotesText)
	if got := h.message(); !strings.HasPrefix(got, "Remotes: ") || h.a.msg.kind != chrome.Warning {
		t.Errorf("message %q, kind %v", got, h.a.msg.kind)
	}
	if h.top().name() != "remotes" {
		t.Errorf("top %s", h.top().name())
	}
}

func TestRemotesHelpViewListsEachRowOneTime(t *testing.T) {
	t.Parallel()
	h := remotesAt(t, plainRepo(t), 140)
	text := h.a.helpText()
	rows := 0
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(squash(l), "<CR>, l open") {
			rows++
		}
	}
	if rows != 1 {
		t.Errorf("the help view has %d rows for <CR>, l", rows)
	}
	i := strings.Index(text, "Keys of the view remotes (remotes table)\n")
	if i < 0 {
		t.Fatal("no section of the remotes table")
	}
	section, _, _ := strings.Cut(text[i:], "\n\n")
	section = squash(strings.ReplaceAll(section, "\n", " | "))
	for _, want := range []string{"f fetch fetch", "<C-x> remove-remote remove"} {
		if !strings.Contains(section, want) {
			t.Errorf("the section lacks %q:\n%s", want, section)
		}
	}
}

func TestRemotesUnboundKeysDoNothing(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git", "main")
	h := remotesAt(t, r, 140)
	notice := map[string]string{
		"1": "<1> and <2> work in the views of the unstaged and the staged changes (:diff)",
		"2": "<1> and <2> work in the views of the unstaged and the staged changes (:diff)",
		"C": "Commit works in the views of the unstaged and the staged changes (:diff)",
	}
	for _, k := range []string{"b", "c", "s", "t", "w", "z", "1", "2", "C"} {
		h.keys(k)
		if got := h.message(); got != notice[k] {
			t.Errorf("key %s: message %q, want %q", k, got, notice[k])
		}
		if h.top().name() != "remotes" || len(h.a.stack) != 1 || h.a.input != nil || h.a.tables.mark.set() || h.a.treeHidden {
			t.Errorf("key %s changed the view: top %s", k, h.top().name())
		}
		h.noOp()
		h.keys("<Esc>")
	}
}

func TestRemoveWhenTheLastReadOfTheRemotesFails(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	hooks := filepath.Join(r.Dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(r.Dir, ".git", "config")
	body := "#!/bin/sh\n[ \"$1\" = prepared ] || exit 0\ncat >/dev/null\necho 'this is not a config line' >> \"" + config + "\"\n"
	if err := os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	h := removeAt(t, r, "origin")
	h.seedClients()
	h.keys("<C-x>", "y")
	h.finishAllOps()
	got := outputContent(t, h)
	if !strings.HasPrefix(got, removeListHeader+"\norigin\n\n") {
		t.Errorf("output view:\n%s", got)
	}
	if !strings.Contains(got, "bad config line") {
		t.Errorf("the view lacks the cause:\n%s", got)
	}
	if h.hasClients() {
		t.Error("the program keeps the forge that it found")
	}
}

func TestRemoveForgetsTheForgeAfterEachRunThatReachedTheRun(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"good", "changed", "failed"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := removeRepo(t)
			h := removeAt(t, r, "up")
			h.seedClients()
			h.keys("<C-x>")
			switch name {
			case "changed":
				r.Git("remote", "set-url", "up", "https://example.invalid/changed.git")
			case "failed":
				if err := os.WriteFile(filepath.Join(r.Dir, ".git", "config.lock"), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			h.keys("y")
			h.finishAllOps()
			if h.hasClients() {
				t.Error("the program keeps the forge that it found")
			}
		})
	}
}

func TestListFailureTextWithAFailedRemove(t *testing.T) {
	t.Parallel()
	le := &git.RemoteListError{Tried: []string{"a", "b"}, Err: errors.New("fatal: broken")}
	want := removeListHeader + "\na\nb\n\nfatal: broken"
	if got := listFailureText(le, ""); got != want {
		t.Errorf("view:\n%s\nwant:\n%s", got, want)
	}
	le.Run = &git.RemoteRemoveError{Name: "b", Err: errors.New("exit status 1")}
	got := listFailureText(le, "raw git")
	if !strings.HasPrefix(got, want[:len(want)-len("fatal: broken")]+"raw git\n\nfatal: broken\n\n") ||
		!strings.HasSuffix(got, "The remove of b failed.\n"+failedNote) {
		t.Errorf("view:\n%s", got)
	}
}

func TestRemoveStopWithAFailedLastReadKeepsTheList(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	dir := t.TempDir()
	sig, hold := filepath.Join(dir, "sig"), filepath.Join(dir, "hold")
	for _, p := range []string{sig, hold} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hooks := filepath.Join(r.Dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(r.Dir, ".git", "config")
	done := filepath.Join(dir, "done")
	body := "#!/bin/sh\n[ \"$1\" = prepared ] || exit 0\n[ -e \"" + done + "\" ] && exit 0\ninput=$(cat)\ncase \"$input\" in\n*refs/remotes/origin/*) touch \"" + done +
		"\"; echo 'this is not a config line' >> \"" + config + "\"; echo go > \"" + sig + "\"; read x < \"" + hold + "\";;\nesac\n"
	if err := os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	h := removeAt(t, r, "")
	h.seedClients()
	h.keys("V", "j", "<C-x>", "y")
	stopWhenHookRuns(t, h, sig)
	got := outputContent(t, h)
	if !strings.HasPrefix(got, removeListHeader+"\nfork\norigin\n\n") || !strings.Contains(got, "The remove of origin was stopped.\n"+failedNote) {
		t.Errorf("output view:\n%s", got)
	}
	if !strings.Contains(got, "\n\ngit remote: ") || !strings.Contains(got, "bad config line") {
		t.Errorf("the output view has no cause of the failed read:\n%s", got)
	}
	if h.hasClients() {
		t.Error("the program keeps the forge that it found")
	}
}

func TestListFailureTextShowsEachCauseOneTime(t *testing.T) {
	t.Parallel()
	cause := errors.New("The remotes changed. Try again.")
	le := &git.RemoteListError{Tried: []string{"a"}, Err: errors.New("fatal: broken"), Run: cause}
	if got := listFailureText(le, ""); strings.Count(got, cause.Error()) != 1 {
		t.Errorf("view:\n%s", got)
	}
	if got := listFailureText(le, cause.Error()+"\nmore"); strings.Count(got, cause.Error()) != 1 {
		t.Errorf("a line that the output of git has is shown again:\n%s", got)
	}
	le.Run = &git.RemoteRemoveError{Name: "a", Err: &git.Error{Stderr: "fatal: x"}}
	if got := listFailureText(le, ""); strings.Contains(got, "fatal: x") {
		t.Errorf("a bare error is shown:\n%s", got)
	}
}
