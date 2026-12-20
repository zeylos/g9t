package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
)

const (
	ghReviewURL = "https://github.com/acme/tool/pull/7#pullrequestreview-1"
	glHost      = "https://gitlab.com/acme/tool.git"
)

func isWrite(r forge.Request) bool { return r.Write }

func (e *prEnv) writes() []forge.Request { return e.fr.CallsMatching(isWrite) }

func (e *prEnv) answerViewer(login string) {
	e.fr.On(forgetest.Contains("gh", "api", "user", "--jq"), forgetest.Out(login+"\n"))
}

func (e *prEnv) answerReview(r forgetest.Reply) {
	e.fr.On(forgetest.Contains("gh", "POST", "/reviews"), r)
}

func (e *prEnv) answerReviewOK() {
	e.answerReview(forgetest.Out(`{"id":1,"html_url":"` + ghReviewURL + `"}`))
}

func prComment(path, body string, from, to int, source review.Source, lines ...string) review.Comment {
	return review.Comment{Path: path, Source: source, StartLine: from, EndLine: to, LineText: lines, Body: body}
}

func (e *prEnv) onHead() review.Source {
	return review.Source{Kind: review.SourceCommit, Hash: e.head, Ref: review.RefPRHead}
}

func (e *prEnv) onBase() review.Source {
	return review.Source{Kind: review.SourceCommit, Hash: e.mbase}
}

// openSubmit opens the pull request diff view and seeds the draft comments.
func (e *prEnv) openSubmit(t *testing.T, cs ...review.Comment) *harness {
	t.Helper()
	h := e.harness(150, 40)
	h.command(e.cmd)
	h.keys("<CR>")
	h.finishOps()
	if !strings.Contains(squash(h.screen()), "> diff(") {
		t.Fatalf("no diff view:\n%s", h.screen())
	}
	if len(cs) > 0 {
		h.seed(cs...)
	}
	return h
}

func (e *prEnv) added() review.Comment {
	return prComment("a.txt", "Why upper case?", 2, 2, e.onHead(), "TWO")
}

func (e *prEnv) removed() review.Comment {
	return prComment("a.txt", "Why remove this?", 2, 2, e.onBase(), "two")
}

func (e *prEnv) rng() review.Comment {
	return prComment("a.txt", "Look at both lines.", 1, 2, e.onHead(), "one", "TWO")
}

func (e *prEnv) unchanged() review.Comment {
	return prComment("a.txt", "Fine line.", 3, 3, e.onHead(), "three")
}

func (e *prEnv) outside() review.Comment {
	return prComment("a.txt", "Local note.", 2, 2, review.Source{Kind: review.SourceWorktree}, "two")
}

func (h *harness) submitKeys(verb, body string) {
	h.t.Helper()
	h.keys("<C-s>", verb)
	if h.a.textBox() == nil {
		return
	}
	h.typeText(body)
	h.keys("<C-s>")
}

func (h *harness) confirmText() string {
	h.t.Helper()
	if rows, ok := dialogLines(h); ok {
		return squash(strings.Join(rows, " "))
	}
	return squash(h.screen())
}

func TestSubmitMenuItems(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.keys("<C-s>")
	s := h.legend()
	for _, want := range []string{"<a>", "<c>", "<p>", "<x>"} {
		if !strings.Contains(s, want) {
			t.Errorf("legend lacks %q:\n%s", want, s)
		}
	}
	h.keys("<Esc>")
	h.keys("?")
	if body := keysText(h); !strings.Contains(body, "<C-s>p  submit menu") || !strings.Contains(body, "<C-s>x  submit menu") || !strings.Contains(body, "<C-s>c  submit menu") {
		t.Errorf("the keys view lacks the keys:\n%s", body)
	}

	e2 := newPREnv(t, prRemoteURL)
	e2.repo.Write("a.txt", "one\nWORK\nthree\n")
	h2 := e2.harness(150, 40)
	h2.command("diff")
	if items := h2.a.submitMenuItems(); len(items) != 1 || items[0].Key != "a" {
		t.Errorf("worktree items: %+v", items)
	}
}

func TestSubmitGitHubBodies(t *testing.T) {
	tests := []struct {
		name    string
		verb    string
		text    string
		pick    func(e *prEnv) []review.Comment
		want    func(e *prEnv) string
		confirm []string
	}{
		{
			name: "comment with an added line", verb: "c", text: "Please check.",
			pick: func(e *prEnv) []review.Comment { return []review.Comment{e.added()} },
			want: func(e *prEnv) string {
				return `{"commit_id":"` + e.head + `","event":"COMMENT","body":"Please check.","comments":[{"path":"a.txt","body":"Why upper case?","line":2,"side":"RIGHT"}]}`
			},
			confirm: []string{"GitHub github.com/acme/tool #7 Add login", "Verdict: comment", "1 inline comment"},
		},
		{
			name: "request changes with a removed line", verb: "x", text: "Fix it.",
			pick: func(e *prEnv) []review.Comment { return []review.Comment{e.removed()} },
			want: func(e *prEnv) string {
				return `{"commit_id":"` + e.head + `","event":"REQUEST_CHANGES","body":"Fix it.","comments":[{"path":"a.txt","body":"Why remove this?","line":2,"side":"LEFT"}]}`
			},
			confirm: []string{"Verdict: request changes", "1 inline comment"},
		},
		{
			name: "approve with a range", verb: "p", text: "",
			pick: func(e *prEnv) []review.Comment { return []review.Comment{e.rng()} },
			want: func(e *prEnv) string {
				return `{"commit_id":"` + e.head + `","event":"APPROVE","comments":[{"path":"a.txt","body":"Look at both lines.","line":2,"side":"RIGHT","start_line":1,"start_side":"RIGHT"}]}`
			},
			confirm: []string{"Verdict: approve", "1 inline comment"},
		},
		{
			name: "default body with an unchanged line", verb: "c", text: "",
			pick: func(e *prEnv) []review.Comment { return []review.Comment{e.unchanged()} },
			want: func(e *prEnv) string {
				return `{"commit_id":"` + e.head + `","event":"COMMENT","body":"Review from g9t.","comments":[{"path":"a.txt","body":"Fine line.","line":3,"side":"RIGHT"}]}`
			},
		},
		{
			name: "approve with no comment and no text", verb: "p", text: "",
			pick:    func(e *prEnv) []review.Comment { return nil },
			want:    func(e *prEnv) string { return `{"commit_id":"` + e.head + `","event":"APPROVE"}` },
			confirm: []string{"Verdict: approve", "0 inline comments"},
		},
		{
			name: "a comment outside the diff goes into the main text", verb: "c", text: "Hello.",
			pick: func(e *prEnv) []review.Comment { return []review.Comment{e.added(), e.outside()} },
			want: func(e *prEnv) string {
				return `{"commit_id":"` + e.head + `","event":"COMMENT","body":"Hello.\n\n` + e.outsideRef() + `\n\nLocal note.","comments":[{"path":"a.txt","body":"Why upper case?","line":2,"side":"RIGHT"}]}`
			},
			confirm: []string{"1 inline comment", "1 comment goes into the main text (not on a diff line)"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			e.answerViewer("me")
			e.answerReviewOK()
			h := e.openSubmit(t, tc.pick(e)...)
			h.submitKeys(tc.verb, tc.text)
			s := h.confirmText()
			if !strings.Contains(s, "Submit the review?") {
				t.Fatalf("no confirmation:\n%s", h.screen())
			}
			for _, want := range tc.confirm {
				if !strings.Contains(s, want) {
					t.Errorf("confirmation lacks %q:\n%s", want, h.screen())
				}
			}
			if n := len(e.writes()); n != 0 {
				t.Fatalf("%d writes before the answer", n)
			}
			h.keys("y")
			if n := len(e.writes()); n != 0 {
				t.Fatalf("%d writes inside Update", n)
			}
			h.finishOps()
			w := e.writes()
			if len(w) != 1 {
				t.Fatalf("writes = %d", len(w))
			}
			if got, want := string(w[0].Stdin), tc.want(e); got != want {
				t.Errorf("body\n got %s\nwant %s", got, want)
			}
			if !strings.Contains(h.message(), "Review sent: #7 ") || !strings.Contains(h.message(), ghReviewURL) {
				t.Errorf("message = %q", h.message())
			}
		})
	}
}

func (e *prEnv) outsideRef() string {
	c := e.outside()
	return review.Reference(diff.DefaultTemplates(), c)
}

// confirmed reaches the confirmation and presses y. The write action waits in h.ops.
func (h *harness) confirmed(verb, body string) {
	h.t.Helper()
	h.submitKeys(verb, body)
	if !strings.Contains(h.confirmText(), "Submit the review?") {
		h.t.Fatalf("no confirmation:\n%s", h.screen())
	}
	h.wantButtons("Cancel", "Submit")
	h.keys("y")
}

func TestSubmitRefusals(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("alice")
	h := e.openSubmit(t, e.added())
	before := readFile(t, e.prDraftPath())
	h.keys("<C-s>", "p")
	if got := h.message(); got != "You cannot approve your own pull request" || h.a.input != nil {
		t.Errorf("approve: message %q, input %v", got, h.a.input)
	}
	h.keys("<C-s>", "x")
	if got := h.message(); got != "You cannot request changes on your own pull request" || h.a.input != nil {
		t.Errorf("request changes: message %q", got)
	}
	h.keys("<C-s>", "c")
	if h.a.textBox() == nil {
		t.Errorf("a comment on an own pull request must open the text box:\n%s", h.screen())
	}
	if n := e.count(forgetest.Contains("gh", "api", "user")); n != 2 {
		t.Errorf("viewer reads = %d, want 2 (one for each of <C-s>p and <C-s>x, none for <C-s>c, no cache)", n)
	}
	if len(e.writes()) != 0 || readFile(t, e.prDraftPath()) != before {
		t.Error("a refusal changed something")
	}
}

func TestSubmitEmptyReview(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.keys("<C-s>", "c")
	h.keys("<C-s>")
	if got := h.message(); got != "The review has no comment and no text" || h.a.textBox() == nil {
		t.Errorf("message %q, box open %v", got, h.a.textBox() != nil)
	}
	h.typeText("Hi")
	h.keys("<C-s>")
	if !strings.Contains(h.confirmText(), "Submit the review?") || !strings.Contains(h.confirmText(), "0 inline comments") {
		t.Errorf("no confirmation:\n%s", h.screen())
	}
	h.keys("n")
	if len(e.writes()) != 0 || h.a.input != nil {
		t.Error("n must send nothing")
	}
}

func TestSubmitRefusesBeforeTheBox(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	h.run(h.a.startOp(okOp("Busy")))
	h.keys("<C-s>", "c")
	if h.a.input != nil || h.message() != opBusyText {
		t.Errorf("busy: message %q", h.message())
	}
	h.finishOps()

	e2 := newPREnv(t, prRemoteURL)
	e2.answerGitHub(e2.head)
	if err := os.MkdirAll(filepath.Dir(e2.prDraftPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e2.prDraftPath(), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	h2 := e2.harness(150, 40)
	openedPR(t, e2, h2)
	h2.keys("<C-s>", "c")
	if h2.a.textBox() != nil || !strings.Contains(h2.message(), "Review:") {
		t.Errorf("load error: message %q", h2.message())
	}
	if len(e2.writes()) != 0 {
		t.Error("a write after a load error")
	}
}

func TestSubmitNoAndEscSendNothing(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	before := readFile(t, e.prDraftPath())
	h.submitKeys("c", "Kept text")
	h.keys("n")
	h.keys("<C-s>", "c")
	if got := h.a.textBox().box.Value(); got != "Kept text" {
		t.Errorf("draft text after n = %q", got)
	}
	h.keys("<C-s>")
	h.keys("<Esc>")
	if h.a.input != nil || len(e.writes()) != 0 {
		t.Error("Esc at the confirmation must send nothing")
	}
	h.keys("<C-s>", "c")
	h.typeText(" more")
	h.keys("<Esc>", "y")
	h.keys("<C-s>", "c")
	if got := h.a.textBox().box.Value(); got != "Kept text more" {
		t.Errorf("draft text after Esc = %q", got)
	}
	if len(e.writes()) != 0 || readFile(t, e.prDraftPath()) != before {
		t.Error("a cancel changed something")
	}
}

func TestSubmitSendsOnce(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	h.submitKeys("c", "Text")
	h.keys("y")
	h.keys("y", "<Esc>")
	h.keys("<C-s>", "c")
	if got := h.message(); got != opBusyText && !strings.Contains(got, "Submit review") {
		t.Errorf("message while the submit runs = %q", got)
	}
	if h.a.textBox() != nil {
		t.Error("a second box opened while the submit runs")
	}
	h.finishOps()
	h.keys("y")
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d", n)
	}
	if n := e.count(forgetest.Cmd("gh", "--json", "headRefOid")); n != 1 {
		t.Errorf("head reads = %d", n)
	}
}

func TestSubmitSuccessMarksSent(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added(), e.removed(), e.outside())
	h.submitKeys("c", "Draft")
	h.keys("<Esc>")
	h.keys("<C-s>", "c")
	if got := h.a.textBox(); got != nil {
		got.box.SetValue("Draft")
	}
	h.keys("<C-s>")
	h.keys("y")
	h.finishOps()
	rev := e.prDraft()
	for _, c := range rev.Comments {
		if c.State != review.Sent {
			t.Errorf("comment %q is %s", c.Body, c.State)
		}
	}
	if got := h.message(); got != "Review sent: #7 comment, 2 inline comments "+ghReviewURL {
		t.Errorf("message = %q", got)
	}
	h.keys("<C-s>", "c")
	if got := h.a.textBox().box.Value(); got != "" {
		t.Errorf("the main text draft stays: %q", got)
	}
}

func TestSubmitGitHubFailures(t *testing.T) {
	apiBody := `{"message":"Unprocessable Entity","errors":["Pull request review thread line must be part of the diff"]}`
	tests := []struct {
		name  string
		reply forgetest.Reply
		head  func(e *prEnv) string
		want  string
		more  string
	}{
		{"api error", forgetest.FailWith(1, apiBody, "gh: Unprocessable Entity (HTTP 422)"), nil, "gh: Unprocessable Entity (HTTP 422)", "must be part of the diff"},
		{"no login", forgetest.Fail(4, "gh: To get started with GitHub CLI, please run: gh auth login"), nil, "gh has no login for github.com. Run: gh auth login --hostname github.com", ""},
		{"no tool", forgetest.NoTool("gh"), nil, "gh is not installed", ""},
		{"unknown result", forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}}, nil, unknownResText("pull request"), ""},
		{"tool did not start", forgetest.Reply{Err: &forge.StartError{Tool: "gh", Err: errors.New("permission denied")}}, nil, "gh did not start: permission denied", "Result: failed. Nothing was marked as sent."},
		{"stale head", forgetest.Out(""), func(e *prEnv) string { return strings.Repeat("8", 40) }, "The pull request has new commits. Fetch it again. Go back to the table and open the pull request again.", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			head := ""
			if tc.head != nil {
				head = tc.head(newPREnv(t, prRemoteURL))
			} else {
				head = "HEAD"
			}
			e := newPREnv(t, prRemoteURL)
			if head == "HEAD" {
				head = e.head
			}
			e.fr.On(forgetest.Cmd("gh", "--json", "headRefOid"), forgetest.Out(`{"headRefOid":"`+head+`"}`))
			e.answerGitHub(e.head)
			e.answerReview(tc.reply)
			h := e.openSubmit(t, e.added())
			before := readFile(t, e.prDraftPath())
			h.confirmed("c", "Text")
			h.finishOps()
			if after := readFile(t, e.prDraftPath()); after != before {
				t.Errorf("the draft file changed:\n%s", after)
			}
			if got := h.message(); !strings.HasPrefix(got, tc.want) {
				t.Errorf("message = %q\nwant      %q", got, tc.want)
			}
			if tc.more != "" && !strings.Contains(h.screen(), tc.more) {
				t.Errorf("the output view lacks %q:\n%s", tc.more, h.screen())
			}
			if len(h.ops) != 0 || h.opBusy() {
				t.Error("a second action started")
			}
			h.keys("<C-s>", "c")
			if got := h.a.textBox(); got != nil && got.box.Value() != "Text" {
				t.Errorf("the text draft = %q", got.box.Value())
			}
		})
	}
}

type glServer struct {
	pending     int
	failPublish bool
	failApprove bool
	failDraft   bool
	posts       []string
}

func (e *prEnv) glMR() string {
	return `{"iid":7,"title":"Add login","description":"Adds it.","state":"opened","target_branch":"main","source_branch":"feat/login",` +
		`"author":{"username":"alice"},"source_project_id":1,"target_project_id":1,"sha":"` + e.head + `",` +
		`"web_url":"https://gitlab.com/acme/tool/-/merge_requests/7","updated_at":"2025-12-31T13:00:00Z",` +
		`"diff_refs":{"base_sha":"` + e.mbase + `","start_sha":"` + e.mbase + `","head_sha":"` + e.head + `"}}`
}

func (e *prEnv) answerGitLab(s *glServer) {
	fail := func(status, msg string) forgetest.Reply {
		return forgetest.FailWith(1, `{"message":"`+msg+`"}`, "glab: "+msg+" (HTTP "+status+")\n")
	}
	e.answerGitLabThreads()
	e.fr.OnFunc(func(r forge.Request) bool { return r.Tool == "glab" }, func(r forge.Request) forgetest.Reply {
		l := strings.Join(r.Args, " ")
		switch {
		case strings.HasSuffix(l, " user"):
			return forgetest.Out(`{"username":"me"}`)
		case strings.Contains(l, "merge_requests?state=opened"):
			return forgetest.Out("[" + e.glMR() + "]")
		case strings.Contains(l, "draft_notes?per_page"):
			var items []string
			for i := 0; i < s.pending; i++ {
				items = append(items, `{"id":`+string(rune('1'+i))+`}`)
			}
			return forgetest.Out("[" + strings.Join(items, ",") + "]")
		case strings.HasSuffix(l, "/draft_notes --input -"):
			s.posts = append(s.posts, string(r.Stdin))
			if s.failDraft {
				return fail("400", "400 Bad request")
			}
			return forgetest.Out(`{"id":11}`)
		case strings.HasSuffix(l, "/bulk_publish --input -"):
			s.posts = append(s.posts, string(r.Stdin))
			if s.failPublish {
				return fail("422", "422 Unprocessable Entity")
			}
			return forgetest.Out("")
		case strings.HasSuffix(l, "/approve --input -"):
			s.posts = append(s.posts, string(r.Stdin))
			if s.failApprove {
				return fail("401", "401 Unauthorized")
			}
			return forgetest.Out("{}")
		case strings.HasSuffix(l, "/merge_requests/7"):
			return forgetest.Out(e.glMR())
		case strings.Contains(l, "DELETE"):
			return forgetest.Out("")
		}
		return forgetest.Fail(97, "fake: no answer for "+l)
	})
}

func TestSubmitGitLab(t *testing.T) {
	pos := func(e *prEnv, oldPath string, extra string) string {
		return `"position":{"position_type":"text","base_sha":"` + e.mbase + `","start_sha":"` + e.mbase + `","head_sha":"` + e.head +
			`","old_path":"a.txt","new_path":"a.txt"` + extra + `}`
	}
	tests := []struct {
		name  string
		verb  string
		text  string
		pick  func(e *prEnv) []review.Comment
		posts func(e *prEnv) []string
		lines []string
	}{
		{
			name: "comment with an added line and a removed line", verb: "c", text: "Look.",
			pick: func(e *prEnv) []review.Comment {
				// The plan orders two comments of the same line by id, so the ids are fixed.
				added, removed := e.added(), e.removed()
				added.ID, removed.ID = "b-added", "a-removed"
				return []review.Comment{added, removed}
			},
			posts: func(e *prEnv) []string {
				return []string{
					`{"note":"Why remove this?",` + pos(e, "a.txt", `,"old_line":2`) + `}`,
					`{"note":"Why upper case?",` + pos(e, "a.txt", `,"new_line":2`) + `}`,
					`{"note":"Look.","reviewer_state":"reviewed"}`,
				}
			},
			lines: []string{"GitLab gitlab.com/acme/tool !7 Add login", "2 inline comments"},
		},
		{
			name: "request changes with a range", verb: "x", text: "Fix.",
			pick: func(e *prEnv) []review.Comment { return []review.Comment{e.rng()} },
			posts: func(e *prEnv) []string {
				return []string{
					`{"note":"Lines 1-2:\n\nLook at both lines.",` + pos(e, "a.txt", `,"new_line":2`) + `}`,
					`{"note":"Fix.","reviewer_state":"requested_changes"}`,
				}
			},
			lines: []string{"GitLab gets a range as a comment on its last line."},
		},
		{
			name: "approve with an unchanged line", verb: "p", text: "",
			pick: func(e *prEnv) []review.Comment { return []review.Comment{e.unchanged()} },
			posts: func(e *prEnv) []string {
				return []string{
					`{"note":"Fine line.",` + pos(e, "a.txt", `,"old_line":3,"new_line":3`) + `}`,
					`{"reviewer_state":"reviewed"}`,
					`{"sha":"` + e.head + `"}`,
				}
			},
		},
		{
			name: "approve with no comment", verb: "p", text: "",
			pick:  func(e *prEnv) []review.Comment { return nil },
			posts: func(e *prEnv) []string { return []string{`{"sha":"` + e.head + `"}`} },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newMREnv(t, glHost)
			s := &glServer{}
			e.answerGitLab(s)
			h := e.openSubmit(t, tc.pick(e)...)
			h.confirmedLines(t, tc.verb, tc.text, tc.lines)
			h.finishOps()
			want := tc.posts(e)
			if strings.Join(s.posts, "\n") != strings.Join(want, "\n") {
				t.Errorf("requests\n got %q\nwant %q", s.posts, want)
			}
			if !strings.Contains(h.message(), "Review sent: !7 ") {
				t.Errorf("message = %q", h.message())
			}
		})
	}
}

func (h *harness) confirmedLines(t *testing.T, verb, text string, lines []string) {
	t.Helper()
	h.submitKeys(verb, text)
	s := h.confirmText()
	if !strings.Contains(s, "Submit the review?") {
		t.Fatalf("no confirmation:\n%s", h.screen())
	}
	for _, l := range lines {
		if !strings.Contains(s, l) {
			t.Errorf("confirmation lacks %q:\n%s", l, h.screen())
		}
	}
	h.keys("y")
}

func TestSubmitGitLabFailures(t *testing.T) {
	t.Run("pending drafts", func(t *testing.T) {
		e := newMREnv(t, glHost)
		s := &glServer{pending: 2}
		e.answerGitLab(s)
		h := e.openSubmit(t, e.added())
		before := readFile(t, e.prDraftPath())
		h.confirmed("c", "Text")
		h.finishOps()
		want := "You have 2 pending draft comments on this merge request on GitLab. Publish or delete them on the web page, then submit again."
		if h.message() != want {
			t.Errorf("message = %q", h.message())
		}
		if len(s.posts) != 0 || readFile(t, e.prDraftPath()) != before {
			t.Errorf("posts %q, file changed %v", s.posts, readFile(t, e.prDraftPath()) != before)
		}
	})
	t.Run("drafts left", func(t *testing.T) {
		e := newMREnv(t, glHost)
		s := &glServer{failPublish: true, pending: 0}
		e.answerGitLab(s)
		h := e.openSubmit(t, e.added())
		before := readFile(t, e.prDraftPath())
		h.confirmed("c", "Text")
		h.finishOps()
		if got := h.message(); !strings.Contains(got, "422") {
			t.Errorf("message = %q", got)
		}
		if readFile(t, e.prDraftPath()) != before {
			t.Error("the draft file changed")
		}
	})
	t.Run("published and not approved", func(t *testing.T) {
		e := newMREnv(t, glHost)
		s := &glServer{failApprove: true}
		e.answerGitLab(s)
		h := e.openSubmit(t, e.added())
		h.confirmed("p", "")
		h.finishOps()
		if got := h.message(); !strings.HasPrefix(got, "The comments are published. The approval failed: ") {
			t.Errorf("message = %q", got)
		}
		for _, c := range e.prDraft().Comments {
			if c.State != review.Sent {
				t.Errorf("comment is %s", c.State)
			}
		}
		h.keys("<Esc>")
		s.failApprove = false
		s.posts = nil
		h.confirmed("p", "")
		h.finishOps()
		if len(s.posts) != 1 || s.posts[0] != `{"sha":"`+e.head+`"}` {
			t.Errorf("second <C-s>p sent %q", s.posts)
		}
		if !strings.Contains(h.message(), "Review sent: !7 approve") {
			t.Errorf("message = %q", h.message())
		}
	})
	t.Run("approved and the text failed", func(t *testing.T) {
		e := newMREnv(t, glHost)
		s := &glServer{}
		e.fr.On(isNotes, forgetest.FailWith(1, `{"message":"403 Forbidden"}`, "glab: 403 Forbidden (HTTP 403)\n"))
		e.answerGitLab(s)
		h := e.openSubmit(t)
		before := readOrEmpty(e.prDraftPath())
		h.confirmed("p", "Great")
		h.finishOps()
		if got := h.message(); !strings.HasPrefix(got, "The merge request is approved. The text was not posted: ") {
			t.Errorf("message = %q", got)
		}
		if readOrEmpty(e.prDraftPath()) != before {
			t.Error("the draft file changed")
		}
		h.keys("<Esc>")
		h.keys("<C-s>", "p")
		if got := h.a.textBox().box.Value(); got != "Great" {
			t.Errorf("the text draft = %q", got)
		}
	})
}

func readOrEmpty(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func TestSubmitUnknownAfterStop(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	started, release := make(chan struct{}), make(chan struct{})
	e.fr.OnFunc(forgetest.Contains("gh", "POST", "/reviews"), func(forge.Request) forgetest.Reply {
		close(started)
		<-release
		return forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}}
	})
	h := e.openSubmit(t, e.added())
	before := readFile(t, e.prDraftPath())
	h.confirmed("c", "Text")
	done := h.detachOp()
	<-started
	h.keys("<C-c>")
	if !strings.Contains(h.confirmText(), "Stop Submit review?") {
		t.Fatalf("no stop question:\n%s", h.screen())
	}
	h.keys("y")
	close(release)
	h.send(<-done)
	if got := h.message(); got != unknownResText("pull request") {
		t.Errorf("message = %q", got)
	}
	if readFile(t, e.prDraftPath()) != before || len(h.ops) != 0 || h.opBusy() {
		t.Error("state changed or a second action started")
	}
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d", n)
	}
}

func TestSubmitTargetSwitch(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	e.repo.Write("a.txt", "one\nWORK\nthree\n")
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	h.keys("<Esc>")
	if h.a.rv.target.Kind != review.TargetWorktree {
		t.Fatalf("target = %+v", h.a.rv.target)
	}
	h.seed(wt("a.txt", 2, "worktree note", "WORK"))
	work := readFile(t, draftPath(e.repo))
	h.finishOps()
	rev := e.prDraft()
	if len(rev.Comments) != 1 || rev.Comments[0].State != review.Sent {
		t.Errorf("pull request draft: %+v", rev.Comments)
	}
	if readFile(t, draftPath(e.repo)) != work {
		t.Error("the worktree draft file changed")
	}
	if got := h.message(); !strings.HasPrefix(got, "Review sent: #7 comment, 1 inline comment") {
		t.Errorf("message = %q", got)
	}
	if h.a.rv.rev.Comments[0].State != review.Draft {
		t.Error("the worktree review in memory changed")
	}
}

func TestSubmitResultTexts(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"drafts left", &forge.DraftsLeftError{Err: errors.New("glab: boom"), Left: 2}, "glab: boom. 2 draft notes stay on GitLab. Delete them in the merge request."},
		{"drafts left unknown", &forge.DraftsLeftError{Err: errors.New("glab: boom"), Unknown: true}, "glab: boom. Some draft notes can stay on GitLab. Delete them in the merge request."},
		{"unknown", &forge.UnknownResultError{Err: context.DeadlineExceeded}, unknownResText("merge request")},
		{"tool did not start", &forge.StartError{Tool: "glab", Err: errors.New("permission denied")}, "glab did not start: permission denied"},
		{"stale", forge.ErrStaleHead, "The pull request has new commits. Fetch it again. Go back to the table and open the merge request again."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newMREnv(t, glHost)
			e.answerGitLab(&glServer{})
			h := e.openSubmit(t, e.added())
			before := readFile(t, e.prDraftPath())
			p := submitPlanned{pc: h.a.stackPR(), store: h.a.rv.store}
			h.run(h.a.submitResult(p, h.a.rv.epoch, submitDone{err: tc.err}))
			if got := h.message(); got != tc.want {
				t.Errorf("message = %q", got)
			}
			if readFile(t, e.prDraftPath()) != before {
				t.Error("the draft file changed")
			}
		})
	}
}

func TestSubmitNoteShows(t *testing.T) {
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t, e.rng())
	h.confirmed("x", "Fix.")
	h.finishOps()
	if !strings.Contains(h.screen(), `GitLab can store "request changes" as "reviewed"`) {
		t.Errorf("no note:\n%s", h.screen())
	}
}

// submitThreadEnv is a pull request with threads where the submit works.
func submitThreadEnv(t *testing.T) *thEnv {
	t.Helper()
	e := newThreadEnv(t, prRemoteURL)
	e.answer()
	e.answerViewer("me")
	e.answerReviewOK()
	return e
}

func TestSubmitLoadsThreadsOnce(t *testing.T) {
	slow(t)
	e := submitThreadEnv(t)
	h := e.openSubmit(t, libComment(e, "inside", 4, 4, false))
	if n := e.graphqlCalls(); n != 1 {
		t.Fatalf("thread reads after open = %d", n)
	}
	e.reply = ghThreadsJSON(e.head, thr{id: "T1", path: "lib.txt", line: 4, cs: []thc{{"me", "inside", hours(1)}}})
	h.confirmed("c", "Text")
	h.finishOps()
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d", n)
	}
	if n := e.graphqlCalls(); n != 2 {
		t.Errorf("thread reads after the submit = %d, want 2", n)
	}
	if got := len(h.a.stackPR().th.list); got != 1 {
		t.Errorf("threads on the context = %d", got)
	}
	if !strings.Contains(h.legend(), "#7: 1 thread") || strings.Contains(h.legend(), "sent") {
		t.Errorf("legend:\n%s", h.legend())
	}
	if n := len(e.prDraft().Comments); n != 0 {
		t.Errorf("the sent inline comment must leave the draft file: %d comments", n)
	}
	if !strings.HasPrefix(h.message(), "Review sent: #7 comment") {
		t.Errorf("message = %q", h.message())
	}
	h.openFile("lib.txt")
	if !strings.Contains(h.screen(), "inside") {
		t.Errorf("no card of the new thread:\n%s", h.screen())
	}
}

func TestSubmitKeepsASentCommentThatNoThreadShows(t *testing.T) {
	slow(t)
	for _, tc := range []struct {
		name string
		thr  thr
	}{
		{"other text", thr{id: "T1", path: "lib.txt", line: 4, cs: []thc{{"me", "something else", hours(1)}}}},
		{"other line", thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"me", "inside", hours(1)}}}},
		{"other side", thr{id: "T1", path: "lib.txt", line: 4, old: true, cs: []thc{{"me", "inside", hours(1)}}}},
		{"other file", thr{id: "T1", path: "other.txt", line: 4, cs: []thc{{"me", "inside", hours(1)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := submitThreadEnv(t)
			h := e.openSubmit(t, libComment(e, "inside", 4, 4, false))
			e.reply = ghThreadsJSON(e.head, tc.thr)
			h.confirmed("c", "Text")
			h.finishOps()
			rev := e.prDraft()
			if len(rev.Comments) != 1 || rev.Comments[0].State != review.Sent {
				t.Errorf("the draft file must keep the comment as sent: %+v", rev.Comments)
			}
		})
	}
}

// A failed submit sends no read request of its own: the threads on screen stay as they are.
func TestSubmitFailureKeepsThreads(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.answer()
	e.answerViewer("me")
	e.answerReview(forgetest.FailWith(1, `{"message":"Unprocessable Entity"}`, "gh: Unprocessable Entity (HTTP 422)"))
	e.reply = ghThreadsJSON(e.head, thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "old thread", hours(1)}}})
	h := e.openSubmit(t, libComment(e, "inside", 4, 4, false))
	h.confirmed("c", "Text")
	h.finishOps()
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d", n)
	}
	if n := e.graphqlCalls(); n != 1 {
		t.Errorf("thread reads = %d, want 1", n)
	}
	if got := len(h.a.stackPR().th.list); got != 1 {
		t.Errorf("threads on the context = %d", got)
	}
	if !strings.HasPrefix(h.message(), "gh: Unprocessable Entity") {
		t.Errorf("message = %q", h.message())
	}
}

// A thread read that fails after a submit must not open an output view or replace the result of the submit.
func TestSubmitThreadReloadFailureIsQuiet(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.answerViewer("me")
	e.answerReviewOK()
	fail := false
	e.fr.OnFunc(forgetest.Cmd("gh", "api", "graphql"), func(forge.Request) forgetest.Reply {
		if fail {
			return forgetest.Fail(1, "gh: line one\nline two")
		}
		return forgetest.Out(e.reply)
	})
	e.answerGitHub(e.head)
	h := e.openSubmit(t, libComment(e, "inside", 4, 4, false))
	fail = true
	h.confirmed("c", "Text")
	h.finishOps()
	s := h.screen()
	if strings.Contains(s, "Threads") && strings.Contains(s, "line two") {
		t.Errorf("an output view opened:\n%s", s)
	}
	if !strings.HasPrefix(h.message(), "Review sent: #7 comment") {
		t.Errorf("message = %q", h.message())
	}
	if !h.a.stackPR().th.loaded {
		t.Error("the threads of the open were lost")
	}
}

// The flag "not in diff" of a card and the plan of the submit use the same rule.
func TestSubmitAgreesWithNotInDiffFlag(t *testing.T) {
	slow(t)
	e := submitThreadEnv(t)
	h := e.harness(140, 60)
	e.open(h)
	h.seed(libComment(e, "inside", 4, 4, false), libComment(e, "outside", 15, 15, false), libComment(e, "removed", 5, 5, true))
	h.openFile("lib.txt")
	s := h.screen()
	if strings.Count(s, "not in diff") != 1 || !strings.Contains(s, "draft · L15 · 0s · not in diff") {
		t.Fatalf("flags:\n%s", s)
	}
	flagged := h.a.stackPR().th.notIn
	if len(flagged) != 1 || !flagged["outside"] {
		t.Fatalf("flagged = %v", flagged)
	}
	h.submitKeys("c", "Text")
	c := h.confirmText()
	for _, want := range []string{"2 inline comments", "1 comment goes into the main text (not on a diff line)"} {
		if !strings.Contains(c, want) {
			t.Errorf("confirmation lacks %q:\n%s", want, h.screen())
		}
	}
	h.keys("y")
	h.finishOps()
	w := e.writes()
	if len(w) != 1 {
		t.Fatalf("writes = %d", len(w))
	}
	body := string(w[0].Stdin)
	if strings.Count(body, `"path":"lib.txt"`) != 2 || !strings.Contains(body, "outside") {
		t.Errorf("body %s", body)
	}
	if strings.Contains(body, `"body":"outside"`) {
		t.Errorf("the outside comment is inline: %s", body)
	}
}

// holdPlan presses <C-s> in the open main text box and returns the plan command without running it.
func (h *harness) holdPlan() tea.Cmd {
	h.t.Helper()
	_, cmd := h.a.Update(keyMsg("<C-s>"))
	return cmd
}

func TestSubmitBoxStaysOpenWhilePlanLoads(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>", "c")
	h.typeText("Main text")
	cmd := h.holdPlan()
	tb := h.a.textBox()
	if tb == nil || !tb.saving {
		t.Fatalf("the box must stay open in the saving state: %T", h.a.input)
	}
	if got := h.message(); got != textPreparing {
		t.Errorf("message = %q", got)
	}
	h.typeText("y")
	if tb.box.Value() != "Main text" || h.a.textBox() != tb {
		t.Errorf("the saving box took a key: %q", tb.box.Value())
	}
	h.run(cmd)
	if h.a.textBox() != nil || !strings.Contains(h.confirmText(), "Submit the review?") {
		t.Fatalf("no confirmation in place of the box:\n%s", h.screen())
	}
	if strings.Contains(h.message(), "Preparing") {
		t.Errorf("message = %q", h.message())
	}
	h.keys("n")
	if len(e.writes()) != 0 || h.a.input != nil {
		t.Error("n must send nothing")
	}
	h.keys("<C-s>", "c")
	if got := h.a.textBox().box.Value(); got != "Main text" {
		t.Errorf("the main text after n = %q", got)
	}
}

func TestSubmitCtrlCCancelsThePlan(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>", "c")
	h.typeText("Main text")
	cmd := h.holdPlan()
	h.keys("<C-c>")
	tb := h.a.textBox()
	if h.quitRequested() || tb == nil || tb.saving {
		t.Fatalf("C-c must cancel the plan and return to the box: quit %v, box %v", h.quitRequested(), tb)
	}
	if got := h.message(); got != "The preparation was cancelled." {
		t.Errorf("message = %q", got)
	}
	h.run(cmd)
	if h.a.textBox() != tb || tb.saving || tb.box.Value() != "Main text" {
		t.Errorf("the late plan changed the box: %T", h.a.input)
	}
	h.typeText("!")
	if tb.box.Value() != "Main text!" {
		t.Errorf("the box does not take keys: %q", tb.box.Value())
	}
	h.keys("<C-s>")
	if !strings.Contains(h.confirmText(), "Submit the review?") {
		t.Fatalf("no confirmation after the second try:\n%s", h.screen())
	}
	if len(e.writes()) != 0 {
		t.Error("a write before the confirmation")
	}
}

func TestSubmitPlanFailureKeepsTheBox(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>", "c")
	h.typeText("Main text")
	cmd := h.holdPlan()
	if err := os.WriteFile(e.prDraftPath(), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.run(cmd)
	tb := h.a.textBox()
	if tb == nil || tb.saving || tb.box.Value() != "Main text" {
		t.Fatalf("the box must stay open with its text: %T", h.a.input)
	}
	if got := h.message(); got == "" || strings.Contains(got, "Preparing") {
		t.Errorf("message = %q", got)
	}
	if len(e.writes()) != 0 {
		t.Error("a write after a failed plan")
	}
}

func TestSubmitPlanDoesNotReplaceACommentBox(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	planCmd := h.a.submitPlan(h.a.stackPR(), forge.VerdictComment, "Main")
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("my long comm")
	box := h.a.textBox()
	if box == nil {
		t.Fatalf("no comment box:\n%s", h.screen())
	}
	h.run(planCmd)
	if h.a.input != inputState(box) || box.box.Value() != "my long comm" {
		t.Fatalf("the plan replaced the comment box: %T", h.a.input)
	}
	if got := h.message(); got != "The submit was cancelled: another input was open." {
		t.Errorf("message = %q", got)
	}
	h.typeText("y")
	h.finishOps()
	if len(e.writes()) != 0 || len(h.ops) != 0 {
		t.Errorf("a review was sent: %d writes", len(e.writes()))
	}
	if box.box.Value() != "my long commy" {
		t.Errorf("the key did not reach the box: %q", box.box.Value())
	}
}

func TestSubmitViewerKeepsTheTypedKeys(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>")
	_, cmd := h.a.Update(keyMsg("p"))
	if got := h.message(); got != textChecking {
		t.Errorf("message = %q", got)
	}
	if h.a.checkWait() == nil {
		t.Fatalf("the check must be an input state: %T", h.a.input)
	}
	h.typeText("my comment")
	if got := h.message(); got != textChecking {
		t.Errorf("a key must not clear the status: %q", got)
	}
	h.run(cmd)
	box := h.a.textBox()
	if box == nil || box.box.Value() != "my comment" {
		t.Fatalf("the typed keys must be in the main text box: %T", h.a.input)
	}
}

func TestSubmitViewerIsReadEachTime(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h := e.openSubmit(t, e.added())
	for i := 0; i < 2; i++ {
		h.keys("<C-s>", "p")
		if h.a.textBox() == nil {
			t.Fatalf("round %d: no box:\n%s", i, h.screen())
		}
		h.keys("<Esc>")
	}
	if n := e.count(forgetest.Contains("gh", "api", "user")); n != 2 {
		t.Errorf("viewer reads = %d, want 2", n)
	}
}

func TestInputGuardNeverReplacesAnInput(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>", "c")
	box := h.a.textBox()
	if box == nil {
		t.Fatal("no box")
	}
	if h.a.openTextBox("Other", "", nil) || h.a.openTextBoxAt("Other", "", nil, nil) {
		t.Error("a text box replaced a text box")
	}
	if h.a.askConfirm("Other?", nil, "Discard", nil) {
		t.Error("a confirmation replaced a text box")
	}
	if h.a.confirmOp("Other?", nil, "Discard", okOp("Other")) {
		t.Error("an action confirmation replaced a text box")
	}
	if h.a.input != inputState(box) {
		t.Fatalf("the input changed: %T", h.a.input)
	}
	if !h.a.askConfirmOver(box, "Over?", nil, "Discard", nil) {
		t.Error("the confirmation cannot replace its own box")
	}
	if h.a.openTextBox("Other", "", nil) {
		t.Error("a text box replaced a confirmation")
	}
}

func TestSubmitCommentChangedBeforeTheRequest(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	id := h.a.rv.rev.Comments[0].ID
	h.run(h.a.reviewWrite(nil, func(r *review.Review) error {
		return r.Edit(id, "NEW TEXT never sent", h.a.now().Add(time.Minute))
	}, nil))
	h.finishOps()
	if len(e.writes()) != 0 {
		t.Fatalf("a request was sent: %d", len(e.writes()))
	}
	if got := h.message(); got != "The comments changed. Submit again." {
		t.Errorf("message = %q", got)
	}
	c := e.prDraft().Comments[0]
	if c.State != review.Draft || c.Body != "NEW TEXT never sent" {
		t.Errorf("comment %+v", c)
	}
}

func TestSubmitCommentRemovedBeforeTheRequest(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	id := h.a.rv.rev.Comments[0].ID
	h.run(h.a.reviewWrite(nil, func(r *review.Review) error { return r.Remove(id) }, nil))
	h.finishOps()
	if len(e.writes()) != 0 || h.message() != "The comments changed. Submit again." {
		t.Errorf("writes %d, message %q", len(e.writes()), h.message())
	}
}

func TestSubmitCommentEditedDuringTheRequest(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	var h *harness
	e.fr.OnFunc(forgetest.Contains("gh", "POST", "/reviews"), func(forge.Request) forgetest.Reply {
		id := h.a.rv.rev.Comments[0].ID
		_, err := h.a.rv.store.Update(func(r *review.Review) error {
			return r.Edit(id, "NEW TEXT never sent", h.a.now().Add(time.Minute))
		})
		if err != nil {
			t.Error(err)
		}
		return forgetest.Out(`{"id":1,"html_url":"` + ghReviewURL + `"}`)
	})
	h = e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	h.finishOps()
	reqs := e.writes()
	if len(reqs) != 1 || strings.Contains(string(reqs[0].Stdin), "NEW TEXT") || !strings.Contains(string(reqs[0].Stdin), "Why upper case?") {
		t.Fatalf("requests: %+v", reqs)
	}
	c := e.prDraft().Comments[0]
	if c.State != review.Draft || c.Body != "NEW TEXT never sent" {
		t.Errorf("the edited comment must stay a draft: %+v", c)
	}
	if got := h.a.msg.text; !strings.Contains(got, "1 comment changed during the submit. It stays a draft.") || !strings.Contains(got, "Review sent") {
		t.Errorf("message = %q", got)
	}
}

func TestChangedText(t *testing.T) {
	if got := changedText(3); got != "3 comments changed during the submit. They stay drafts." {
		t.Errorf("text = %q", got)
	}
}

func TestSubmitQuitQuestionHasTheNote(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	h.command("q")
	s := h.confirmText()
	if !strings.Contains(s, "Stop Submit review and quit?") || !strings.Contains(s, textStopNote) {
		t.Fatalf("quit question:\n%s", h.screen())
	}
	h.keys("n")
	h.keys("<C-c>")
	if !strings.Contains(h.confirmText(), textStopNote) {
		t.Errorf("stop question:\n%s", h.screen())
	}
}

func TestSubmitUsesTheCapturedHashes(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	pc := h.a.stackPR()
	if pc.pair().Compare.Ref != e.head || pc.pair().Base.Ref != e.base {
		t.Fatalf("pair %+v", pc.pair())
	}
	e.repo.Git("update-ref", "refs/g9t/pr/origin/7", e.mbase)
	e.repo.Git("update-ref", "refs/remotes/origin/main", e.head)
	h.confirmed("c", "Text")
	h.finishOps()
	reqs := e.writes()
	if len(reqs) != 1 || !strings.Contains(string(reqs[0].Stdin), `"commit_id":"`+e.head+`"`) || !strings.Contains(string(reqs[0].Stdin), `"line":2`) {
		t.Errorf("requests: %+v", reqs)
	}
}

func TestChangesByKey(t *testing.T) {
	m := changesByKey([]git.FileChange{{Path: "sub/"}, {Path: "a.txt"}})
	if _, ok := m[pathKey("sub/")]; !ok {
		t.Error("no change for sub/")
	}
	if _, ok := m[pathKey("sub")]; !ok {
		t.Error("no change for sub")
	}
	if pathKey("a.txt") != "a.txt" {
		t.Error("a plain path changed")
	}
}

func TestGitLabUnsureNoteAfterApprovalKeepsTheText(t *testing.T) {
	e := newMREnv(t, glHost)
	failNotes := true
	e.fr.OnFunc(isNotes, func(forge.Request) forgetest.Reply {
		if failNotes {
			return forgetest.FailWith(1, `{"message":"502 Bad Gateway"}`, "glab: 502 Bad Gateway (HTTP 502)\n")
		}
		return forgetest.Out("{}")
	})
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t)
	h.confirmed("p", "Great")
	h.finishOps()
	want := "The merge request is approved. The result of the text is not known: glab: 502 Bad Gateway (HTTP 502)."
	if got := h.message(); !strings.HasPrefix(got, want) {
		t.Fatalf("message = %q, want the prefix %q", got, want)
	}
	s := h.screen()
	for _, want := range []string{"Not known: the result of the text.", "Do not post the text again before you check."} {
		if !strings.Contains(s, want) {
			t.Errorf("the result view has no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Failed: the text.") {
		t.Errorf("the view says that the text failed:\n%s", s)
	}
	h.keys("<Esc>")
	failNotes = false
	h.keys("<C-s>", "p")
	h.keys("<C-s>")
	if s := h.confirmText(); !strings.Contains(s, textAlreadyApprovedOnlyText) {
		t.Errorf("the approval memory is lost:\n%s", h.screen())
	}
	h.keys("y")
	h.finishOps()
	if n := e.count(isApprove); n != 1 {
		t.Errorf("approve requests = %d, want 1", n)
	}
	notes := e.fr.CallsMatching(isNotes)
	if len(notes) != 2 || !strings.Contains(string(notes[1].Stdin), "Great") {
		t.Errorf("note requests = %d, the second must carry the kept text", len(notes))
	}
}

func TestGitHubGatewayStatusShowsTheAnswerAndTheUnknownResult(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.fr.On(forgetest.Contains("gh", "POST", "/reviews"), forgetest.FailWith(1, `{"message":"Bad Gateway"}`, "gh: Bad Gateway (HTTP 502)\n"))
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	h.finishOps()
	want := "gh: Bad Gateway (HTTP 502). " + unknownResText("pull request")
	if got := h.message(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	if s := h.screen(); strings.Contains(s, "fix the cause and submit again") {
		t.Errorf("the view tells the user to submit again:\n%s", s)
	}
}

func TestPartialReasonUsesTheDescribeText(t *testing.T) {
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t, e.added())
	err := &forge.PartialError{Published: true, Err: &forge.NotSentError{Err: context.Canceled}}
	p := submitPlanned{pc: h.a.stackPR(), store: h.a.rv.store}
	h.run(h.a.submitResult(p, h.a.rv.epoch, submitDone{err: err}))
	h.send(tea.WindowSizeMsg{Width: h.a.width, Height: h.a.height})
	s := h.screen()
	if !strings.Contains(s, "Reason: Canceled.") || strings.Contains(s, "context canceled") {
		t.Errorf("the result view has the wrong reason:\n%s", s)
	}
}
