package app

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge/forgetest"
)

// userState is what the open of a pull request must not change.
func (e *prEnv) userState() string {
	return strings.Join([]string{
		e.repo.Git("status", "--porcelain=v2", "--branch", "--untracked-files=all"),
		e.repo.Git("rev-parse", "HEAD"),
		e.repo.Git("for-each-ref", "refs/heads"),
		e.repo.Git("diff", "--cached", "--stat"),
		readFile(e.t, e.repo.Dir+"/a.txt"),
	}, "\n--\n")
}

func openedPR(t *testing.T, e *prEnv, h *harness) {
	t.Helper()
	h.command("pr")
	h.keys("<CR>")
	h.finishOps()
	if !strings.Contains(squash(h.screen()), "View: pr(2) > diff(") {
		t.Fatalf("no diff view:\n%s", h.screen())
	}
}

func TestPROpenDiff(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.repo.Write("a.txt", "one\nWORK\nthree\n")
	e.repo.Write("untracked.txt", "x\n")
	h := e.harness(140, 30)
	h.command("pr")
	before := e.userState()
	h.keys("<CR>")
	if got := h.message(); got != "Fetch #7..." {
		t.Errorf("progress = %q", got)
	}
	if len(h.ops) != 1 {
		t.Fatalf("ops = %d", len(h.ops))
	}
	h.finishOps()
	s := squash(h.screen())
	for _, want := range []string{
		"View: pr(2) > diff(2)", "Base: main", "Compare: #7 feat/login",
		"a.txt M", "b.txt A", "#7",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
	if strings.Contains(s, "c.txt") || strings.Contains(s, "WORK") {
		t.Errorf("the diff has files or lines of the target branch or the working tree:\n%s", h.screen())
	}
	if got := e.repo.Git("rev-parse", "refs/g9t/pr/origin/7"); got != e.head {
		t.Errorf("refs/g9t/pr/origin/7 = %s, want %s", got, e.head)
	}
	if got := e.repo.Git("rev-parse", "refs/remotes/origin/main"); got != e.base {
		t.Errorf("remote-tracking main = %s, want %s", got, e.base)
	}
	if after := e.userState(); after != before {
		t.Errorf("the user state changed:\n%s\n---- after ----\n%s", before, after)
	}
	d := h.diff()
	if d.rp.BaseRev != e.mbase || d.rp.CompareRev != e.head {
		t.Errorf("hashes: base %s compare %s, want merge base %s head %s", d.rp.BaseRev, d.rp.CompareRev, e.mbase, e.head)
	}
	if got := e.count(forgetest.Cmd("gh", "pr", "view")); got != 0 {
		t.Errorf("pr view called %d times with an unmoved head", got)
	}
}

func TestPROpenWhileFetching(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 30)
	h.command("pr")
	h.keys("<CR>")
	done := h.detachOp()
	h.keys("j")
	if !strings.Contains(squash(h.screen()), "Compare: #8 other") {
		t.Errorf("the table does not answer while the fetch runs:\n%s", h.screen())
	}
	h.send(<-done)
	if !strings.Contains(squash(h.screen()), "Compare: #7 feat/login") || !strings.Contains(squash(h.screen()), "pr(2) > diff(") {
		t.Errorf("the diff is not the one of the row that started the fetch:\n%s", h.screen())
	}
}

func TestPROpenHeadMoved(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(strings.Repeat("9", 40))
	h := e.harness(140, 30)
	openedPR(t, e, h)
	if got := e.count(forgetest.Cmd("gh", "pr", "view", "7")); got != 1 {
		t.Errorf("pr view called %d times, want 1", got)
	}
	if c := h.a.stackPR(); c == nil || c.headSHA != e.head {
		t.Errorf("context %+v", c)
	}
	if strings.Contains(h.message(), "rror") || strings.Contains(h.message(), "ailed") {
		t.Errorf("message = %q", h.message())
	}
}

func TestPROpenHeadMovedGetFails(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(e.ghList(strings.Repeat("9", 40))))
	e.fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.Fail(1, "gh: Bad Gateway (HTTP 502)"))
	e.fr.On(forgetest.Cmd("gh", "api", "graphql"), forgetest.Out(ghThreadsJSON(e.head)))
	h := e.harness(140, 30)
	openedPR(t, e, h)
	if c := h.a.stackPR(); c == nil || c.headSHA != e.head {
		t.Errorf("context %+v", c)
	}
}

func TestPROpenFetchFails(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(strings.ReplaceAll(e.ghList(e.head), `"number":7`, `"number":9`)))
	h := e.harness(140, 30)
	h.command("pr")
	before := e.userState()
	h.keys("<CR>")
	h.finishOps()
	if got := h.message(); got != "Fetch #9: The remote has no head for #9" {
		t.Errorf("message = %q", got)
	}
	if _, ok := h.top().(*prScreen); !ok || len(h.a.stack) != 1 {
		t.Errorf("a view opened: %d views, top %T", len(h.a.stack), h.top())
	}
	if e.userState() != before {
		t.Error("the user state changed")
	}
	if out := e.repo.Git("for-each-ref", "refs/g9t"); out != "" {
		t.Errorf("refs: %s", out)
	}
	if h.a.rv.target.Kind != "worktree" {
		t.Errorf("target = %+v", h.a.rv.target)
	}
}

func TestPROpenCommits(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 30)
	h.command("pr")
	h.keys("c")
	h.finishOps()
	s := squash(h.screen())
	if !strings.Contains(s, "View: pr(2) > commits(1) #7") || !strings.Contains(s, "Add login") {
		t.Fatalf("commit table:\n%s", h.screen())
	}
	if strings.Contains(s, "first") || strings.Contains(s, "Later") || strings.Contains(s, "seed") {
		t.Errorf("commits of the target branch in the table:\n%s", h.screen())
	}
	if got := h.a.rv.target; got.Kind != "pull_request" || got.Number != 7 {
		t.Errorf("target = %+v", got)
	}
	h.keys("<CR>")
	if !strings.Contains(squash(h.screen()), "pr(2) > commits(1) #7 > diff(") {
		t.Errorf("commit diff:\n%s", h.screen())
	}
	if h.a.rv.target.Number != 7 {
		t.Errorf("target after the commit diff = %+v", h.a.rv.target)
	}
	h.keys("<Esc>", "<Esc>")
	if h.a.rv.target.Kind != "worktree" {
		t.Errorf("target after the way back = %+v", h.a.rv.target)
	}
}

func TestPROpenGitLab(t *testing.T) {
	e := newPREnv(t, "https://gitlab.com/acme/tools/g9t.git")
	list := `[{"iid":7,"title":"Add login","state":"opened","updated_at":"2025-12-31T13:00:00Z","target_branch":"main","source_branch":"feat/login","author":{"username":"bob"},"draft":false,"sha":"` + e.head + `","web_url":"https://gitlab.com/acme/tools/g9t/-/merge_requests/7"}]`
	e.fr.On(forgetest.Contains("glab", "merge_requests?state=opened"), forgetest.Out(list))
	e.fr.On(forgetest.Contains("glab", "user"), forgetest.Out(`{"username":"me"}`))
	e.fr.On(forgetest.Contains("glab", "discussions"), forgetest.Out(""))
	h := e.harness(140, 30)
	h.command("mr")
	h.keys("<CR>")
	if got := h.message(); got != "Fetch !7..." {
		t.Errorf("progress = %q", got)
	}
	h.finishOps()
	s := squash(h.screen())
	if !strings.Contains(s, "View: mr(1) > diff(2)") || !strings.Contains(s, "Compare: !7 feat/login") {
		t.Errorf("diff:\n%s", h.screen())
	}
	if got := e.repo.Git("rev-parse", "refs/g9t/pr/origin/7"); got != e.head {
		t.Errorf("ref = %s", got)
	}
}

func TestPROpenRetargeted(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(e.ghList(strings.Repeat("9", 40))))
	e.fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.Out(strings.Replace(e.ghView(e.head, "x"), `"baseRefName":"main"`, `"baseRefName":"develop"`, 1)))
	e.fr.On(forgetest.Cmd("gh", "api", "graphql"), forgetest.Out(ghThreadsJSON(e.head)))
	h := e.harness(140, 30)
	h.command("pr")
	h.keys("<CR>")
	h.finishOps()
	if got := h.message(); got != "The pull request has a new target branch. Open it again." {
		t.Errorf("message = %q", got)
	}
	if _, ok := h.top().(*prScreen); !ok || len(h.a.stack) != 1 || h.a.stackPR() != nil {
		t.Errorf("a view opened: %d views, top %T", len(h.a.stack), h.top())
	}
	if n := e.count(forgetest.Cmd("gh", "pr", "list")); n != 2 {
		t.Errorf("the table was loaded %d times, want 2", n)
	}
}

func TestSubmitMainTextSurvivesTableRefresh(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>", "c")
	h.typeText("Long main text")
	h.keys("<Esc>")
	if h.a.input != nil {
		h.keys("y")
	}
	h.keys("<Esc>")
	if _, ok := h.top().(*prScreen); !ok {
		t.Fatalf("top = %s", h.top().name())
	}
	h.keys("<C-l>")
	h.keys("<CR>")
	h.finishOps()
	h.keys("<C-s>", "c")
	tb := h.a.textBox()
	if tb == nil || tb.box.Value() != "Long main text" {
		t.Fatalf("the main text is lost after the refresh of the table:\n%s", h.screen())
	}
}

func TestPRHeadRefName(t *testing.T) {
	names := []string{"origin", "my.fork", "a/b", "a/7", "..", "x:y", "~x", "-x", "x.lock", ".hidden", "a b", "é", "o@{rigin", strings.Repeat("long", 40), strings.Repeat("long", 41)}
	seen := map[string]string{}
	for _, name := range names {
		ref := prHeadRef(name, 7)
		if !strings.HasPrefix(ref, "refs/g9t/pr/") || !strings.HasSuffix(ref, "/7") {
			t.Errorf("%q: ref %q", name, ref)
		}
		if out, err := exec.Command("git", "check-ref-format", ref).CombinedOutput(); err != nil {
			t.Errorf("%q: %q is not a valid ref: %s", name, ref, out)
		}
		if other, ok := seen[ref]; ok {
			t.Errorf("%q and %q give %q", name, other, ref)
		}
		seen[ref] = name
		if strings.Count(strings.TrimPrefix(ref, "refs/g9t/pr/"), "/") != 1 {
			t.Errorf("%q: the remote adds path parts: %q", name, ref)
		}
	}
	if got := prHeadRef("origin", 7); got != "refs/g9t/pr/origin/7" {
		t.Errorf("ref = %q", got)
	}
}
