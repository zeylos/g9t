package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

// entryHarness turns the entry read on. With hold, a test runs each step of the read itself.
func entryHarness(t *testing.T, r *testutil.Repo, hold bool) *harness {
	t.Helper()
	h := newTableHarness(t, r, 160, 40)
	h.a.entryReadOff = false
	if hold {
		h.a.tagReadSpawn = func(c tea.Cmd) tea.Cmd { h.bg = append(h.bg, c); return nil }
	}
	return h
}

func (h *harness) openTags() {
	h.t.Helper()
	h.command("tags")
	h.table()
}

func (h *harness) stepBG() {
	h.t.Helper()
	if len(h.bg) == 0 {
		h.t.Fatal("no pending step of the read")
	}
	c := h.bg[0]
	h.bg = h.bg[1:]
	h.send(c())
}

func (h *harness) finishBG() {
	h.t.Helper()
	for i := 0; len(h.bg) > 0; i++ {
		if i > 20 {
			h.t.Fatal("the read does not end")
		}
		h.stepBG()
	}
}

// takeBG runs the oldest step now and returns its result without delivering it.
func (h *harness) takeBG() tea.Msg {
	h.t.Helper()
	c := h.bg[0]
	h.bg = h.bg[1:]
	return c()
}

func (h *harness) detachBG() <-chan tea.Msg {
	h.t.Helper()
	c := h.bg[0]
	h.bg = h.bg[1:]
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	return ch
}

func (h *harness) wantNoMessage() {
	h.t.Helper()
	if h.a.msg.text != "" {
		h.t.Errorf("message %q", h.a.msg.text)
	}
}

func (h *harness) wantRemoteRows(want ...string) {
	h.t.Helper()
	got := h.remoteRowNames()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		h.t.Errorf("remote rows %v, want %v", got, want)
	}
}

func readTitle(n int, extra string) string {
	return "tags(" + strconv.Itoa(n) + ") · remote tags read " + tableClock.Format("15:04") + extra
}

func TestRemoteTagsEntryReadsEachRemoteWithNoKeyAndNoMessage(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, false)
	h.openTags()
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
	h.wantNoMessage()
	if h.opBusy() || len(h.ops) != 0 || h.a.tagRead != nil {
		t.Errorf("busy %v, ops %d, read %v", h.opBusy(), len(h.ops), h.a.tagRead)
	}
	if h.a.viewPath() != readTitle(6, "") {
		t.Errorf("title %q", h.a.viewPath())
	}
	if h.top().name() != "tags" {
		t.Errorf("top is %s", h.top().name())
	}
}

func TestRemoteTagsEntryReadsOnlyTheFirstTimeForARepository(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	log := gitLog(t, false)
	h := entryHarness(t, r, false)
	h.openTags()
	if n := lsRemoteCalls(t, log); n != 2 {
		t.Fatalf("%d reads at the first entry", n)
	}
	h.command("branches")
	h.command("tags")
	h.command("views")
	h.keys("<Esc>")
	h.command("tags")
	h.keys("<C-l>")
	h.finishAllOps()
	if n := lsRemoteCalls(t, log); n != 2 {
		t.Errorf("%d reads after the later entries", n)
	}
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
}

func TestRemoteTagsEntryReadsThroughTheViewsTable(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, false)
	h.command("views")
	h.top().(*viewsScreen).tb.SelectID("tags")
	h.keys("<CR>")
	if h.top().name() != "tags" {
		t.Fatalf("top is %s", h.top().name())
	}
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
}

func TestRemoteTagsEntryFailedRemoteIsQuietAndTheTitleNamesIt(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	r.Git("remote", "set-url", "backup", filepath.Join(t.TempDir(), "gone.git"))
	h := entryHarness(t, r, false)
	h.openTags()
	h.wantRemoteRows("origin/v1", "origin/v3")
	h.wantNoMessage()
	if h.top().name() != "tags" || len(h.a.held) != 0 {
		t.Errorf("top is %s, held %d", h.top().name(), len(h.a.held))
	}
	if h.a.viewPath() != readTitle(5, ", not backup") {
		t.Errorf("title %q", h.a.viewPath())
	}
}

func TestRemoteTagsEntryEveryRemoteFailsWithNoWarningAndNoOutput(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	gitLog(t, true)
	h := entryHarness(t, r, false)
	h.openTags()
	h.wantNoMessage()
	if h.top().name() != "tags" || len(h.a.held) != 0 {
		t.Errorf("top is %s, held %d", h.top().name(), len(h.a.held))
	}
	if want := "tags(3) · remote tags not read: backup, origin"; h.a.viewPath() != want {
		t.Errorf("title %q, want %q", h.a.viewPath(), want)
	}
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsEntryRefusedRemoteGivesNoMessage(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t)
	r.Git("config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*")
	h := entryHarness(t, r, false)
	h.openTags()
	h.wantNoMessage()
	if want := "tags(3) · remote tags not read: nourl"; h.a.viewPath() != want {
		t.Errorf("title %q, want %q", h.a.viewPath(), want)
	}
}

func TestRemoteTagsEntryWithNoRemoteReadsNothing(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.finishBG()
	if h.a.tagRead != nil || len(h.bg) != 0 {
		t.Errorf("read %v, steps %d", h.a.tagRead, len(h.bg))
	}
	if h.a.viewPath() != "tags(3)" {
		t.Errorf("title %q", h.a.viewPath())
	}
	h.wantNoMessage()
}

func TestRemoteTagsEntryTitleShowsTheReadWhileItRuns(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	if want := "tags(3) · reading the remote tags..."; h.a.viewPath() != want {
		t.Fatalf("title %q, want %q", h.a.viewPath(), want)
	}
	h.stepBG()
	h.stepBG()
	h.wantRemoteRows("backup/v2")
	if want := "tags(4) · reading the remote tags..."; h.a.viewPath() != want {
		t.Errorf("title %q, want %q", h.a.viewPath(), want)
	}
	h.wantNoMessage()
	h.finishBG()
	if h.a.viewPath() != readTitle(6, "") {
		t.Errorf("title %q", h.a.viewPath())
	}
	if h.a.tagRead != nil {
		t.Error("the read still runs")
	}
}

func TestRemoteTagsEntryStopKeyStopsTheRead(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	log := gitLog(t, false)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.stepBG()
	h.keys("<C-c>")
	h.wantTagNote(chrome.Warning, "The read of the remote tags stopped. Press <C-c> again to quit.")
	if h.quitRequested() || h.a.tagRead != nil {
		t.Fatalf("quit %v, read %v", h.quitRequested(), h.a.tagRead)
	}
	h.wantRemoteRows("backup/v2")
	if h.a.viewPath() != readTitle(4, ", not origin") {
		t.Errorf("title %q", h.a.viewPath())
	}
	h.stepBG()
	h.wantRemoteRows("backup/v2")
	h.command("branches")
	h.command("tags")
	h.finishBG()
	if n := lsRemoteCalls(t, log); n != 1 {
		t.Errorf("%d reads, want 1", n)
	}
	h.wantRemoteRows("backup/v2")
}

func TestRemoteTagsEntryStopKeyWithNoReadStillQuits(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t)
	h := entryHarness(t, r, false)
	h.openTags()
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("<C-c> with no read did not quit")
	}
}

func TestRemoteTagsEntryStopKeyKeepsItsActionMeaningWhileTheReadRuns(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.keys("<C-x>", "y")
	if !h.opBusy() {
		t.Fatalf("no action runs:\n%s", h.screen())
	}
	h.keys("<C-c>")
	if _, ok := h.a.input.(*confirmState); !ok || h.a.tagRead == nil || h.quitRequested() {
		t.Fatalf("input %T, read %v, quit %v", h.a.input, h.a.tagRead, h.quitRequested())
	}
	h.keys("<Esc>")
	h.finishAllOps()
	h.finishBG()
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
}

func TestRemoteTagsEntryLeavingTheViewKeepsTheReadAndTheRows(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.stepBG()
	h.command("branches")
	if h.a.tagRead == nil {
		t.Fatal("leaving the view cancelled the read")
	}
	h.finishBG()
	h.command("tags")
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
	if len(h.bg) != 0 || h.a.tagRead != nil {
		t.Errorf("steps %d, read %v", len(h.bg), h.a.tagRead)
	}
	if h.a.viewPath() != readTitle(6, "") {
		t.Errorf("title %q", h.a.viewPath())
	}
}

func TestRemoteTagsEntryCdDuringTheReadStoresNothingForTheNewRepository(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	b, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	ran := h.takeBG()
	waiting := h.bg
	h.bg = nil
	h.command("cd " + rootOf(t, b.Dir))
	if h.a.repo.Root() != rootOf(t, b.Dir) || h.a.tagRead != nil {
		t.Fatalf("root %q, read %v", h.a.repo.Root(), h.a.tagRead)
	}
	h.send(ran)
	for _, c := range waiting {
		h.send(c())
	}
	if got := h.a.tagStore().snapshot(rootOf(t, b.Dir)); len(got) != 0 {
		t.Errorf("sets of the new repository: %v", got)
	}
	if got := h.a.tagStore().snapshot(rootOf(t, r.Dir)); len(got) != 0 {
		t.Errorf("sets of the old repository: %v", got)
	}
	h.command("tags")
	if h.a.tagRead == nil {
		t.Fatal("the new repository has no first read")
	}
	h.finishBG()
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
	if got := h.a.tagStore().snapshot(rootOf(t, r.Dir)); len(got) != 0 {
		t.Errorf("sets of the old repository: %v", got)
	}
}

func TestRemoteTagsEntryFDuringTheReadCancelsItAndRunsTheFlow(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	log := gitLog(t, false)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.keys("f")
	if h.a.tagRead != nil || !h.opBusy() {
		t.Fatalf("read %v, busy %v", h.a.tagRead, h.opBusy())
	}
	h.finishAllOps()
	h.wantTagNoteStart(chrome.Info, "Read the tags of backup, origin")
	h.stepBG()
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
	if n := lsRemoteCalls(t, log); n != 2 {
		t.Errorf("%d reads, want 2", n)
	}
}

func TestRemoteTagsEntryFWhileAnActionRunsKeepsTheRead(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.keys("<C-x>", "y")
	if !h.opBusy() {
		t.Fatalf("no action runs:\n%s", h.screen())
	}
	h.keys("f")
	if h.a.msg.text != opBusyText || h.a.tagRead == nil {
		t.Errorf("message %q, read %v", h.a.msg.text, h.a.tagRead)
	}
	h.finishAllOps()
}

func TestRemoteTagsEntryForcePushReadDuringTheReadKeepsTheNewerSet(t *testing.T) {
	r, bares := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.stepBG()
	late := h.takeBG()
	r.Git("tag", "late")
	sendTag(r, bares["origin"], "late")
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>", "<CR>")
	h.finishOps()
	h.keys("<Esc>")
	h.wantRemoteRows("backup/v2", "origin/v1", "origin/v3", "origin/late")
	h.send(late)
	h.wantRemoteRows("backup/v2", "origin/v1", "origin/v3", "origin/late")
	if h.a.tagRead != nil {
		t.Error("the read still runs")
	}
}

func TestRemoteTagsEntryPushDuringTheReadKeepsTheNewerSet(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	empty := h.takeBG()
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	h.wantRemoteRows("origin/v1")
	h.send(empty)
	h.wantRemoteRows("origin/v1")
}

func TestRemoteTagsEntryAnActionStartsAndEndsWhileTheReadRuns(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.keys("a")
	h.typeText("v9")
	h.keys("<CR>")
	h.keys("<C-s>")
	if !h.opBusy() || h.a.tagRead == nil {
		t.Fatalf("busy %v, read %v", h.opBusy(), h.a.tagRead)
	}
	h.finishAllOps()
	if h.opBusy() || h.a.tagRead == nil {
		t.Fatalf("busy %v, read %v", h.opBusy(), h.a.tagRead)
	}
	if got := r.Git("tag", "-l", "v9"); strings.TrimSpace(got) != "v9" {
		t.Errorf("tag list %q", got)
	}
	h.finishBG()
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
	if h.rowNamed("v9", true) == nil {
		t.Error("no row of the new tag")
	}
}

func TestRemoteTagsEntryRowsThatAppearKeepTheCursorAndTheKeysOnTheLocalRow(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	first := h.cursorID()
	if !isLocalRow(&rowInfo{id: first}) {
		t.Fatalf("cursor on %q", first)
	}
	name := strings.TrimPrefix(first, "refs/tags/")
	h.stepBG()
	h.stepBG()
	h.stepBG()
	h.wantRemoteRows("backup/v2", "origin/v1", "origin/v3")
	if h.cursorID() != first {
		t.Errorf("cursor on %q", h.cursorID())
	}
	h.keys("<C-x>")
	if _, ok := h.a.input.(*confirmState); !ok || !strings.Contains(h.screen(), name) {
		t.Fatalf("input %T:\n%s", h.a.input, h.screen())
	}
	h.keys("<Esc>")
	h.finishBG()
	h.keys("<C-x>")
	if _, ok := h.a.input.(*confirmState); !ok || !strings.Contains(h.screen(), name) {
		t.Fatalf("input %T:\n%s", h.a.input, h.screen())
	}
}

// blockingLsRemote makes each ls-remote write its pid, tell the test, and wait. It returns the pid file and the fifo that tells the test.
func blockingLsRemote(t *testing.T, remote string) (pidFile, up string) {
	t.Helper()
	dir := t.TempDir()
	pidFile, up = filepath.Join(dir, "pid"), filepath.Join(dir, "up")
	block := filepath.Join(dir, "block")
	for _, f := range []string{up, block} {
		if err := syscall.Mkfifo(f, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pattern := `*" ls-remote "*`
	if remote != "" {
		pattern += `" ` + remote + ` "*`
	}
	gitScript(t, `case " $* " in `+pattern+`) echo $$ > `+pidFile+`; echo up > `+up+`; exec cat `+block+`;; esac`)
	return pidFile, up
}

func waitUp(t *testing.T, up string) {
	t.Helper()
	if _, err := os.ReadFile(up); err != nil {
		t.Fatal(err)
	}
}

func wantGone(t *testing.T, pidFile string) {
	t.Helper()
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Errorf("the process %d still exists (%v)", pid, err)
	}
}

func TestRemoteTagsEntryStopKeyKillsTheRunningGit(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	pidFile, up := blockingLsRemote(t, "")
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	done := h.detachBG()
	waitUp(t, up)
	h.keys("<C-c>")
	h.wantTagNote(chrome.Warning, "The read of the remote tags stopped. Press <C-c> again to quit.")
	h.send(<-done)
	wantGone(t, pidFile)
	if h.quitRequested() || len(h.bg) != 0 || len(h.remoteRowNames()) != 0 {
		t.Errorf("quit %v, steps %d, rows %v", h.quitRequested(), len(h.bg), h.remoteRowNames())
	}
}

func TestRemoteTagsEntryQuitDuringTheReadLeavesNoProcess(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	pidFile, up := blockingLsRemote(t, "")
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	done := h.detachBG()
	waitUp(t, up)
	h.command("q")
	if !h.quitRequested() {
		t.Error("no quit")
	}
	wantGone(t, pidFile)
	<-done
}

// fakeAskRemote adds the remote web. A fake remote helper asks git for a login, as git-remote-http does. The askpass program of the user writes the marker file.
func fakeAskRemote(t *testing.T, r *testutil.Repo) (marker string) {
	t.Helper()
	dir := t.TempDir()
	marker = filepath.Join(dir, "marker")
	ask := filepath.Join(dir, "ask.sh")
	if err := os.WriteFile(ask, []byte("#!/bin/sh\necho asked >> "+marker+"\necho u\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	helper := "#!/bin/sh\nprintf 'protocol=fake\\nhost=h\\n\\n' | git credential fill >/dev/null 2>&1\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "git-remote-fake"), []byte(helper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_ASKPASS", ask)
	t.Setenv("SSH_ASKPASS", ask)
	r.Git("remote", "add", "web", "fake://h/x")
	r.Git("config", "core.askPass", ask)
	return marker
}

func TestRemoteTagsEntryNeverRunsAnAskpassProgramButFStillCan(t *testing.T) {
	r, _ := tagPushRepo(t)
	marker := fakeAskRemote(t, r)
	h := entryHarness(t, r, false)
	h.openTags()
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the automatic read ran the askpass program")
	}
	h.wantNoMessage()
	if want := "tags(3) · remote tags not read: web"; h.a.viewPath() != want {
		t.Errorf("title %q, want %q", h.a.viewPath(), want)
	}
	h.keys("f")
	h.finishAllOps()
	if _, err := os.Stat(marker); err != nil {
		t.Error("f did not ask through the askpass program")
	}
}

func TestRemoteTagsEntryStopKeyJustAfterTheReadEndedDoesNotQuit(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.finishBG()
	h.keys("<C-c>")
	h.wantTagNote(chrome.Warning, "The read of the remote tags already ended.")
	if h.quitRequested() {
		t.Fatal("quit")
	}
	h.a.now = func() time.Time { return tableClock.Add(tagReadEndGrace) }
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("<C-c> after the grace time did not quit")
	}
}

func TestRemoteTagsEntryStopKeyTwiceStopsThenQuits(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.keys("<C-c>")
	if h.quitRequested() || h.a.tagRead != nil {
		t.Fatalf("quit %v, read %v", h.quitRequested(), h.a.tagRead)
	}
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("the second <C-c> did not quit")
	}
}

func TestRemoteTagsEntryStopKeyKeepsItsOldMeaningWhileAnActionStops(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.keys("<C-x>", "y")
	h.keys("<C-c>", "y")
	if h.a.op == nil || !h.a.op.stopping || h.a.tagRead == nil {
		t.Fatalf("op %v, read %v", h.a.op, h.a.tagRead)
	}
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Errorf("<C-c> did not quit; message %q", h.a.msg.text)
	}
}

func TestRemoteTagsEntryAnOldListResultDoesNotEndTheReadOfTheNewRepository(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	b, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	old := h.takeBG()
	h.command("cd " + rootOf(t, b.Dir))
	h.command("tags")
	if h.a.tagRead == nil {
		t.Fatal("no read of the new repository")
	}
	h.send(old)
	if h.a.tagRead == nil {
		t.Error("the old list result ended the new read")
	}
	h.finishBG()
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
}

func TestRemoteTagsEntryAHungRemoteFailsQuietlyAfterTheTimeAndTheNextRemoteIsRead(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	_, up := blockingLsRemote(t, "backup")
	old := tagEntryTimeout
	tagEntryTimeout = 300 * time.Millisecond
	t.Cleanup(func() { tagEntryTimeout = old })
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	done := h.detachBG()
	waitUp(t, up)
	h.send(<-done)
	if h.a.tagRead == nil {
		t.Fatal("the read ended")
	}
	h.finishBG()
	h.wantRemoteRows("origin/v1", "origin/v3")
	h.wantNoMessage()
	if h.a.viewPath() != readTitle(5, ", not backup") {
		t.Errorf("title %q", h.a.viewPath())
	}
}

func TestRemoteTagsEntryFInAnotherViewKeepsTheRead(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.command("branches")
	h.keys("f")
	if h.a.tagRead == nil {
		t.Fatal("f in the branches view cancelled the read")
	}
	h.finishAllOps()
	h.finishBG()
	h.command("tags")
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
}

func TestRemoteTagsEntryAFailedListOfTheRemotesKeepsTheLocalRows(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, false)
	h.openTags()
	gitScript(t, `case " $* " in *" remote get-url "*) ;; *" remote "*) echo "fatal: boom" >&2; exit 1;; esac`)
	h.keys("<C-l>")
	h.finishAllOps()
	h.wantNoMessage()
	if h.top().name() != "tags" || len(h.table().rows) < 3 {
		t.Errorf("top %s, rows %d", h.top().name(), len(h.table().rows))
	}
}

func TestRemoteTagsEntryPushedRowsStayOverTheReadResult(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.stepBG()
	h.stepBG()
	read := h.takeBG()
	h.moveTo("refs/tags/v2")
	h.keys("P", "<CR>", "y")
	h.finishAllOps()
	h.wantRemoteRows("backup/v2", "origin/v2")
	h.send(read)
	h.wantRemoteRows("backup/v2", "origin/v1", "origin/v3", "origin/v2")
	if h.a.viewPath() != readTitle(7, "") {
		t.Errorf("title %q", h.a.viewPath())
	}
}

func TestRemoteTagsEntryRefusedPushKeepsTheReadRow(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	old := rev(r, "v1^{commit}")
	r.Git("tag", "-f", "v1", "HEAD")
	h := entryHarness(t, r, false)
	h.openTags()
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("message %q (kind %d)", h.a.msg.text, h.a.msg.kind)
	}
	h.wantRemoteRows("origin/v1")
	if ri := h.rowNamed("origin/v1", false); ri.hash != old {
		t.Errorf("hash %q, want the read value %q", ri.hash, old)
	}
}

func TestRemoteTagsEntryAPushAddsTheRowAndKeepsTheReadTime(t *testing.T) {
	r, _ := tagPushRepo(t, "origin")
	log := gitLog(t, false)
	h := entryHarness(t, r, false)
	h.openTags()
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	h.wantTagNote(chrome.Info, "Pushed tag v1 to origin")
	h.wantRemoteRows("origin/v1")
	if n := lsRemoteCalls(t, log); n != 1 {
		t.Errorf("%d ls-remote calls, want the one of the entry read", n)
	}
	if h.a.viewPath() != readTitle(4, "") {
		t.Errorf("title %q", h.a.viewPath())
	}
}

func TestRemoteTagsEntryIsOnInAModelBuiltAsMainBuildsIt(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	repo, err := git.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Options{Dir: r.Dir, Repo: repo, Config: testConfig(), Getenv: func(string) string { return "" }}).(*Model)
	if m.entryReadOff {
		t.Fatal("the entry read is off")
	}
	m.openTable(kindTags, nil)
	if m.tagRead == nil {
		t.Error("opening the tags view started no read")
	}
	m.drainEntryRead()
}

func newTag(commit string) []git.RemoteTag {
	return []git.RemoteTag{{Name: "v1", Object: commit, Commit: commit}}
}

func storeCommit(st *remoteTagStore, root, remote string) string {
	tags := st.snapshot(root)[remote].tags
	if len(tags) == 0 {
		return ""
	}
	return tags[0].Commit
}

func TestRemoteTagsStorePushDuringAReadStepStaysOverASetThatWasReadBefore(t *testing.T) {
	t.Parallel()
	st := &remoteTagStore{sets: map[string]map[string]remoteTagSet{}}
	st.put("r", "origin", newTag("old"), tableClock, "u")
	start := st.setGen("r", "origin")
	st.merge("r", "origin", newTag("new"), "u")
	if !st.putRead("r", "origin", start, newTag("old"), tableClock.Add(time.Second), "u") {
		t.Fatal("the read result was not stored")
	}
	if got := storeCommit(st, "r", "origin"); got != "new" {
		t.Errorf("row shows %q, want the pushed value", got)
	}
}

func TestRemoteTagsStorePushBeforeAReadStepIsReplacedByTheRead(t *testing.T) {
	t.Parallel()
	st := &remoteTagStore{sets: map[string]map[string]remoteTagSet{}}
	st.put("r", "origin", newTag("old"), tableClock, "u")
	st.merge("r", "origin", newTag("pushed"), "u")
	start := st.setGen("r", "origin")
	st.putRead("r", "origin", start, newTag("read"), tableClock.Add(time.Second), "u")
	if got := storeCommit(st, "r", "origin"); got != "read" {
		t.Errorf("row shows %q, want the read value", got)
	}
}

func TestRemoteTagsStoreAWholeSetWriteClearsThePushRecord(t *testing.T) {
	t.Parallel()
	st := &remoteTagStore{sets: map[string]map[string]remoteTagSet{}}
	st.put("r", "origin", newTag("old"), tableClock, "u")
	start := st.setGen("r", "origin")
	st.merge("r", "origin", newTag("pushed"), "u")
	st.put("r", "origin", newTag("again"), tableClock.Add(time.Second), "u")
	if st.putRead("r", "origin", start, newTag("read"), tableClock, "u") {
		t.Error("an older read replaced a newer set")
	}
	if got := storeCommit(st, "r", "origin"); got != "again" {
		t.Errorf("row shows %q", got)
	}
}

func TestRemoteTagsStoreANewerSetStaysWhateverItsURLIs(t *testing.T) {
	t.Parallel()
	st := &remoteTagStore{sets: map[string]map[string]remoteTagSet{}}
	start := st.setGen("r", "origin")
	st.put("r", "origin", newTag("fresh"), tableClock, "new-url")
	if st.putRead("r", "origin", start, newTag("stale"), tableClock, "old-url") {
		t.Error("the read of the old URL replaced the newer set")
	}
	if got := st.snapshot("r")["origin"]; got.url != "new-url" || storeCommit(st, "r", "origin") != "fresh" {
		t.Errorf("set %+v", got)
	}
}

func TestRemoteTagsEntryAFailedListKeepsTheRowsAndTheTitle(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, false)
	h.openTags()
	gitScript(t, `case " $* " in *" remote get-url "*) ;; *" remote "*) echo "fatal: boom" >&2; exit 1;; esac`)
	h.keys("<C-l>")
	h.finishAllOps()
	h.wantRemoteRows("origin/v1", "origin/v3", "backup/v2")
	if h.a.viewPath() != readTitle(6, "") {
		t.Errorf("title %q", h.a.viewPath())
	}
	h.wantNoMessage()
}

func TestRemoteTagsEntryStopKeyAfterTheReadEndedQuitsAtOnceInAnotherView(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := entryHarness(t, r, true)
	h.openTags()
	h.finishBG()
	h.command("branches")
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("<C-c> in another view did not quit")
	}
}
