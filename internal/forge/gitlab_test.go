package forge_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

const (
	glHost  = "git.example.com"
	glBase  = "projects/acme%2Ftools%2Fg9t"
	glMR    = glBase + "/merge_requests/133"
	headSHA = "e82eb4a098e32c796079ca3915e07487fc4db24c"
	baseSHA = "1162f719d711319a2efb2a35566f3bfdadee8bab"
	startSH = "2262f719d711319a2efb2a35566f3bfdadee8bab"
	postHdr = "-X POST -H Content-Type: application/json "
)

func glFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "gitlab", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func glRepo(path string) forge.Repo {
	return forge.Repo{Kind: forge.GitLab, Host: glHost, Path: path, Remote: "origin"}
}

// argLine returns the arguments after "api --hostname <host>".
func argLine(t testing.TB, req forge.Request) string {
	t.Helper()
	if req.Tool != "glab" || len(req.Args) < 3 || req.Args[0] != "api" || req.Args[1] != "--hostname" || req.Args[2] != glHost {
		t.Errorf("request does not start with glab api --hostname %s: %v", glHost, req.Args)
		return ""
	}
	return strings.Join(req.Args[3:], " ")
}

func checkHygiene(t *testing.T, fr *forgetest.FakeRunner) {
	for _, req := range fr.Calls() {
		line := strings.Join(req.Args, " ")
		if strings.Contains(line, ":id") || strings.Contains(line, ":fullpath") {
			t.Errorf("placeholder in %q", line)
		}
		if strings.Contains(line, "-X POST") && !strings.Contains(line, "-H Content-Type: application/json") {
			t.Errorf("POST without content type: %q", line)
		}
		if strings.Contains(line, "--input") && !strings.Contains(line, "--input -") {
			t.Errorf("input is not the standard input: %q", line)
		}
		for _, e := range req.Env {
			name, val, _ := strings.Cut(e, "=")
			switch name {
			case "GITLAB_HOST", "GITLAB_URI", "GL_HOST", "GITLAB_URL":
				if val != "" {
					t.Errorf("request sets %s: %q", name, e)
				}
			}
		}
		if len(req.Args) < 3 || req.Args[0] != "api" || req.Args[1] != "--hostname" || req.Args[2] != glHost {
			t.Errorf("no --hostname %s: %q", glHost, line)
		}
		if req.Dir != "" {
			t.Errorf("Dir is %q", req.Dir)
		}
	}
}

func newGL(t *testing.T, path string) (forge.Forge, *forgetest.FakeRunner) {
	t.Helper()
	fr := forgetest.NewFakeRunner(t)
	f, err := forge.New(glRepo(path), fr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { checkHygiene(t, fr) })
	return f, fr
}

// line matches a request by its arguments after the host.
func line(t *testing.T, want string) forgetest.Matcher {
	return func(req forge.Request) bool {
		return len(req.Args) >= 3 && strings.Join(req.Args[3:], " ") == want
	}
}

func lines(t *testing.T, fr *forgetest.FakeRunner) []string {
	var out []string
	for _, req := range fr.Calls() {
		l := argLine(t, req)
		if len(req.Stdin) > 0 {
			l += " <<< " + string(req.Stdin)
		}
		out = append(out, l)
	}
	return out
}

func equalLines(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requests differ\n got: %s\nwant: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
}

func TestGitLabRepoAndHeadRef(t *testing.T) {
	f, _ := newGL(t, "acme/tools/g9t")
	if f.Repo().Path != "acme/tools/g9t" {
		t.Errorf("repo = %+v", f.Repo())
	}
	if got := f.HeadRef(7); got != "refs/merge-requests/7/head" {
		t.Errorf("HeadRef = %q", got)
	}
}

func TestGitLabCheckAndViewer(t *testing.T) {
	f, fr := newGL(t, "acme/g9t")
	fr.On(line(t, "user"), forgetest.Out(glFixture(t, "user.json")))
	if err := f.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	login, err := f.Viewer(context.Background())
	if err != nil || login != "alice" {
		t.Fatalf("login = %q, err = %v", login, err)
	}
	equalLines(t, lines(t, fr), []string{"user", "user"})
	req := fr.Calls()[0]
	if !reflect.DeepEqual(req.Args, []string{"api", "--hostname", glHost, "user"}) {
		t.Errorf("args = %v", req.Args)
	}
}

func TestGitLabCheckErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("401", func(t *testing.T) {
		f, fr := newGL(t, "acme/g9t")
		fr.On(forgetest.Any(), forgetest.FailWith(1, `{"message":"401 Unauthorized"}`, "glab: 401 Unauthorized (HTTP 401)\n"))
		err := f.Check(ctx)
		var login *forge.LoginError
		if !errors.As(err, &login) || !errors.Is(err, forge.ErrNoLogin) {
			t.Fatalf("err = %T %v", err, err)
		}
		want := "glab has no login for git.example.com. Run: glab auth login --hostname git.example.com"
		if err.Error() != want {
			t.Errorf("text = %q", err.Error())
		}
	})
	t.Run("no tool", func(t *testing.T) {
		f, fr := newGL(t, "acme/g9t")
		fr.On(forgetest.Any(), forgetest.NoTool("glab"))
		if err := f.Check(ctx); !errors.Is(err, forge.ErrNoTool) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("keyring", func(t *testing.T) {
		f, fr := newGL(t, "acme/g9t")
		fr.On(forgetest.Any(), forgetest.Fail(1, "the token for \"git.example.com\" is missing from the operating system keyring; run `glab auth login --hostname git.example.com` to re-authenticate\n"))
		if err := f.Check(ctx); !errors.Is(err, forge.ErrNoLogin) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("404 is not a login error", func(t *testing.T) {
		f, fr := newGL(t, "acme/g9t")
		fr.On(forgetest.Any(), forgetest.FailWith(1, `{"message":"404 Not Found"}`, "glab: 404 Not Found (HTTP 404)\n"))
		err := f.Check(ctx)
		if errors.Is(err, forge.ErrNoLogin) || err == nil {
			t.Errorf("err = %v", err)
		}
	})
}

func TestGitLabViewerNoUsername(t *testing.T) {
	f, fr := newGL(t, "acme/g9t")
	fr.On(forgetest.Any(), forgetest.Out(`{"id":9}`))
	if _, err := f.Viewer(context.Background()); err == nil {
		t.Error("no error")
	}
}

func TestGitLabList(t *testing.T) {
	f, fr := newGL(t, "acme/tools/g9t")
	fr.On(forgetest.Any(), forgetest.Out(glFixture(t, "list.json")))
	prs, err := f.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equalLines(t, lines(t, fr), []string{glBase + "/merge_requests?state=opened&order_by=updated_at&sort=desc&per_page=100"})
	want := []forge.PR{
		{
			Number: 133, Title: "Add review pane", Author: "bob", HeadBranch: "feature/review-pane", BaseBranch: "main",
			HeadSHA: headSHA, Review: forge.ReviewChanges, Fork: true,
			Updated: time.Date(2026, 11, 12, 3, 38, 31, 354000000, time.UTC),
			URL:     "https://git.example.com/acme/tools/g9t/-/merge_requests/133",
		},
		{
			Number: 134, Title: "Draft: old flag", Author: "alice", HeadBranch: "old-flag", BaseBranch: "main",
			HeadSHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Draft: true, Review: forge.ReviewPending,
			Updated: time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC),
			URL:     "https://git.example.com/acme/tools/g9t/-/merge_requests/134",
		},
		{
			Number: 135, Title: "Plain", HeadBranch: "plain", BaseBranch: "main",
			HeadSHA: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Draft: true, Checks: forge.ChecksPending,
			Updated: time.Date(2026, 11, 10, 1, 0, 0, 0, time.UTC),
			URL:     "https://git.example.com/acme/tools/g9t/-/merge_requests/135",
		},
	}
	if !reflect.DeepEqual(prs, want) {
		t.Errorf("prs =\n%+v\nwant\n%+v", prs, want)
	}
}

func TestGitLabMappingRules(t *testing.T) {
	cases := []struct {
		name, item string
		check      func(forge.PR) bool
	}{
		{"approved", `{"detailed_merge_status":"approved"}`, func(p forge.PR) bool { return p.Review == forge.ReviewApproved }},
		{"mergeable is none", `{"detailed_merge_status":"mergeable"}`, func(p forge.PR) bool { return p.Review == forge.ReviewNone }},
		{"pipeline success", `{"head_pipeline":{"status":"success"}}`, func(p forge.PR) bool { return p.Checks == forge.ChecksPass }},
		{"pipeline failed", `{"head_pipeline":{"status":"failed"}}`, func(p forge.PR) bool { return p.Checks == forge.ChecksFail }},
		{"pipeline canceled", `{"head_pipeline":{"status":"canceled"}}`, func(p forge.PR) bool { return p.Checks == forge.ChecksNone }},
		{"pipeline null", `{"head_pipeline":null}`, func(p forge.PR) bool { return p.Checks == forge.ChecksNone }},
		{"same project", `{"source_project_id":4,"target_project_id":4}`, func(p forge.PR) bool { return !p.Fork }},
		{"draft", `{"draft":true}`, func(p forge.PR) bool { return p.Draft }},
		{"no fields", `{}`, func(p forge.PR) bool { return !p.Draft && !p.Fork && p.Author == "" && p.Updated.IsZero() }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, fr := newGL(t, "acme/g9t")
			fr.On(forgetest.Any(), forgetest.Out("["+c.item+"]"))
			prs, err := f.List(context.Background())
			if err != nil || len(prs) != 1 || !c.check(prs[0]) {
				t.Errorf("prs = %+v, err = %v", prs, err)
			}
		})
	}
}

func TestGitLabListEmpty(t *testing.T) {
	f, fr := newGL(t, "acme/g9t")
	fr.On(forgetest.Any(), forgetest.Out("[]\n"))
	prs, err := f.List(context.Background())
	if err != nil || len(prs) != 0 {
		t.Errorf("prs = %v, err = %v", prs, err)
	}
}

func TestGitLabGet(t *testing.T) {
	f, fr := newGL(t, "acme/tools/g9t")
	fr.On(forgetest.Any(), forgetest.Out(glFixture(t, "mr.json")))
	pr, err := f.Get(context.Background(), 133)
	if err != nil {
		t.Fatal(err)
	}
	equalLines(t, lines(t, fr), []string{glMR})
	want := forge.PR{
		Number: 133, Title: "Add review pane", Author: "bob", HeadBranch: "feature/review-pane", BaseBranch: "main",
		HeadSHA: headSHA, BaseSHA: baseSHA, StartSHA: startSH, Checks: forge.ChecksPass, Fork: true,
		Updated: time.Date(2026, 11, 12, 3, 38, 31, 354000000, time.UTC),
		URL:     "https://git.example.com/acme/tools/g9t/-/merge_requests/133",
		Body:    "Adds the review pane.\n\nCloses #12",
	}
	if !reflect.DeepEqual(pr, want) {
		t.Errorf("pr =\n%+v\nwant\n%+v", pr, want)
	}
}

func TestGitLabSubgroupPath(t *testing.T) {
	f, fr := newGL(t, "acme/tools/sub/g9t")
	fr.On(forgetest.Any(), forgetest.Out(glFixture(t, "mr.json")))
	if _, err := f.Get(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	equalLines(t, lines(t, fr), []string{"projects/acme%2Ftools%2Fsub%2Fg9t/merge_requests/5"})
}

func TestGitLabReadErrors(t *testing.T) {
	ctx := context.Background()
	calls := map[string]func(forge.Forge) error{
		"viewer":  func(f forge.Forge) error { _, err := f.Viewer(ctx); return err },
		"list":    func(f forge.Forge) error { _, err := f.List(ctx); return err },
		"get":     func(f forge.Forge) error { _, err := f.Get(ctx, 1); return err },
		"threads": func(f forge.Forge) error { _, err := f.Threads(ctx, 1); return err },
	}
	replies := map[string]struct {
		reply forgetest.Reply
		check func(error) bool
	}{
		"bad json": {forgetest.Out("<html>"), func(err error) bool {
			var o *forge.OutputError
			return errors.As(err, &o)
		}},
		"no tool": {forgetest.NoTool("glab"), func(err error) bool { return errors.Is(err, forge.ErrNoTool) }},
		"401": {forgetest.FailWith(1, `{"message":"401 Unauthorized"}`, "glab: 401 Unauthorized (HTTP 401)\n"), func(err error) bool {
			var a *forge.APIError
			return errors.As(err, &a) && a.Status == 401 && errors.Is(err, forge.ErrNoLogin)
		}},
		"404": {forgetest.FailWith(1, `{"message":"404 Project Not Found"}`, "glab: 404 Project Not Found (HTTP 404)\n"), func(err error) bool {
			var a *forge.APIError
			return errors.As(err, &a) && a.Status == 404 && a.Message == "404 Project Not Found"
		}},
		"400 object": {forgetest.FailWith(1, `{"message":{"base":["bad thing"]}}`, "glab: map[message:map[base:[bad thing]]]\n"), func(err error) bool {
			var a *forge.APIError
			return errors.As(err, &a) && len(a.Details) == 1 && a.Details[0] == "base: bad thing"
		}},
	}
	for cn, call := range calls {
		for rn, r := range replies {
			t.Run(cn+"/"+rn, func(t *testing.T) {
				f, fr := newGL(t, "acme/g9t")
				fr.On(forgetest.Any(), r.reply)
				if err := call(f); err == nil || !r.check(err) {
					t.Errorf("err = %T %v", err, err)
				}
			})
		}
	}
}

func wantThreads() []forge.Thread {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			panic(err)
		}
		return v
	}
	return []forge.Thread{
		{
			ID: "87805b7c09016a7058e91bdbe7b29d1f284a39e6", Path: "pkg/tui/review.go", Side: forge.SideNew, Line: 27, StartLine: 25,
			Comments: []forge.ThreadComment{
				{Author: "alice", Body: "diff comment", Created: at("2026-11-11T09:17:22.520Z")},
				{Author: "bob", Body: "reply", Created: at("2026-11-11T10:00:00.000Z")},
			},
		},
		{
			ID: "removed-line", Path: "old/name.go", Side: forge.SideOld, Line: 9, Resolved: true,
			Comments: []forge.ThreadComment{{Author: "alice", Body: "why remove this?", Created: at("2026-11-11T11:00:00.000Z")}},
		},
		{
			ID: "unchanged-line-outdated", Path: "a.go", Side: forge.SideNew, Line: 42, Outdated: true,
			Comments: []forge.ThreadComment{{Author: "alice", Body: "context line", Created: at("2026-11-11T12:00:00.000Z")}},
		},
	}
}

func TestGitLabThreadsForms(t *testing.T) {
	forms := map[string]string{
		"ndjson":       glFixture(t, "discussions.ndjson"),
		"back to back": glFixture(t, "discussions_back_to_back.json"),
		"pretty pages": glFixture(t, "discussions_page1.json") + glFixture(t, "discussions_page2.json"),
	}
	for name, out := range forms {
		t.Run(name, func(t *testing.T) {
			f, fr := newGL(t, "acme/tools/g9t")
			fr.On(line(t, glMR+"/discussions?per_page=100 --paginate --output ndjson"), forgetest.Out(out))
			fr.On(line(t, glMR), forgetest.Out(glFixture(t, "mr.json")))
			got, err := f.Threads(context.Background(), 133)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, wantThreads()) {
				t.Errorf("threads =\n%+v\nwant\n%+v", got, wantThreads())
			}
			equalLines(t, lines(t, fr), []string{glMR + "/discussions?per_page=100 --paginate --output ndjson", glMR})
		})
	}
}

func TestGitLabThreadsEmptyAndFiltered(t *testing.T) {
	cases := map[string]string{
		"empty output":         "",
		"empty array":          "[]",
		"first note is system": `[{"id":"s","notes":[{"body":"x","system":true,"position":{"position_type":"text","new_line":3,"new_path":"a.go","head_sha":"` + headSHA + `"}}]}]`,
		"no notes":             `[{"id":"n","notes":[]}]`,
		"no position":          `[{"id":"p","notes":[{"body":"x","system":false,"position":null}]}]`,
		"image":                `[{"id":"i","notes":[{"body":"x","position":{"position_type":"image","head_sha":"` + headSHA + `"}}]}]`,
	}
	for name, out := range cases {
		t.Run(name, func(t *testing.T) {
			f, fr := newGL(t, "acme/g9t")
			fr.On(forgetest.Any(), forgetest.Out(out))
			got, err := f.Threads(context.Background(), 133)
			if err != nil || len(got) != 0 {
				t.Errorf("threads = %v, err = %v", got, err)
			}
			if n := len(fr.Calls()); n != 1 {
				t.Errorf("%d requests, want 1 (no head request without a thread)", n)
			}
		})
	}
}

func TestGitLabThreadsRangeAndResolved(t *testing.T) {
	const disc = `[{"id":"r","notes":[
	 {"body":"a","resolvable":true,"resolved":true,"author":{"username":"x"},"position":{"position_type":"text","head_sha":"` + headSHA + `","old_path":"a.go","new_path":"a.go","new_line":30,
	  "line_range":{"start":{"type":"new","new_line":28},"end":{"type":"new","new_line":30}}}},
	 {"body":"b","resolvable":true,"resolved":true,"author":{"username":"y"}}]},
	{"id":"old-range","notes":[
	 {"body":"c","resolvable":true,"resolved":true,"position":{"position_type":"text","head_sha":"` + headSHA + `","old_path":"b.go","new_path":"b.go","old_line":8,
	  "line_range":{"start":{"type":"old","old_line":5},"end":{"type":"old","old_line":8}}}},
	 {"body":"d","resolvable":true,"resolved":false}]},
	{"id":"mixed","notes":[
	 {"body":"e","resolvable":false,"position":{"position_type":"text","head_sha":"` + headSHA + `","old_path":"c.go","new_path":"c.go","new_line":9,
	  "line_range":{"start":{"type":"old","old_line":3},"end":{"type":"new","new_line":9}}}}]}]`
	f, fr := newGL(t, "acme/tools/g9t")
	fr.On(line(t, glBase+"/merge_requests/1/discussions?per_page=100 --paginate --output ndjson"), forgetest.Out(disc))
	fr.On(line(t, glBase+"/merge_requests/1"), forgetest.Out(glFixture(t, "mr.json")))
	got, err := f.Threads(context.Background(), 1)
	if err != nil || len(got) != 3 {
		t.Fatalf("threads = %+v, err = %v", got, err)
	}
	if g := got[0]; g.Line != 30 || g.StartLine != 28 || g.Side != forge.SideNew || !g.Resolved || g.Outdated || len(g.Comments) != 2 {
		t.Errorf("new range = %+v", g)
	}
	if g := got[1]; g.Line != 8 || g.StartLine != 5 || g.Side != forge.SideOld || g.Resolved || g.Path != "b.go" {
		t.Errorf("old range, one open note = %+v", g)
	}
	if g := got[2]; g.Line != 9 || g.StartLine != 0 || g.Resolved {
		t.Errorf("mixed sides, not resolvable = %+v", g)
	}
}

func TestGitLabThreadsBadJSON(t *testing.T) {
	f, fr := newGL(t, "acme/g9t")
	fr.On(forgetest.Any(), forgetest.Out(`[{"id":"a"}][{"id":`))
	_, err := f.Threads(context.Background(), 1)
	var o *forge.OutputError
	if !errors.As(err, &o) {
		t.Errorf("err = %v", err)
	}
}

// Submit.

func draftBody(note, oldPath, newPath string, lines string) string {
	return `{"note":"` + note + `","position":{"position_type":"text","base_sha":"` + baseSHA + `","start_sha":"` + startSH +
		`","head_sha":"` + headSHA + `","old_path":"` + oldPath + `","new_path":"` + newPath + `"` + lines + `}}`
}

const (
	mrGet     = glMR
	draftsURL = glMR + "/draft_notes"
	listReq   = draftsURL + "?per_page=100 --paginate --output ndjson"
	postDraft = postHdr + draftsURL + " --input -"
	publish   = postHdr + draftsURL + "/bulk_publish --input -"
	pubState  = publish + ` <<< {"reviewer_state":"reviewed"}`
	approveRq = postHdr + glMR + "/approve --input - <<< {\"sha\":\"" + headSHA + "\"}"
	postNote  = postHdr + glMR + "/notes --input -"
	mrWebURL  = "https://git.example.com/acme/tools/g9t/-/merge_requests/133"
)

var errLost = errors.New("signal: killed")

var errNoStart = &forge.StartError{Tool: "glab", Err: errors.New("fork/exec /bin/glab: permission denied")}

// submitOpts drives a small model of the GitLab server.
type submitOpts struct {
	pending     int
	failDraftAt int
	lostDraftAt int
	failPublish bool
	lostPublish string
	failListAt  int
	failDelete  map[string]bool
	failApprove bool
	failNote    bool
	noStart     string
	mrJSON      string

	mu     sync.Mutex
	drafts []int
	bodies map[int]string
	lists  int
}

func (o *submitOpts) listItem(id int) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return draftItem(id, o.bodies[id])
}

func draftItem(id int, body string) string {
	if len(body) < 2 {
		return `{"id":` + strconv.Itoa(id) + `}`
	}
	return `{"id":` + strconv.Itoa(id) + `,` + body[1:]
}

func (o *submitOpts) serverDrafts() []int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.drafts)
}

func (o *submitOpts) setDrafts(ids []int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.drafts = ids
}

func (o *submitOpts) install(t *testing.T, fr *forgetest.FakeRunner) {
	fail := func(status, msg string) forgetest.Reply {
		return forgetest.FailWith(1, `{"message":"`+msg+`"}`, "glab: "+msg+" (HTTP "+status+")\n")
	}
	mr := o.mrJSON
	if mr == "" {
		mr = glFixture(t, "mr.json")
	}
	for i := 0; i < o.pending; i++ {
		o.drafts = append(o.drafts, 900+i)
	}
	fr.On(line(t, mrGet), forgetest.Out(mr))
	fr.OnFunc(line(t, listReq), func(forge.Request) forgetest.Reply {
		o.mu.Lock()
		o.lists++
		failNow := o.failListAt > 0 && o.lists >= o.failListAt
		o.mu.Unlock()
		if failNow {
			return forgetest.Reply{Err: errLost}
		}
		var items []string
		for _, id := range o.serverDrafts() {
			items = append(items, o.listItem(id))
		}
		return forgetest.Out("[" + strings.Join(items, ",") + "]")
	})
	var n atomic.Int32
	fr.OnFunc(func(req forge.Request) bool {
		return strings.HasSuffix(strings.Join(req.Args, " "), draftsURL+" --input -")
	},
		func(req forge.Request) forgetest.Reply {
			i := int(n.Add(1))
			if o.noStart == "draft" && i == 2 {
				return forgetest.Reply{Err: errNoStart}
			}
			if i == o.failDraftAt {
				return fail("400", "400 Bad request - Note {:line_code=>[\\\"can't be blank\\\"]}")
			}
			o.mu.Lock()
			if o.bodies == nil {
				o.bodies = map[int]string{}
			}
			o.bodies[i] = string(req.Stdin)
			o.mu.Unlock()
			o.setDrafts(append(o.serverDrafts(), i))
			if i == o.lostDraftAt {
				return forgetest.Reply{Err: errLost}
			}
			return forgetest.Out(`{"id":` + strconv.Itoa(i) + `,"note":"x"}`)
		})
	fr.OnFunc(line(t, publish), func(forge.Request) forgetest.Reply {
		if o.noStart == "publish" {
			return forgetest.Reply{Err: errNoStart}
		}
		if o.failPublish {
			return fail("422", "422 Unprocessable Entity")
		}
		switch o.lostPublish {
		case "applied":
			o.setDrafts(nil)
			return forgetest.Reply{Err: errLost}
		case "not applied":
			return forgetest.Reply{Err: errLost}
		}
		o.setDrafts(nil)
		return forgetest.Out("")
	})
	fr.OnFunc(line(t, postNote), func(forge.Request) forgetest.Reply {
		if o.noStart == "note" {
			return forgetest.Reply{Err: errNoStart}
		}
		if o.failNote {
			return fail("403", "403 Forbidden")
		}
		return forgetest.Out(`{"id":1}`)
	})
	fr.OnFunc(line(t, postHdr+glMR+"/approve --input -"), func(forge.Request) forgetest.Reply {
		if o.noStart == "approve" {
			return forgetest.Reply{Err: errNoStart}
		}
		if o.failApprove {
			return fail("409", "409 Conflict")
		}
		return forgetest.Out(`{"approved":true}`)
	})
	fr.OnFunc(func(req forge.Request) bool { return strings.Contains(strings.Join(req.Args, " "), "-X DELETE") },
		func(req forge.Request) forgetest.Reply {
			last := req.Args[len(req.Args)-1]
			if o.failDelete[last] {
				return fail("500", "500 Internal Server Error")
			}
			id, _ := strconv.Atoi(last[strings.LastIndex(last, "/")+1:])
			cur := o.serverDrafts()
			i := slices.Index(cur, id)
			if i < 0 {
				return fail("404", "404 Not found")
			}
			o.setDrafts(slices.Delete(cur, i, i+1))
			return forgetest.Out("")
		})
}

func added(path, body string, line int) forge.InlineComment {
	return forge.InlineComment{Path: path, Side: forge.SideNew, Line: line, NewLine: line, Body: body}
}

func submit(t *testing.T, o *submitOpts, r forge.Review) (forge.SubmitResult, error, []string) {
	t.Helper()
	f, fr := newGL(t, "acme/tools/g9t")
	o.install(t, fr)
	res, err := f.Submit(context.Background(), 133, r)
	return res, err, lines(t, fr)
}

func TestGitLabSubmitVerdicts(t *testing.T) {
	cmts := []forge.InlineComment{added("a.go", "first", 12), added("b.go", "second", 7)}
	d1 := postDraft + " <<< " + draftBody("first", "a.go", "a.go", `,"new_line":12`)
	d2 := postDraft + " <<< " + draftBody("second", "b.go", "b.go", `,"new_line":7`)
	cases := []struct {
		name string
		r    forge.Review
		want []string
		note bool
		url  string
	}{
		{"comment", forge.Review{Verdict: forge.VerdictComment, HeadSHA: headSHA, Comments: cmts},
			[]string{mrGet, listReq, d1, d2, listReq, pubState}, false, mrWebURL},
		{"comment with text", forge.Review{Verdict: forge.VerdictComment, Body: "Main <text> & more", HeadSHA: headSHA, Comments: cmts},
			[]string{mrGet, listReq, d1, d2, listReq, publish + ` <<< {"note":"Main <text> & more","reviewer_state":"reviewed"}`}, false, mrWebURL},
		{"approve", forge.Review{Verdict: forge.VerdictApprove, Body: "Good", HeadSHA: headSHA, Comments: cmts},
			[]string{mrGet, listReq, d1, d2, listReq, publish + ` <<< {"note":"Good","reviewer_state":"reviewed"}`, approveRq}, false, mrWebURL},
		{"request changes", forge.Review{Verdict: forge.VerdictRequestChanges, Body: "Fix", HeadSHA: headSHA, Comments: cmts},
			[]string{mrGet, listReq, d1, d2, listReq, publish + ` <<< {"note":"Fix","reviewer_state":"requested_changes"}`}, true, mrWebURL},
		{"comment no inline", forge.Review{Verdict: forge.VerdictComment, Body: "Only text", HeadSHA: headSHA},
			[]string{postNote + ` <<< {"body":"Only text"}`}, false, ""},
		{"approve no inline, with text", forge.Review{Verdict: forge.VerdictApprove, Body: "LGTM", HeadSHA: headSHA},
			[]string{approveRq, postNote + ` <<< {"body":"LGTM"}`}, false, ""},
		{"approve alone", forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA},
			[]string{approveRq}, false, ""},
		{"request changes no inline", forge.Review{Verdict: forge.VerdictRequestChanges, Body: "Fix", HeadSHA: headSHA},
			[]string{postNote + ` <<< {"body":"Fix"}`}, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err, got := submit(t, &submitOpts{}, c.r)
			if err != nil {
				t.Fatal(err)
			}
			equalLines(t, got, c.want)
			if res.URL != c.url {
				t.Errorf("URL = %q, want %q", res.URL, c.url)
			}
			if (res.Note != "") != c.note {
				t.Errorf("Note = %q", res.Note)
			}
		})
	}
}

func TestGitLabSubmitURLFromResponse(t *testing.T) {
	const want = "https://git.example.com:8443/sub/acme/tools/g9t/-/merge_requests/133"
	mr := strings.Replace(glFixture(t, "mr.json"), mrWebURL, want, 1)
	res, err, _ := submit(t, &submitOpts{mrJSON: mr}, forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1)}})
	if err != nil || res.URL != want {
		t.Errorf("URL = %q, err = %v", res.URL, err)
	}
}

func TestGitLabSubmitLines(t *testing.T) {
	removed := forge.InlineComment{Path: "new/name.go", OldPath: "old/name.go", Side: forge.SideOld, Line: 9, OldLine: 9, Body: "removed"}
	unchanged := forge.InlineComment{Path: "a.go", Side: forge.SideNew, Line: 42, NewLine: 42, OldLine: 40, Body: "unchanged"}
	rng := forge.InlineComment{Path: "a.go", Side: forge.SideNew, StartLine: 10, Line: 12, NewLine: 12, Body: "range"}
	onlyLine := forge.InlineComment{Path: "c.go", Side: forge.SideOld, Line: 4, Body: "plain line field"}
	oldContext := forge.InlineComment{Path: "d.go", Side: forge.SideOld, StartLine: 5, Line: 8, OldLine: 8, NewLine: 11, Body: "old side context"}
	_, err, got := submit(t, &submitOpts{}, forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{removed, unchanged, rng, onlyLine, oldContext}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		mrGet,
		listReq,
		postDraft + " <<< " + draftBody("removed", "old/name.go", "new/name.go", `,"old_line":9`),
		postDraft + " <<< " + draftBody("unchanged", "a.go", "a.go", `,"old_line":40,"new_line":42`),
		postDraft + " <<< " + draftBody(`Lines 10-12:\n\nrange`, "a.go", "a.go", `,"new_line":12`),
		postDraft + " <<< " + draftBody("plain line field", "c.go", "c.go", `,"old_line":4`),
		postDraft + " <<< " + draftBody(`Lines 5-8:\n\nold side context`, "d.go", "d.go", `,"old_line":8,"new_line":11`),
		listReq,
		pubState,
	}
	equalLines(t, got, want)
}

func TestGitLabSubmitRefusals(t *testing.T) {
	base := func(c forge.InlineComment) forge.Review {
		return forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{c}}
	}
	cmtQA := func(where string) string {
		return `The comment on ` + where + ` has a line that starts with "/". GitLab runs such a line as a command. Change the comment.`
	}
	const textQA = `The main text has a line that starts with "/". GitLab runs such a line as a command. Change the text.`
	cases := []struct {
		name string
		r    forge.Review
		want string
	}{
		{"quick action in comment", base(added("a.go", "ok\n/merge", 12)), cmtQA("a.go:12")},
		{"quick action after spaces", base(added("dir/b.go", "  \t/approve", 3)), cmtQA("dir/b.go:3")},
		{"quick action after carriage return", base(added("a.go", "ok\r/merge", 5)), cmtQA("a.go:5")},
		{"quick action after crlf", base(added("a.go", "ok\r\n/merge", 5)), cmtQA("a.go:5")},
		{"quick action after no-break space", base(added("a.go", "ok\n /merge", 5)), cmtQA("a.go:5")},
		{"quick action after ideographic space", base(added("a.go", "　/merge", 5)), cmtQA("a.go:5")},
		{"quick action in main text", forge.Review{HeadSHA: headSHA, Body: "fine\n/submit_review approve", Comments: []forge.InlineComment{added("a.go", "x", 1)}}, textQA},
		{"quick action, no inline", forge.Review{HeadSHA: headSHA, Body: "/merge"}, textQA},
		{"quick action in main text after carriage return", forge.Review{HeadSHA: headSHA, Body: "fine\r/merge"}, textQA},
		{"no head", forge.Review{Body: "x"}, "The review has no head hash."},
		{"no comment and no text", forge.Review{HeadSHA: headSHA, Verdict: forge.VerdictComment, Body: " \n"}, "The review has no comment and no text."},
		{"request changes with nothing", forge.Review{HeadSHA: headSHA, Verdict: forge.VerdictRequestChanges}, "The review has no comment and no text."},
		{"no body", base(added("a.go", "  ", 4)), "The comment on a.go:4 has no text."},
		{"no path", base(added("", "x", 4)), "Comment 1 has no file path."},
		{"no line", base(forge.InlineComment{Path: "a.go", Body: "x"}), "The comment on a.go has no line."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err, got := submit(t, &submitOpts{}, c.r)
			if err == nil || err.Error() != c.want {
				t.Errorf("err = %v, want %q", err, c.want)
			}
			if len(got) != 0 {
				t.Errorf("requests = %v", got)
			}
		})
	}
}

func TestGitLabSubmitStaleHead(t *testing.T) {
	const text = "The merge request has new commits. Fetch it again."
	t.Run("review is older", func(t *testing.T) {
		_, err, got := submit(t, &submitOpts{}, forge.Review{HeadSHA: "ffff", Comments: []forge.InlineComment{added("a.go", "x", 1)}})
		if err == nil || err.Error() != text {
			t.Errorf("err = %v", err)
		}
		equalLines(t, got, []string{mrGet})
	})
	t.Run("sha moved, diff refs not yet", func(t *testing.T) {
		mr := strings.Replace(glFixture(t, "mr.json"), `"sha": "`+headSHA+`"`, `"sha": "9999"`, 1)
		_, err, got := submit(t, &submitOpts{mrJSON: mr}, forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1)}})
		if err == nil || err.Error() != text {
			t.Errorf("err = %v", err)
		}
		equalLines(t, got, []string{mrGet})
	})
	t.Run("no diff refs", func(t *testing.T) {
		_, err, got := submit(t, &submitOpts{mrJSON: `{"sha":"` + headSHA + `"}`}, forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1)}})
		if err == nil || !strings.Contains(err.Error(), "no diff hashes") {
			t.Errorf("err = %v", err)
		}
		equalLines(t, got, []string{mrGet})
	})
}

func TestGitLabSubmitPendingDrafts(t *testing.T) {
	r := forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1)}}
	for count, want := range map[int]string{
		2: "You have 2 pending draft comments on this merge request on GitLab. Publish or delete them on the web page, then submit again.",
		1: "You have 1 pending draft comment on this merge request on GitLab. Publish or delete them on the web page, then submit again.",
	} {
		_, err, got := submit(t, &submitOpts{pending: count}, r)
		var p *forge.PendingDraftsError
		if !errors.As(err, &p) || p.Count != count || err.Error() != want {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq})
	}
}

func TestGitLabSubmitPendingListFails(t *testing.T) {
	_, err, got := submit(t, &submitOpts{failListAt: 1}, forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1)}})
	if !errors.Is(err, errLost) {
		t.Errorf("err = %v", err)
	}
	equalLines(t, got, []string{mrGet, listReq})
}

func TestGitLabSubmitFailures(t *testing.T) {
	two := forge.Review{Verdict: forge.VerdictComment, HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "first", 12), added("b.go", "second", 7)}}
	d1 := postDraft + " <<< " + draftBody("first", "a.go", "a.go", `,"new_line":12`)
	d2 := postDraft + " <<< " + draftBody("second", "b.go", "b.go", `,"new_line":7`)
	del := func(id int) string { return "-X DELETE " + draftsURL + "/" + strconv.Itoa(id) }
	noDrafts := func(t *testing.T, o *submitOpts) {
		t.Helper()
		if left := o.serverDrafts(); len(left) != 0 {
			t.Errorf("drafts stay on the server: %v", left)
		}
	}

	t.Run("second draft fails", func(t *testing.T) {
		o := &submitOpts{failDraftAt: 2}
		_, err, got := submit(t, o, two)
		var api *forge.APIError
		if !errors.As(err, &api) || api.Status != 400 {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, del(1)})
		noDrafts(t, o)
	})
	t.Run("first draft fails, nothing to delete", func(t *testing.T) {
		_, err, got := submit(t, &submitOpts{failDraftAt: 1}, two)
		var api *forge.APIError
		if !errors.As(err, &api) {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, listReq})
	})
	t.Run("draft request lost, the draft exists", func(t *testing.T) {
		o := &submitOpts{lostDraftAt: 2}
		_, err, got := submit(t, o, two)
		if !errors.Is(err, errLost) {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, del(1), del(2)})
		noDrafts(t, o)
	})
	t.Run("first draft request lost, the draft exists", func(t *testing.T) {
		o := &submitOpts{lostDraftAt: 1}
		_, err, got := submit(t, o, two)
		if !errors.Is(err, errLost) {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, listReq, del(1)})
		noDrafts(t, o)
	})
	t.Run("draft request lost, list fails", func(t *testing.T) {
		o := &submitOpts{lostDraftAt: 2, failListAt: 2}
		_, err, got := submit(t, o, two)
		var left *forge.DraftsLeftError
		if !errors.As(err, &left) || !left.Unknown || left.Left != 0 || !errors.Is(left.Err, errLost) {
			t.Fatalf("err = %T %v", err, err)
		}
		if !strings.Contains(err.Error(), "Some draft notes can stay on GitLab") {
			t.Errorf("text = %q", err.Error())
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, del(1)})
	})
	t.Run("publish fails", func(t *testing.T) {
		o := &submitOpts{failPublish: true}
		_, err, got := submit(t, o, two)
		var api *forge.APIError
		if !errors.As(err, &api) || api.Status != 422 {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, pubState, listReq, del(1), del(2)})
		noDrafts(t, o)
	})
	t.Run("publish lost, not applied", func(t *testing.T) {
		o := &submitOpts{lostPublish: "not applied"}
		_, err, got := submit(t, o, two)
		if !errors.Is(err, forge.ErrUnknownResult) {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, pubState, listReq, del(1), del(2)})
		noDrafts(t, o)
	})
	t.Run("publish lost, applied, no approval", func(t *testing.T) {
		_, err, got := submit(t, &submitOpts{lostPublish: "applied"}, two)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, pubState, listReq})
	})
	t.Run("publish lost, applied, approval follows", func(t *testing.T) {
		r := two
		r.Verdict = forge.VerdictApprove
		_, err, got := submit(t, &submitOpts{lostPublish: "applied"}, r)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, pubState, listReq, approveRq})
	})
	t.Run("publish lost, applied, approval fails", func(t *testing.T) {
		r := two
		r.Verdict = forge.VerdictApprove
		_, err, _ := submit(t, &submitOpts{lostPublish: "applied", failApprove: true}, r)
		var part *forge.PartialError
		if !errors.As(err, &part) || !part.Published || part.Approved {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("publish lost, list fails", func(t *testing.T) {
		o := &submitOpts{lostPublish: "not applied", failListAt: 3}
		_, err, got := submit(t, o, two)
		var left *forge.DraftsLeftError
		if !errors.As(err, &left) || !left.Unknown {
			t.Fatalf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, pubState, listReq, del(1), del(2)})
	})
	t.Run("cleanup fails", func(t *testing.T) {
		o := &submitOpts{failPublish: true, failDelete: map[string]bool{draftsURL + "/1": true}}
		_, err, got := submit(t, o, two)
		var left *forge.DraftsLeftError
		if !errors.As(err, &left) || left.Left != 1 || left.Unknown {
			t.Fatalf("err = %T %v", err, err)
		}
		var api *forge.APIError
		if !errors.As(left.Err, &api) || api.Status != 422 {
			t.Errorf("original = %v", left.Err)
		}
		if !strings.Contains(err.Error(), "1 draft note stays on GitLab") || !strings.Contains(err.Error(), "422 Unprocessable Entity") {
			t.Errorf("text = %q", err.Error())
		}
		equalLines(t, got[len(got)-2:], []string{del(1), del(2)})
	})
	t.Run("cleanup fails twice", func(t *testing.T) {
		o := &submitOpts{failPublish: true, failDelete: map[string]bool{draftsURL + "/1": true, draftsURL + "/2": true}}
		_, err, _ := submit(t, o, two)
		var left *forge.DraftsLeftError
		if !errors.As(err, &left) || left.Left != 2 || !strings.Contains(err.Error(), "2 draft notes stay on GitLab") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("approve fails after publish", func(t *testing.T) {
		r := two
		r.Verdict = forge.VerdictApprove
		_, err, got := submit(t, &submitOpts{failApprove: true}, r)
		var part *forge.PartialError
		if !errors.As(err, &part) || !part.Published || part.Approved {
			t.Fatalf("err = %T %v", err, err)
		}
		var api *forge.APIError
		if !errors.As(part.Err, &api) || api.Status != 409 {
			t.Errorf("inner = %v", part.Err)
		}
		want := "The comments are published. The approval failed: glab: 409 Conflict (HTTP 409). Approve on the web page or press <C-s>p again."
		if err.Error() != want {
			t.Errorf("text = %q", err.Error())
		}
		equalLines(t, got, []string{mrGet, listReq, d1, d2, listReq, pubState, approveRq})
	})
	t.Run("plain approve fails, nothing is posted", func(t *testing.T) {
		_, err, got := submit(t, &submitOpts{failApprove: true}, forge.Review{Verdict: forge.VerdictApprove, Body: "ok", HeadSHA: headSHA})
		var part *forge.PartialError
		var api *forge.APIError
		if errors.As(err, &part) || !errors.As(err, &api) || api.Status != 409 {
			t.Errorf("err = %T %v", err, err)
		}
		equalLines(t, got, []string{approveRq})
	})
	t.Run("approve alone fails", func(t *testing.T) {
		_, err, _ := submit(t, &submitOpts{failApprove: true}, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA})
		var part *forge.PartialError
		var api *forge.APIError
		if errors.As(err, &part) || !errors.As(err, &api) {
			t.Errorf("err = %T %v", err, err)
		}
	})
	t.Run("plain note fails after approval", func(t *testing.T) {
		_, err, got := submit(t, &submitOpts{failNote: true}, forge.Review{Verdict: forge.VerdictApprove, Body: "ok", HeadSHA: headSHA})
		var part *forge.PartialError
		if !errors.As(err, &part) || !part.Approved || part.Published {
			t.Fatalf("err = %T %v", err, err)
		}
		var api *forge.APIError
		if !errors.As(part.Err, &api) || api.Status != 403 {
			t.Errorf("inner = %v", part.Err)
		}
		want := "The merge request is approved. The text was not posted: glab: 403 Forbidden (HTTP 403). Post the text on the web page."
		if err.Error() != want {
			t.Errorf("text = %q", err.Error())
		}
		equalLines(t, got, []string{approveRq, postNote + ` <<< {"body":"ok"}`})
	})
	t.Run("plain note fails without approval", func(t *testing.T) {
		_, err, _ := submit(t, &submitOpts{failNote: true}, forge.Review{Body: "ok", HeadSHA: headSHA})
		var part *forge.PartialError
		var api *forge.APIError
		if errors.As(err, &part) || !errors.As(err, &api) || api.Status != 403 {
			t.Errorf("err = %T %v", err, err)
		}
	})
	t.Run("get fails", func(t *testing.T) {
		f, fr := newGL(t, "acme/tools/g9t")
		fr.On(forgetest.Any(), forgetest.FailWith(1, `{"message":"404 Not Found"}`, "glab: 404 Not Found (HTTP 404)\n"))
		_, err := f.Submit(context.Background(), 133, two)
		var api *forge.APIError
		if !errors.As(err, &api) || api.Status != 404 || len(fr.Calls()) != 1 {
			t.Errorf("err = %v, calls = %d", err, len(fr.Calls()))
		}
	})
}

func TestGitLabSubmitCleanupAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fr := forgetest.NewFakeRunner(t)
	f, err := forge.New(glRepo("acme/tools/g9t"), fr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { checkHygiene(t, fr) })
	var drafts int
	fr.On(line(t, mrGet), forgetest.Out(glFixture(t, "mr.json")))
	fr.OnFunc(line(t, listReq), func(forge.Request) forgetest.Reply {
		if drafts == 0 {
			return forgetest.Out("[]")
		}
		return forgetest.Out(`[{"id":1},{"id":2}]`)
	})
	fr.OnFunc(func(req forge.Request) bool {
		return strings.HasSuffix(strings.Join(req.Args, " "), draftsURL+" --input -")
	}, func(forge.Request) forgetest.Reply {
		drafts++
		if drafts == 2 {
			cancel()
		}
		return forgetest.Out(`{"id":` + strconv.Itoa(drafts) + `}`)
	})
	fr.On(forgetest.Contains("glab", "-X DELETE"), forgetest.Out(""))
	_, err = f.Submit(ctx, 133, forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "1", 1), added("a.go", "2", 2), added("a.go", "3", 3)}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	deletes := 0
	for _, l := range lines(t, fr) {
		if strings.HasPrefix(l, "-X DELETE") {
			deletes++
		}
	}
	if deletes != 2 {
		t.Errorf("%d deletes, want 2", deletes)
	}
}

func TestGitLabSubmitNoRetry(t *testing.T) {
	_, err, got := submit(t, &submitOpts{failPublish: true}, forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1)}})
	if err == nil {
		t.Fatal("no error")
	}
	n := 0
	for _, l := range got {
		if strings.HasPrefix(l, postHdr+draftsURL+"/bulk_publish") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d publish requests", n)
	}
}
