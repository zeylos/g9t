package app

import (
	"context"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/text"
)

// pickRepo returns a repository on the branch feat, with no upstream and a bare remote for each name. The remotes hold main only.
func pickRepo(t *testing.T, names ...string) (*testutil.Repo, map[string]string) {
	t.Helper()
	r := testutil.NewRepo(t)
	configRepo(t, r)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	bares := map[string]string{}
	for _, n := range names {
		bares[n] = addBareRemote(t, r, n)
	}
	r.Git("checkout", "-q", "-b", "feat")
	r.Write("b.txt", "two\n")
	r.Commit("second")
	return r, bares
}

// upstreamPickRepo is pickRepo with the upstream origin/feat and one more commit that no remote has.
func upstreamPickRepo(t *testing.T, names ...string) (*testutil.Repo, map[string]string) {
	t.Helper()
	r, bares := pickRepo(t, names...)
	r.Git("push", "-q", "-u", "origin", "feat")
	r.Write("c.txt", "three\n")
	r.Commit("third")
	return r, bares
}

// forcePickRepo has the upstream origin/feat and a tracking ref on backup. An amend of the last commit makes a force push necessary.
func forcePickRepo(t *testing.T) (*testutil.Repo, map[string]string) {
	t.Helper()
	r, bares := upstreamPickRepo(t, "origin", "backup")
	r.Git("push", "-q", "backup", "feat")
	r.Git("commit", "-q", "--amend", "-m", "third, amended")
	return r, bares
}

func bareHead(r *testutil.Repo, bare string) string {
	out, _ := r.GitErr("--git-dir", bare, "rev-parse", "-q", "--verify", "refs/heads/feat")
	return strings.TrimSpace(out)
}

func hasFeat(r *testutil.Repo, bare string) bool {
	_, err := r.GitErr("--git-dir", bare, "rev-parse", "--verify", "-q", "refs/heads/feat")
	return err == nil
}

func (h *harness) remotePicker() *remotePickState {
	h.t.Helper()
	ps, ok := h.a.input.(*remotePickState)
	if !ok {
		h.t.Fatalf("input = %T, want the remote picker:\n%s", h.a.input, h.screen())
	}
	return ps
}

func (h *harness) moveToRemote(name string) {
	h.t.Helper()
	for i := 0; h.remotePicker().p.Selected() != name; i++ {
		if i > 5 {
			h.t.Fatalf("no row %q", name)
		}
		h.keys("j")
	}
}

func TestRemotePickShowsTheTitleAndTheRows(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t)
	r.Git("remote", "add", "origin", "git@host:path")
	r.Git("remote", "add", "upstream", "https://host/path")
	r.Git("remote", "set-url", "--add", "--push", "upstream", "https://host/other")
	r.Git("remote", "set-url", "--add", "--push", "upstream", "https://host/third")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	h.remotePicker()
	s := h.screen()
	for _, want := range []string{"Push feat: select the remote"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
	for _, re := range []string{`origin {4}git@host:path\s`, `upstream {2}https://host/other \(\+1\)`} {
		if !regexp.MustCompile(re).MatchString(s) {
			t.Errorf("no row for %q:\n%s", re, s)
		}
	}
	if strings.Contains(s, "▪") {
		t.Errorf("the picker shows a mark:\n%s", s)
	}
}

func TestRemotePickStartItem(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		remote []string
		config [][]string
		want   string
	}{
		{"origin", []string{"backup", "origin"}, nil, "origin"},
		{"push default", []string{"origin", "backup"}, [][]string{{"remote.pushDefault", "backup"}}, "backup"},
		{"branch push remote", []string{"origin", "backup", "third"}, [][]string{{"branch.feat.pushRemote", "third"}}, "third"},
		{"no origin", []string{"beta", "alpha"}, nil, "alpha"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _ := pickRepo(t, c.remote...)
			for _, kv := range c.config {
				r.Git("config", kv[0], kv[1])
			}
			h := newHarness(t, r, 120, 36)
			h.keys("P")
			if got := h.remotePicker().p.Selected(); got != c.want {
				t.Errorf("start item %q, want %q", got, c.want)
			}
		})
	}
}

func TestRemotePickSecondRemotePushesThere(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup", "third")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	h.moveToRemote("backup")
	h.keys("<CR>")
	if _, ok := h.a.input.(*confirmState); ok {
		t.Fatalf("a confirmation follows the choice:\n%s", h.screen())
	}
	h.finishOps()
	h.wantExactMessage("Pushed feat to backup/feat")
	if !hasFeat(r, bares["backup"]) || hasFeat(r, bares["origin"]) || hasFeat(r, bares["third"]) {
		t.Errorf("branch on backup %v, origin %v, third %v", hasFeat(r, bares["backup"]), hasFeat(r, bares["origin"]), hasFeat(r, bares["third"]))
	}
	if got := strings.TrimSpace(r.Git("rev-parse", "--abbrev-ref", "@{upstream}")); got != "backup/feat" {
		t.Errorf("upstream %q", got)
	}
}

func TestRemotePickCancelPushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P", "<Esc>")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Fatalf("<Esc>: input %T, ops %d", h.a.input, len(h.ops))
	}
	h.keys("P", "q")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Fatalf("q: input %T, ops %d", h.a.input, len(h.ops))
	}
	if hasFeat(r, bares["origin"]) || hasFeat(r, bares["backup"]) {
		t.Error("a remote has the branch")
	}
}

func TestRemotePickKeyBeforeThePickerCancelsTheOpen(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	cmd := h.heldKeys("P")
	h.keys("<Esc>")
	h.run(cmd)
	if h.a.input != nil {
		t.Fatalf("the picker opened late: %T", h.a.input)
	}
	h.wantExactMessage("Push was cancelled: a key came before the menu.")
}

func TestRemotePickGraceBlocksTheKeysAtOnce(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keysAtOnce("P", "j", "<CR>", "<CR>")
	if got := h.remotePicker().p.Selected(); got != "origin" || len(h.ops) != 0 {
		t.Fatalf("selected %q, ops %d", got, len(h.ops))
	}
	h.keys("j")
	if got := h.remotePicker().p.Selected(); got != "backup" {
		t.Errorf("after the grace: selected %q", got)
	}
	if hasFeat(r, bares["origin"]) || hasFeat(r, bares["backup"]) {
		t.Error("a remote has the branch")
	}
}

func TestRemotePickAtOnceDoesNotConfirmThePush(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	h.keysAtOnce("<CR>", "<CR>")
	h.remotePicker()
	h.finishOps()
	if len(h.ops) != 0 || hasFeat(r, bares["origin"]) {
		t.Fatalf("ops %d", len(h.ops))
	}
	h.keys("<CR>")
	h.finishOps()
	h.wantExactMessage("Pushed feat to origin/feat")
	if !hasFeat(r, bares["origin"]) {
		t.Error("origin has no branch after the grace")
	}
}

func TestRemotePickIgnoresYAndNAndTheMouse(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	ps := h.remotePicker()
	h.keys("y", "n")
	h.send(tea.MouseClickMsg{X: 60, Y: 18, Button: tea.MouseLeft})
	h.send(tea.MouseWheelMsg{X: 60, Y: 18, Button: tea.MouseWheelDown})
	if h.a.input != inputState(ps) || ps.p.Selected() != "origin" || len(h.ops) != 0 {
		t.Fatalf("input %T, selected %q, ops %d", h.a.input, ps.p.Selected(), len(h.ops))
	}
	if hasFeat(r, bares["origin"]) {
		t.Error("origin has the branch")
	}
}

func TestRemotePickActionKeysDoNothing(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	ps := h.remotePicker()
	h.keys("P", "<C-p>", "C", "f", "a", ":", "/", "!", "<Tab>")
	if h.a.input != inputState(ps) || len(h.ops) != 0 || h.opBusy() {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
}

func TestRemotePickStackChangeClosesThePicker(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	h.remotePicker()
	h.a.stackChanged()
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

func TestRemotePickProblemRowCannotBeSelected(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "mirrored")
	r.Git("config", "remote.mirrored.mirror", "true")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	s := h.screen()
	if !strings.Contains(s, "The remote mirrored is a mirror.") {
		t.Errorf("the row does not show the problem:\n%s", s)
	}
	h.keys("j", "<CR>")
	ps := h.remotePicker()
	if ps.p.Selected() != "mirrored" || len(h.ops) != 0 {
		t.Fatalf("selected %q, ops %d", ps.p.Selected(), len(h.ops))
	}
	h.wantMessage("The remote mirrored is a mirror. g9t does not push to it.")
	if hasFeat(r, bares["mirrored"]) {
		t.Error("the mirror has the branch")
	}
}

func TestRemotePickUrlChangeAfterTheChoiceRefuses(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	h.moveToRemote("backup")
	moved := filepath.Join(t.TempDir(), "moved.git")
	r.Git("init", "-q", "--bare", "-b", "main", moved)
	r.Git("remote", "set-url", "backup", moved)
	h.keys("<CR>")
	h.finishOps()
	h.wantExactMessage("The URLs of the remote changed. Try again.")
	if h.a.top().name() == "output" {
		t.Errorf("the refusal opened the output view:\n%s", h.screen())
	}
	for name, bare := range map[string]string{"origin": bares["origin"], "old backup": bares["backup"], "new backup": moved} {
		if hasFeat(r, bare) {
			t.Errorf("%s has the branch", name)
		}
	}
	if out, err := r.GitErr("rev-parse", "@{upstream}"); err == nil {
		t.Errorf("the upstream exists: %s", out)
	}
}

func TestRemotePickNextPushLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		config [][]string
		want   string
	}{
		{"none", nil, "sets the upstream"},
		{"other remote", [][]string{{"branch.feat.pushRemote", "origin"}}, "sets the upstream, the next push goes to origin"},
		{"push default", [][]string{{"remote.pushDefault", "origin"}}, "sets the upstream, the next push goes to origin"},
		{"same remote", [][]string{{"branch.feat.pushRemote", "backup"}}, "sets the upstream"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _ := pickRepo(t, "origin", "backup")
			for _, kv := range c.config {
				r.Git("config", kv[0], kv[1])
			}
			h := newHarness(t, r, 160, 36)
			h.keys("P")
			var row string
			for _, l := range strings.Split(h.screen(), "\n") {
				if strings.Contains(l, "→ backup/feat") {
					row = l
				}
			}
			if !strings.Contains(row, "→ backup/feat, "+c.want) {
				t.Errorf("row %q, want note %q", row, c.want)
			}
			if c.want == "sets the upstream" && strings.Contains(row, "next push") {
				t.Errorf("row %q names the next push", row)
			}
		})
	}
}

func TestRemotePickSmallTerminal(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	ps := h.remotePicker()
	h.send(tea.WindowSizeMsg{Width: 20, Height: 4})
	h.keys("<CR>")
	if h.a.input != inputState(ps) || h.a.msg.text != tooSmallDialog || len(h.ops) != 0 {
		t.Fatalf("input %T, message %q, ops %d", h.a.input, h.a.msg.text, len(h.ops))
	}
	h.keys("j")
	if h.a.msg.text != tooSmallDialog || ps.p.Selected() != "origin" {
		t.Errorf("message %q, selected %q", h.a.msg.text, ps.p.Selected())
	}
	h.keys("<Esc>")
	if h.a.input != nil || hasFeat(r, bares["origin"]) {
		t.Errorf("input %T", h.a.input)
	}
}

func TestRemotePickSmallTerminalAtOpen(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 20, 4)
	h.keys("P")
	if _, ok := h.a.input.(*remotePickState); ok {
		t.Fatal("the picker opened in a terminal that is too small")
	}
}

func TestRemotePickThemeChangeRestyles(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	h.remotePicker()
	before := h.raw()
	if h.a.isDark() {
		h.a.cfg.Theme.Mode = "light"
	} else {
		h.a.cfg.Theme.Mode = "dark"
	}
	h.a.setTheme(h.a.buildTheme())
	if after := h.raw(); after == before {
		t.Error("the picker did not change with the theme")
	}
	h.remotePicker()
}

func TestRemotePickHidesThePassword(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t)
	r.Git("remote", "add", "origin", "https://user:s3cret@host/path")
	r.Git("remote", "add", "backup", "https://user2:s3cret@host/other")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	s := h.screen()
	if strings.Contains(s, "s3cret") || !strings.Contains(s, "https://host/path") {
		t.Errorf("picker:\n%s", s)
	}
}

func TestRemotePickForcePushWithNoUpstreamStillRefuses(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin")
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
	h.wantExactMessage("No upstream: the first push cannot use force")
}

func TestRemotePickOneRemoteHasNoPicker(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input = %T, want the confirmation:\n%s", h.a.input, h.screen())
	}
	if s := h.confirmText(); !strings.Contains(s, "Push feat to origin and set the upstream?") {
		t.Errorf("confirmation:\n%s", s)
	}
}

func TestRemotePickYBeforeTheConfirmationIsVisiblePushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := forcePickRepo(t)
	old := rev(r, "origin/feat")
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>")
	h.pastGrace()
	h.keysAtOnce("<CR>", "y")
	h.finishOps()
	if _, ok := h.a.input.(*confirmState); !ok || len(h.ops) != 0 {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
	if bareHead(r, bares["origin"]) != old {
		t.Error("origin changed")
	}
	h.pastGrace()
	h.keysAtOnce("y")
	h.finishOps()
	h.wantExactMessage("Force pushed feat to origin/feat")
	if bareHead(r, bares["origin"]) != rev(r, "HEAD") {
		t.Error("origin has no new head after the grace")
	}
}
func TestRemotePickAnswerKeysWaitForTheGraceAfterTheChoice(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"y", "<CR>", "h", "l", "<Tab>", "<Left>", "<Right>"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			r, bares := forcePickRepo(t)
			old := rev(r, "origin/feat")
			h := newHarness(t, r, 160, 36)
			h.keys("<C-p>", "<CR>")
			h.keysAtOnce(key, "y")
			h.finishOps()
			if _, ok := h.a.input.(*confirmState); !ok || len(h.ops) != 0 {
				t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
			}
			if bareHead(r, bares["origin"]) != old {
				t.Error("origin changed")
			}
		})
	}
}
func TestRemotePickNCancelsAtOnce(t *testing.T) {
	t.Parallel()
	r, bares := forcePickRepo(t)
	old := rev(r, "origin/feat")
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>", "<CR>")
	h.keysAtOnce("n")
	if h.a.input != nil || len(h.ops) != 0 || bareHead(r, bares["origin"]) != old {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
}
func twoPushURLs(t *testing.T, r *testutil.Repo, name, good string) {
	t.Helper()
	r.Git("remote", "set-url", "--push", name, good)
	r.Git("remote", "set-url", "--add", "--push", name, filepath.Join(t.TempDir(), "missing.git"))
}

func TestRemotePickPartialFailureTellsTheUpstream(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	twoPushURLs(t, r, "origin", bares["origin"])
	h := newHarness(t, r, 160, 36)
	h.keys("P", "<CR>")
	h.finishOps()
	h.wantExactMessage("Push: failed, but the upstream is now origin/feat. Read the output.")
	if !hasFeat(r, bares["origin"]) {
		t.Error("the first URL has no branch")
	}
	if h.a.top().name() != "output" {
		t.Errorf("no output view:\n%s", h.screen())
	}
}

func TestPushFirstPushPartialFailureTellsTheUpstream(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin")
	twoPushURLs(t, r, "origin", bares["origin"])
	h := newHarness(t, r, 160, 36)
	h.keys("P", "y")
	h.finishOps()
	h.wantExactMessage("Push: failed, but the upstream is now origin/feat. Read the output.")
}

func TestPushFirstPushFailureWithNoUpstreamKeepsTheSummary(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin")
	r.Git("remote", "set-url", "--push", "origin", filepath.Join(t.TempDir(), "missing.git"))
	h := newHarness(t, r, 160, 36)
	h.keys("P", "y")
	h.finishOps()
	if m := h.message(); !strings.HasPrefix(m, "Push: ") || strings.Contains(m, "upstream is now") {
		t.Errorf("message %q", m)
	}
}

func TestFirstPushStopTextIsNotKnown(t *testing.T) {
	t.Parallel()
	plain := "stopped. The result of the push is not known. Fetch to see the state of the remote."
	if got := firstPushStopText(context.Canceled); got != plain {
		t.Errorf("got %q", got)
	}
	err := &git.PushUpstreamSetError{Upstream: "origin/feat", Err: context.Canceled}
	want := "stopped, but the upstream is now origin/feat. The result of the push is not known. Fetch to see the state of the remote."
	if got := firstPushStopText(err); got != want {
		t.Errorf("got %q", got)
	}
}

func TestFirstPushStoppedOpUsesTheStopText(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	o, started := blockingOp("Push")
	o.stopText = firstPushStopText
	h.startOp(o)
	res := h.detachOp()
	<-started
	h.keys("<C-c>", "y")
	h.send(<-res)
	h.wantExactMessage("Push: " + firstPushStopText(context.Canceled))
}

func openFirstPushPicker(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	h.remotePicker()
	return h
}

func (h *harness) wantNoPushAfterChoice(r *testutil.Repo, bares map[string]string, warning string) {
	h.t.Helper()
	h.keys("<CR>")
	h.finishOps()
	if h.a.input != nil || h.a.top().name() == "output" {
		h.t.Errorf("input %T, top %s", h.a.input, h.a.top().name())
	}
	h.wantExactMessage(warning)
	if strings.Contains(h.message(), "\n") {
		h.t.Errorf("the warning has more than one line: %q", h.message())
	}
	for name, bare := range bares {
		if hasFeat(r, bare) {
			h.t.Errorf("%s has the branch", name)
		}
	}
}

func TestRemotePickRemoteRemovedAfterTheChoicePushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := openFirstPushPicker(t, r)
	r.Git("remote", "remove", "origin")
	h.wantNoPushAfterChoice(r, bares, "No remote named origin")
}

func TestRemotePickUpstreamSetElsewhereAfterTheChoicePushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := openFirstPushPicker(t, r)
	r.Git("branch", "--set-upstream-to=origin/main", "feat")
	h.wantNoPushAfterChoice(r, bares, "The branch feat already has an upstream. g9t does not set it again.")
}

func TestRemotePickHeadMovedAfterTheChoicePushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := openFirstPushPicker(t, r)
	r.Git("checkout", "-q", "main")
	h.wantNoPushAfterChoice(r, bares, git.ErrPushTargetChanged.Error())
}

func TestRemotePickThemeChangeByTheTerminalKeepsThePicker(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	ps := h.remotePicker()
	before := h.raw()
	next := lipgloss.Color("#ffffff")
	if !h.a.isDark() {
		next = lipgloss.Color("#000000")
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.send(tea.BackgroundColorMsg{Color: next})
	if h.a.input != inputState(ps) || h.raw() == before {
		t.Errorf("input %T, the picker did not change with the theme", h.a.input)
	}
}

func TestRemotePickMouseDoesNotAnswerTheConfirmation(t *testing.T) {
	t.Parallel()
	r, bares := forcePickRepo(t)
	old := rev(r, "origin/feat")
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>", "<CR>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input = %T, want the confirmation:\n%s", h.a.input, h.screen())
	}
	for _, grace := range []bool{false, true} {
		if grace {
			h.pastGrace()
		}
		for _, p := range [][2]int{{60, 18}, {80, 18}, {0, 0}} {
			h.send(tea.MouseClickMsg{X: p[0], Y: p[1], Button: tea.MouseLeft})
			h.send(tea.MouseWheelMsg{X: p[0], Y: p[1], Button: tea.MouseWheelDown})
		}
	}
	h.finishOps()
	if _, ok := h.a.input.(*confirmState); !ok || len(h.ops) != 0 || h.opBusy() {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
	if bareHead(r, bares["origin"]) != old {
		t.Error("origin changed")
	}
}

func pickerLabels(t *testing.T, ps *remotePickState) []string {
	t.Helper()
	items := reflect.ValueOf(ps.p).Elem().FieldByName("items")
	labels := make([]string, items.Len())
	for i := range labels {
		labels[i] = items.Index(i).FieldByName("Label").String()
	}
	return labels
}

func (h *harness) wantLabels(want ...string) {
	h.t.Helper()
	got := pickerLabels(h.t, h.remotePicker())
	if !slices.Equal(got, want) {
		h.t.Errorf("labels:\n got = %q\nwant = %q", got, want)
	}
}

// choose opens the picker with key, moves to the remote and presses <CR>. A force push then answers the confirmation.
func (h *harness) choose(key, remote string) {
	h.t.Helper()
	h.keys(key)
	h.moveToRemote(remote)
	h.keys("<CR>")
	if key == "<C-p>" {
		h.keys("y")
	}
	h.finishOps()
}

func upstreamConfig(r *testutil.Repo) string {
	out, _ := r.GitErr("config", "--get-regexp", `^branch\.feat\.(remote|merge)$`)
	return strings.TrimSpace(out)
}

func TestRemotePickPushRunsEachCase(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		repo   func(t *testing.T) (*testutil.Repo, map[string]string)
		choose string
		check  func(t *testing.T, r *testutil.Repo, bares map[string]string, oldOrigin string)
	}{
		{"normal destination", func(t *testing.T) (*testutil.Repo, map[string]string) { return upstreamPickRepo(t, "origin", "backup") }, "origin",
			func(t *testing.T, r *testutil.Repo, bares map[string]string, _ string) {
				if bareHead(r, bares["origin"]) != rev(r, "HEAD") || hasFeat(r, bares["backup"]) {
					t.Error("the branch is not on origin only")
				}
				if got := r.Git("rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/feat" {
					t.Errorf("upstream %q", got)
				}
			}},
		{"other remote, the upstream stays", func(t *testing.T) (*testutil.Repo, map[string]string) { return upstreamPickRepo(t, "origin", "backup") }, "backup",
			func(t *testing.T, r *testutil.Repo, bares map[string]string, oldOrigin string) {
				if bareHead(r, bares["backup"]) != rev(r, "HEAD") || bareHead(r, bares["origin"]) != oldOrigin {
					t.Error("the branch is not on backup only")
				}
				if got := r.Git("rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/feat" {
					t.Errorf("upstream %q", got)
				}
			}},
		{"no upstream, the push sets it", func(t *testing.T) (*testutil.Repo, map[string]string) { return pickRepo(t, "origin", "backup") }, "backup",
			func(t *testing.T, r *testutil.Repo, bares map[string]string, _ string) {
				if bareHead(r, bares["backup"]) != rev(r, "HEAD") || hasFeat(r, bares["origin"]) {
					t.Error("the branch is not on backup only")
				}
				if got := r.Git("rev-parse", "--abbrev-ref", "@{upstream}"); got != "backup/feat" {
					t.Errorf("upstream %q", got)
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, bares := c.repo(t)
			old := bareHead(r, bares["origin"])
			h := newHarness(t, r, 160, 36)
			h.choose("P", c.choose)
			h.wantExactMessage("Pushed feat to " + c.choose + "/feat")
			c.check(t, r, bares, old)
		})
	}
}

func TestRemotePickForcePushRunsEachCase(t *testing.T) {
	t.Parallel()
	noUpstream := func(t *testing.T) (*testutil.Repo, map[string]string) {
		r, bares := pickRepo(t, "origin", "backup")
		r.Git("push", "-q", "backup", "feat")
		r.Git("commit", "-q", "--amend", "-m", "second, amended")
		return r, bares
	}
	cases := []struct {
		name   string
		repo   func(t *testing.T) (*testutil.Repo, map[string]string)
		choose string
		check  func(t *testing.T, r *testutil.Repo, bares map[string]string, oldOrigin, oldBackup string)
	}{
		{"normal destination", func(t *testing.T) (*testutil.Repo, map[string]string) { return forcePickRepo(t) }, "origin",
			func(t *testing.T, r *testutil.Repo, bares map[string]string, _, oldBackup string) {
				if bareHead(r, bares["origin"]) != rev(r, "HEAD") || bareHead(r, bares["backup"]) != oldBackup {
					t.Error("the force push did not reach origin only")
				}
				if got := r.Git("rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/feat" {
					t.Errorf("upstream %q", got)
				}
			}},
		{"other remote, the upstream stays", func(t *testing.T) (*testutil.Repo, map[string]string) { return forcePickRepo(t) }, "backup",
			func(t *testing.T, r *testutil.Repo, bares map[string]string, oldOrigin, _ string) {
				if bareHead(r, bares["backup"]) != rev(r, "HEAD") || bareHead(r, bares["origin"]) != oldOrigin {
					t.Error("the force push did not reach backup only")
				}
				if got := r.Git("rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/feat" {
					t.Errorf("upstream %q", got)
				}
			}},
		{"no upstream, the upstream stays unset", noUpstream, "backup",
			func(t *testing.T, r *testutil.Repo, bares map[string]string, _, _ string) {
				if bareHead(r, bares["backup"]) != rev(r, "HEAD") || hasFeat(r, bares["origin"]) {
					t.Error("the force push did not reach backup only")
				}
				if out, err := r.GitErr("rev-parse", "@{upstream}"); err == nil {
					t.Errorf("the upstream exists: %s", out)
				}
				if out := upstreamConfig(r); out != "" {
					t.Errorf("upstream config: %s", out)
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, bares := c.repo(t)
			oldOrigin, oldBackup := bareHead(r, bares["origin"]), bareHead(r, bares["backup"])
			h := newHarness(t, r, 160, 36)
			h.choose("<C-p>", c.choose)
			h.wantExactMessage("Force pushed feat to " + c.choose + "/feat")
			c.check(t, r, bares, oldOrigin, oldBackup)
		})
	}
}

func TestRemotePickRowTexts(t *testing.T) {
	t.Parallel()
	const (
		originURL = "git@host:path"
		backupURL = "https://host/other"
	)
	fake := func(t *testing.T, upstream bool) *testutil.Repo {
		r := plainRepo(t)
		r.Git("checkout", "-q", "-b", "feat")
		fakeRemote(r, "backup", backupURL, "feat")
		fakeRemote(r, "origin", originURL, "feat")
		if upstream {
			r.Git("config", "branch.feat.remote", "origin")
			r.Git("config", "branch.feat.merge", "refs/heads/feat")
		}
		return r
	}
	cases := []struct {
		name   string
		repo   func(t *testing.T) *testutil.Repo
		key    string
		title  string
		labels []string
	}{
		{"no upstream, P", func(t *testing.T) *testutil.Repo { return fake(t, false) }, "P", "Push feat: select the remote", []string{
			"backup  https://host/other  → backup/feat, sets the upstream",
			"origin  git@host:path       → origin/feat, sets the upstream",
		}},
		{"no upstream, P, push remote set", func(t *testing.T) *testutil.Repo {
			r := fake(t, false)
			r.Git("config", "branch.feat.pushRemote", "origin")
			return r
		}, "P", "Push feat: select the remote", []string{
			"backup  https://host/other  → backup/feat, sets the upstream, the next push goes to origin",
			"origin  git@host:path       → origin/feat, sets the upstream",
		}},
		{"upstream, P", func(t *testing.T) *testutil.Repo { return fake(t, true) }, "P", "Push feat: select the remote", []string{
			"backup  https://host/other  → backup/feat, the upstream stays origin/feat",
			"origin  git@host:path       → origin/feat",
		}},
		{"upstream, force", func(t *testing.T) *testutil.Repo { return fake(t, true) }, "<C-p>", "Force push feat: select the remote", []string{
			"backup  https://host/other  → backup/feat, the upstream stays origin/feat",
			"origin  git@host:path       → origin/feat",
		}},
		{"no upstream, force", func(t *testing.T) *testutil.Repo { return fake(t, false) }, "<C-p>", "Force push feat: select the remote", []string{
			"backup  https://host/other  → backup/feat",
			"origin  git@host:path       → origin/feat",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, c.repo(t), 160, 36)
			h.keys(c.key)
			ps := h.remotePicker()
			if got := reflect.ValueOf(ps.p).Elem().FieldByName("title").String(); got != c.title {
				t.Errorf("title %q, want %q", got, c.title)
			}
			h.wantLabels(c.labels...)
			s := h.screen()
			for _, l := range c.labels {
				if !strings.Contains(s, l) {
					t.Errorf("the screen lacks %q:\n%s", l, s)
				}
			}
		})
	}
}

func TestRemotePickRowTextsWithMoreURLsAndProblems(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	r.Git("checkout", "-q", "-b", "feat")
	fakeRemote(r, "origin", "git@host:path", "feat")
	fakeRemote(r, "mirrored", "https://host/mirror", "feat")
	r.Git("config", "remote.mirrored.mirror", "true")
	fakeRemote(r, "many", "https://host/a")
	r.Git("remote", "set-url", "--add", "--push", "many", "https://host/b")
	r.Git("remote", "set-url", "--add", "--push", "many", "https://host/c")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	h.wantLabels(
		"many      https://host/b (+1)  → many/feat, sets the upstream",
		"mirrored  The remote mirrored is a mirror. g9t does not push to it. Push with !push.",
		"origin    git@host:path        → origin/feat, sets the upstream",
	)
}

func TestRemotePickStartItemWithAnUpstream(t *testing.T) {
	t.Parallel()
	r, _ := upstreamPickRepo(t, "aaa", "origin", "zzz")
	r.Git("branch", "-q", "--set-upstream-to=zzz/main", "feat")
	r.Git("config", "push.default", "current")
	r.Git("config", "branch.feat.pushRemote", "zzz")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	if got := h.remotePicker().p.Selected(); got != "zzz" {
		t.Errorf("start item %q, want the normal destination zzz", got)
	}
}

func TestRemotePickStartRowWithAProblemStillGetsTheCursor(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	r.Git("config", "remote.origin.mirror", "true")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	if got := h.remotePicker().p.Selected(); got != "origin" {
		t.Fatalf("start item %q", got)
	}
	h.keys("<CR>")
	h.wantMessage("The remote origin is a mirror.")
	if len(h.ops) != 0 || hasFeat(r, bares["origin"]) {
		t.Error("the problem row pushed")
	}
}

func TestRemotePickNoValidDestinationPushesByName(t *testing.T) {
	t.Parallel()
	r, bares := upstreamPickRepo(t, "origin", "backup")
	r.Git("branch", "-q", "--set-upstream-to=origin/main", "feat")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	labels := pickerLabels(t, h.remotePicker())
	for i, want := range []string{"→ backup/feat, the upstream stays origin/main", "→ origin/feat, the upstream stays origin/main"} {
		if !strings.Contains(labels[i], want) {
			t.Errorf("label %q lacks %q", labels[i], want)
		}
	}
	h.keys("<CR>")
	h.finishOps()
	h.wantExactMessage("Pushed feat to origin/feat")
	if bareHead(r, bares["origin"]) != rev(r, "HEAD") {
		t.Error("origin has no new head")
	}
	if got := r.Git("rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/main" {
		t.Errorf("upstream %q", got)
	}
}

func TestRemotePickForceRowWithNoTrackingRefIsAProblem(t *testing.T) {
	t.Parallel()
	r, bares := forcePickRepo(t)
	r.Git("remote", "add", "third", filepath.Join(t.TempDir(), "third.git"))
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>")
	labels := pickerLabels(t, h.remotePicker())
	want := "third   " + git.NoTrackingText("third/feat")
	if labels[2] != want {
		t.Errorf("label %q, want %q", labels[2], want)
	}
	h.moveToRemote("third")
	h.keys("<CR>")
	h.wantExactMessage(git.NoTrackingText("third/feat"))
	if _, ok := h.a.input.(*remotePickState); !ok || len(h.ops) != 0 {
		t.Errorf("input %T, ops %d", h.a.input, len(h.ops))
	}
	if bareHead(r, bares["backup"]) == rev(r, "HEAD") {
		t.Error("backup changed")
	}
}

func TestRemotePickForceNormalDestinationWithNoTrackingIsAProblem(t *testing.T) {
	t.Parallel()
	r, _ := forcePickRepo(t)
	r.Git("update-ref", "-d", "refs/remotes/origin/feat")
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>")
	labels := pickerLabels(t, h.remotePicker())
	if !strings.HasPrefix(labels[0], "backup  ") || !strings.Contains(labels[0], "→ backup/feat") || strings.Contains(labels[0], "Fetch first") {
		t.Errorf("label %q", labels[0])
	}
	if !strings.HasSuffix(labels[1], git.NoTrackingText("origin/feat")) {
		t.Errorf("label %q", labels[1])
	}
}

func TestRemotePickOneRemoteHasNoPickerWithAnUpstream(t *testing.T) {
	t.Parallel()
	r, bares := upstreamPickRepo(t, "origin")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	if _, ok := h.a.input.(*remotePickState); ok {
		t.Fatal("the picker opened")
	}
	h.finishOps()
	h.wantExactMessage("Pushed feat to origin/feat")
	if bareHead(r, bares["origin"]) != rev(r, "HEAD") {
		t.Error("origin has no new head")
	}
	r.Git("commit", "-q", "--amend", "-m", "third, amended")
	h.keys("<C-p>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input %T, want the confirmation:\n%s", h.a.input, h.screen())
	}
	s := h.confirmText()
	for _, want := range []string{"Force push?", "feat to origin/feat", "The remote branch gets the local commits."} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "URL:") {
		t.Errorf("the one-remote confirmation has a URL line:\n%s", s)
	}
}

func TestRemotePickPCRAtOncePushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keysAtOnce("P", "<CR>")
	h.remotePicker()
	h.finishOps()
	if len(h.ops) != 0 || h.opBusy() || hasFeat(r, bares["origin"]) || hasFeat(r, bares["backup"]) {
		t.Errorf("ops %d", len(h.ops))
	}
}

func TestRemotePickPWaitCRPushes(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keysAtOnce("P")
	h.pastGrace()
	h.keysAtOnce("<CR>")
	h.finishOps()
	h.wantExactMessage("Pushed feat to origin/feat")
	if !hasFeat(r, bares["origin"]) || hasFeat(r, bares["backup"]) {
		t.Error("the branch is not on origin only")
	}
}

func TestRemotePickPJCRAtOncePushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keysAtOnce("P", "j", "<CR>")
	h.finishOps()
	if got := h.remotePicker().p.Selected(); got != "origin" || len(h.ops) != 0 || h.opBusy() {
		t.Errorf("selected %q, ops %d", got, len(h.ops))
	}
	if hasFeat(r, bares["origin"]) || hasFeat(r, bares["backup"]) {
		t.Error("a remote has the branch")
	}
}

func TestRemotePickPasteOfCRDoesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	ps := h.remotePicker()
	h.pastGrace()
	h.send(tea.PasteMsg{Content: "\r"})
	h.send(tea.PasteMsg{Content: "\n"})
	h.finishOps()
	if h.a.input != inputState(ps) || len(h.ops) != 0 || h.opBusy() || hasFeat(r, bares["origin"]) {
		t.Errorf("input %T, ops %d", h.a.input, len(h.ops))
	}
}

func TestRemotePickMouseOnARowDoesNothing(t *testing.T) {
	t.Parallel()
	r, bares := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	ps := h.remotePicker()
	h.pastGrace()
	for y := 0; y < 36; y += 2 {
		for _, x := range []int{20, 60, 80, 100} {
			h.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			h.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		}
	}
	h.finishOps()
	if h.a.input != inputState(ps) || len(h.ops) != 0 || h.opBusy() {
		t.Errorf("input %T, ops %d", h.a.input, len(h.ops))
	}
	if hasFeat(r, bares["origin"]) || hasFeat(r, bares["backup"]) {
		t.Error("a remote has the branch")
	}
}

func TestRemotePickForceKeyBeforeThePickerCancelsTheOpen(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	cmd := h.heldKeys("<C-p>")
	h.keys("<Esc>")
	h.run(cmd)
	if h.a.input != nil {
		t.Fatalf("the picker opened late: %T", h.a.input)
	}
	h.wantExactMessage("Force push was cancelled: a key came before the menu.")
}

func TestRemotePickForceConfirmationNamesTheDestination(t *testing.T) {
	t.Parallel()
	r, bares := forcePickRepo(t)
	old := bareHead(r, bares["backup"])
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>")
	h.moveToRemote("backup")
	h.keys("<CR>")
	cs, ok := h.a.input.(*confirmState)
	if !ok {
		t.Fatalf("input %T:\n%s", h.a.input, h.screen())
	}
	if !cs.slow {
		t.Error("the confirmation is not slow")
	}
	s := strings.ReplaceAll(h.confirmText(), " ", "")
	for _, want := range []string{"Forcepush?", "feattobackup/feat", "URL:" + bares["backup"],
		"Theremotebranchgetsthelocalcommits.", "Thepushfailswhentheremotehascommitsthatyoudidnotfetch."} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
	h.keysAtOnce("y")
	h.finishOps()
	if bareHead(r, bares["backup"]) != old || len(h.ops) != 0 {
		t.Fatal("y at once pushed")
	}
	h.pastGrace()
	h.keysAtOnce("y")
	h.finishOps()
	h.wantExactMessage("Force pushed feat to backup/feat")
	if bareHead(r, bares["backup"]) != rev(r, "HEAD") {
		t.Error("y after the grace did not push")
	}
}

func TestRemotePickForceConfirmationHidesThePassword(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	r.Git("checkout", "-q", "-b", "feat")
	fakeRemote(r, "origin", "https://user:s3cret@host/path", "feat")
	fakeRemote(r, "backup", "https://user2:s3cret@host/other", "feat")
	r.Git("config", "branch.feat.remote", "origin")
	r.Git("config", "branch.feat.merge", "refs/heads/feat")
	h := newHarness(t, r, 160, 36)
	h.keys("<C-p>", "<CR>")
	if s := h.confirmText(); strings.Contains(s, "s3cret") || !strings.Contains(s, "URL: https://host/path") {
		t.Errorf("confirmation:\n%s", s)
	}
}

func TestRemotePickForceOnADetachedHeadAndOtherRefusalsComeBeforeThePicker(t *testing.T) {
	t.Parallel()
	r, _ := pickRepo(t, "origin", "backup")
	r.Git("checkout", "-q", "--detach")
	h := newHarness(t, r, 160, 36)
	for _, k := range []string{"P", "<C-p>"} {
		h.keys(k)
		if h.a.input != nil || h.message() != detachedText {
			t.Errorf("key %s: input %T, message %q", k, h.a.input, h.message())
		}
	}
}

func TestRemotePickForcePickerKeepsTheGuards(t *testing.T) {
	t.Parallel()
	r, _ := forcePickRepo(t)
	h := newHarness(t, r, 160, 36)
	h.keysAtOnce("<C-p>", "j", "<CR>")
	ps := h.remotePicker()
	if ps.p.Selected() != "origin" || len(h.ops) != 0 {
		t.Fatalf("selected %q, ops %d", ps.p.Selected(), len(h.ops))
	}
	h.keys("y", "n")
	h.send(tea.MouseClickMsg{X: 60, Y: 18, Button: tea.MouseLeft})
	h.send(tea.PasteMsg{Content: "\r"})
	if h.a.input != inputState(ps) || len(h.ops) != 0 {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
	h.a.stackChanged()
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

type pushPath struct {
	name     string
	key      string
	upstream bool
	choose   string
}

var pushPaths = []pushPath{
	{"PushAt", "P", true, "origin"},
	{"ForcePushAt", "<C-p>", true, "origin"},
	{"PushBranchToAt", "P", true, "backup"},
	{"ForcePushBranchToAt", "<C-p>", true, "backup"},
	{"PushSetUpstreamAt", "P", false, "backup"},
}

func pathRepo(t *testing.T, p pushPath) (*testutil.Repo, map[string]string) {
	t.Helper()
	switch {
	case p.key == "<C-p>":
		return forcePickRepo(t)
	case p.upstream:
		return upstreamPickRepo(t, "origin", "backup")
	}
	return pickRepo(t, "origin", "backup")
}

func snapshot(r *testutil.Repo, bares map[string]string) map[string]string {
	out := map[string]string{}
	for name, bare := range bares {
		out[name], _ = r.GitErr("--git-dir", bare, "for-each-ref")
	}
	return out
}

// pickAndRun opens the picker, calls change, then chooses the row. It returns the harness after the run.
func (h *harness) pickAndRun(p pushPath, change func()) {
	h.t.Helper()
	h.keys(p.key)
	h.moveToRemote(p.choose)
	change()
	h.keys("<CR>")
	if p.key == "<C-p>" {
		h.keys("y")
	}
	h.finishOps()
}

func (h *harness) wantRefusal(r *testutil.Repo, bares map[string]string, before map[string]string, warning string) {
	h.t.Helper()
	h.wantExactMessage(warning)
	if h.a.top().name() == "output" || h.a.input != nil {
		h.t.Errorf("top %s, input %T", h.a.top().name(), h.a.input)
	}
	for name, was := range before {
		if got, _ := r.GitErr("--git-dir", bares[name], "for-each-ref"); got != was {
			h.t.Errorf("%s changed", name)
		}
	}
}

func TestRemotePickEachRunPathRefusesAfterAConfigChange(t *testing.T) {
	t.Parallel()
	for _, p := range pushPaths {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			r, bares := pathRepo(t, p)
			moved := filepath.Join(t.TempDir(), "moved.git")
			r.Git("init", "-q", "--bare", "-b", "main", moved)
			before := snapshot(r, bares)
			h := newHarness(t, r, 160, 36)
			h.pickAndRun(p, func() { r.Git("remote", "set-url", p.choose, moved) })
			h.wantRefusal(r, bares, before, "The URLs of the remote changed. Try again.")
			if got, _ := r.GitErr("--git-dir", moved, "for-each-ref"); got != "" {
				t.Errorf("the new URL got refs: %s", got)
			}
		})
	}
}

func TestRemotePickEachRunPathRefusesWhenHeadMoves(t *testing.T) {
	t.Parallel()
	for _, p := range pushPaths {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			r, bares := pathRepo(t, p)
			before := snapshot(r, bares)
			h := newHarness(t, r, 160, 36)
			h.pickAndRun(p, func() { r.Git("checkout", "-q", "main") })
			h.wantRefusal(r, bares, before, git.ErrPushTargetChanged.Error())
		})
	}
}

func TestRemotePickEachRunPathRefusesWhenTheRemoteIsRemoved(t *testing.T) {
	t.Parallel()
	for _, p := range pushPaths {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			r, bares := pathRepo(t, p)
			before := snapshot(r, bares)
			h := newHarness(t, r, 160, 36)
			h.pickAndRun(p, func() { r.Git("remote", "remove", p.choose) })
			warning := "No remote named " + p.choose
			if p.choose == "origin" {
				warning = git.ErrPushTargetChanged.Error()
			}
			h.wantRefusal(r, bares, before, warning)
		})
	}
}

func TestRemotePickRunPathsRefuseWhenTheUpstreamChanges(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path    pushPath
		change  func(r *testutil.Repo)
		warning string
	}{
		{pushPaths[4], func(r *testutil.Repo) { r.Git("branch", "-q", "--set-upstream-to=origin/main", "feat") }, "The branch feat already has an upstream. g9t does not set it again."},
		{pushPaths[0], func(r *testutil.Repo) { r.Git("branch", "-q", "--unset-upstream", "feat") }, git.ErrPushTargetChanged.Error()},
		{pushPaths[1], func(r *testutil.Repo) { r.Git("branch", "-q", "--unset-upstream", "feat") }, git.ErrPushTargetChanged.Error()},
		{pushPaths[0], func(r *testutil.Repo) { r.Git("branch", "-q", "--set-upstream-to=backup/main", "feat") }, git.ErrPushTargetChanged.Error()},
	}
	for i, c := range cases {
		t.Run(c.path.name+"/"+strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			r, bares := pathRepo(t, c.path)
			if c.path.key == "<C-p>" {
				r.Git("fetch", "-q", "backup")
			}
			before := snapshot(r, bares)
			h := newHarness(t, r, 160, 36)
			h.pickAndRun(c.path, func() { c.change(r) })
			h.wantRefusal(r, bares, before, c.warning)
		})
	}
}

func extURL(bare string) string { return "ext::git %s " + bare }

func TestRemotePickUpstreamOnARemoteWithTheVcsSettingPushesThere(t *testing.T) {
	t.Parallel()
	r, bares := upstreamPickRepo(t, "origin", "backup")
	r.Git("config", "remote.origin.vcs", "ext")
	r.Git("config", "protocol.ext.allow", "always")
	r.Git("config", "remote.origin.url", extURL(bares["origin"]))
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	ps := h.remotePicker()
	if ps.p.Selected() != "origin" {
		t.Fatalf("start item %q", ps.p.Selected())
	}
	labels := pickerLabels(t, ps)
	if !strings.Contains(labels[1], "→ origin/feat") || strings.Contains(labels[1], "helper") {
		t.Errorf("label %q", labels[1])
	}
	if !strings.Contains(labels[0], "→ backup/feat, the upstream stays origin/feat") {
		t.Errorf("label %q", labels[0])
	}
	h.keys("<CR>")
	h.finishOps()
	h.wantExactMessage("Pushed feat to origin/feat")
	if bareHead(r, bares["origin"]) != rev(r, "HEAD") {
		t.Error("the push did not reach the bare repository")
	}
}

func TestRemotePickAnotherRemoteWithTheVcsSettingIsAProblemRow(t *testing.T) {
	t.Parallel()
	r, bares := upstreamPickRepo(t, "origin", "backup")
	r.Git("config", "remote.backup.vcs", "ext")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	labels := pickerLabels(t, h.remotePicker())
	if !strings.HasPrefix(labels[0], "backup  The remote backup has the setting vcs") {
		t.Errorf("label %q", labels[0])
	}
	h.moveToRemote("backup")
	h.keys("<CR>")
	h.wantMessage("The remote backup has the setting vcs")
	if len(h.ops) != 0 || hasFeat(r, bares["backup"]) {
		t.Error("the problem row pushed")
	}
}

func TestRemotePickLongURLIsCutBeforeTheDestination(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	r.Git("checkout", "-q", "-b", "feat")
	long := "https://example.com/some/long/path/to/repo.git"
	fakeRemote(r, "origin", long, "feat")
	fakeRemote(r, "backup", "https://host/b", "feat")
	h := newHarness(t, r, 80, 36)
	h.keys("P")
	ps := h.remotePicker()
	room := ps.p.LabelRoom(h.a.dialogW())
	for _, l := range pickerLabels(t, ps) {
		if w := text.Width(l); w > room {
			t.Errorf("label %q is %d cells, room %d", l, w, room)
		}
		if !strings.Contains(l, "→ ") || !strings.HasSuffix(l, "sets the upstream") {
			t.Errorf("label %q lost the destination or the note", l)
		}
	}
	if l := pickerLabels(t, ps)[1]; !strings.Contains(l, "…") {
		t.Errorf("label %q: the URL is not cut", l)
	}
	h2 := newHarness(t, r, 200, 36)
	h2.keys("P")
	for _, l := range pickerLabels(t, h2.remotePicker()) {
		if strings.Contains(l, "…") {
			t.Errorf("label %q is cut in a wide terminal", l)
		}
	}
}

func TestRemotePickRealPushFailureOpensTheOutput(t *testing.T) {
	t.Parallel()
	r, bares := upstreamPickRepo(t, "origin", "backup")
	other := r.Git("commit-tree", "-p", "HEAD~1", "-m", "sibling", "HEAD^{tree}")
	r.Git("push", "-q", "backup", other+":refs/heads/feat")
	h := newHarness(t, r, 160, 36)
	h.choose("P", "backup")
	h.wantMessage("Push: ")
	if h.a.top().name() != "output" {
		t.Errorf("no output view:\n%s", h.screen())
	}
	if bareHead(r, bares["backup"]) != other {
		t.Error("backup changed")
	}
}

// The upstream is not part of the state of a push by name: the push goes to the remote that the row names.
func TestRemotePickPushByNameIgnoresALostUpstream(t *testing.T) {
	t.Parallel()
	r, bares := upstreamPickRepo(t, "origin", "backup")
	h := newHarness(t, r, 160, 36)
	h.pickAndRun(pushPaths[2], func() { r.Git("branch", "-q", "--unset-upstream", "feat") })
	h.wantExactMessage("Pushed feat to backup/feat")
	if bareHead(r, bares["backup"]) != rev(r, "HEAD") {
		t.Error("backup has no new head")
	}
}

func longURLRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := plainRepo(t)
	r.Git("checkout", "-q", "-b", "feat")
	fakeRemote(r, "origin", "https://example.com/"+strings.Repeat("a", 66)+".git", "feat")
	r.Git("remote", "set-url", "--add", "--push", "origin", "https://example.com/"+strings.Repeat("b", 66)+".git")
	r.Git("remote", "set-url", "--add", "--push", "origin", "https://example.com/"+strings.Repeat("c", 66)+".git")
	fakeRemote(r, "backup", "https://host/b", "feat")
	return r
}

func TestRemotePickMoreURLsMarkShowsAtEachWidth(t *testing.T) {
	t.Parallel()
	for _, width := range []int{80, 100, 160} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, longURLRepo(t), width, 36)
			h.keys("P")
			ps := h.remotePicker()
			label := pickerLabels(t, ps)[1]
			if !strings.Contains(label, " (+1)") {
				t.Errorf("label %q lost the mark of the other push URL", label)
			}
			if !strings.Contains(label, "→ origin/feat") || text.Width(label) > ps.p.LabelRoom(h.a.dialogW()) {
				t.Errorf("label %q", label)
			}
			if s := h.screen(); !strings.Contains(s, "(+1)") {
				t.Errorf("the screen lacks the mark:\n%s", s)
			}
			if cut := strings.Contains(label, "…"); cut != (width < 160) {
				t.Errorf("width %d: cut = %v, label %q", width, cut, label)
			}
		})
	}
}

func TestRemotePickRelabelsOnResize(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	r.Git("checkout", "-q", "-b", "feat")
	long := "https://example.com/some/long/path/to/repo.git"
	fakeRemote(r, "origin", long, "feat")
	fakeRemote(r, "backup", "https://host/b", "feat")
	h := newHarness(t, r, 160, 36)
	h.keys("P")
	h.moveToRemote("backup")
	for _, width := range []int{160, 70, 160} {
		h.send(tea.WindowSizeMsg{Width: width, Height: 36})
		ps := h.remotePicker()
		if got := ps.p.Selected(); got != "backup" {
			t.Fatalf("width %d: cursor on %q", width, got)
		}
		room := ps.p.LabelRoom(h.a.dialogW())
		for _, l := range pickerLabels(t, ps) {
			if text.Width(l) > room || !strings.Contains(l, "→ ") || !strings.HasSuffix(l, "sets the upstream") {
				t.Errorf("width %d: label %q, room %d", width, l, room)
			}
			if cut := strings.Contains(l, "…"); cut != (width < 160) && strings.Contains(l, "origin") {
				t.Errorf("width %d: label %q cut = %v", width, l, cut)
			}
		}
	}
}

func pickMoveHarness(t *testing.T, r *testutil.Repo) (*harness, *time.Time) {
	t.Helper()
	h, clock := graceHarness(t, r)
	return h, clock
}

func TestRemotePickEnterWaitsAfterACursorMove(t *testing.T) {
	t.Parallel()
	r, bares := upstreamPickRepo(t, "origin", "backup")
	h, clock := pickMoveHarness(t, r)
	h.keysAtOnce("P")
	*clock = clock.Add(dialogGrace)
	first := h.remotePicker().p.Selected()
	h.keysAtOnce("j", "<CR>")
	second := h.remotePicker().p.Selected()
	if second == first || len(h.ops) != 0 || h.opBusy() {
		t.Fatalf("cursor %q to %q, ops %d", first, second, len(h.ops))
	}
	*clock = clock.Add(pickMoveGrace - time.Millisecond)
	h.keysAtOnce("<CR>")
	h.remotePicker()
	if len(h.ops) != 0 || h.opBusy() {
		t.Fatal("the push started inside the short time")
	}
	*clock = clock.Add(time.Millisecond)
	h.keysAtOnce("<CR>")
	h.finishOps()
	h.wantExactMessage("Pushed feat to " + second + "/feat")
	if bareHead(r, bares[second]) != rev(r, "HEAD") {
		t.Errorf("%s has no new head", second)
	}
}

func TestRemotePickForceConfirmationWaitsAfterACursorMove(t *testing.T) {
	t.Parallel()
	r, _ := forcePickRepo(t)
	h, clock := pickMoveHarness(t, r)
	h.keysAtOnce("<C-p>")
	*clock = clock.Add(dialogGrace)
	h.keysAtOnce("j", "<CR>")
	h.remotePicker()
	*clock = clock.Add(pickMoveGrace)
	h.keysAtOnce("<CR>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input %T, want the confirmation", h.a.input)
	}
}

func TestPushRowsOfABranchAlwaysHaveADestination(t *testing.T) {
	t.Parallel()
	for name, setup := range map[string]func(t *testing.T) *testutil.Repo{
		"no upstream": func(t *testing.T) *testutil.Repo { r, _ := pickRepo(t, "origin", "backup"); return r },
		"upstream":    func(t *testing.T) *testutil.Repo { r, _ := upstreamPickRepo(t, "origin", "backup"); return r },
		"push remote": func(t *testing.T) *testutil.Repo {
			r, _ := upstreamPickRepo(t, "origin", "backup")
			r.Git("config", "branch.feat.pushRemote", "backup")
			return r
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := setup(t)
			repo, err := git.Open(context.Background(), r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			info, err := repo.PushInfo(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			remotes, err := repo.PushRemotes(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, force := range []bool{false, true} {
				for _, row := range pushRows(repo, info, remotes, force) {
					if row.dest == "" {
						t.Errorf("force %v: the row of %s has no destination", force, row.remote.Name)
					}
				}
			}
		})
	}
}
