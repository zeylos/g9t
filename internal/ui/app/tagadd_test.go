package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/theme"
)

// addTagRepo has the lightweight tag v1, the annotated tag v2 and the branch feature. v2 and feature are on HEAD.
func addTagRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := plainRepo(t)
	r.Git("tag", "v1")
	r.Write("b.txt", "two\n")
	r.Commit("second")
	r.Git("tag", "-a", "v2", "-m", "release two")
	r.Git("branch", "feature")
	return r
}

func tagsAt(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	h := newTableHarness(t, r, 120, 40)
	h.command("tags")
	return h
}

func tagRefsOf(r *testutil.Repo) string {
	return r.Git("for-each-ref", "--format=%(refname) %(objecttype) %(objectname)", "refs/tags")
}

func tagPrompt(h *harness) *tagAddState {
	h.t.Helper()
	s, ok := h.a.input.(*tagAddState)
	if !ok {
		h.t.Fatalf("input %T, want the tag prompt", h.a.input)
	}
	return s
}

func wantTagPrompt(t *testing.T, h *harness, value string) {
	t.Helper()
	if got := tagPrompt(h).in.Value(); got != value {
		t.Errorf("prompt %q, want %q", got, value)
	}
}

func tagBox(h *harness) *textBoxState {
	h.t.Helper()
	tb, ok := h.a.input.(*textBoxState)
	if !ok {
		h.t.Fatalf("input %T, want the text box", h.a.input)
	}
	return tb
}

func tagCursor(h *harness) string {
	h.t.Helper()
	return h.cursorID()
}

func wantNoTagWrite(t *testing.T, h *harness, r *testutil.Repo, before string) {
	t.Helper()
	h.noOp()
	if got := tagRefsOf(r); got != before {
		t.Errorf("the tags changed:\n%s\nwant\n%s", got, before)
	}
}

func TestAddTagOpensThePromptOnlyInTheTagsTable(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	h.keys("a")
	wantTagPrompt(t, h, "")
	h.has("Tag name:")
	h.keys("<Esc>")

	h.keys("<Tab>")
	h.keys("a")
	if h.a.input != nil {
		t.Errorf("input %T with the focus in the file tree", h.a.input)
	}
	h.keys("<Tab>")

	for _, kind := range []string{"branches", "commits", "stash", "remotes", "diff"} {
		other := newTableHarness(t, r, 120, 40)
		other.command(kind)
		other.keys("a")
		if _, ok := other.a.input.(*tagAddState); ok {
			t.Errorf("a opens the tag prompt in %s", kind)
		}
		other.noOp()
	}
	first := newTableHarness(t, r, 120, 40)
	first.keys("a")
	if _, ok := first.a.input.(*tagAddState); ok {
		t.Error("a opens the tag prompt in the first view")
	}
}

func TestAddTagLightweightFlow(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	short := shortOf(r, "HEAD")
	head := rev(r, "HEAD")
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	tagBox(h)
	h.has("Tag v3 on " + short + ": message, or empty for a lightweight tag")
	h.keys("<C-s>")
	h.finishAllOps()
	if h.a.input != nil {
		t.Fatalf("input %T", h.a.input)
	}
	if got := r.Git("cat-file", "-t", "refs/tags/v3"); got != "commit" {
		t.Errorf("type %q", got)
	}
	if got := rev(r, "refs/tags/v3"); got != head {
		t.Errorf("tag at %s, want %s", got, head)
	}
	h.wantExactMessage("Added tag v3 on " + short)
	if got := tagCursor(h); got != "refs/tags/v3" {
		t.Errorf("cursor on %q", got)
	}
}

func TestAddTagAnnotatedFlow(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	short := shortOf(r, "HEAD")
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("rel/3")
	h.keys("<CR>")
	h.typeText("Release three")
	h.keys("<CR>", "<CR>")
	h.typeText("# kept line")
	h.keys("<C-s>")
	h.finishAllOps()
	if got := r.Git("cat-file", "-t", "refs/tags/rel/3"); got != "tag" {
		t.Errorf("type %q", got)
	}
	if got := r.Git("tag", "-l", "--format=%(contents)", "rel/3"); got != "Release three\n\n# kept line" {
		t.Errorf("message %q", got)
	}
	if got := rev(r, "rel/3^{commit}"); got != rev(r, "HEAD") {
		t.Errorf("tag at %s", got)
	}
	h.wantExactMessage("Added tag rel/3 on " + short)
	if got := tagCursor(h); got != "refs/tags/rel/3" {
		t.Errorf("cursor on %q", got)
	}
}

func TestAddTagBlankMessageGivesALightweightTag(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.keys("<Space>", "<CR>", "<Space>")
	h.keys("<C-s>")
	h.finishAllOps()
	if got := r.Git("cat-file", "-t", "refs/tags/v3"); got != "commit" {
		t.Errorf("type %q", got)
	}
}

func TestAddTagRefusalsKeepThePrompt(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.keys("a")
	for _, c := range []struct{ name, msg string }{
		{"", "The tag name is empty."},
		{"   ", "The tag name is empty."},
		{"-x", `The tag name "-x" is not valid.`},
		{"--end-of-options", `The tag name "--end-of-options" is not valid.`},
		{"a b", `The tag name "a b" is not valid.`},
		{"a..b", `The tag name "a..b" is not valid.`},
		{"a:b", `The tag name "a:b" is not valid.`},
		{"x.lock", `The tag name "x.lock" is not valid.`},
		{"HEAD", `The tag name "HEAD" is not valid.`},
		{"v1", "The tag v1 already exists."},
		{"v2", "The tag v2 already exists."},
	} {
		h.keys("<C-u>")
		h.typeText(c.name)
		h.keys("<CR>")
		h.wantExactMessage(c.msg)
		wantTagPrompt(t, h, c.name)
	}
	wantNoTagWrite(t, h, r, before)
}

func TestAddTagBranchNameIsAllowed(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("feature")
	h.keys("<CR>", "<C-s>")
	h.finishAllOps()
	if got := rev(r, "refs/tags/feature"); got != rev(r, "HEAD") {
		t.Errorf("tag at %s", got)
	}
}

func TestAddTagWhileAGitCommandRuns(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.startOp(okOp("Push"))
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.wantExactMessage("A git command runs")
	wantTagPrompt(t, h, "v3")
	h.finishAllOps()
	h.keys("<CR>")
	tagBox(h)
	h.startOp(okOp("Push"))
	h.keys("<C-s>")
	h.wantExactMessage("A git command runs")
	tagBox(h)
	h.finishAllOps()
	if got := tagRefsOf(r); got != before {
		t.Errorf("the tags changed:\n%s", got)
	}
	h.keys("<C-s>")
	h.finishAllOps()
	if got := r.Git("cat-file", "-t", "refs/tags/v3"); got != "commit" {
		t.Errorf("type %q", got)
	}
}

func TestAddTagEscWritesNothing(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	before := tagRefsOf(r)
	h := tagsAt(t, r)

	h.keys("a")
	h.typeText("v3")
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Errorf("input %T after Esc in the prompt", h.a.input)
	}

	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Errorf("input %T after Esc in an empty box", h.a.input)
	}

	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.typeText("some text")
	h.keys("<Esc>")
	h.has("Close the text box?", "The text is not saved.")
	h.keys("n")
	tagBox(h)
	h.keys("<Esc>")
	h.keys("y")
	if h.a.input != nil {
		t.Errorf("input %T after the close question", h.a.input)
	}
	wantNoTagWrite(t, h, r, before)

	h.keys("a")
	wantTagPrompt(t, h, "")
}

func TestAddTagLegendAndKeysView(t *testing.T) {
	t.Parallel()
	h := tagsAt(t, addTagRepo(t))
	h.legendHas("<a> add", "<C-x> delete")
	h.keys("?")
	rows := allKeys(keysView(t, h))
	if !hasRow(rows, "a", "add", ":tags") {
		t.Error("no row a add of :tags")
	}
	for _, where := range []string{":branches", ":commits", ":stash"} {
		if hasRow(rows, "a", "add", where) {
			t.Errorf("a add in %s", where)
		}
	}
}

func TestAddTagKeysTypedAtOnce(t *testing.T) {
	t.Parallel()
	for _, hold := range []string{"nothing", "load", "op"} {
		for _, message := range []string{"", "fast message"} {
			t.Run(fmt.Sprintf("%s message=%q", hold, message), func(t *testing.T) {
				t.Parallel()
				r := addTagRepo(t)
				var h *harness
				var cmd tea.Cmd
				if hold == "load" {
					h = newTableHarness(t, r, 120, 40)
					h.keys(":")
					h.typeText("tags")
					cmd = h.hold(keyMsg("<CR>"))
				} else {
					h = tagsAt(t, r)
				}
				if hold == "op" {
					h.startOp(okOp("Push"))
				}
				h.keysAtOnce("a")
				for _, c := range "fast-1" {
					h.keysAtOnce(string(c))
				}
				h.keysAtOnce("<CR>")
				switch hold {
				case "load":
					h.wantExactMessage("The view is loading.")
					h.run(cmd)
				case "op":
					h.wantExactMessage("A git command runs")
					h.finishAllOps()
				}
				if hold != "nothing" {
					wantTagPrompt(t, h, "fast-1")
					h.keysAtOnce("<CR>")
				}
				for _, c := range message {
					h.keysAtOnce(string(c))
				}
				h.keysAtOnce("<C-s>")
				h.finishAllOps()
				want := "refs/tags/fast-1 commit " + rev(r, "HEAD")
				if message != "" {
					want = "refs/tags/fast-1 tag "
				}
				got := r.Git("for-each-ref", "--format=%(refname) %(objecttype) %(objectname)", "refs/tags/fast-1")
				if !strings.HasPrefix(got, want) {
					t.Errorf("tag %q, want %q", got, want)
				}
				if message != "" {
					if c := r.Git("tag", "-l", "--format=%(contents)", "fast-1"); c != message {
						t.Errorf("message %q, want %q", c, message)
					}
				}
				if all := tagRefsOf(r); strings.Count(all, "\n") != 2 {
					t.Errorf("tags:\n%s", all)
				}
			})
		}
	}
}

func TestAddTagTypedTextGoesToThePromptWhileBusy(t *testing.T) {
	t.Parallel()
	for _, hold := range []string{"load", "op"} {
		for _, fast := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s fast=%v", hold, fast), func(t *testing.T) {
				t.Parallel()
				r := addTagRepo(t)
				before := tagRefsOf(r)
				var h *harness
				var cmd tea.Cmd
				if hold == "load" {
					h = newTableHarness(t, r, 120, 40)
					h.keys(":")
					h.typeText("tags")
					cmd = h.hold(keyMsg("<CR>"))
				} else {
					h = tagsAt(t, r)
					h.startOp(okOp("Push"))
				}
				history := len(h.a.history)
				send := h.keys
				if fast {
					send = h.keysAtOnce
				}
				send("a")
				for _, c := range "jjb<C-x>x" {
					send(string(c))
				}
				if len(h.a.history) != history || strings.Contains(h.message(), "Unknown") {
					t.Errorf("history %q, message %q", h.a.history, h.message())
				}
				if _, ok := h.a.input.(*tagAddState); !ok {
					t.Fatalf("input %T", h.a.input)
				}
				if cmd != nil {
					h.run(cmd)
				}
				h.finishAllOps()
				if got := tagRefsOf(r); got != before {
					t.Errorf("the tags changed:\n%s", got)
				}
				if _, ok := h.a.input.(*tagAddState); !ok {
					t.Errorf("input %T", h.a.input)
				}
			})
		}
	}
}

func TestAddTagPasteWithANewlineCreatesNoTag(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.keys("a")
	h.send(tea.PasteMsg{Content: "v3\nv4\r\n"})
	h.keys("<CR>")
	if _, ok := h.a.input.(*tagAddState); !ok {
		t.Fatalf("input %T", h.a.input)
	}
	if !strings.Contains(h.message(), "is not valid") {
		t.Errorf("message %q", h.message())
	}
	wantNoTagWrite(t, h, r, before)
}

func TestAddTagPasteIntoTheBoxDoesNotSave(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.send(tea.PasteMsg{Content: "line one\nline two\n"})
	tagBox(h)
	wantNoTagWrite(t, h, r, before)
	h.keys("<C-s>")
	h.finishAllOps()
	if got := r.Git("tag", "-l", "--format=%(contents)", "v3"); got != "line one\nline two" {
		t.Errorf("message %q", got)
	}
}

func TestAddTagStackChangeClosesThePromptAndTheBox(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	h.keys("a")
	tagPrompt(h)
	h.a.stackChanged()
	if h.a.input != nil {
		t.Errorf("input %T after the prompt", h.a.input)
	}
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	tagBox(h)
	h.a.stackChanged()
	if h.a.input != nil {
		t.Errorf("input %T after the box", h.a.input)
	}
	h.noOp()
}

func TestAddTagPromptTakesANewTheme(t *testing.T) {
	t.Parallel()
	h := tagsAt(t, addTagRepo(t))
	h.keys("a")
	h.typeText("abc")
	old := tagPrompt(h).in.View(40)
	th := theme.New("opencode", true, h.a.profile)
	if th == h.a.th {
		t.Fatal("the test needs another theme")
	}
	want := chrome.NewInput(th, "Tag name: ")
	want.SetValue("abc")
	if want.View(40) == old {
		t.Fatal("the two themes draw the prompt the same")
	}
	h.a.setTheme(th)
	if got := tagPrompt(h).in.View(40); got != want.View(40) {
		t.Errorf("the prompt keeps the old theme:\n%q\nwant\n%q", got, want.View(40))
	}
}

func TestAddTagHeadMovedAfterTheBoxOpened(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.typeText("text")
	r.Write("c.txt", "three\n")
	r.Commit("third")
	h.keys("<C-s>")
	h.finishAllOps()
	h.wantExactMessage("HEAD changed. Try again.")
	if h.a.input != nil || h.a.top().name() != "tags" {
		t.Errorf("input %T, top %q", h.a.input, h.a.top().name())
	}
	if got := tagRefsOf(r); got != before {
		t.Errorf("the tags changed:\n%s", got)
	}
}

func TestAddTagNameTakenAfterThePromptOnlyWarns(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("late")
	h.keys("<CR>")
	h.typeText("keep me")
	r.Git("tag", "late", "v1")
	h.keys("<C-s>")
	h.finishAllOps()
	h.wantExactMessage("The tag late already exists.")
	if tb := tagBox(h); tb.box.Value() != "keep me" || tb.saving {
		t.Errorf("box text %q, saving %v", tb.box.Value(), tb.saving)
	}
	if got := rev(r, "refs/tags/late"); got != rev(r, "v1") {
		t.Errorf("the tag moved to %s", got)
	}
	if h.a.top().name() != "tags" {
		t.Errorf("top %q", h.a.top().name())
	}
}

func TestAddTagNameThatClashesWithATagDirectoryShowsAFailure(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v1/x")
	h.keys("<CR>")
	h.typeText("keep me")
	h.keys("<C-s>")
	h.finishAllOps()
	if msg := h.message(); !strings.HasPrefix(msg, "Add tag: ") || !strings.Contains(msg, "refs/tags/v1/x") {
		t.Errorf("message %q", msg)
	}
	if tb := tagBox(h); tb.box.Value() != "keep me" || tb.saving {
		t.Errorf("box text %q, saving %v", tb.box.Value(), tb.saving)
	}
	if got := tagRefsOf(r); got != before {
		t.Errorf("the tags changed:\n%s", got)
	}
}

func TestAddTagWithNoCommitWarns(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	configRepo(t, r)
	h := newTableHarness(t, r, 120, 40)
	h.command("tags")
	h.keys("a")
	h.wantExactMessage("HEAD has no commit.")
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

func TestAddTagLightweightIgnoresForceSignAnnotated(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	r.Git("config", "tag.forceSignAnnotated", "true")
	r.Git("config", "gpg.program", "false")
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("light")
	h.keys("<CR>", "<C-s>")
	h.finishAllOps()
	h.keys("a")
	h.typeText("note")
	h.keys("<CR>")
	h.typeText("text")
	h.keys("<C-s>")
	h.finishAllOps()
	if got := r.Git("cat-file", "-t", "refs/tags/light"); got != "commit" {
		t.Errorf("light has type %q", got)
	}
	if _, err := r.GitErr("rev-parse", "--verify", "refs/tags/note"); err == nil {
		t.Error("the tag note exists after a failed signature")
	}
	h.wantExactMessage("The tag signature failed. Unlock the key in gpg-agent or ssh-agent, then try again.")
	if tb := tagBox(h); tb.box.Value() != "text" {
		t.Errorf("box text %q", tb.box.Value())
	}
}

func TestAddTagLongNameShortensInTheBoxTitle(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	h.keys("a")
	name := strings.Repeat("n", 90)
	h.typeText(name)
	h.keys("<CR>")
	if title := tagBox(h).box.View(); strings.Contains(title, name) {
		t.Error("the box title has the whole name")
	}
	h.has("Tag " + strings.Repeat("n", tagTitleMax-1))
}

func TestAddTagCursorTargetGoesWhenTheUserMoves(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	h.table().focusAfterLoad = "refs/tags/v9"
	h.keys("j")
	if h.table().focusAfterLoad != "" {
		t.Errorf("target %q stays", h.table().focusAfterLoad)
	}
}

func TestAddTagSigningOnWithAnEmptyMessageKeepsTheBox(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	r.Git("config", "tag.gpgSign", "true")
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>", "<C-s>")
	h.wantExactMessage("tag.gpgSign is set: a signed tag needs a message.")
	if tb := tagBox(h); tb.saving {
		t.Error("the box stays in the saving state")
	}
	wantNoTagWrite(t, h, r, before)
	h.keys("<Space>", "<C-s>")
	h.wantExactMessage("tag.gpgSign is set: a signed tag needs a message.")
	tagBox(h)
	wantNoTagWrite(t, h, r, before)
}

func TestAddTagSignatureFailureWarnsAndCreatesNoTag(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	r.Git("config", "tag.gpgSign", "true")
	r.Git("config", "gpg.program", "false")
	before := tagRefsOf(r)
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.typeText("text")
	h.keys("<C-s>")
	h.finishAllOps()
	h.wantExactMessage("The tag signature failed. Unlock the key in gpg-agent or ssh-agent, then try again.")
	if tb := tagBox(h); tb.box.Value() != "text" || tb.saving {
		t.Errorf("box text %q, saving %v", tb.box.Value(), tb.saving)
	}
	if got := tagRefsOf(r); got != before {
		t.Errorf("the tags changed:\n%s", got)
	}
}

func TestAddTagSignedFlow(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	home := t.TempDir()
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GNUPGHOME", home)
	t.Cleanup(func() { _ = exec.Command("gpgconf", "--kill", "gpg-agent").Run() })
	if out, err := exec.Command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", "", "--quick-gen-key", "t <t@example.invalid>", "default", "default", "never").CombinedOutput(); err != nil {
		t.Fatalf("gpg: %v: %s", err, out)
	}
	r := addTagRepo(t)
	r.Git("config", "tag.gpgSign", "true")
	r.Git("config", "user.signingkey", "t@example.invalid")
	h := tagsAt(t, r)
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.typeText("signed")
	h.keys("<C-s>")
	h.finishAllOps()
	if got := r.Git("cat-file", "tag", "refs/tags/v3"); !strings.Contains(got, "BEGIN PGP SIGNATURE") {
		t.Errorf("the tag is not signed:\n%s", got)
	}
	h.wantExactMessage("Added tag v3 on " + shortOf(r, "HEAD"))
}

func TestAddTagHeadMovedDropsTheKeptKeys(t *testing.T) {
	t.Parallel()
	r := addTagRepo(t)
	h := tagsAt(t, r)
	start := h.cursorIndex()
	h.keys("a")
	h.typeText("v3")
	h.keys("<CR>")
	h.typeText("text")
	r.Write("c.txt", "three\n")
	r.Commit("third")
	h.keys("<C-s>")
	if tb := tagBox(h); !tb.saving {
		t.Fatal("the box does not save")
	}
	h.keys("j", "j", "G")
	h.finishAllOps()
	if h.a.input != nil {
		t.Fatalf("input %T", h.a.input)
	}
	if got := h.cursorIndex(); got != start {
		t.Errorf("a kept key moved the cursor from %d to %d", start, got)
	}
	if !strings.Contains(h.message(), textTypedDropped) {
		t.Errorf("message %q", h.message())
	}
}
