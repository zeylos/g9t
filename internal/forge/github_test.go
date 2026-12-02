package forge_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

const (
	ghHost = "github.example.com"
	ghHead = "2222222222222222222222222222222222222222"
)

var ghRepo = forge.Repo{Kind: forge.GitHub, Host: ghHost, Path: "acme/widget", Remote: "origin"}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "github", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func checkCalls(t testing.TB, calls []forge.Request) {
	t.Helper()
	for _, c := range calls {
		line := c.Tool + " " + strings.Join(c.Args, " ")
		if strings.Contains(line, "{owner}") || strings.Contains(line, "{repo}") ||
			strings.Contains(string(c.Stdin), "{owner}") || strings.Contains(string(c.Stdin), "{repo}") {
			t.Errorf("placeholder in request: %s", line)
		}
		if c.Dir != "" {
			t.Errorf("request has a directory: %s", line)
		}
		var want []string
		switch c.Args[0] {
		case "pr":
			want = []string{"-R", ghHost + "/acme/widget"}
		case "api", "auth":
			want = []string{"--hostname", ghHost}
		default:
			t.Errorf("unexpected command: %s", line)
			continue
		}
		if !hasRun(c.Args, want) {
			t.Errorf("request without %v: %s", want, line)
		}
	}
}

func hasRun(args, run []string) bool {
	for i := 0; i+len(run) <= len(args); i++ {
		if slices.Equal(args[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

func newGH(t *testing.T) (forge.Forge, *forgetest.FakeRunner) {
	t.Helper()
	fr := forgetest.NewFakeRunner(t)
	f, err := forge.New(ghRepo, fr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { checkCalls(t, fr.Calls()) })
	return f, fr
}

func onlyCall(t *testing.T, fr *forgetest.FakeRunner) forge.Request {
	t.Helper()
	calls := fr.Calls()
	if len(calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(calls))
	}
	return calls[0]
}

func headIs(fr *forgetest.FakeRunner, head string) {
	fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.Out(`{"headRefOid":"`+head+`"}`))
}

func postCall(t *testing.T, fr *forgetest.FakeRunner) forge.Request {
	t.Helper()
	for _, c := range fr.Calls() {
		if slices.Contains(c.Args, "POST") {
			return c
		}
	}
	t.Fatal("no POST request")
	return forge.Request{}
}

func wantArgs(t *testing.T, got forge.Request, want ...string) {
	t.Helper()
	if got.Tool != "gh" || !slices.Equal(got.Args, want) {
		t.Errorf("request = %s %q\nwant      gh %q", got.Tool, got.Args, want)
	}
	if len(got.Env) != 0 || got.Dir != "" {
		t.Errorf("env %v dir %q, want none", got.Env, got.Dir)
	}
}

func TestGitHubNewRejectsBadPath(t *testing.T) {
	for _, path := range []string{"", "acme", "acme/", "/widget", "a/b/c"} {
		if _, err := forge.New(forge.Repo{Kind: forge.GitHub, Host: ghHost, Path: path}, forgetest.NewFakeRunner(t)); err == nil {
			t.Errorf("path %q: no error", path)
		}
	}
	if _, err := forge.New(forge.Repo{Kind: forge.GitHub, Path: "a/b"}, forgetest.NewFakeRunner(t)); err == nil {
		t.Error("no host: no error")
	}
}

func TestGitHubHeadRefAndRepo(t *testing.T) {
	f, _ := newGH(t)
	if got := f.HeadRef(42); got != "refs/pull/42/head" {
		t.Errorf("HeadRef = %q", got)
	}
	if f.Repo() != ghRepo {
		t.Errorf("Repo = %+v", f.Repo())
	}
}

func TestGitHubCheck(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("gho_secret\n"))
		if err := f.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		wantArgs(t, onlyCall(t, fr), "auth", "token", "--hostname", ghHost)
	})
	t.Run("no tool", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.NoTool("gh"))
		if err := f.Check(context.Background()); !errors.Is(err, forge.ErrNoTool) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no login", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Fail(1, "no oauth token found for "+ghHost))
		err := f.Check(context.Background())
		var le *forge.LoginError
		if !errors.As(err, &le) || !errors.Is(err, forge.ErrNoLogin) {
			t.Fatalf("err = %T %v", err, err)
		}
		want := "gh has no login for " + ghHost + ". Run: gh auth login --hostname " + ghHost
		if err.Error() != want {
			t.Errorf("text = %q, want %q", err.Error(), want)
		}
	})
	t.Run("exit 4", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Fail(4, "To get started with GitHub CLI, please run:  gh auth login"))
		if err := f.Check(context.Background()); !errors.Is(err, forge.ErrNoLogin) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("token never in the error", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.FailWith(1, "gho_secret", "no oauth token found"))
		err := f.Check(context.Background())
		line, full := forge.Describe(err)
		if strings.Contains(line+full, "gho_secret") {
			t.Errorf("token in error: %q %q", line, full)
		}
	})
}

func TestGitHubViewer(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Cmd("gh", "api"), forgetest.Out("alice\n"))
		got, err := f.Viewer(context.Background())
		if err != nil || got != "alice" {
			t.Fatalf("got %q, %v", got, err)
		}
		wantArgs(t, onlyCall(t, fr), "api", "--hostname", ghHost, "user", "--jq", ".login")
	})
	t.Run("empty", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out("\n"))
		_, err := f.Viewer(context.Background())
		var oe *forge.OutputError
		if !errors.As(err, &oe) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("401", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.FailWith(1, `{"message":"Bad credentials","status":"401"}`, "gh: Bad credentials (HTTP 401)"))
		_, err := f.Viewer(context.Background())
		if !errors.Is(err, forge.ErrNoLogin) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestGitHubList(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(fixture(t, "list.json")))
	got, err := f.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wantArgs(t, onlyCall(t, fr), "pr", "list", "-R", ghHost+"/acme/widget", "--state", "open", "-L", "100", "--json",
		"number,title,author,headRefName,baseRefName,headRefOid,isDraft,reviewDecision,updatedAt,url,statusCheckRollup,isCrossRepository")
	want := []forge.PR{
		{Number: 118, Title: "Fix typo in README", Author: "carol", HeadBranch: "fix-typo", BaseBranch: "main",
			HeadSHA: "4444444444444444444444444444444444444444", Review: forge.ReviewApproved, Checks: forge.ChecksNone,
			Updated: time.Date(2026, 3, 5, 12, 30, 0, 0, time.UTC), URL: "https://github.com/acme/widget/pull/118", Fork: true},
		{Number: 123, Title: "Add login form", Author: "alice", HeadBranch: "feature/login", BaseBranch: "main",
			HeadSHA: ghHead, Review: forge.ReviewPending, Checks: forge.ChecksPending,
			Updated: time.Date(2026, 3, 4, 10, 2, 11, 0, time.UTC), URL: "https://github.com/acme/widget/pull/123"},
		{Number: 120, Title: "Bump x from 1.2.2 to 1.2.3", Author: "app/dependabot", HeadBranch: "dependabot/go_modules/x-1.2.3", BaseBranch: "main",
			HeadSHA: "3333333333333333333333333333333333333333", Draft: true, Review: forge.ReviewNone, Checks: forge.ChecksNone,
			Updated: time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC), URL: "https://github.com/acme/widget/pull/120"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestGitHubListFailures(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out("[]\n"))
		got, err := f.List(context.Background())
		if err != nil || len(got) != 0 {
			t.Fatalf("got %v, %v", got, err)
		}
	})
	t.Run("bad json", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out("<html>oops</html>"))
		_, err := f.List(context.Background())
		var oe *forge.OutputError
		if !errors.As(err, &oe) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("no tool", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.NoTool("gh"))
		if _, err := f.List(context.Background()); !errors.Is(err, forge.ErrNoTool) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no login", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Fail(4, "To get started with GitHub CLI, please run:  gh auth login"))
		if _, err := f.List(context.Background()); !errors.Is(err, forge.ErrNoLogin) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("repository not found", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Fail(1, "GraphQL: Could not resolve to a Repository with the name 'acme/widget'. (repository)"))
		_, err := f.List(context.Background())
		var ee *forge.ExitError
		if !errors.As(err, &ee) || !strings.Contains(err.Error(), "Could not resolve") {
			t.Fatalf("err = %T %v", err, err)
		}
	})
}

func TestGitHubChecksReduction(t *testing.T) {
	run := func(status, conclusion string) string {
		return `{"__typename":"CheckRun","name":"x","status":"` + status + `","conclusion":"` + conclusion + `"}`
	}
	ctxt := func(state string) string {
		return `{"__typename":"StatusContext","context":"c","state":"` + state + `"}`
	}
	tests := []struct {
		name    string
		entries []string
		want    string
	}{
		{"null", nil, forge.ChecksNone},
		{"success", []string{run("COMPLETED", "SUCCESS")}, forge.ChecksPass},
		{"skipped and neutral", []string{run("COMPLETED", "SKIPPED"), run("COMPLETED", "NEUTRAL")}, forge.ChecksPass},
		{"context success", []string{ctxt("SUCCESS")}, forge.ChecksPass},
		{"failure", []string{run("COMPLETED", "FAILURE")}, forge.ChecksFail},
		{"timed out", []string{run("COMPLETED", "TIMED_OUT")}, forge.ChecksFail},
		{"action required", []string{run("COMPLETED", "ACTION_REQUIRED")}, forge.ChecksFail},
		{"cancelled", []string{run("COMPLETED", "CANCELLED")}, forge.ChecksFail},
		{"context error", []string{ctxt("ERROR")}, forge.ChecksFail},
		{"context failure", []string{ctxt("FAILURE")}, forge.ChecksFail},
		{"in progress", []string{run("IN_PROGRESS", "")}, forge.ChecksPending},
		{"queued", []string{run("QUEUED", "")}, forge.ChecksPending},
		{"waiting", []string{run("WAITING", "")}, forge.ChecksPending},
		{"requested", []string{run("REQUESTED", "")}, forge.ChecksPending},
		{"pending", []string{run("PENDING", "")}, forge.ChecksPending},
		{"context pending", []string{ctxt("PENDING")}, forge.ChecksPending},
		{"context expected", []string{ctxt("EXPECTED")}, forge.ChecksPending},
		{"stale", []string{run("COMPLETED", "STALE")}, forge.ChecksPending},
		{"pass and pending", []string{run("COMPLETED", "SUCCESS"), run("IN_PROGRESS", "")}, forge.ChecksPending},
		{"fail wins over pending", []string{run("IN_PROGRESS", ""), run("COMPLETED", "FAILURE"), ctxt("SUCCESS")}, forge.ChecksFail},
		{"pass fail pass", []string{run("COMPLETED", "SUCCESS"), ctxt("FAILURE"), run("COMPLETED", "SKIPPED")}, forge.ChecksFail},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, fr := newGH(t)
			rollup := "null"
			if tc.entries != nil {
				rollup = "[" + strings.Join(tc.entries, ",") + "]"
			}
			fr.On(forgetest.Any(), forgetest.Out(`[{"number":1,"author":{"login":"a"},"statusCheckRollup":`+rollup+`,"updatedAt":"2026-01-01T00:00:00Z"}]`))
			got, err := f.List(context.Background())
			if err != nil || len(got) != 1 {
				t.Fatalf("got %v, %v", got, err)
			}
			if got[0].Checks != tc.want {
				t.Errorf("checks = %q, want %q", got[0].Checks, tc.want)
			}
		})
	}
}

func TestGitHubReviewDecisionMapping(t *testing.T) {
	tests := map[string]string{
		"APPROVED":          forge.ReviewApproved,
		"CHANGES_REQUESTED": forge.ReviewChanges,
		"REVIEW_REQUIRED":   forge.ReviewPending,
		"":                  forge.ReviewNone,
		"SOMETHING_NEW":     forge.ReviewNone,
	}
	for decision, want := range tests {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(`[{"number":1,"reviewDecision":"`+decision+`","updatedAt":"2026-01-01T00:00:00Z"}]`))
		got, err := f.List(context.Background())
		if err != nil || len(got) != 1 {
			t.Fatalf("%q: %v, %v", decision, got, err)
		}
		if got[0].Review != want {
			t.Errorf("%q: review = %q, want %q", decision, got[0].Review, want)
		}
	}
}

func TestGitHubListMapsDraftForkAndGhost(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Any(), forgetest.Out(`[
	 {"number":1,"author":{"is_bot":true,"login":"app/"},"isDraft":true,"isCrossRepository":true,"updatedAt":"2026-01-01T00:00:00Z"},
	 {"number":2,"author":{"login":"bob"},"isDraft":false,"isCrossRepository":false,"updatedAt":"2026-01-01T00:00:00Z"}]`))
	got, err := f.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Draft || !got[0].Fork || got[0].Author != "ghost" {
		t.Errorf("first = %+v", got[0])
	}
	if got[1].Draft || got[1].Fork || got[1].Author != "bob" {
		t.Errorf("second = %+v", got[1])
	}
}

func TestGitHubGet(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.Out(fixture(t, "view.json")))
	got, err := f.Get(context.Background(), 123)
	if err != nil {
		t.Fatal(err)
	}
	wantArgs(t, onlyCall(t, fr), "pr", "view", "123", "-R", ghHost+"/acme/widget", "--json",
		"number,title,author,headRefName,baseRefName,headRefOid,isDraft,reviewDecision,updatedAt,url,statusCheckRollup,isCrossRepository,body")
	want := forge.PR{Number: 123, Title: "Add login form", Author: "alice", HeadBranch: "feature/login", BaseBranch: "main",
		HeadSHA: ghHead, Review: forge.ReviewChanges, Checks: forge.ChecksFail, Body: "Adds the login form.\n\nFixes #99",
		Updated: time.Date(2026, 3, 4, 10, 2, 11, 0, time.UTC), URL: "https://github.com/acme/widget/pull/123"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestGitHubGetFailures(t *testing.T) {
	t.Run("bad json", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(`{"number":`))
		_, err := f.Get(context.Background(), 1)
		var oe *forge.OutputError
		if !errors.As(err, &oe) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("empty output", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(""))
		_, err := f.Get(context.Background(), 1)
		var oe *forge.OutputError
		if !errors.As(err, &oe) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("no tool", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.NoTool("gh"))
		if _, err := f.Get(context.Background(), 1); !errors.Is(err, forge.ErrNoTool) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("graphql not found", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Fail(1, "GraphQL: Could not resolve to a PullRequest with the number of 99999. (repository.pullRequest)"))
		_, err := f.Get(context.Background(), 99999)
		if err == nil || !strings.Contains(err.Error(), "Could not resolve to a PullRequest") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestGitHubThreads(t *testing.T) {
	f, fr := newGH(t)
	out := fixture(t, "threads_page1.json") + fixture(t, "threads_page2.json")
	fr.On(forgetest.Cmd("gh", "api", "graphql"), forgetest.Out(out))
	got, err := f.Threads(context.Background(), 123)
	if err != nil || len(got) != 4 {
		t.Fatalf("got %d threads, %v", len(got), err)
	}
	call := onlyCall(t, fr)
	last := len(call.Args) - 1
	wantArgs(t, forge.Request{Tool: call.Tool, Args: call.Args[:last]},
		"api", "graphql", "--hostname", ghHost, "--paginate", "-f", "owner=acme", "-f", "name=widget", "-F", "number=123", "-f")
	if !strings.HasPrefix(call.Args[last], "query=query ReviewThreads(") {
		t.Errorf("last argument = %q", call.Args[last])
	}
}

func TestGitHubThreadsQueryShape(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Any(), forgetest.Out(fixture(t, "threads_empty.json")))
	if _, err := f.Threads(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	args := onlyCall(t, fr).Args
	q := args[len(args)-1]
	if !strings.HasPrefix(q, "query=query ReviewThreads(") {
		t.Fatalf("last argument = %q", q)
	}
	if n := strings.Count(q, "pageInfo"); n != 1 {
		t.Errorf("pageInfo count = %d, want 1", n)
	}
	if !strings.Contains(q, "reviewThreads(first: 100, after: $endCursor)") || !strings.Contains(q, "comments(first: 100)") {
		t.Errorf("query = %s", q)
	}
	if strings.Index(q, "pageInfo") > strings.Index(q, "nodes") {
		t.Error("pageInfo is after nodes")
	}
	if !hasRun(args, []string{"-F", "number=7"}) || !hasRun(args, []string{"-f", "owner=acme", "-f", "name=widget"}) {
		t.Errorf("variables are wrong: %q", args[:len(args)-1])
	}
}

func TestGitHubThreadsMapping(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Any(), forgetest.Out(fixture(t, "threads_page1.json")+"\n"+fixture(t, "threads_page2.json")))
	got, err := f.Threads(context.Background(), 123)
	if err != nil {
		t.Fatal(err)
	}
	ts := func(h, m int) time.Time { return time.Date(2026, 3, 4, h, m, 0, 0, time.UTC) }
	want := []forge.Thread{
		{ID: "PRRT_kwDOAAAAAc5aaa", Path: "src/login.go", Side: forge.SideNew, Line: 24, StartLine: 22, Comments: []forge.ThreadComment{
			{Author: "bob", Body: "This can be nil.", Created: ts(11, 5)},
			{Author: "alice", Body: "Fixed in the next push.", Created: ts(12, 0)},
			{Author: "bob", Body: "Thanks.", Created: ts(12, 30)},
		}},
		{ID: "PRRT_kwDOAAAAAc5bbb", Path: "src/old.go", Side: forge.SideOld, Line: 12, Comments: []forge.ThreadComment{
			{Author: "bob", Body: "Why was this removed?", Created: ts(11, 6)},
		}},
		{ID: "PRRT_kwDOAAAAAc5ccc", Path: "src/main.go", Side: forge.SideNew, Line: 5, Resolved: true, Comments: []forge.ThreadComment{
			{Author: "bob", Body: "Rename this.", Created: time.Date(2026, 3, 3, 10, 0, 0, 0, time.UTC)},
		}},
		{ID: "PRRT_kwDOAAAAAc5ddd", Path: "README.md", Side: forge.SideNew, Outdated: true, Comments: []forge.ThreadComment{
			{Author: "ghost", Body: "Typo.", Created: time.Date(2026, 3, 3, 16, 0, 0, 0, time.UTC)},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestGitHubThreadsFlags(t *testing.T) {
	tests := []struct {
		name         string
		json         string
		wantOutdated bool
		wantResolved bool
		wantLine     int
	}{
		{"outdated flag", `"isOutdated":true,"line":9`, true, false, 9},
		{"null line", `"isOutdated":false,"line":null`, true, false, 0},
		{"resolved", `"isResolved":true,"isOutdated":false,"line":3`, false, true, 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, fr := newGH(t)
			fr.On(forgetest.Any(), forgetest.Out(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[
			 {"id":"T","path":"a.go","diffSide":"RIGHT",`+tc.json+`,"comments":{"nodes":[]}}]}}}}}`))
			got, err := f.Threads(context.Background(), 1)
			if err != nil || len(got) != 1 {
				t.Fatalf("got %v, %v", got, err)
			}
			if got[0].Outdated != tc.wantOutdated || got[0].Resolved != tc.wantResolved || got[0].Line != tc.wantLine {
				t.Errorf("thread = %+v", got[0])
			}
		})
	}
}

func TestGitHubThreadsEmpty(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Any(), forgetest.Out(fixture(t, "threads_empty.json")))
	got, err := f.Threads(context.Background(), 1)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestGitHubThreadsFailures(t *testing.T) {
	t.Run("bad json", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(`{"data":`))
		_, err := f.Threads(context.Background(), 1)
		var oe *forge.OutputError
		if !errors.As(err, &oe) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("second page is bad", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(fixture(t, "threads_page1.json")+"not json"))
		_, err := f.Threads(context.Background(), 1)
		var oe *forge.OutputError
		if !errors.As(err, &oe) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("empty output", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(""))
		_, err := f.Threads(context.Background(), 1)
		var oe *forge.OutputError
		if !errors.As(err, &oe) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("graphql error with exit 1", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.FailWith(1, fixture(t, "threads_graphql_error.json"),
			"gh: Could not resolve to a Repository with the name 'acme/widget'."))
		_, err := f.Threads(context.Background(), 1)
		var api *forge.APIError
		if !errors.As(err, &api) {
			t.Fatalf("err = %T %v", err, err)
		}
		if !strings.Contains(err.Error(), "Could not resolve to a Repository") {
			t.Errorf("text = %q", err.Error())
		}
	})
	t.Run("graphql error with exit 0", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(fixture(t, "threads_graphql_error.json")))
		_, err := f.Threads(context.Background(), 1)
		var api *forge.APIError
		if !errors.As(err, &api) || !strings.Contains(err.Error(), "Could not resolve to a Repository") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no pull request", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.Out(fixture(t, "threads_no_pr.json")))
		_, err := f.Threads(context.Background(), 5)
		var api *forge.APIError
		if !errors.As(err, &api) || api.Status != 404 {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no tool", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.NoTool("gh"))
		if _, err := f.Threads(context.Background(), 1); !errors.Is(err, forge.ErrNoTool) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("404", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.FailWith(1, fixture(t, "error_404.json"), "gh: Not Found (HTTP 404)"))
		_, err := f.Threads(context.Background(), 1)
		var api *forge.APIError
		if !errors.As(err, &api) || api.Status != 404 || api.Message != "Not Found" {
			t.Fatalf("err = %v", err)
		}
	})
}

type sentReview struct {
	CommitID string           `json:"commit_id"`
	Event    string           `json:"event"`
	Body     *string          `json:"body"`
	Comments []map[string]any `json:"comments"`
}

func submitOK(t *testing.T, r forge.Review) (forge.SubmitResult, forge.Request) {
	t.Helper()
	f, fr := newGH(t)
	headIs(fr, r.HeadSHA)
	fr.On(forgetest.Cmd("gh", "api"), forgetest.Out(fixture(t, "review_ok.json")))
	res, err := f.Submit(context.Background(), 123, r)
	if err != nil {
		t.Fatal(err)
	}
	return res, postCall(t, fr)
}

func TestGitHubSubmitRequest(t *testing.T) {
	res, call := submitOK(t, forge.Review{Verdict: forge.VerdictRequestChanges, Body: "Fix <this> & that", HeadSHA: ghHead,
		Comments: []forge.InlineComment{{Path: "a.go", Line: 12, Body: "x"}}})
	wantArgs(t, call, "api", "--hostname", ghHost, "-X", "POST", "repos/acme/widget/pulls/123/reviews",
		"-H", "Content-Type: application/json", "--input", "-")
	if res.URL != "https://github.com/acme/widget/pull/123#pullrequestreview-5001" {
		t.Errorf("URL = %q", res.URL)
	}
	want := `{"commit_id":"` + ghHead + `","event":"REQUEST_CHANGES","body":"Fix <this> & that","comments":[{"path":"a.go","body":"x","line":12,"side":"RIGHT"}]}`
	if string(call.Stdin) != want {
		t.Errorf("stdin = %s\nwant    %s", call.Stdin, want)
	}
}

func TestGitHubSubmitVerdicts(t *testing.T) {
	tests := []struct {
		name string
		r    forge.Review
		want string
	}{
		{"approve with no text", forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead},
			`{"commit_id":"` + ghHead + `","event":"APPROVE"}`},
		{"approve with text", forge.Review{Verdict: forge.VerdictApprove, Body: "LGTM", HeadSHA: ghHead},
			`{"commit_id":"` + ghHead + `","event":"APPROVE","body":"LGTM"}`},
		{"comment with text", forge.Review{Verdict: forge.VerdictComment, Body: "Note", HeadSHA: ghHead},
			`{"commit_id":"` + ghHead + `","event":"COMMENT","body":"Note"}`},
		{"request changes with text", forge.Review{Verdict: forge.VerdictRequestChanges, Body: "No", HeadSHA: ghHead},
			`{"commit_id":"` + ghHead + `","event":"REQUEST_CHANGES","body":"No"}`},
		{"approve with comment", forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead,
			Comments: []forge.InlineComment{{Path: "a.go", Line: 3, Body: "nit"}}},
			`{"commit_id":"` + ghHead + `","event":"APPROVE","comments":[{"path":"a.go","body":"nit","line":3,"side":"RIGHT"}]}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, call := submitOK(t, tc.r)
			if string(call.Stdin) != tc.want {
				t.Errorf("stdin = %s\nwant    %s", call.Stdin, tc.want)
			}
		})
	}
}

func TestGitHubSubmitComments(t *testing.T) {
	_, call := submitOK(t, forge.Review{Verdict: forge.VerdictComment, Body: "Review from g9t.", HeadSHA: ghHead,
		Comments: []forge.InlineComment{
			{Path: "src/login.go", Side: forge.SideNew, Line: 24, Body: "This can be nil."},
			{Path: "src/login.go", Side: forge.SideNew, StartLine: 30, Line: 33, Body: "Extract this block."},
			{Path: "src/old.go", Side: forge.SideOld, Line: 12, Body: "Why was this removed?"},
			{Path: "src/old.go", Side: forge.SideOld, StartLine: 3, Line: 5, Body: "@todo 42 \"quoted\"\nline two"},
		}})
	var got sentReview
	if err := json.Unmarshal(call.Stdin, &got); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"path": "src/login.go", "line": 24.0, "side": "RIGHT", "body": "This can be nil."},
		{"path": "src/login.go", "start_line": 30.0, "start_side": "RIGHT", "line": 33.0, "side": "RIGHT", "body": "Extract this block."},
		{"path": "src/old.go", "line": 12.0, "side": "LEFT", "body": "Why was this removed?"},
		{"path": "src/old.go", "start_line": 3.0, "start_side": "LEFT", "line": 5.0, "side": "LEFT", "body": "@todo 42 \"quoted\"\nline two"},
	}
	if got.CommitID != ghHead || got.Event != "COMMENT" || got.Body == nil || *got.Body != "Review from g9t." {
		t.Errorf("head = %+v", got)
	}
	if !reflect.DeepEqual(got.Comments, want) {
		t.Errorf("comments = %v\nwant %v", got.Comments, want)
	}
	if strings.Count(string(call.Stdin), "start_line") != 2 {
		t.Errorf("single line comments must not have start_line: %s", call.Stdin)
	}
}

func TestGitHubSubmitValidation(t *testing.T) {
	ok := forge.InlineComment{Path: "a.go", Line: 3, Body: "x"}
	with := func(f func(c *forge.InlineComment)) []forge.InlineComment {
		c := ok
		f(&c)
		return []forge.InlineComment{c}
	}
	tests := []struct {
		name string
		r    forge.Review
		want string
	}{
		{"no head", forge.Review{Verdict: forge.VerdictApprove}, "no head commit hash"},
		{"blank head", forge.Review{Verdict: forge.VerdictApprove, HeadSHA: "  "}, "no head commit hash"},
		{"unknown verdict", forge.Review{Verdict: forge.Verdict(9), HeadSHA: ghHead}, "unknown review verdict"},
		{"empty comment body", forge.Review{HeadSHA: ghHead, Body: "t", Comments: with(func(c *forge.InlineComment) { c.Body = " \n" })}, "Inline comment 1 (a.go) has an empty text."},
		{"no path", forge.Review{HeadSHA: ghHead, Body: "t", Comments: with(func(c *forge.InlineComment) { c.Path = "" })}, "Inline comment 1 has no file path."},
		{"line zero", forge.Review{HeadSHA: ghHead, Body: "t", Comments: with(func(c *forge.InlineComment) { c.Line = 0 })}, "line number below 1"},
		{"line negative", forge.Review{HeadSHA: ghHead, Body: "t", Comments: with(func(c *forge.InlineComment) { c.Line = -4 })}, "line number below 1"},
		{"range equal", forge.Review{HeadSHA: ghHead, Body: "t", Comments: with(func(c *forge.InlineComment) { c.StartLine = 3 })}, "range that does not start below its end (3-3)"},
		{"range reversed", forge.Review{HeadSHA: ghHead, Body: "t", Comments: with(func(c *forge.InlineComment) { c.StartLine = 9 })}, "range that does not start below its end (9-3)"},
		{"range negative start", forge.Review{HeadSHA: ghHead, Body: "t", Comments: with(func(c *forge.InlineComment) { c.StartLine = -1 })}, "range that does not start below its end"},
		{"second comment is bad", forge.Review{HeadSHA: ghHead, Body: "t", Comments: []forge.InlineComment{ok, {Path: "b.go", Line: 1}}}, "Inline comment 2 (b.go) has an empty text."},
		{"comment with no text and no comment", forge.Review{Verdict: forge.VerdictComment, HeadSHA: ghHead}, `A review with the verdict "comment" needs a main text or an inline comment.`},
		{"request changes with no text and no comment", forge.Review{Verdict: forge.VerdictRequestChanges, HeadSHA: ghHead, Body: " "}, `A review with the verdict "request changes" needs a main text or an inline comment.`},
		{"comment with comments and no text", forge.Review{Verdict: forge.VerdictComment, HeadSHA: ghHead, Comments: []forge.InlineComment{ok}}, `GitHub needs a main text for the verdict "comment", also with inline comments.`},
		{"request changes with comments and no text", forge.Review{Verdict: forge.VerdictRequestChanges, HeadSHA: ghHead, Comments: []forge.InlineComment{ok}}, `GitHub needs a main text for the verdict "request changes", also with inline comments.`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, fr := newGH(t)
			_, err := f.Submit(context.Background(), 1, tc.r)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if n := len(fr.Calls()); n != 0 {
				t.Errorf("%d requests sent", n)
			}
		})
	}
}

func TestGitHubSubmitErrors(t *testing.T) {
	review := forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead}
	tests := []struct {
		name     string
		file     string
		stderr   string
		status   int
		original string
		hint     string
	}{
		{"outside the diff", "error_422_diff.json", "gh: Unprocessable Entity (HTTP 422)", 422,
			"Pull request review thread line must be part of the diff", "not in the diff"},
		{"own pull request", "error_422_own.json", "gh: Unprocessable Entity (HTTP 422)", 422,
			"Can not approve your own pull request", "does not let you approve or request changes on your own"},
		{"pending review", "error_422_pending.json", "gh: Unprocessable Entity (HTTP 422)", 422,
			"User can only have one pending review per pull request", "submit or discard the pending review"},
		{"not found", "error_404.json", "gh: Not Found (HTTP 404)", 404, "Not Found", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, fr := newGH(t)
			headIs(fr, ghHead)
			fr.On(forgetest.Any(), forgetest.FailWith(1, fixture(t, tc.file), tc.stderr))
			res, err := f.Submit(context.Background(), 123, review)
			var api *forge.APIError
			if !errors.As(err, &api) {
				t.Fatalf("err = %T %v", err, err)
			}
			if api.Status != tc.status || res != (forge.SubmitResult{}) {
				t.Errorf("status %d, result %+v", api.Status, res)
			}
			if tc.status == 422 && api.Message != "Unprocessable Entity" {
				t.Errorf("message = %q", api.Message)
			}
			text := err.Error()
			if !strings.Contains(text, tc.original) {
				t.Errorf("original text is lost: %q", text)
			}
			if tc.hint == "" {
				if strings.Contains(text, "Hint:") {
					t.Errorf("unexpected hint: %q", text)
				}
			} else if !strings.Contains(text, "Hint:") || !strings.Contains(text, tc.hint) {
				t.Errorf("no hint %q in %q", tc.hint, text)
			}
			if n := len(fr.Calls()); n != 2 {
				t.Errorf("%d requests, want 2 (head check and one POST, no retry)", n)
			}
		})
	}
}

func TestGitHubSubmitOtherFailures(t *testing.T) {
	review := forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead}
	t.Run("no tool", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.NoTool("gh"))
		if _, err := f.Submit(context.Background(), 1, review); !errors.Is(err, forge.ErrNoTool) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("401", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Any(), forgetest.FailWith(1, `{"message":"Bad credentials","status":"401"}`, "gh: Bad credentials (HTTP 401)"))
		if _, err := f.Submit(context.Background(), 1, review); !errors.Is(err, forge.ErrNoLogin) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		f, fr := newGH(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := f.Submit(ctx, 1, review); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		if len(fr.Calls()) != 0 {
			t.Error("request sent")
		}
	})
	t.Run("unreadable answer is not a failure", func(t *testing.T) {
		f, fr := newGH(t)
		headIs(fr, ghHead)
		fr.On(forgetest.Any(), forgetest.Out("not json"))
		res, err := f.Submit(context.Background(), 1, review)
		if err != nil || res.URL != "" || res.Note == "" {
			t.Fatalf("res %+v, err %v", res, err)
		}
	})
}

func TestGitHubNoPlaceholderAndAlwaysHostAndRepo(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Cmd("gh", "auth"), forgetest.Out("tok"))
	fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out("[]"))
	fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.Out(fixture(t, "view.json")))
	fr.On(forgetest.Contains("gh", "graphql"), forgetest.Out(fixture(t, "threads_empty.json")))
	fr.On(forgetest.Contains("gh", "user"), forgetest.Out("alice"))
	fr.On(forgetest.Contains("gh", "reviews"), forgetest.Out(fixture(t, "review_ok.json")))
	ctx := context.Background()
	_ = f.Check(ctx)
	_, _ = f.Viewer(ctx)
	_, _ = f.List(ctx)
	_, _ = f.Get(ctx, 1)
	_, _ = f.Threads(ctx, 1)
	_, _ = f.Submit(ctx, 1, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead})
	if n := len(fr.Calls()); n != 7 {
		t.Fatalf("calls = %d, want 7", n)
	}
	checkCalls(t, fr.Calls())
}

func TestGitHubSubmitRefusesStaleHead(t *testing.T) {
	f, fr := newGH(t)
	headIs(fr, "3333333333333333333333333333333333333333")
	fr.On(forgetest.Cmd("gh", "api"), forgetest.Out(fixture(t, "review_ok.json")))
	res, err := f.Submit(context.Background(), 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead})
	if !errors.Is(err, forge.ErrStaleHead) || res != (forge.SubmitResult{}) {
		t.Fatalf("res %+v, err %v", res, err)
	}
	if line, _ := forge.Describe(err); line != "The pull request has new commits. Fetch it again." {
		t.Errorf("line = %q", line)
	}
	calls := fr.Calls()
	if len(calls) != 1 || !hasRun(calls[0].Args, []string{"pr", "view", "123", "-R", ghHost + "/acme/widget", "--json", "headRefOid"}) {
		t.Errorf("calls = %+v", calls)
	}
}

func TestGitHubSubmitHeadCheckFailureSendsNothing(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.FailWith(1, fixture(t, "error_404.json"), "gh: Not Found (HTTP 404)"))
	if _, err := f.Submit(context.Background(), 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead}); err == nil {
		t.Fatal("no error")
	}
	if n := len(fr.Calls()); n != 1 {
		t.Errorf("calls = %d, want 1", n)
	}
}

func TestGitHubSubmitIsAWriteRequest(t *testing.T) {
	f, fr := newGH(t)
	headIs(fr, ghHead)
	fr.On(forgetest.Cmd("gh", "api"), forgetest.Out(fixture(t, "review_ok.json")))
	if _, err := f.Submit(context.Background(), 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead}); err != nil {
		t.Fatal(err)
	}
	for _, c := range fr.Calls() {
		if isPost := slices.Contains(c.Args, "POST"); c.Write != isPost {
			t.Errorf("Write = %v for %q", c.Write, c.Args)
		}
	}
}

func TestGitHubEnterpriseTokensOnlyForCloudHosts(t *testing.T) {
	tests := []struct {
		host  string
		unset bool
	}{
		{"github.com", false},
		{"acme.ghe.com", false},
		{"github.example.com", true},
		{"evil-github.example", true},
		{"ghe.com", true},
		{"notgithub.com", true},
	}
	for _, tc := range tests {
		t.Run(tc.host, func(t *testing.T) {
			fr := forgetest.NewFakeRunner(t)
			f, err := forge.New(forge.Repo{Kind: forge.GitHub, Host: tc.host, Path: "acme/widget"}, fr)
			if err != nil {
				t.Fatal(err)
			}
			fr.On(forgetest.Any(), forgetest.Out(`[]`))
			ctx := context.Background()
			_ = f.Check(ctx)
			_, _ = f.List(ctx)
			_, _ = f.Viewer(ctx)
			_, _ = f.Threads(ctx, 1)
			if len(fr.Calls()) != 4 {
				t.Fatalf("calls = %d", len(fr.Calls()))
			}
			for _, c := range fr.Calls() {
				got := slices.Contains(c.Unset, "GH_ENTERPRISE_TOKEN") && slices.Contains(c.Unset, "GITHUB_ENTERPRISE_TOKEN")
				if got != tc.unset {
					t.Errorf("Unset = %v for %q; want enterprise tokens removed: %v", c.Unset, c.Args, tc.unset)
				}
				if slices.Contains(c.Unset, "GH_TOKEN") || slices.Contains(c.Unset, "GITHUB_TOKEN") {
					t.Errorf("Unset removes a cloud token: %v", c.Unset)
				}
			}
		})
	}
}

func TestGitHubThreadsMoreComments(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Any(), forgetest.Out(`{"data":{"repository":{"pullRequest":{"headRefOid":"abc","reviewThreads":{"nodes":[
	 {"id":"T","path":"a.go","diffSide":"RIGHT","line":3,"subjectType":"LINE","comments":{"totalCount":103,"nodes":[
	  {"author":{"login":"bob"},"body":"one","createdAt":"2026-03-04T11:05:00Z"}]}}]}}}}}`))
	got, err := f.Threads(context.Background(), 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	c := got[0].Comments
	if len(c) != 2 || c[1].Body != "(102 more comments on GitHub)" {
		t.Errorf("comments = %+v", c)
	}
	args := fr.Calls()[0].Args
	if q := args[len(args)-1]; !strings.Contains(q, "totalCount") || strings.Count(q, "pageInfo") != 1 {
		t.Errorf("query = %s", q)
	}
}

func TestGitHubThreadsFileLevel(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Any(), forgetest.Out(`{"data":{"repository":{"pullRequest":{"headRefOid":"abc","reviewThreads":{"nodes":[
	 {"id":"F","path":"a.go","diffSide":"RIGHT","line":null,"startLine":null,"isOutdated":false,"subjectType":"FILE","comments":{"totalCount":0,"nodes":[]}},
	 {"id":"L","path":"a.go","diffSide":"RIGHT","line":null,"isOutdated":false,"subjectType":"LINE","comments":{"totalCount":0,"nodes":[]}}]}}}}}`))
	got, err := f.Threads(context.Background(), 1)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got[0].Line != 0 || got[0].Outdated || !got[0].File {
		t.Errorf("file thread = %+v", got[0])
	}
	if got[1].Line != 0 || !got[1].Outdated || got[1].File {
		t.Errorf("line thread = %+v", got[1])
	}
}

func TestGitHubThreadsOldServerWithoutSubjectType(t *testing.T) {
	f, fr := newGH(t)
	fr.OnFunc(func(r forge.Request) bool { return strings.Contains(strings.Join(r.Args, " "), "subjectType") },
		func(forge.Request) forgetest.Reply {
			return forgetest.FailWith(1, `{"data":null,"errors":[{"message":"Field 'subjectType' doesn't exist on type 'PullRequestReviewThread'"}]}`,
				"gh: Field 'subjectType' doesn't exist on type 'PullRequestReviewThread'\n")
		})
	fr.On(forgetest.Any(), forgetest.Out(fixture(t, "threads_empty.json")))
	if _, err := f.Threads(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	calls := fr.Calls()
	if len(calls) != 2 || strings.Contains(strings.Join(calls[1].Args, " "), "subjectType") {
		t.Errorf("calls = %d; the second query must not ask subjectType", len(calls))
	}
}

func TestGitHubLastHead(t *testing.T) {
	f, fr := newGH(t)
	hr, ok := f.(forge.HeadReporter)
	if !ok {
		t.Fatal("the GitHub forge must implement HeadReporter")
	}
	if hr.LastHead() != "" {
		t.Error("LastHead before Threads must be empty")
	}
	fr.On(forgetest.Any(), forgetest.Out(`{"data":{"repository":{"pullRequest":{"headRefOid":"abc123","reviewThreads":{"nodes":[]}}}}}`))
	if _, err := f.Threads(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if hr.LastHead() != "abc123" {
		t.Errorf("LastHead = %q", hr.LastHead())
	}
}

func TestDefaultReviewBody(t *testing.T) {
	if forge.DefaultReviewBody != "Review from g9t." {
		t.Errorf("DefaultReviewBody = %q", forge.DefaultReviewBody)
	}
}
