package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

const (
	notInRepoText = "The commit of %s is not in the repository. Fetch the tag with git first."
	remoteTagText = "%s is a tag of a remote. g9t does not change it."
	localOnlyText = "Select local tags only."
)

func isLocalRow(ri *rowInfo) bool { return strings.HasPrefix(ri.id, "refs/tags/") }

func (h *harness) remoteRowNames() []string {
	var out []string
	for _, ri := range h.table().rows {
		if !isLocalRow(&ri) {
			out = append(out, ri.name)
		}
	}
	return out
}

func (h *harness) rowNamed(name string, local bool) *rowInfo {
	h.t.Helper()
	for i := range h.table().rows {
		ri := &h.table().rows[i]
		if ri.name == name && isLocalRow(ri) == local {
			return ri
		}
	}
	h.t.Fatalf("no row %q (local %v) in %v", name, local, h.table().rows)
	return nil
}

// readRemoteTags presses f in the tags table and runs the fetch and each read.
func (h *harness) readRemoteTags() {
	h.t.Helper()
	h.keys("f")
	h.finishAllOps()
}

// gitLog puts a git wrapper first on PATH. It writes a line to the returned file for each ls-remote. With fail it makes each ls-remote fail.
func gitLog(t *testing.T, fail bool) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "ls-remote.log")
	failLine := ""
	if fail {
		failLine = "echo 'fatal: boom' >&2; exit 128;"
	}
	script := "#!/bin/sh\nif [ \"$1\" = ls-remote ]; then echo \"$@\" >> " + log + "; " + failLine + " fi\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func lsRemoteCalls(t *testing.T, log string) int {
	t.Helper()
	b, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(strings.Split(strings.TrimSpace(string(b)), "\n"))
}

// remoteOnlyTag pushes a tag on a commit that the repository does not have. It returns the commit.
func remoteOnlyTag(t *testing.T, bare, name string) string {
	t.Helper()
	other := testutil.NewRepo(t)
	other.Write("only.txt", "only on the remote "+name+"\n")
	other.Commit("remote only " + name)
	other.Git("tag", name)
	other.Git("push", "-q", bare, "refs/tags/"+name)
	return rev(other, name)
}

func objectList(r *testutil.Repo) string {
	return r.Git("cat-file", "--batch-all-objects", "--batch-check")
}

// twoRemotesRepo has v1 (annotated, on the first commit) and v3 on origin, and v2 on backup.
func twoRemotesRepo(t *testing.T) (*testutil.Repo, map[string]string) {
	t.Helper()
	r, bares := tagPushRepo(t, "origin", "backup")
	r.Git("tag", "-f", "-a", "-m", "release one", "v1", "v1^{commit}")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["origin"], "v3")
	sendTag(r, bares["backup"], "v2")
	return r, bares
}

func TestRemoteTagsNoRowsWithTheEntryReadOff(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Fatalf("remote rows %v", got)
	}
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Fatalf("remote rows after a reload %v", got)
	}
	if strings.Contains(h.a.viewPath(), "remote tags") {
		t.Errorf("title %q", h.a.viewPath())
	}
}

func TestRemoteTagsFAddsTheRowsOfTwoRemotes(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.keys("f")
	h.finishOps()
	if !h.opBusy() || h.message() != "Reading the tags of backup..." {
		t.Fatalf("busy %v, message %q", h.opBusy(), h.message())
	}
	h.finishOps()
	if !h.opBusy() || h.message() != "Reading the tags of origin..." {
		t.Fatalf("busy %v, message %q", h.opBusy(), h.message())
	}
	h.finishOps()
	h.wantTagNote(chrome.Info, "Read the tags of backup, origin")
	want := map[string]string{"origin/v1": "v1^{commit}", "origin/v3": "v3", "backup/v2": "v2^{commit}"}
	if got := h.remoteRowNames(); len(got) != 3 {
		t.Fatalf("remote rows %v", got)
	}
	for name, ref := range want {
		ri := h.rowNamed(name, false)
		if ri.hash != rev(r, ref) {
			t.Errorf("%s: hash %q, want the commit %q", name, ri.hash, rev(r, ref))
		}
		if ri.cells[0] != name || ri.cells[1] != shortOf(r, ref) || ri.cells[3] == "" {
			t.Errorf("%s: cells %q", name, ri.cells)
		}
	}
	if h.rowNamed("v1", true).hash != h.rowNamed("origin/v1", false).hash {
		t.Error("the local tag and the remote row differ")
	}
}

func TestRemoteTagsFInAnotherViewReadsNoTags(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	log := gitLog(t, false)
	h := newTableHarness(t, r, 160, 40)
	for _, view := range []string{"branches", "commits", "stash", "remotes"} {
		h.command(view)
		h.keys("f")
		h.finishAllOps()
	}
	h.command("tags")
	h.table()
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("remote rows %v", got)
	}
	if n := lsRemoteCalls(t, log); n != 0 {
		t.Errorf("%d ls-remote calls", n)
	}
}

func TestRemoteTagsRowsStayAfterLeavingAndAfterAReload(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.command("branches")
	h.command("tags")
	if got := h.remoteRowNames(); len(got) != 3 {
		t.Fatalf("after leaving: %v", got)
	}
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); len(got) != 3 {
		t.Fatalf("after a reload: %v", got)
	}
}

func TestRemoteTagsReloadAndRefreshReadNoTags(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	log := gitLog(t, true)
	h.keys("<C-l>")
	h.finishAllOps()
	h.command("branches")
	h.command("tags")
	if n := lsRemoteCalls(t, log); n != 0 {
		t.Errorf("%d ls-remote calls", n)
	}
	if got := h.remoteRowNames(); len(got) != 3 {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsATagOfTheRemoteWithoutItsCommitIsShownButNotFetched(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	commit := remoteOnlyTag(t, bares["origin"], "far")
	tagsBefore, objectsBefore := r.Git("tag"), objectList(r)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	ri := h.rowNamed("origin/far", false)
	if ri.hash != commit || ri.cells[1] != commit[:7] || ri.cells[2] != "" || ri.cells[3] != "" {
		t.Errorf("row %+v", ri)
	}
	h.moveTo(ri.id)
	h.keys("<CR>")
	h.wantTagNote(chrome.Warning, "The commit of origin/far is not in the repository. Fetch the tag with git first.")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Errorf("top is %s", h.top().name())
	}
	for _, key := range []string{"b", "s", "c"} {
		h.keys(key)
		h.wantTagNote(chrome.Warning, "The commit of origin/far is not in the repository. Fetch the tag with git first.")
	}
	if r.Git("tag") != tagsBefore || objectList(r) != objectsBefore {
		t.Error("the repository changed")
	}
	h.keys("y", "y")
	if got := h.copied(); len(got) != 1 || got[0] != "origin/far" {
		t.Errorf("copied %q", got)
	}
	h.keys("y", "h")
	if got := h.copied(); len(got) != 2 || got[1] != commit {
		t.Errorf("copied %q", got)
	}
}

func TestRemoteTagsACommitInTheRepositoryWorksForOpenMarkAndShow(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	ri := h.rowNamed("origin/v3", false)
	h.moveTo(ri.id)
	h.keys("b")
	if h.a.tables.mark.id != ri.id {
		t.Errorf("mark %+v", h.a.tables.mark)
	}
	h.keys("b")
	h.keys("s")
	if h.top().name() != "message" {
		t.Errorf("top is %s", h.top().name())
	}
	h.keys("<Esc>")
	h.keys("<CR>")
	if _, ok := h.top().(*diffScreen); !ok {
		t.Errorf("top is %s", h.top().name())
	}
}

func TestRemoteTagsOneRemoteFailsAndTheOthersShow(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	r.Git("remote", "set-url", "backup", filepath.Join(t.TempDir(), "gone.git"))
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.wantTagNoteStart(chrome.Warning, "Read the tags of origin. backup failed: ")
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"origin/v3", "origin/v1"}) {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsEveryRemoteFailsOpensTheOutput(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	gitLog(t, true)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	if h.a.msg.kind != chrome.Failure || !strings.HasPrefix(h.a.msg.text, "Read the tags: backup failed: fatal: boom. origin failed: fatal: boom") {
		t.Errorf("message %q (kind %d)", h.a.msg.text, h.a.msg.kind)
	}
	if h.top().name() != "output" {
		t.Errorf("top is %s", h.top().name())
	}
	h.keys("<Esc>")
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsARemoteWithNoURLIsAWarning(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	r.Git("config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.wantTagNote(chrome.Warning, "Read the tags of backup, origin. nourl failed: The remote nourl has no URL. g9t does not read its tags.")
	if h.top().name() != "tags" {
		t.Errorf("top is %s", h.top().name())
	}
}

func TestRemoteTagsAStopKeepsTheRowsThatWereRead(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.keys("f")
	h.finishOps()
	h.finishOps()
	if !h.opBusy() || h.message() != "Reading the tags of origin..." {
		t.Fatalf("busy %v, message %q", h.opBusy(), h.message())
	}
	h.keys("<C-c>", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "Reading the tags of origin: stopped. The rows that were read stay.")
	if h.opBusy() {
		t.Error("an action still runs")
	}
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"backup/v2"}) {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsAFailedFetchReadsNoTags(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	log := gitLog(t, false)
	h := tagPushAt(t, r)
	r.Git("remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	h.keys("f")
	h.finishAllOps()
	if h.a.msg.kind != chrome.Failure || !strings.HasPrefix(h.a.msg.text, "Fetch: ") {
		t.Errorf("message %q (kind %d)", h.a.msg.text, h.a.msg.kind)
	}
	h.keys("<Esc>")
	if n := lsRemoteCalls(t, log); n != 0 {
		t.Errorf("%d ls-remote calls", n)
	}
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsTitleShowsWhenTheTagsWereRead(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	want := "tags(6) · remote tags read " + tableClock.Format("15:04")
	if got := h.a.viewPath(); got != want {
		t.Errorf("title %q, want %q", got, want)
	}
}

func TestRemoteTagsASecondFRemovesATagThatTheRemoteDeleted(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	r.Git("--git-dir", bares["origin"], "tag", "-d", "v3")
	h.readRemoteTags()
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"backup/v2", "origin/v1"}) {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsAPushAddsTheRowWithNoRead(t *testing.T) {
	r, _ := tagPushRepo(t, "origin")
	log := gitLog(t, true)
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	h.wantTagNote(chrome.Info, "Pushed tag v1 to origin")
	ri := h.rowNamed("origin/v1", false)
	if ri.hash != rev(r, "v1^{commit}") {
		t.Errorf("hash %q", ri.hash)
	}
	if n := lsRemoteCalls(t, log); n != 0 {
		t.Errorf("%d ls-remote calls", n)
	}
	if strings.Contains(h.a.viewPath(), "remote tags read") {
		t.Errorf("title %q", h.a.viewPath())
	}
}

func TestRemoteTagsAForcePushAddsTheRowOfAMovedTag(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	r.Git("tag", "-f", "v1", "HEAD")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	if ri := h.rowNamed("origin/v1", false); ri.hash != rev(r, "HEAD") {
		t.Errorf("hash %q, want %q", ri.hash, rev(r, "HEAD"))
	}
}

func TestRemoteTagsTheReadOfAForcePushUpdatesTheRows(t *testing.T) {
	r, bares := tagPushRepo(t, "origin", "backup")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["backup"], "v3")
	log := gitLog(t, false)
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>", "<CR>")
	h.finishOps()
	h.keys("<Esc>")
	if n := lsRemoteCalls(t, log); n != 1 {
		t.Fatalf("%d ls-remote calls", n)
	}
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"origin/v1"}) {
		t.Errorf("rows %v", got)
	}
	if want := "tags(4) · remote tags read " + tableClock.Format("15:04") + ", not backup"; h.a.viewPath() != want {
		t.Errorf("title %q, want %q", h.a.viewPath(), want)
	}
}

func TestRemoteTagsRefusals(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	tagsBefore, remoteBefore := r.Git("tag"), r.Git("--git-dir", bares["origin"], "tag")
	h.moveTo(h.rowNamed("origin/v1", false).id)
	h.keys("<C-x>")
	h.wantTagNote(chrome.Warning, "origin/v1 is a tag of a remote. g9t does not change it.")
	h.wantNoTagDialog()
	for _, key := range []string{"P", "<C-p>"} {
		h.keys(key)
		h.wantTagNote(chrome.Warning, localOnlyText)
		h.wantNoTagDialog()
		if h.opBusy() {
			t.Fatalf("%s starts an action", key)
		}
	}
	h.moveTo(h.rowNamed("v1", true).id)
	h.keys("V")
	for h.cursorID() != h.rowNamed("origin/v3", false).id {
		h.keys("j")
	}
	for _, key := range []string{"<C-x>", "P", "<C-p>"} {
		h.keys(key)
		if h.a.msg.kind != chrome.Warning || (h.a.msg.text != localOnlyText && !strings.HasSuffix(h.a.msg.text, "is a tag of a remote. g9t does not change it.")) {
			t.Errorf("%s: message %q", key, h.a.msg.text)
		}
		h.wantNoTagDialog()
	}
	if r.Git("tag") != tagsBefore || r.Git("--git-dir", bares["origin"], "tag") != remoteBefore || h.opBusy() {
		t.Error("something changed")
	}
}

func TestRemoteTagsAddTagStillWorksOnARemoteRow(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.moveTo(h.rowNamed("origin/v1", false).id)
	h.keys("a")
	if h.a.input == nil {
		t.Fatalf("no prompt:\n%s", h.screen())
	}
}

func TestRemoteTagsALocalTagWithASlashIsNotARemoteRow(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	r.Git("tag", "origin/1.0.0", "v3")
	r.Git("--git-dir", bares["origin"], "update-ref", "refs/tags/1.0.0", rev(r, "v1^{commit}"))
	h := tagPushAt(t, r)
	h.readRemoteTags()
	local, remote := h.rowNamed("origin/1.0.0", true), h.rowNamed("origin/1.0.0", false)
	if local.id == remote.id || local.hash == remote.hash {
		t.Fatalf("local %+v, remote %+v", local, remote)
	}

	h.moveTo(remote.id)
	h.keys("<C-x>")
	h.wantTagNote(chrome.Warning, "origin/1.0.0 is a tag of a remote. g9t does not change it.")
	h.keys("P")
	h.wantTagNote(chrome.Warning, localOnlyText)
	h.keys("<CR>")
	d := h.diff()
	if d.pair.Base.Ref != rev(r, "v1^{commit}") {
		t.Errorf("remote row opens %+v", d.pair)
	}
	h.keys("<Esc>")

	h.moveTo(local.id)
	h.keys("<CR>")
	if d := h.diff(); d.pair.Base.Ref != "refs/tags/origin/1.0.0" {
		t.Errorf("local row opens %+v", d.pair)
	}
	h.keys("<Esc>")

	h.moveTo(local.id)
	h.keys("P", "<CR>")
	h.wantTagDialog("Push tag origin/1.0.0 to origin?", "URL: "+bares["origin"], "origin/1.0.0  "+shortOf(r, "v3"), tagHardText)
	h.keys("n")

	before := strings.Fields(r.Git("tag"))
	h.keys("<C-x>")
	h.keys("y")
	h.finishOps()
	if got := strings.Fields(r.Git("tag")); slices.Contains(got, "origin/1.0.0") || len(got) != len(before)-1 {
		t.Errorf("tags %v, before %v", got, before)
	}
	if got := bareTagNames(r, bares["origin"]); !slices.Contains(got, "1.0.0") {
		t.Errorf("remote tags %v", got)
	}
	if h.rowNamed("origin/1.0.0", false).hash != rev(r, "v1^{commit}") {
		t.Error("the remote row changed")
	}
}

func TestRemoteTagsFilterAndOrder(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	remoteOnlyTag(t, bares["origin"], "far")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	var names []string
	for _, ri := range h.table().rows {
		names = append(names, ri.name)
	}
	want := []string{"v1", "v3", "v2", "origin/v3", "backup/v2", "origin/v1", "origin/far"}
	if !slices.Equal(names, want) {
		t.Errorf("order %v, want %v", names, want)
	}
	h.table().tb.SetFilter("backup/")
	h.has("backup/v2")
	h.hasNot("origin/v1", " v3 ")
	h.table().tb.SetFilter("origin/")
	h.has("origin/v1", "origin/far")
	h.hasNot("backup/v2")
	h.table().tb.SetFilter("")
	h.moveTo(h.rowNamed("origin/v1", false).id)
	h.keys("V", "j")
	if got := len(h.table().selectedInfos()); got != 2 {
		t.Errorf("%d rows selected", got)
	}
}

func TestRemoteTagsFocusAfterLoadAndTheCursorKeepTheKind(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	id := h.rowNamed("origin/v3", false).id
	h.moveTo(id)
	h.keys("<C-l>")
	h.finishAllOps()
	if h.cursorID() != id {
		t.Errorf("cursor %q, want %q", h.cursorID(), id)
	}
	h.moveTo(h.rowNamed("v3", true).id)
	h.keys("a")
	h.typeText("v4")
	h.keys("<CR>")
	h.keys("<C-s>")
	h.finishAllOps()
	if h.cursorID() != "refs/tags/v4" {
		t.Errorf("cursor %q", h.cursorID())
	}
}

func TestRemoteTagsARemovedRemoteLeavesAtTheNextLoad(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	r.Git("remote", "remove", "backup")
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"origin/v3", "origin/v1"}) {
		t.Errorf("rows %v", got)
	}
	r.Git("remote", "rename", "origin", "main2")
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsHostileNamesAreAbsentAndCounted(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 2} {
		r, bares := twoRemotesRepo(t)
		for i := range n {
			r.Git("--git-dir", bares["origin"], "update-ref", "refs/tags/bad\u009b"+string(rune('a'+i)), rev(r, "v1^{commit}"))
		}
		h := tagPushAt(t, r)
		h.readRemoteTags()
		for _, name := range h.remoteRowNames() {
			if strings.Contains(name, "bad") {
				t.Errorf("row %q", name)
			}
		}
		want := "Read the tags of backup, origin. The read ignored 1 tag name."
		if n > 1 {
			want = "Read the tags of backup, origin. The read ignored 2 tag names."
		}
		if !strings.HasSuffix(h.a.msg.text, want) || h.a.msg.kind != chrome.Info {
			t.Errorf("message %q (kind %d), want the end %q", h.a.msg.text, h.a.msg.kind, want)
		}
	}
}

func TestRemoteTagsFastKeysOnARemoteRowDeleteNothing(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.moveTo(h.rowNamed("origin/v1", false).id)
	tagsBefore, remoteBefore := r.Git("tag"), r.Git("--git-dir", bares["origin"], "tag")
	h.keysAtOnce("f", "<C-x>", "y")
	h.finishAllOps()
	h.keysAtOnce("<C-x>", "y")
	h.finishAllOps()
	if r.Git("tag") != tagsBefore || r.Git("--git-dir", bares["origin"], "tag") != remoteBefore {
		t.Error("a tag was deleted")
	}
}

func TestRemoteTagsRawGitVariablesOfARemoteRow(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.moveTo(h.rowNamed("origin/v3", false).id)
	got := map[string]string{}
	h.table().rawVars(true, func(k, v string) { got[k] = v })
	if got["HASH"] != rev(r, "v3") {
		t.Errorf("vars %v", got)
	}
}

func TestRemoteTagsAPushThatFindsTheTagThereAddsTheRow(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	h.wantTagNote(chrome.Info, "origin already has the tag v1")
	if ri := h.rowNamed("origin/v1", false); ri.hash != rev(r, "v1^{commit}") {
		t.Errorf("hash %q", ri.hash)
	}
}

func TestRemoteTagsARefusedPushAddsNoRow(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	r.Git("tag", "-f", "v1", "HEAD")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("message %q (kind %d)", h.a.msg.text, h.a.msg.kind)
	}
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows %v", got)
	}
}

func otherBare(t *testing.T) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "other.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return bare
}

func TestRemoteTagsARenamedAndAddedRemoteDoesNotShowTheOldRows(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.command("branches")
	r.Git("remote", "rename", "origin", "o2")
	r.Git("remote", "add", "origin", otherBare(t))
	h.command("tags")
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"backup/v2"}) {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsAChangedFetchURLDropsTheRows(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	r.Git("remote", "set-url", "origin", otherBare(t))
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"backup/v2"}) {
		t.Errorf("rows %v", got)
	}
}

func TestRemoteTagsAPushRowKeepsTheFetchURL(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); !slices.Equal(got, []string{"origin/v1"}) {
		t.Errorf("rows %v", got)
	}
	r.Git("remote", "set-url", "origin", otherBare(t))
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows %v (%s)", got, bares["origin"])
	}
}

func TestRemoteTagsCursorGoesToTheNearestRemoteRow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, on string
		drop     map[string][]string
		want     string
	}{
		{"next", "backup/v2", map[string][]string{"backup": {"v2"}}, "origin/v1"},
		{"previous", "origin/v1", map[string][]string{"origin": {"v1"}}, "backup/v2"},
		{"none left", "backup/v2", map[string][]string{"backup": {"v2"}, "origin": {"v1", "v3"}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, bares := twoRemotesRepo(t)
			h := tagPushAt(t, r)
			h.readRemoteTags()
			h.moveTo(h.rowNamed(c.on, false).id)
			for remote, names := range c.drop {
				for _, n := range names {
					r.Git("--git-dir", bares[remote], "tag", "-d", n)
				}
			}
			h.readRemoteTags()
			want := h.table().rows[0].id
			if c.want != "" {
				want = h.rowNamed(c.want, false).id
			}
			if got := h.cursorID(); got != want {
				t.Errorf("cursor %q, want %q", got, want)
			}
		})
	}
}

func TestRemoteTagsAtMostTheLimitRowsForEachRemote(t *testing.T) {
	old := remoteTagRowsLimit
	remoteTagRowsLimit = 2
	t.Cleanup(func() { remoteTagRowsLimit = old })
	r, bares := tagPushRepo(t, "origin")
	for _, n := range []string{"v1", "v2", "v3"} {
		sendTag(r, bares["origin"], n)
	}
	h := tagPushAt(t, r)
	h.readRemoteTags()
	if got := h.remoteRowNames(); len(got) != 2 {
		t.Errorf("rows %v", got)
	}
	h.wantTagNote(chrome.Info, "Read the tags of origin. origin: more than 2 tags, the table shows 2.")
}

func TestRemoteTagsARemoteNameWithAControlCharacterIsCleaned(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	bad := "x\u009by"
	r.Git("remote", "add", bad, otherBare(t))
	h := tagPushAt(t, r)
	h.keys("f")
	h.finishOps()
	h.finishOps()
	h.finishOps()
	if m := h.message(); !strings.Contains(m, "Reading the tags of x?y") || strings.ContainsRune(m, '\u009b') || strings.ContainsRune(h.a.op.op.label, '\u009b') {
		t.Errorf("message %q, label %q", m, h.a.op.op.label)
	}
	h.finishAllOps()
	if strings.ContainsRune(h.a.msg.text, '\u009b') {
		t.Errorf("message %q", h.a.msg.text)
	}
}

func TestRemoteTagsTitleShowsTheDateWhenTheReadIsNotOfToday(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.a.now = func() time.Time { return tableClock.Add(24 * time.Hour) }
	if want := "tags(6) · remote tags read " + tableClock.Format("2006-01-02 15:04"); h.a.viewPath() != want {
		t.Errorf("title %q, want %q", h.a.viewPath(), want)
	}
}

func TestRemoteTagsTitleNamesTheRemotesWithNoRead(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin", "backup", "third")
	sendTag(r, bares["origin"], "v1")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>", "<CR>")
	h.finishOps()
	h.keys("<Esc>")
	if want := "tags(4) · remote tags read " + tableClock.Format("15:04") + ", not backup, third"; h.a.viewPath() != want {
		t.Errorf("title %q, want %q", h.a.viewPath(), want)
	}
}

func TestRemoteTagsTwoRepositoriesKeepTheirOwnRows(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	b, _ := twoRemotesRepo(t)
	b.Git("tag", "only-b")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.command("cd " + rootOf(t, b.Dir))
	h.command("tags")
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows of the other repository: %v", got)
	}
	h.command("cd " + rootOf(t, r.Dir))
	h.command("tags")
	if got := h.remoteRowNames(); len(got) != 3 {
		t.Errorf("rows after the return: %v", got)
	}
}

func TestRemoteTagsTheTableLoadNeverFetchesAMissingObject(t *testing.T) {
	r, bares := twoRemotesRepo(t)
	remoteOnlyTag(t, bares["origin"], "far")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log.env")
	script := "#!/bin/sh\nif [ \"$1\" = log ]; then echo \"lazy=$GIT_NO_LAZY_FETCH\" >> " + log + "; fi\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	before := objectList(r)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.keys("<C-l>")
	h.finishAllOps()
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "lazy=1") {
		t.Errorf("log %q", b)
	}
	if objectList(r) != before {
		t.Error("an object came")
	}
}

func TestRemoteTagsThePreviewOfARowWithNoCommitShowsNothing(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	remoteOnlyTag(t, bares["origin"], "far")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.moveTo(h.rowNamed("origin/far", false).id)
	h.settle()
	before := h.loadCount(h.table().keyPrefix() + "preview")
	h.keys("j")
	h.settle()
	if n := h.loadCount(h.table().keyPrefix() + "preview"); n != before {
		t.Errorf("%d preview loads", n-before)
	}
	if strings.HasPrefix(h.a.msg.text, "Preview") {
		t.Errorf("message %q", h.a.msg.text)
	}
}

// gitScript puts a wrapper first on PATH. body runs before the real git and can exit.
func gitScript(t *testing.T, body string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\n" + body + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestRemoteTagsAFailedURLCheckKeepsTheRows(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	gitScript(t, `case " $* " in *" remote get-url "*) echo "fatal: boom" >&2; exit 1;; esac`)
	h.keys("<C-l>")
	h.finishAllOps()
	if got := h.remoteRowNames(); len(got) != 3 {
		t.Errorf("rows %v", got)
	}
}

func storeWithOrigin(t *testing.T, r *testutil.Repo) (*git.Repo, *remoteTagStore, string) {
	t.Helper()
	repo, err := git.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	url, err := repo.FetchURL(context.Background(), "origin")
	if err != nil {
		t.Fatal(err)
	}
	st := &remoteTagStore{sets: map[string]map[string]remoteTagSet{}}
	c := rev(r, "v1^{commit}")
	st.put(repo.Root(), "origin", []git.RemoteTag{{Name: "v1", Object: c, Commit: c}}, tableClock, url)
	return repo, st, url
}

func TestRemoteTagsACancelledLoadKeepsTheSets(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	repo, st, _ := storeWithOrigin(t, r)
	ctx, cancel := context.WithCancel(context.Background())
	old := fetchURLFor
	fetchURLFor = func(context.Context, *git.Repo, string) (string, error) { cancel(); return "", ctx.Err() }
	t.Cleanup(func() { fetchURLFor = old })
	var d tableData
	if err := readRemoteTagData(ctx, repo, st, &d); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
	if len(st.snapshot(repo.Root())) != 1 {
		t.Error("the set is gone")
	}
}

func TestRemoteTagsASetStoredDuringALoadSurvives(t *testing.T) {
	r, _ := twoRemotesRepo(t)
	repo, st, _ := storeWithOrigin(t, r)
	old := fetchURLFor
	fetchURLFor = func(context.Context, *git.Repo, string) (string, error) {
		c := rev(r, "v3")
		st.put(repo.Root(), "origin", []git.RemoteTag{{Name: "v3", Object: c, Commit: c}}, tableClock, "new-url")
		return "different", nil
	}
	t.Cleanup(func() { fetchURLFor = old })
	var d tableData
	if err := readRemoteTagData(context.Background(), repo, st, &d); err != nil {
		t.Fatal(err)
	}
	if got := st.snapshot(repo.Root())["origin"]; got.url != "new-url" {
		t.Errorf("set %+v", got)
	}
}

func TestRemoteTagsAStopAfterTheReadEndsTheFlow(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.keys("f")
	h.finishOps()
	msg := <-h.detachOp()
	h.keys("<C-c>", "y")
	h.send(msg)
	if h.opBusy() || len(h.ops) != 0 {
		t.Fatalf("the flow goes on: busy %v, ops %d, message %q", h.opBusy(), len(h.ops), h.message())
	}
	h.wantTagNote(chrome.Warning, "Reading the tags of backup: stopped. The rows that were read stay.")
}

func TestRemoteTagsAPushToADifferentURLAddsNoRow(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	pushOnly := otherBare(t)
	r.Git("remote", "set-url", "--push", "origin", pushOnly)
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.finishOps()
	h.keys("y")
	h.finishAllOps()
	h.wantTagNote(chrome.Info, "Pushed tag v1 to origin")
	if got := bareTag(r, pushOnly, "v1"); got == "" {
		t.Error("the push URL has no tag")
	}
	if got := h.remoteRowNames(); len(got) != 0 {
		t.Errorf("rows %v (%s)", got, bares["origin"])
	}
}

func TestRemoteTagsTheYankMenuActsOnTheRowsItShowed(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.moveTo(h.rowNamed("origin/v1", false).id)
	h.keys("y")
	url, err := h.a.repo.FetchURL(context.Background(), "origin")
	if err != nil {
		t.Fatal(err)
	}
	c := rev(r, "v3")
	h.a.tagStore().put(h.a.repo.Root(), "origin", []git.RemoteTag{{Name: "v3", Object: c, Commit: c}}, tableClock, url)
	h.run(h.a.refreshAll(refreshRefs))
	h.keys("y")
	if got := h.copied(); len(got) != 1 || got[0] != "origin/v1" {
		t.Errorf("copied %q", got)
	}
}

func TestRemoteTagsAReloadAsksGitForTheCommitsOnlyOnce(t *testing.T) {
	r, bares := twoRemotesRepo(t)
	remoteOnlyTag(t, bares["origin"], "far")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	gitScript(t, `if [ "$1" = log ]; then echo "$@" | grep -q -- --ignore-missing && echo x >> `+log+`; fi`)
	calls := func() int { b, _ := os.ReadFile(log); return len(strings.Fields(string(b))) }
	for range 2 {
		h.run(h.a.refreshAll(refreshRefs))
	}
	if n := calls(); n != 0 {
		t.Errorf("%d git log calls on a plain reload", n)
	}
	h.keys("<C-l>")
	h.finishAllOps()
	if n := calls(); n != 1 {
		t.Errorf("%d git log calls after the manual refresh, want 1 for the absent commit", n)
	}
	h.readRemoteTags()
	if n := calls(); n < 2 {
		t.Errorf("%d git log calls after a fetch, want one more at least", n)
	}
}

func TestRemoteTagsAStopReportsTheFailuresOfTheRemotesThatWereRead(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	r.Git("remote", "set-url", "backup", filepath.Join(t.TempDir(), "gone.git"))
	h := tagPushAt(t, r)
	h.keys("f")
	h.finishOps()
	h.finishOps()
	h.keys("<C-c>", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "Reading the tags of origin: stopped. backup failed.")
}

func TestRemoteTagsTheFetchSummaryJoinsTheResultWhenItFits(t *testing.T) {
	t.Parallel()
	for _, width := range []int{200, 50} {
		r, bares := tagPushRepo(t, "origin")
		other := testutil.NewRepo(t)
		other.Git("remote", "add", "o", bares["origin"])
		other.Git("fetch", "-q", "o")
		other.Git("checkout", "-q", "-b", "work", "o/main")
		other.Write("n.txt", "n\n")
		other.Commit("newer")
		other.Git("push", "-q", "o", "work:main")
		h := newTableHarness(t, r, width, 40)
		h.command("tags")
		h.readRemoteTags()
		m := h.a.msg.text
		if joined := strings.HasPrefix(m, "Fetched: "); joined != (width == 200) || !strings.Contains(m, "Read the tags of origin") {
			t.Errorf("width %d: message %q", width, m)
		}
	}
}

func TestRemoteTagsTheForceReadSaysWhenItCutsAtTheCap(t *testing.T) {
	old := remoteTagRowsLimit
	remoteTagRowsLimit = 1
	t.Cleanup(func() { remoteTagRowsLimit = old })
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["origin"], "v2")
	r.Git("tag", "-f", "v1", "HEAD")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	if got := strings.Join(h.tagDialogOf(), "|"); !strings.Contains(got, "origin: more than 1 tags, the table shows 1.") {
		t.Errorf("dialog %q", got)
	}
}

func TestRemoteTagsASelectionOfVanishedRowsIsCleared(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.moveTo(h.rowNamed("origin/v3", false).id)
	h.keys("V", "j")
	r.Git("--git-dir", bares["origin"], "tag", "-d", "v1")
	r.Git("--git-dir", bares["origin"], "tag", "-d", "v3")
	r.Git("--git-dir", bares["backup"], "tag", "-d", "v2")
	h.readRemoteTags()
	if h.table().tb.HasSelection() || h.cursorID() != h.table().rows[0].id {
		t.Errorf("selection %v, cursor %q", h.table().tb.HasSelection(), h.cursorID())
	}
}

func TestRemoteTagsTheCursorUnderAFilterGoesToAVisibleRow(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.table().tb.SetFilter("v2")
	h.moveTo(h.rowNamed("backup/v2", false).id)
	r.Git("--git-dir", bares["backup"], "tag", "-d", "v2")
	h.readRemoteTags()
	if got := h.cursorID(); got != "refs/tags/v2" {
		t.Errorf("cursor %q", got)
	}
	h.keys("<C-x>")
	h.has("Delete the tag?")
}

func TestRemoteTagsAGoneCommitIsCheckedBeforeAnAction(t *testing.T) {
	r, bares := twoRemotesRepo(t)
	r.Git("checkout", "-q", "-b", "tmp")
	r.Write("gone.txt", "gone\n")
	r.Commit("gone commit")
	r.Git("tag", "gone")
	sendTag(r, bares["origin"], "gone")
	r.Git("checkout", "-q", "main")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	if ri := h.rowNamed("origin/gone", false); ri.cells[3] != "gone commit" {
		t.Fatalf("row %+v", ri)
	}
	r.Git("tag", "-d", "gone")
	r.Git("branch", "-D", "tmp")
	r.Git("reflog", "expire", "--expire=now", "--all")
	r.Git("gc", "-q", "--prune=now")
	h.moveTo(h.rowNamed("origin/gone", false).id)
	h.keys("s")
	h.wantTagNote(chrome.Warning, "The commit of origin/gone is not in the repository. Fetch the tag with git first.")
	h.keys("<C-l>")
	h.finishAllOps()
	if ri := h.rowNamed("origin/gone", false); ri.cells[3] != "" || !ri.missing {
		t.Errorf("row after the refresh %+v", ri)
	}
	h.readRemoteTags()
	if ri := h.rowNamed("origin/gone", false); ri.cells[3] != "" {
		t.Errorf("row after f %+v", ri)
	}
}

func TestRemoteTagsACommitThatArrivesOutsideG9tOpensWithNoRefusal(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	remoteOnlyTag(t, bares["origin"], "far")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	r.Git("fetch", "-q", "origin", "refs/tags/far:refs/tags/far")
	h.moveTo(h.rowNamed("origin/far", false).id)
	h.keys("<CR>")
	if h.message() == missingCommitText("origin/far") {
		t.Errorf("refused: %q", h.message())
	}
	if ri := h.rowNamed("origin/far", false); ri.missing {
		t.Error("the row still says that the commit is missing")
	}
}

func TestRemoteTagsAWriteInG9tShowsTheDataOfACommitThatArrived(t *testing.T) {
	t.Parallel()
	r, bares := twoRemotesRepo(t)
	remoteOnlyTag(t, bares["origin"], "far")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	r.Git("fetch", "-q", "origin", "refs/tags/far:refs/tags/far")
	h.keys("a")
	h.typeText("zz")
	h.keys("<CR>")
	h.keys("<C-s>")
	h.finishAllOps()
	if ri := h.rowNamed("origin/far", false); ri.cells[3] == "" {
		t.Errorf("row %+v", ri)
	}
}

func TestRemoteTagsTheCursorUnderAFilterGoesToTheFirstVisibleRow(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	r.Git("tag", "v2b", "v2^{commit}")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["origin"], "v2")
	sendTag(r, bares["origin"], "v2b")
	h := tagPushAt(t, r)
	h.readRemoteTags()
	h.table().tb.SetFilter("v2")
	h.moveTo(h.rowNamed("origin/v2", false).id)
	r.Git("--git-dir", bares["origin"], "tag", "-d", "v2")
	r.Git("--git-dir", bares["origin"], "tag", "-d", "v2b")
	h.readRemoteTags()
	if want := h.table().tb.VisibleIDs()[0]; h.cursorID() != want {
		t.Errorf("cursor %q, want %q", h.cursorID(), want)
	}
}

func TestRemoteTagsAStopAfterTheLastReadIsASuccess(t *testing.T) {
	t.Parallel()
	r, _ := twoRemotesRepo(t)
	h := tagPushAt(t, r)
	h.keys("f")
	h.finishOps()
	h.finishOps()
	msg := <-h.detachOp()
	h.keys("<C-c>", "y")
	h.send(msg)
	h.wantTagNote(chrome.Info, "Read the tags of backup, origin")
}

func TestRemoteTagsAStopKeepsTheNotesOfTheRemotesThatWereRead(t *testing.T) {
	old := remoteTagRowsLimit
	remoteTagRowsLimit = 1
	t.Cleanup(func() { remoteTagRowsLimit = old })
	r, bares := twoRemotesRepo(t)
	sendTag(r, bares["backup"], "v1")
	h := tagPushAt(t, r)
	h.keys("f")
	h.finishOps()
	h.finishOps()
	h.keys("<C-c>", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "Reading the tags of origin: stopped. The rows that were read stay. backup: more than 1 tags, the table shows 1.")
}
