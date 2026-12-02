package app

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

func TestPRTableGitHub(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	list, err := os.ReadFile("../../forge/testdata/github/list.json")
	if err != nil {
		t.Fatal(err)
	}
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(string(list)))
	h := e.harness(140, 30)
	h.command("pr")
	s := h.screen()
	for _, want := range []string{
		"NUMBER", "TITLE", "AUTHOR", "BRANCH", "STATE", "AGE",
		"#123 Add login form", "alice", "feature/login", "review …",
		"#120 Draft: Bump x from 1.2.2 to 1.2.3", "app/dependabot",
		"#118 Fix typo in README", "carol", "fix-typo", "approved",
		"View: pr(3)", "Base: main", "Compare: #118 fix-typo",
	} {
		if !strings.Contains(squash(s), want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if sc, ok := h.top().(*prScreen); !ok || sc.tree() != nil {
		t.Errorf("top = %T", h.top())
	}
	h.keys("jj")
	if !strings.Contains(squash(h.screen()), "Compare: #120 dependabot/go_modules/x-1.2.3") {
		t.Errorf("legend does not follow the cursor:\n%s", h.legend())
	}
}

func TestPRTableChecksSigns(t *testing.T) {
	for _, tc := range []struct{ checks, want string }{
		{forge.ChecksPass, "review ✓"}, {forge.ChecksFail, "review ✗"}, {forge.ChecksPending, "review …"}, {forge.ChecksNone, "review"},
	} {
		if got := prState(forge.PR{Review: forge.ReviewPending, Checks: tc.checks}); got != tc.want {
			t.Errorf("%q: got %q", tc.checks, got)
		}
	}
	if got := prState(forge.PR{Review: forge.ReviewChanges}); got != "changes" {
		t.Errorf("changes: %q", got)
	}
	if got := prState(forge.PR{Checks: forge.ChecksPass}); got != "✓" {
		t.Errorf("checks only: %q", got)
	}
	if got := prState(forge.PR{}); got != "" {
		t.Errorf("empty: %q", got)
	}
}

func TestPRTableGitLab(t *testing.T) {
	e := newPREnv(t, "https://gitlab.com/acme/tools/g9t.git")
	list, err := os.ReadFile("../../forge/testdata/gitlab/list.json")
	if err != nil {
		t.Fatal(err)
	}
	e.fr.On(forgetest.Contains("glab", "merge_requests?state=opened"), forgetest.Out(string(list)))
	e.fr.On(forgetest.Contains("glab", "user"), forgetest.Out(`{"username":"me"}`))
	h := e.harness(140, 30)
	h.command("mr")
	s := squash(h.screen())
	for _, want := range []string{"!133 Add review pane", "bob", "feature/review-pane", "changes", "!134 Draft: old flag", "!135 Draft: Plain", "View: mr(3)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
}

func TestPRTableEmpty(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out("[]"))
	h := e.harness(120, 24)
	h.command("pr")
	if !strings.Contains(h.screen(), "No open pull requests") || !strings.Contains(squash(h.screen()), "View: pr(0)") {
		t.Errorf("empty table:\n%s", h.screen())
	}
	e2 := newPREnv(t, "https://gitlab.com/acme/tools.git")
	e2.fr.On(forgetest.Contains("glab", "merge_requests?state"), forgetest.Out("[]"))
	e2.fr.On(forgetest.Contains("glab", "user"), forgetest.Out(`{"username":"me"}`))
	h2 := e2.harness(120, 24)
	h2.command("mr")
	if !strings.Contains(h2.screen(), "No open merge requests") {
		t.Errorf("empty table:\n%s", h2.screen())
	}
}

func TestPRLoadingMessage(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.fr.On(forgetest.Any(), forgetest.Fail(1, "glab: unreachable"))
	h := e.harness(120, 24)
	h.keys(":")
	h.typeText("mr")
	_, cmd := h.a.Update(keyMsg("<CR>"))
	if got := h.message(); got != "Loading merge requests..." {
		t.Errorf("message = %q", got)
	}
	h.run(cmd)
	h.command("pr")
	_, cmd = h.a.Update(keyMsg("<C-l>"))
	if got := h.message(); got != "Loading pull requests..." {
		t.Errorf("message = %q", got)
	}
	h.run(cmd)
}

func TestPRRefreshKeepsTheKind(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	if !strings.Contains(squash(h.screen()), "View: pr(2)") {
		t.Fatalf("github table:\n%s", h.screen())
	}
	e.repo.Git("remote", "set-url", "origin", "https://gitlab.com/acme/tools.git")
	h.keys("<C-l>")
	if !strings.Contains(squash(h.screen()), "View: pr(2)") {
		t.Errorf("the refresh changed the kind:\n%s", h.screen())
	}
	calls := e.fr.CallsMatching(forgetest.Cmd("gh", "auth", "token", "--hostname", "gitlab.com"))
	if len(calls) != 1 {
		t.Errorf("%d gh checks for gitlab.com after the refresh, want 1", len(calls))
	}
	if len(e.fr.CallsMatching(func(r forge.Request) bool { return r.Tool == "glab" })) != 0 {
		t.Errorf("glab ran after the refresh of a pr table")
	}
}

func TestPRDetectionIsCached(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	first := h.a.fg.clients[forge.GitHub]
	if first == nil {
		t.Fatal("no cached client")
	}
	e.repo.Git("remote", "set-url", "origin", "https://gitlab.com/acme/tools.git")
	h.command("pr")
	if h.a.fg.clients[forge.GitHub] != first {
		t.Error(":pr detected again")
	}
}

func TestPRDescription(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	h.keys("s")
	s := h.screen()
	if h.top().name() != "description" || !strings.Contains(s, "Adds the login.") || !strings.Contains(s, "Fixes #9") ||
		!strings.Contains(squash(s), "View: pr(2) > #7 Add login") {
		t.Errorf("description:\n%s", s)
	}
	h.keys("<Esc>")
	e.fr.On(forgetest.Cmd("gh", "pr", "view", "7"), forgetest.Out(e.ghView(e.head, "")))
	if _, ok := h.top().(*prScreen); !ok {
		t.Fatalf("top = %T", h.top())
	}
}

func TestPRDescriptionEmpty(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(e.ghList(e.head)))
	e.fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.Out(e.ghView(e.head, "")))
	h := e.harness(140, 24)
	h.command("pr")
	h.keys("s")
	if !strings.Contains(h.screen(), "No description") {
		t.Errorf("empty description:\n%s", h.screen())
	}
}

func TestPRYank(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	h.keys("yu", "yn", "yb")
	got := h.copied()
	want := []string{"https://github.com/acme/tool/pull/7", "7", "feat/login"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("copied %q, want %q", got, want)
	}
	h.keys("y")
	for _, w := range []string{"URL", "number", "head branch"} {
		if !strings.Contains(h.screen(), w) {
			t.Errorf("menu has no %q:\n%s", w, h.screen())
		}
	}
}

func TestPRSelectDoesNothing(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	h.keys("V", "j")
	h.keys("yn")
	if got := h.copied(); len(got) != 1 || got[0] != "7\n8" {
		t.Errorf("copied %q", got)
	}
}

func TestPRNoRequestInUpdate(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	step := func(name string, msg tea.Msg) {
		t.Helper()
		before := len(e.fr.Calls())
		_, cmd := h.a.Update(msg)
		if got := len(e.fr.Calls()); got != before {
			t.Errorf("%s: %d requests in Update", name, got-before)
		}
		h.run(cmd)
	}
	h.keys(":")
	h.typeText("pr")
	step("enter the command", keyMsg("<CR>"))
	step("refresh", keyMsg("<C-l>"))
	step("description", keyMsg("s"))
	h.keys("<Esc>")
	step("open", keyMsg("<CR>"))
	h.finishOps()
	h.keys("<Esc>")
	step("commits", keyMsg("c"))
	h.finishOps()
	if len(e.fr.Calls()) == 0 {
		t.Error("no request at all")
	}
}

func TestPRFailures(t *testing.T) {
	t.Run("no remote", func(t *testing.T) {
		e := newPREnv(t, prRemoteURL)
		e.repo.Git("remote", "remove", "origin")
		h := e.harness(120, 24)
		h.command("pr")
		if got := h.message(); got != "No remote named origin" {
			t.Errorf("message = %q", got)
		}
		if len(e.fr.Calls()) != 0 {
			t.Error("a request went to the forge")
		}
	})
	t.Run("an unknown host is used as it is", func(t *testing.T) {
		e := newPREnv(t, "https://git.example.org/acme/tool.git")
		e.answerGitHub(e.head)
		h := e.harness(120, 24)
		h.command("pr")
		if n := e.count(forgetest.Cmd("gh", "auth", "token", "--hostname", "git.example.org")); n != 1 {
			t.Errorf("%d gh calls with the host git.example.org, want 1", n)
		}
		if got := h.top().name(); got != "pr" {
			t.Errorf("view %q", got)
		}
	})
	t.Run("tool missing", func(t *testing.T) {
		e := newPREnv(t, prRemoteURL)
		e.fr.On(forgetest.Cmd("gh"), forgetest.NoTool("gh"))
		h := e.harness(120, 24)
		h.command("pr")
		if got := h.message(); got != "gh is not installed" {
			t.Errorf("message = %q", got)
		}
	})
	t.Run("no login", func(t *testing.T) {
		e := newPREnv(t, prRemoteURL)
		e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Fail(1, "no oauth token found for github.com\nRun gh auth login\n"))
		h := e.harness(120, 24)
		h.command("pr")
		if got := h.message(); got != "gh has no login for github.com. Run: gh auth login --hostname github.com" {
			t.Errorf("message = %q", got)
		}
		if h.top().name() != "output" || !strings.Contains(h.screen(), "no oauth token found") {
			t.Errorf("no output view:\n%s", h.screen())
		}
	})
	t.Run("http error", func(t *testing.T) {
		e := newPREnv(t, prRemoteURL)
		e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
		e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Fail(1, "gh: Bad Gateway (HTTP 502)"))
		h := e.harness(120, 24)
		h.command("pr")
		if got := h.message(); !strings.Contains(got, "HTTP 502") {
			t.Errorf("message = %q", got)
		}
		if !strings.Contains(h.screen(), "HTTP 502") {
			t.Errorf("the table does not keep the reason:\n%s", h.screen())
		}
	})
}

func TestPRFilter(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	h.keys("/")
	h.typeText("other")
	h.keys("<CR>")
	s := h.screen()
	if !strings.Contains(s, "Other work") || strings.Contains(s, "Add login") {
		t.Errorf("filter:\n%s", s)
	}
	h.keys("<Esc>")
	if !strings.Contains(h.screen(), "Add login") {
		t.Errorf("filter stays:\n%s", h.screen())
	}
}

func TestPRRefreshOnlyManual(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 24)
	h.command("pr")
	lists := func() int { return e.count(forgetest.Cmd("gh", "pr", "list")) }
	if lists() != 1 {
		t.Fatalf("lists = %d", lists())
	}
	h.keys("j")
	h.poll()
	h.focus(false)
	h.focus(true)
	e.repo.Write("zzz.txt", "x\n")
	h.poll()
	if lists() != 1 {
		t.Errorf("a poll or a focus loaded the table: %d", lists())
	}
	h.keys("<C-l>")
	if lists() != 2 {
		t.Errorf("<C-l> did not load: %d", lists())
	}
	if !strings.Contains(h.screen(), "> #8") && !strings.Contains(squash(h.screen()), "Compare: #8 other") {
		t.Errorf("the cursor lost its row:\n%s", h.screen())
	}
}

func TestPRCommandCompletion(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	h := e.harness(120, 24)
	for in, want := range map[string]string{"p": "r", "m": "r", "pr": "", "re": "view", "rem": "otes", "rev": "iew"} {
		if got := h.a.complete(in); got != want {
			t.Errorf("complete(%q) = %q, want %q", in, got, want)
		}
	}
	h.command("pr extra")
	if got := h.message(); got != "Usage: :pr" {
		t.Errorf("message = %q", got)
	}
}

func TestPRHelp(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 60)
	h.command("pr")
	h.keys("?")
	s := h.screen()
	for _, want := range []string{"pull request table", "show-commits", "description", "yu", "head branch", "open"} {
		if !strings.Contains(s, want) {
			t.Errorf("help has no %q:\n%s", want, s)
		}
	}
	for _, want := range []string{"\n  :pr\n", "\n  :mr\n"} {
		if !strings.Contains(h.a.helpText(), want) {
			t.Errorf("the command list has no %q", want)
		}
	}
}
