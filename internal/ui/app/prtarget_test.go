package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/review"
)

func (e *prEnv) prDraft() review.Review {
	e.t.Helper()
	rev, err := review.Open(e.prDraftPath()).Load()
	if err != nil {
		e.t.Fatal(err)
	}
	return rev
}

func TestPRTargetComments(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.repo.Write("a.txt", "one\nWORK\nthree\n")
	h := e.harness(140, 34)
	h.seed(wt("a.txt", 2, "worktree note", "WORK"))
	openedPR(t, e, h)
	if !strings.Contains(h.legend(), "Review:  #7") || strings.Contains(h.screen(), "worktree note") {
		t.Errorf("worktree comment in the pull request view:\n%s", h.screen())
	}
	h.comment(diff.Added, "TWO", "PR note")
	h.comment(diff.Removed, "two", "Gone line")
	s := h.screen()
	if !strings.Contains(s, "PR note") || !strings.Contains(h.legend(), "Review:  #7: 2 draft") {
		t.Errorf("no card or legend:\n%s", s)
	}

	rev := e.prDraft()
	if len(rev.Comments) != 2 {
		t.Fatalf("pull request draft file: %+v", rev.Comments)
	}
	if rev.Target.Kind != review.TargetPullRequest || rev.Target.Number != 7 || rev.Target.Remote != "origin" ||
		rev.Target.Host != "github.com" || rev.Target.Repo != "acme/tool" || rev.Target.HeadBranch != "feat/login" || rev.Target.BaseBranch != "main" {
		t.Errorf("target %+v", rev.Target)
	}
	byBody := map[string]review.Comment{}
	for _, c := range rev.Comments {
		byBody[c.Body] = c
	}
	if got := byBody["PR note"].Source; got != (review.Source{Kind: review.SourceCommit, Hash: e.head, Ref: review.RefPRHead}) {
		t.Errorf("added line source = %+v", got)
	}
	if got := byBody["Gone line"].Source; got != (review.Source{Kind: review.SourceCommit, Hash: e.mbase}) {
		t.Errorf("removed line source = %+v", got)
	}
	if work := draftOf(t, e.repo); len(work.Comments) != 1 || work.Comments[0].Body != "worktree note" {
		t.Errorf("worktree draft file: %+v", work.Comments)
	}
	if _, err := os.Stat(filepath.Join(e.repo.Dir, ".git", "g9t", "pr-origin-7.json")); err != nil {
		t.Error(err)
	}
	if stale := h.a.rv.stale; len(stale) != 0 {
		t.Errorf("stale flags: %v", stale)
	}

	h2 := e.harness(140, 34)
	openedPR(t, e, h2)
	s = h2.screen()
	if !strings.Contains(s, "PR note") || !strings.Contains(s, "Gone line") || strings.Contains(s, "worktree note") {
		t.Errorf("after a restart:\n%s", s)
	}
	if !strings.Contains(h2.legend(), "Review:  #7: 2 draft") {
		t.Errorf("legend:\n%s", h2.legend())
	}

	h2.keys("<Esc>")
	if h2.a.rv.target.Kind != review.TargetWorktree || strings.Contains(h2.legend(), "Review:  #7") {
		t.Errorf("target = %+v, legend:\n%s", h2.a.rv.target, h2.legend())
	}
	h2.command("diff")
	s = h2.screen()
	if !strings.Contains(s, "worktree note") || strings.Contains(s, "PR note") {
		t.Errorf("worktree diff:\n%s", s)
	}
	if !strings.Contains(h2.legend(), "Review:  1 draft") {
		t.Errorf("legend:\n%s", h2.legend())
	}
}

func TestPRTargetLateResult(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 34)
	h.seed(wt("a.txt", 2, "worktree note", "two"))
	cmd := h.a.reviewCheck()
	late := cmd()
	openedPR(t, e, h)
	h.send(late)
	if n := len(h.a.rv.rev.Comments); n != 0 {
		t.Errorf("the late result of the worktree store gave %d comments", n)
	}
	if got := h.legend(); strings.Contains(got, "worktree") || strings.Contains(got, "draft") {
		t.Errorf("legend:\n%s", got)
	}
}

func TestPRTargetMismatch(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	dir := filepath.Join(e.repo.Dir, ".git", "g9t")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"version":1,"target":{"kind":"pull_request","remote":"origin","number":7,"forge":"gitlab","host":"git.other.example","repo":"x/y"},"comments":[]}`
	if err := os.WriteFile(e.prDraftPath(), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	h := e.harness(260, 34)
	openedPR(t, e, h)
	want := "The draft file " + e.prDraftPath() + " belongs to git.other.example/x/y. Move or delete it to start a review of github.com/acme/tool."
	if got := h.message(); got != want {
		t.Errorf("message = %q", got)
	}
	if !strings.Contains(h.legend(), "Review:  #7: draft file error") {
		t.Errorf("legend:\n%s", h.legend())
	}
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	if got := h.message(); got != want {
		t.Errorf("message after c = %q", got)
	}
	if h.a.input != nil {
		t.Error("a text box opened")
	}
	if got := readFile(t, e.prDraftPath()); got != content {
		t.Errorf("the draft file changed: %s", got)
	}
}

func TestPRTargetAgentPrompt(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 34)
	openedPR(t, e, h)
	h.comment(diff.Added, "TWO", "Say why.")
	h.keys("<C-s>", "a")
	got := h.copied()
	if len(got) != 1 || !strings.HasPrefix(got[0], "Review of pull request #7 (`feat/login` into `main`). 1 comment.\n") ||
		!strings.Contains(got[0], "a.txt:2 (at "+e.head[:7]+")\nSay why.") {
		t.Fatalf("copied %q", got)
	}
	if rev := e.prDraft(); len(rev.Comments) != 1 || rev.Comments[0].State != review.Sent {
		t.Errorf("state: %+v", rev.Comments)
	}
	if h.a.rv.target.Number != 7 {
		t.Errorf("target = %+v", h.a.rv.target)
	}
}

func TestPRTargetGitLabHeader(t *testing.T) {
	tg := review.Target{Kind: review.TargetPullRequest, Forge: review.ForgeGitLab, Number: 5}
	if got := prNumber(tg); got != "!5" {
		t.Errorf("prNumber = %q", got)
	}
}

func TestPRTargetReviewTable(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 34)
	openedPR(t, e, h)
	h.comment(diff.Added, "TWO", "PR note")
	h.command("review")
	s := squash(h.screen())
	if !strings.Contains(s, "PR note") || !strings.Contains(s, "a.txt:2") || !strings.Contains(s, "Review: #7: 1 draft") {
		t.Fatalf("review table:\n%s", h.screen())
	}
	if !strings.Contains(s, "Base: main") || !strings.Contains(s, "Compare: #7 feat/login") {
		t.Errorf("sides:\n%s", h.screen())
	}
	h.keys("<CR>")
	s = h.screen()
	if _, ok := h.top().(*diffScreen); !ok || !strings.Contains(s, "PR note") || !strings.Contains(squash(s), "Compare: #7 feat/login") {
		t.Errorf("diff from the review table:\n%s", s)
	}
	h.keys("<Esc>")
	if h.a.rv.target.Number != 7 || h.top().name() != "review" {
		t.Errorf("the review table of the pull request is gone: %+v", h.a.rv.target)
	}
	h.command("branches")
	if h.a.rv.target.Kind != review.TargetWorktree {
		t.Errorf("target = %+v", h.a.rv.target)
	}
	h.command("review")
	if !strings.Contains(h.screen(), "No comments") {
		t.Errorf("worktree review table:\n%s", h.screen())
	}
}
