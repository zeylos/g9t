package app

import (
	"os"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

const otherHostURL = "https://git.example.org/acme/tool.git"

func isTool(tool string) forgetest.Matcher {
	return func(r forge.Request) bool { return r.Tool == tool }
}

func (e *prEnv) answerGitLabList() {
	list, err := os.ReadFile("../../forge/testdata/gitlab/list.json")
	if err != nil {
		e.t.Fatal(err)
	}
	e.fr.On(forgetest.Contains("glab", "merge_requests?state=opened"), forgetest.Out(string(list)))
	e.fr.On(forgetest.Contains("glab", "user"), forgetest.Out(`{"username":"me"}`))
}

func TestPROnAnUnknownHostCallsGhWithThatHost(t *testing.T) {
	e := newPREnv(t, otherHostURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	if !strings.Contains(squash(h.screen()), "View: pr(2)") {
		t.Fatalf("no table:\n%s", h.screen())
	}
	if n := e.count(forgetest.Cmd("gh", "auth", "token", "--hostname", "git.example.org")); n != 1 {
		t.Errorf("%d gh login checks for git.example.org, want 1", n)
	}
	if n := e.count(forgetest.Cmd("gh", "pr", "list", "-R", "git.example.org/acme/tool")); n != 1 {
		t.Errorf("%d gh list calls with -R git.example.org/acme/tool, want 1", n)
	}
	if n := e.count(isTool("glab")); n != 0 {
		t.Errorf("glab ran %d times", n)
	}
}

func TestMROnAGitHubURLCallsGlabAndNeverGh(t *testing.T) {
	e := newMREnv(t, prRemoteURL)
	e.answerGitLabList()
	h := e.harness(140, 24)
	h.command("mr")
	s := squash(h.screen())
	if !strings.Contains(s, "View: mr(3)") || !strings.Contains(s, "!133 Add review pane") {
		t.Fatalf("no merge request table:\n%s", h.screen())
	}
	if n := e.count(forgetest.Cmd("glab", "api", "--hostname", "github.com")); n == 0 {
		t.Error("glab did not get the host github.com")
	}
	if n := e.count(isTool("gh")); n != 0 {
		t.Errorf("gh ran %d times", n)
	}
}

func TestPRThenMREachUseTheirOwnToolAndWords(t *testing.T) {
	for _, first := range []string{"pr", "mr"} {
		t.Run(first+" first", func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			e.answerGitLabList()
			h := e.harness(140, 24)
			order := []string{first, "mr"}
			if first == "mr" {
				order[1] = "pr"
			}
			words := map[string][]string{
				"pr": {"View: pr(2)", "#7 Add login"},
				"mr": {"View: mr(3)", "!133 Add review pane"},
			}
			other := map[string]string{"pr": "!", "mr": "#"}
			for _, cmd := range order {
				h.command(cmd)
				s := squash(h.screen())
				for _, want := range words[cmd] {
					if !strings.Contains(s, want) {
						t.Errorf(":%s: no %q:\n%s", cmd, want, h.screen())
					}
				}
				if strings.Contains(s, other[cmd]+"7 ") || strings.Contains(s, other[cmd]+"133 ") {
					t.Errorf(":%s shows the number mark of the other kind:\n%s", cmd, h.screen())
				}
				ps, ok := h.top().(*prScreen)
				if !ok || ps.client == nil || ps.client.repo.Kind.Tool() != map[string]string{"pr": "gh", "mr": "glab"}[cmd] {
					t.Errorf(":%s: client %+v", cmd, ps)
				}
			}
			if h.a.fg.clients[forge.GitHub] == nil || h.a.fg.clients[forge.GitLab] == nil ||
				h.a.fg.clients[forge.GitHub].repo.Kind != forge.GitHub || h.a.fg.clients[forge.GitLab].repo.Kind != forge.GitLab {
				t.Errorf("clients %+v", h.a.fg.clients)
			}
			for _, r := range e.fr.CallsMatching(forgetest.Any()) {
				if r.Tool == "gh" && strings.Contains(strings.Join(r.Args, " "), "merge_requests") {
					t.Errorf("gh got a GitLab request: %v", r.Args)
				}
				if r.Tool == "glab" && strings.Contains(strings.Join(r.Args, " "), "pr list") {
					t.Errorf("glab got a GitHub request: %v", r.Args)
				}
			}
		})
	}
}

func TestRefreshOfAnMRTableKeepsTheKind(t *testing.T) {
	e := newMREnv(t, prRemoteURL)
	e.answerGitLabList()
	h := e.harness(140, 24)
	h.command("mr")
	h.keys("<C-l>")
	if !strings.Contains(squash(h.screen()), "View: mr(3)") {
		t.Errorf("the refresh changed the view:\n%s", h.screen())
	}
	if n := e.count(forgetest.Contains("glab", "merge_requests?state=opened")); n != 2 {
		t.Errorf("%d glab lists, want 2", n)
	}
	if n := e.count(isTool("gh")); n != 0 {
		t.Errorf("gh ran %d times", n)
	}
}

func TestTableOfTheOtherKindOpensOverAPullRequestDiff(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerGitLabList()
	h := e.harness(150, 40)
	openedPR(t, e, h)
	if h.a.stackPR() == nil || h.a.stackPR().noun() != "pull request" {
		t.Fatal("no pull request on the stack")
	}
	h.command("mr")
	ps, ok := h.top().(*prScreen)
	if !ok || ps.kind != forge.GitLab || ps.client == nil || ps.client.repo.Kind != forge.GitLab {
		t.Fatalf("top %T, %+v", h.top(), ps)
	}
	if h.a.stackPR() != nil {
		t.Error("the pull request of the other kind stays on the stack")
	}
	if got := h.a.nounNow(); got != "merge request" {
		t.Errorf("noun %q", got)
	}
	s := squash(h.screen())
	if !strings.Contains(s, "View: mr(3)") || !strings.Contains(s, "!133") || strings.Contains(s, "#7") {
		t.Errorf("table:\n%s", h.screen())
	}
}

func TestLoginErrorOfEachToolHasTheHintInTheOutputView(t *testing.T) {
	cases := []struct {
		name, cmd, first, hint string
		prep                   func(e *prEnv)
	}{
		{"gh", "pr", "gh has no login for github.com. Run: gh auth login --hostname github.com", "If the remote is a GitLab, use :mr.",
			func(e *prEnv) {
				e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Fail(1, "You are not logged into any GitHub hosts.\n"))
			}},
		{"glab", "mr", "glab has no login for github.com. Run: glab auth login --hostname github.com", "If the remote is a GitHub, use :pr.",
			func(e *prEnv) {
				e.fr.On(forgetest.Contains("glab", "user"), forgetest.FailWith(1, `{"message":"401 Unauthorized"}`, "glab: 401 Unauthorized (HTTP 401)\n"))
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			c.prep(e)
			h := e.harness(140, 30)
			h.command(c.cmd)
			h.settle()
			if got := h.a.msg.text; got != c.first {
				t.Errorf("message %q, want %q", got, c.first)
			}
			out, ok := h.top().(*textScreen)
			if !ok || out.name() != "output" {
				t.Fatalf("top view is %s:\n%s", h.top().name(), h.screen())
			}
			if !strings.HasPrefix(out.content, "Pull requests\n\n"+c.first) && !strings.HasPrefix(out.content, "Merge requests\n\n"+c.first) {
				t.Errorf("output starts %q", out.content)
			}
			if !strings.HasSuffix(strings.TrimSpace(out.content), "\n\n"+c.hint) {
				t.Errorf("output lacks the hint at its end:\n%s", out.content)
			}
		})
	}
}

func TestGitHubPathErrorOnPR(t *testing.T) {
	e := newPREnv(t, "https://git.example.org/group/sub/tool.git")
	h := e.harness(140, 24)
	h.command("pr")
	h.settle()
	want := "The repository path group/sub/tool is not a GitHub path (owner/name). If the remote is a GitLab, use :mr."
	if h.a.msg.text != want || h.a.msg.kind != chrome.Warning {
		t.Errorf("message %q (kind %v), want %q as a warning", h.a.msg.text, h.a.msg.kind, want)
	}
	if n := e.count(forgetest.Any()); n != 0 {
		t.Errorf("%d tool calls", n)
	}
}

func TestMRKeepsAGitLabPathWithSubgroups(t *testing.T) {
	e := newMREnv(t, "https://git.example.org/group/sub/tool.git")
	e.answerGitLabList()
	h := e.harness(140, 24)
	h.command("mr")
	if !strings.Contains(squash(h.screen()), "View: mr(3)") {
		t.Fatalf("no table:\n%s", h.screen())
	}
	if n := e.count(forgetest.Contains("glab", "projects/group%2Fsub%2Ftool/merge_requests")); n != 1 {
		t.Errorf("%d list calls with the project group/sub/tool", n)
	}
}

func TestTypedCommandWithNoToolGivesTheWarning(t *testing.T) {
	for _, c := range []struct{ cmd, tool string }{{"pr", "gh"}, {"mr", "glab"}} {
		t.Run(c.cmd, func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.fr.On(forgetest.Any(), forgetest.NoTool(c.tool))
			h := e.harness(140, 24)
			h.a.onPath = toolsOnPath()
			h.command(c.cmd)
			h.settle()
			want := c.tool + " is not installed"
			if h.a.msg.text != want || h.a.msg.kind != chrome.Warning {
				t.Errorf("message %q (kind %v), want %q as a warning", h.a.msg.text, h.a.msg.kind, want)
			}
			if got := h.top().name(); got != c.cmd {
				t.Errorf("view %q, want %q", got, c.cmd)
			}
		})
	}
}

func TestCommandCompletionOfPAndM(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 24)
	for in, want := range map[string]string{"p": "r", "m": "r", "pr": "", "mr": ""} {
		if got := h.a.complete(in); got != want {
			t.Errorf("complete(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHelpViewNamesTheTableOfTheKind(t *testing.T) {
	cases := []struct{ cmd, want, not string }{
		{"pr", "pull request table", "merge request table"},
		{"mr", "merge request table", "pull request table"},
	}
	for _, c := range cases {
		t.Run(c.cmd, func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			e.answerGitLabList()
			h := e.harness(140, 60)
			h.command(c.cmd)
			h.keys("?")
			s := h.screen()
			if !strings.Contains(s, c.want) || strings.Contains(s, c.not) {
				t.Errorf("help of :%s:\n%s", c.cmd, s)
			}
		})
	}
}

func TestDraftFileOfTheOtherKindIsNotLoadedAndNotSent(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	srv := &glServer{}
	e.answerGitLab(srv)
	gh := e.openSubmit(t, e.added())
	path := gh.a.rv.store.Path()
	before := readFile(t, path)
	if !strings.Contains(before, `"forge": "github"`) {
		t.Fatalf("the draft file has no forge github:\n%s", before)
	}

	e.cmd = "mr"
	h := e.harness(150, 40)
	h.command("mr")
	h.keys("<CR>")
	h.finishOps()
	want := "The draft file " + path + " is a GitHub pull request review. Move or delete it to start a GitLab merge request review of github.com/acme/tool."
	if got := h.a.msg.text; got != want || h.a.msg.kind != chrome.Warning {
		t.Errorf("message %q (kind %v), want %q", got, h.a.msg.kind, want)
	}
	if rv := h.a.rv; rv.err == nil || len(rv.rev.Comments) != 0 {
		t.Errorf("the draft was loaded: err %v, %d comments", rv.err, len(rv.rev.Comments))
	}
	h.keys("S", "p")
	h.keys("<C-s>")
	h.keys("y")
	h.finishOps()
	if len(srv.posts) != 0 {
		t.Errorf("%d requests were sent: %v", len(srv.posts), srv.posts)
	}
	if after := readFile(t, path); after != before {
		t.Errorf("the draft file changed:\n%s", after)
	}
}

func TestRemoveOfOriginThenMR(t *testing.T) {
	e := newMREnv(t, prRemoteURL)
	e.answerGitLabList()
	h := e.harness(140, 30)
	h.command("mr")
	if h.a.fg.clients[forge.GitLab] == nil {
		t.Fatal("the table did not keep the client")
	}
	h.command("remotes")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	if h.hasClients() {
		t.Fatal("the program keeps a client after the remove of origin")
	}
	h.command("mr")
	h.settle()
	if got := h.a.msg.text; got != "No remote named origin" {
		t.Errorf("message after :mr %q", got)
	}
	if h.top().name() != "mr" {
		t.Errorf("top view %s", h.top().name())
	}
}

func TestSameReviewNeedsTheSameForge(t *testing.T) {
	t.Parallel()
	a := review.Target{Kind: review.TargetPullRequest, Remote: "origin", Number: 7, Forge: review.ForgeGitHub, Host: "github.com", Repo: "acme/tool"}
	b := a
	if !sameReview(a, b) {
		t.Fatal("equal targets differ")
	}
	b.Forge = review.ForgeGitLab
	if sameReview(a, b) {
		t.Error("two targets of a different kind are the same review")
	}
}

func TestMRChecksOfAHostOfTheOtherKindShowTheHint(t *testing.T) {
	html := "<!DOCTYPE html><html><body>Not a GitLab</body></html>"
	cases := []struct {
		name  string
		reply forgetest.Reply
		first string
		hint  bool
	}{
		{"404", forgetest.FailWith(1, `{"message":"404 Not Found"}`, "glab: 404 Not Found (HTTP 404)\n"), "glab: 404 Not Found (HTTP 404)", true},
		{"html", forgetest.Out(html), "glab output is not valid JSON (not JSON): " + html, true},
		{"403", forgetest.FailWith(1, `{"error":"insufficient_scope","error_description":"The request requires higher privileges."}`, "glab: insufficient_scope (HTTP 403)\n"), "glab: insufficient_scope (HTTP 403): The request requires higher privileges.", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newMREnv(t, prRemoteURL)
			e.fr.On(forgetest.Contains("glab", " user"), c.reply)
			h := e.harness(160, 30)
			h.command("mr")
			h.settle()
			if h.a.msg.text != c.first {
				t.Errorf("message %q, want %q", h.a.msg.text, c.first)
			}
			out, ok := h.top().(*textScreen)
			if !ok || strings.HasSuffix(strings.TrimSpace(out.content), "\n\nIf the remote is a GitHub, use :pr.") != c.hint {
				t.Errorf("output view:\n%v", h.screen())
			}
		})
	}
}
