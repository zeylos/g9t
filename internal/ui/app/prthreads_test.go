package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

type thc struct {
	author, body string
	ago          time.Duration
}

type thr struct {
	id, path    string
	line, start int
	old         bool
	resolved    bool
	outdated    bool
	file        bool
	cs          []thc
}

func ghThreadsJSON(head string, ts ...thr) string {
	var nodes []any
	for _, t := range ts {
		var cs []any
		for _, c := range t.cs {
			cs = append(cs, map[string]any{
				"author":    map[string]any{"login": c.author},
				"body":      c.body,
				"createdAt": fixedNow.Add(-c.ago).Format(time.RFC3339),
			})
		}
		var line, start any
		if t.line > 0 {
			line = t.line
		}
		if t.start > 0 {
			start = t.start
		}
		side, subject := "RIGHT", "LINE"
		if t.old {
			side = "LEFT"
		}
		if t.file {
			subject = "FILE"
		}
		nodes = append(nodes, map[string]any{
			"id": t.id, "isResolved": t.resolved, "isOutdated": t.outdated, "path": t.path,
			"line": line, "startLine": start, "diffSide": side, "subjectType": subject,
			"comments": map[string]any{"totalCount": len(cs), "nodes": cs},
		})
	}
	page := map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequest": map[string]any{
		"headRefOid": head,
		"reviewThreads": map[string]any{
			"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil},
			"nodes":    nodes,
		},
	}}}}
	b, err := json.Marshal(page)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func seqLines(prefix string, n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%s%d\n", prefix, i)
	}
	return b.String()
}

// thEnv is a pull request 7 whose lib.txt has 40 lines and two changes: lines 5 and 30. The hunks with 3 context lines are 2-8 and 27-33.
type thEnv struct {
	*prEnv
	reply string
}

func newThreadEnv(t *testing.T, url string) *thEnv {
	t.Helper()
	repo := testutil.NewRepo(t)
	repo.Git("config", "user.name", "Test User")
	repo.Git("config", "user.email", "test@example.invalid")
	repo.Write("a.txt", "one\ntwo\nthree\n")
	repo.Write("same.txt", seqLines("s", 10))
	repo.Write("lib.txt", seqLines("l", 40))
	repo.Commit("first")
	bare := t.TempDir()
	gitIn(t, repo, bare, "init", "-q", "--bare", "-b", "main")
	repo.Git("remote", "add", "origin", url)
	repo.Git("config", "url."+bare+".insteadOf", url)
	repo.Git("push", "-q", "origin", "main")
	mbase := repo.Git("rev-parse", "HEAD")
	repo.Git("checkout", "-q", "-b", "feat/login")
	repo.Write("a.txt", "one\nTWO\nthree\n")
	repo.Write("b.txt", "new file\n")
	lib := strings.Split(seqLines("l", 40), "\n")
	lib[4], lib[29] = "L5 new", "L30 new"
	repo.Write("lib.txt", strings.Join(lib, "\n"))
	repo.Git("add", "-A")
	head := repo.Commit("Add login")
	repo.Git("push", "-q", "origin", "feat/login:refs/pull/7/head", "feat/login:refs/merge-requests/7/head")
	repo.Git("checkout", "-q", "main")
	repo.Git("branch", "-q", "-D", "feat/login")
	repo.Write("c.txt", "later on main\n")
	repo.Git("add", "-A")
	base := repo.Commit("Later")
	repo.Git("push", "-q", "origin", "main")
	pe := &prEnv{t: t, repo: repo, bare: bare, head: head, base: base, mbase: mbase, fr: forgetest.NewFakeRunner(t), cmd: "pr"}
	return &thEnv{prEnv: pe, reply: ghThreadsJSON(head)}
}

// answer registers the threads rule before the default of answerGitHub, so that it wins.
func (e *thEnv) answer() {
	e.fr.OnFunc(forgetest.Cmd("gh", "api", "graphql"), func(forge.Request) forgetest.Reply { return forgetest.Out(e.reply) })
	e.answerGitHub(e.head)
}

func (e *thEnv) answerGitLab() {
	list := `[{"iid":7,"title":"Add login","state":"opened","updated_at":"2025-12-31T13:00:00Z","target_branch":"main","source_branch":"feat/login","author":{"username":"bob"},"draft":false,"sha":"` + e.head + `","web_url":"https://gitlab.com/acme/tools/g9t/-/merge_requests/7"}]`
	mr := `{"iid":7,"sha":"` + e.head + `","diff_refs":{"head_sha":"` + e.head + `"}}`
	e.fr.On(forgetest.Contains("glab", "merge_requests?state=opened"), forgetest.Out(list))
	e.fr.On(forgetest.Contains("glab", "user"), forgetest.Out(`{"username":"me"}`))
	e.fr.OnFunc(forgetest.Contains("glab", "discussions"), func(forge.Request) forgetest.Reply { return forgetest.Out(e.reply) })
	e.fr.On(forgetest.Contains("glab", "merge_requests/7"), forgetest.Out(mr))
}

func (e *thEnv) graphqlCalls() int { return e.count(forgetest.Cmd("gh", "api", "graphql")) }

func (e *thEnv) open(h *harness) {
	h.t.Helper()
	openedPR(h.t, e.prEnv, h)
}

func (e *thEnv) openLib(width, height int) *harness {
	e.t.Helper()
	h := e.harness(width, height)
	e.open(h)
	h.openFile("lib.txt")
	return h
}

func screenRow(s, sub string) int {
	for i, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

func (h *harness) cursorCardID() string {
	h.t.Helper()
	id, _ := h.diff().dv.CursorCard()
	return id
}

func (h *harness) threadRows() []string {
	var out []string
	for _, l := range h.lines() {
		if i := strings.Index(l, "│"); i >= 0 {
			l = l[:i]
		}
		if l = squash(l); strings.HasPrefix(l, "thread") {
			out = append(out, l)
		}
	}
	return out
}

func hours(n int) time.Duration { return time.Duration(n) * time.Hour }

func TestThreadsLoadOnOpenRefreshNotOnPoll(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head, thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "first thread", hours(2)}}})
	e.answer()
	h := e.harness(140, 40)
	e.open(h)
	if n := e.graphqlCalls(); n != 1 {
		t.Fatalf("graphql calls after open = %d", n)
	}
	pc := h.a.stackPR()
	if !pc.th.loaded || len(pc.th.list) != 1 {
		t.Fatalf("threads on the context: %+v", pc.th)
	}
	h.poll()
	h.poll()
	if n := e.graphqlCalls(); n != 1 {
		t.Errorf("the poll loaded the threads: %d calls", n)
	}
	e.reply = ghThreadsJSON(e.head,
		thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "first thread", hours(2)}}},
		thr{id: "T2", path: "lib.txt", line: 6, cs: []thc{{"bob", "second thread", hours(2)}}})
	h.keys("<C-l>")
	if n := e.graphqlCalls(); n != 2 {
		t.Errorf("graphql calls after <C-l> = %d", n)
	}
	if len(pc.th.list) != 2 {
		t.Errorf("threads after <C-l>: %d", len(pc.th.list))
	}
	if !strings.Contains(h.legend(), "Review:  #7: 2 threads") {
		t.Errorf("legend:\n%s", h.legend())
	}
}

func TestThreadsLoadFailure(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "api", "graphql"), forgetest.Fail(1, "gh: Bad Gateway (HTTP 502)"))
	e.answerGitHub(e.head)
	h := e.harness(140, 40)
	e.open(h)
	if m := h.message(); !strings.Contains(m, "502") {
		t.Errorf("message = %q", m)
	}
	if _, ok := h.top().(*diffScreen); !ok || !strings.Contains(h.screen(), "a.txt") {
		t.Errorf("the view does not work:\n%s", h.screen())
	}
	if pc := h.a.stackPR(); pc.th.loaded || len(pc.th.list) != 0 {
		t.Errorf("threads: %+v", pc.th)
	}
	if strings.Contains(h.legend(), "thread") {
		t.Errorf("legend:\n%s", h.legend())
	}
}

func TestThreadsLoadFailureMultiLine(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "api", "graphql"), forgetest.FailWith(1, `{"message":"Resource not accessible","errors":[{"message":"line two"},{"message":"line three"}]}`, "gh: HTTP 403"))
	e.answerGitHub(e.head)
	h := e.harness(140, 40)
	e.open(h)
	if m := h.message(); strings.Contains(m, "\n") || m == "" {
		t.Errorf("message = %q", m)
	}
	if _, ok := h.top().(*diffScreen); !ok && h.top().name() != "output" {
		t.Errorf("top = %s", h.top().name())
	}
}

func TestThreadsHeadMismatch(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(strings.Repeat("9", 40), thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "moved head", hours(2)}}})
	e.answer()
	h := e.openLib(140, 40)
	want := "The pull request has new commits. Press <CR> on it in the table to fetch it again."
	if m := h.message(); m != want {
		t.Errorf("message = %q", m)
	}
	if strings.Contains(h.screen(), "moved head") {
		t.Errorf("a card shows for a thread of another head:\n%s", h.screen())
	}
	h.command("review")
	if rows := h.threadRows(); len(rows) != 1 || !strings.Contains(rows[0], "thread outdated lib.txt:5") {
		t.Errorf("rows %q", rows)
	}
}

func TestThreadCards(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head,
		thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "single-added", hours(2)}}},
		thr{id: "T2", path: "lib.txt", line: 8, start: 6, cs: []thc{{"carol", "range-ctx", hours(3)}, {"alice", "range-reply", hours(1)}}},
		thr{id: "T3", path: "lib.txt", line: 5, old: true, cs: []thc{{"dave", "removed-old", hours(4)}}},
		thr{id: "T4", path: "lib.txt", line: 29, resolved: true, cs: []thc{{"erin", "resolved-one", hours(5)}}},
		thr{id: "T5", path: "same.txt", line: 3, cs: []thc{{"bob", "not-in-diff-file", hours(5)}}},
		thr{id: "T6", path: "lib.txt", line: 31, outdated: true, cs: []thc{{"bob", "outdated-one", hours(5)}}},
	)
	e.answer()
	h := e.openLib(140, 60)
	s := h.screen()
	for _, want := range []string{
		"thread · L5 · bob · 2h", "single-added", "bob · 2h",
		"thread · L6-8 · carol · 3h", "range-ctx", "range-reply", "alice · 1h",
		"thread · L5 · dave · 4h", "removed-old",
		"thread · L29 · erin · 5h · resolved", "resolved-one",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, bad := range []string{"not-in-diff-file", "outdated-one"} {
		if strings.Contains(s, bad) {
			t.Errorf("%q has a card:\n%s", bad, s)
		}
	}
	removed := screenRow(s, " l5")
	oldCard := screenRow(s, "thread · L5 · dave")
	added := screenRow(s, "L5 new")
	newCard := screenRow(s, "thread · L5 · bob")
	if !(removed >= 0 && removed < oldCard && oldCard < added && added < newCard) {
		t.Errorf("rows: removed %d, old card %d, added %d, new card %d:\n%s", removed, oldCard, added, newCard, s)
	}
	if rng, l8 := screenRow(s, "thread · L6-8"), screenRow(s, " l8"); l8 < 0 || rng < l8 {
		t.Errorf("the range card is not below its last line (%d, %d)", rng, l8)
	}
	if h.a.rv.rev.Comments != nil && len(h.a.rv.rev.Comments) != 0 {
		t.Errorf("a thread changed the draft file")
	}
}

func TestThreadCardTenComments(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	var cs []thc
	for i := 1; i <= 10; i++ {
		cs = append(cs, thc{fmt.Sprintf("user%d", i), fmt.Sprintf("body-%d", i), time.Duration(11-i) * time.Hour})
	}
	e.reply = ghThreadsJSON(e.head, thr{id: "T1", path: "lib.txt", line: 31, cs: cs})
	e.answer()
	h := e.openLib(140, 60)
	h.keys("]")
	s := h.screen()
	for i := 1; i <= 10; i++ {
		if !strings.Contains(s, fmt.Sprintf("body-%d", i)) || !strings.Contains(s, fmt.Sprintf("user%d · ", i)) {
			t.Errorf("comment %d is not on the screen:\n%s", i, s)
		}
	}
	top, bottom, line31 := screenRow(s, "thread · L31"), strings.LastIndex(s, "╰"), screenRow(s, " l31")
	bottom = strings.Count(s[:bottom], "\n")
	if line31 < 0 || top <= line31 || bottom-top+1 != 2+10*3-1 {
		t.Errorf("card rows: top %d bottom %d line %d (want height %d):\n%s", top, bottom, line31, 2+10*3-1, s)
	}
	small := e.harness(140, 24)
	e.open(small)
	small.openFile("lib.txt")
	small.keys("]")
	if small.cursorCardID() == "" || !strings.Contains(small.screen(), "more lines") {
		t.Errorf("a long card does not end with a count of hidden lines:\n%s", small.screen())
	}
}

func TestThreadAndDraftOnSameLine(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head,
		thr{id: "T1", path: "lib.txt", line: 7, cs: []thc{{"bob", "first-thread", hours(2)}}},
		thr{id: "T2", path: "lib.txt", line: 7, cs: []thc{{"carol", "second-thread", hours(1)}}})
	e.answer()
	h := e.openLib(140, 60)
	h.comment(diff.Context, "l7", "my-draft")
	s := h.screen()
	a, b, c := screenRow(s, "first-thread"), screenRow(s, "second-thread"), screenRow(s, "my-draft")
	if a < 0 || b < 0 || c < 0 || !(a < b && b < c) {
		t.Errorf("order: %d %d %d (want threads in the order of the forge, then the draft):\n%s", a, b, c, s)
	}
	if !strings.Contains(h.legend(), "Review:  #7: 1 draft, 2 threads") {
		t.Errorf("legend:\n%s", h.legend())
	}
}

func TestThreadCursorAndJump(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head,
		thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "one", hours(2)}}},
		thr{id: "T2", path: "lib.txt", line: 29, cs: []thc{{"carol", "two", hours(3)}}})
	e.answer()
	h := e.openLib(140, 40)
	h.keys("gg", "]")
	if got := h.cursorCardID(); got != "thread:T1" {
		t.Fatalf("first jump = %q", got)
	}
	h.keys("]")
	if got := h.cursorCardID(); got != "thread:T2" {
		t.Errorf("second jump = %q", got)
	}
	h.keys("[")
	if got := h.cursorCardID(); got != "thread:T1" {
		t.Errorf("jump back = %q", got)
	}
	h.keys("j")
	if got := h.cursorCardID(); got != "" {
		t.Errorf("j stays on the card: %q", got)
	}
	h.keys("k")
	if got := h.cursorCardID(); got != "thread:T1" {
		t.Errorf("k does not stop on the card: %q", got)
	}
}

func TestThreadCardKeys(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head,
		thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "line one\nline two", hours(2)}, {"alice", "reply", hours(1)}}},
		thr{id: "T2", path: "lib.txt", line: 8, start: 6, cs: []thc{{"carol", "range", hours(3)}}})
	e.answer()
	h := e.openLib(140, 40)
	h.keys("gg", "]")
	const warning = "This thread is on the forge. g9t does not change it."
	for _, k := range []string{"e", "r", "<C-x>"} {
		h.keys(k)
		if h.message() != warning {
			t.Errorf("%s: message = %q", k, h.message())
		}
		if h.a.input != nil {
			t.Errorf("%s opened a dialog", k)
		}
	}
	h.keys("y", "t")
	want := "bob:\nline one\nline two\n\nalice:\nreply"
	if got := h.copied(); len(got) != 1 || got[0] != want {
		t.Errorf("yt copied %q", got)
	}
	h.keys("y", "f")
	if got := h.copied(); len(got) != 2 || got[1] != "lib.txt" {
		t.Errorf("yf copied %q", got)
	}
	h.keys("c")
	if h.a.input == nil {
		t.Fatal("c on a thread card does not open the text box")
	}
	h.typeText("my reply")
	h.keys("<C-s>")
	rev := e.prDraft()
	if len(rev.Comments) != 1 {
		t.Fatalf("draft file: %+v", rev.Comments)
	}
	c := rev.Comments[0]
	if c.Path != "lib.txt" || c.StartLine != 5 || c.EndLine != 5 || c.Body != "my reply" ||
		c.Source != (review.Source{Kind: review.SourceCommit, Hash: e.head, Ref: review.RefPRHead}) {
		t.Errorf("comment %+v", c)
	}
	h.keys("gg", "]", "]", "]")
	h.keys("c")
	h.typeText("on range")
	h.keys("<C-s>")
	rev = e.prDraft()
	if len(rev.Comments) != 2 {
		t.Fatalf("draft file: %+v", rev.Comments)
	}
	for _, c := range rev.Comments {
		if c.Body == "on range" && (c.StartLine != 6 || c.EndLine != 8) {
			t.Errorf("range comment %+v", c)
		}
	}
	if !strings.Contains(h.legend(), "Review:  #7: 2 draft, 2 threads") {
		t.Errorf("legend:\n%s", h.legend())
	}
}

func TestThreadCardHunkMode(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head,
		thr{id: "T1", path: "lib.txt", line: 15, cs: []thc{{"bob", "between-hunks", hours(2)}}})
	e.answer()
	h := e.openLib(140, 60)
	if !strings.Contains(h.screen(), "between-hunks") || screenRow(h.screen(), " l12") < 0 {
		t.Errorf("full file mode:\n%s", h.screen())
	}
	h.keys("z")
	s := h.screen()
	if h.diff().dv.FullFile() || !strings.Contains(s, "between-hunks") || !strings.Contains(s, " l15") {
		t.Errorf("hunk mode does not show the card and its line:\n%s", s)
	}
	if screenRow(s, " l12") >= 0 {
		t.Errorf("hunk mode shows a line that no card needs:\n%s", s)
	}
}

func TestThreadReviewRows(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head,
		thr{id: "R1", path: "lib.txt", line: 5, cs: []thc{{"bob", "first line\nsecond line", hours(3)}, {"alice", "reply", hours(2)}, {"bob", "again", hours(1)}}},
		thr{id: "R2", path: "lib.txt", line: 8, start: 6, resolved: true, cs: []thc{{"carol", "rng", hours(5)}}},
		thr{id: "R3", path: "a.txt", line: 2, outdated: true, cs: []thc{{"dave", "old stuff", hours(26)}}},
		thr{id: "R4", path: "b.txt", file: true, cs: []thc{{"erin", "whole file", hours(2)}}},
	)
	e.answer()
	h := e.harness(140, 40)
	e.open(h)
	h.seed(review.Comment{ID: "d1", Path: "a.txt", Source: review.Source{Kind: review.SourceCommit, Hash: e.head, Ref: review.RefPRHead}, StartLine: 2, EndLine: 2, Body: "my draft", LineText: []string{"TWO"}})
	h.command("review")
	want := []string{
		"thread outdated a.txt:2 1d dave: old stuff",
		"thread file b.txt 2h erin: whole file",
		"thread lib.txt:5 1h bob: first line (+2)",
		"thread resolved lib.txt:6-8 5h carol: rng",
	}
	if got := h.threadRows(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("rows\n%q\nwant\n%q\n%s", got, want, h.screen())
	}
	if s := h.screen(); !strings.Contains(s, "review(5)") || screenRow(s, "my draft") > screenRow(s, "thread outdated") {
		t.Errorf("draft rows come first:\n%s", s)
	}
	if !strings.Contains(h.legend(), "Review:  #7: 1 draft, 4 threads") {
		t.Errorf("legend:\n%s", h.legend())
	}

	for _, k := range []string{"e", "r", "<C-x>"} {
		h.keys("j", k)
		if h.message() != "This thread is on the forge. g9t does not change it." {
			t.Errorf("%s: message = %q", k, h.message())
		}
		h.keys("k")
	}
	h.keys("gg", "j", "j")
	h.keys("<CR>")
	if d := h.diff(); d.path != "b.txt" {
		t.Errorf("file-level thread: diff on %q", d.path)
	}
	h.keys("<Esc>")
	h.keys("gg", "j")
	h.keys("<CR>")
	if d := h.diff(); d.path != "a.txt" {
		t.Errorf("outdated thread: diff on %q", d.path)
	}
	h.keys("<Esc>")
	h.keys("gg", "j", "j", "j")
	h.keys("<CR>")
	if d := h.diff(); d.path != "lib.txt" || h.cursorCardID() != "thread:R1" {
		t.Errorf("thread with a line: path %q card %q", d.path, h.cursorCardID())
	}
	h.keys("<Esc>")

	h.keys("s")
	if h.top().name() != "thread" {
		t.Fatalf("s: top = %s", h.top().name())
	}
	if s := h.screen(); !strings.Contains(s, "lib.txt:5") || !strings.Contains(s, "again") || !strings.Contains(s, "alice:") {
		t.Errorf("thread view:\n%s", s)
	}
	h.keys("<Esc>")

	h.keys("y", "t")
	wantText := "bob:\nfirst line\nsecond line\n\nalice:\nreply\n\nbob:\nagain"
	if got := h.copied(); len(got) != 1 || got[0] != wantText {
		t.Errorf("yt copied %q", got)
	}
	h.keys("y", "f")
	if got := h.copied(); len(got) != 2 || got[1] != "lib.txt" {
		t.Errorf("yf copied %q", got)
	}

	h.keys("/")
	h.typeText("carol")
	h.keys("<CR>")
	rows := h.threadRows()
	if len(rows) != 1 || !strings.Contains(rows[0], "carol") {
		t.Errorf("filtered rows %q", rows)
	}
}

func TestThreadRowWithoutPlace(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head, thr{id: "N1", path: "", cs: []thc{{"bob", "no place", hours(1)}}})
	e.answer()
	h := e.harness(140, 40)
	e.open(h)
	h.command("review")
	h.keys("<CR>")
	if h.top().name() != "thread" || !strings.Contains(h.screen(), "no place") {
		t.Errorf("top = %s:\n%s", h.top().name(), h.screen())
	}
}

func TestThreadLateResultDropped(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.answer()
	h := e.harness(140, 40)
	e.open(h)
	pc := h.a.stackPR()
	e.reply = ghThreadsJSON(e.head, thr{id: "L1", path: "lib.txt", line: 5, cs: []thc{{"bob", "late", hours(1)}}})
	late := h.a.loadThreads(pc)()
	h.keys("<Esc>")
	h.send(late)
	if len(pc.th.list) != 0 {
		t.Errorf("a late result changed the context: %+v", pc.th)
	}
	if strings.Contains(h.legend(), "thread") {
		t.Errorf("legend:\n%s", h.legend())
	}
}

func TestThreadTextsAreCleaned(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head, thr{id: "C1", path: "lib.txt", line: 5, cs: []thc{{"bo\x1b[31mb", "ev\x1b]0;title\x07il\nsecond\x1b[2J line", hours(1)}}})
	e.answer()
	h := e.openLib(140, 40)
	d := h.diff()
	cards := h.a.threadCards(d.rp, d.dv.File(), "lib.txt")
	if len(cards) != 1 {
		t.Fatalf("%d cards", len(cards))
	}
	for _, s := range []string{cards[0].Body, cards[0].Label, cards[0].Age} {
		if strings.ContainsRune(s, 0x1b) || strings.ContainsRune(s, 0x07) {
			t.Errorf("control character in %q", s)
		}
	}
	h.keys("gg", "]", "y", "t")
	if got := h.copied(); len(got) != 1 || strings.ContainsRune(got[0], 0x1b) {
		t.Errorf("copied %q", got)
	}
	h.command("review")
	for _, r := range h.a.threadRows(fixedNow) {
		for _, c := range r.Cells {
			if strings.ContainsRune(c, 0x1b) || strings.ContainsRune(c, 0x07) {
				t.Errorf("control character in the row %q", c)
			}
		}
	}
}

func glNote(id, user, body string, pos string, resolved bool, ago time.Duration) string {
	return fmt.Sprintf(`{"id":%q,"individual_note":false,"notes":[{"id":1,"type":"DiffNote","body":%q,"author":{"username":%q},"created_at":%q,"system":false,"resolvable":true,"resolved":%v,"position":%s}]}`,
		id, body, user, fixedNow.Add(-ago).Format(time.RFC3339), resolved, pos)
}

func TestThreadCardsGitLab(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, "https://gitlab.com/acme/tools/g9t.git")
	pos := func(head, extra string) string {
		return `{"position_type":"text","head_sha":"` + head + `","old_path":"lib.txt","new_path":"lib.txt",` + extra + `}`
	}
	e.reply = strings.Join([]string{
		glNote("d1", "alice", "gl-removed", pos(e.head, `"old_line":5,"new_line":null`), false, hours(2)),
		glNote("d2", "bob", "gl-unchanged", pos(e.head, `"old_line":3,"new_line":3`), true, hours(3)),
		glNote("d3", "carol", "gl-outdated", pos(strings.Repeat("0", 40), `"old_line":4,"new_line":4`), false, hours(4)),
		glNote("d4", "dave", "gl-range", pos(e.head, `"old_line":null,"new_line":8,"line_range":{"start":{"type":"new","new_line":6},"end":{"type":"new","new_line":8}}`), false, hours(5)),
	}, "\n")
	e.answerGitLab()
	h := e.harness(140, 60)
	h.command("mr")
	h.keys("<CR>")
	h.finishOps()
	h.openFile("lib.txt")
	s := h.screen()
	for _, want := range []string{
		"thread · L5 · alice · 2h", "gl-removed",
		"thread · L3 · bob · 3h · resolved", "gl-unchanged",
		"thread · L6-8 · dave · 5h", "gl-range",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "gl-outdated") {
		t.Errorf("outdated thread has a card:\n%s", s)
	}
	if removed, card, added := screenRow(s, " l5"), screenRow(s, "gl-removed"), screenRow(s, "L5 new"); !(removed < card && card < added) {
		t.Errorf("old side card: removed %d card %d added %d:\n%s", removed, card, added, s)
	}
	if l3, card := screenRow(s, " l3"), screenRow(s, "gl-unchanged"); !(l3 >= 0 && l3 < card) {
		t.Errorf("unchanged line card: line %d card %d", l3, card)
	}
	if !strings.Contains(h.legend(), "Review:  !7: 4 threads") {
		t.Errorf("legend:\n%s", h.legend())
	}
	h.command("review")
	if rows := h.threadRows(); len(rows) != 4 || !strings.Contains(strings.Join(rows, "\n"), "thread outdated lib.txt:4 4h carol: gl-outdated") {
		t.Errorf("rows %q", rows)
	}
}

func libText(base bool, start, end int) []string {
	var out []string
	for n := start; n <= end; n++ {
		switch {
		case !base && n == 5:
			out = append(out, "L5 new")
		case !base && n == 30:
			out = append(out, "L30 new")
		default:
			out = append(out, fmt.Sprintf("l%d", n))
		}
	}
	return out
}

func libComment(e *thEnv, id string, start, end int, base bool, lineText ...string) review.Comment {
	if lineText == nil {
		lineText = libText(base, start, end)
	}
	src := review.Source{Kind: review.SourceCommit, Hash: e.head, Ref: review.RefPRHead}
	if base {
		src = review.Source{Kind: review.SourceCommit, Hash: e.mbase}
	}
	return review.Comment{ID: id, Path: "lib.txt", Source: src, StartLine: start, EndLine: end, Body: id, LineText: lineText}
}

func TestNotInDiff(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.answer()
	h := e.harness(160, 50)
	e.open(h)
	same := libComment(e, "nochange", 2, 2, false, "s2")
	same.Path = "same.txt"
	h.seed(
		libComment(e, "mid", 4, 4, false),
		libComment(e, "first-ctx", 2, 2, false),
		libComment(e, "before", 1, 1, false),
		libComment(e, "last-ctx", 8, 8, false),
		libComment(e, "after", 9, 9, false),
		libComment(e, "between", 15, 15, false),
		libComment(e, "range-in", 6, 8, false),
		libComment(e, "range-out", 7, 9, false),
		libComment(e, "added", 5, 5, false),
		libComment(e, "second-last", 33, 33, false),
		libComment(e, "second-after", 34, 34, false),
		libComment(e, "removed", 5, 5, true),
		libComment(e, "removed-out", 15, 15, true),
		libComment(e, "stale-out", 1, 1, false, "wrong text"),
		same,
	)
	want := map[string]bool{"before": true, "after": true, "between": true, "range-out": true, "second-after": true, "removed-out": true, "stale-out": true, "nochange": true}
	got := h.a.stackPR().th.notIn
	for id := range want {
		if !got[id] {
			t.Errorf("%s is not flagged", id)
		}
	}
	for id := range got {
		if !want[id] {
			t.Errorf("%s is flagged", id)
		}
	}
	h.command("review")
	var table []string
	for _, l := range h.lines() {
		table = append(table, squash(l))
	}
	all := strings.Join(table, "\n")
	for _, w := range []string{"draft not in diff lib.txt:1", "draft not in diff lib.txt:9", "draft not in diff lib.txt:15", "draft not in diff same.txt:2"} {
		if !strings.Contains(all, w) {
			t.Errorf("no row %q:\n%s", w, h.screen())
		}
	}
	if !strings.Contains(all, "draft stale not in diff lib.txt:1") {
		t.Errorf("stale and not in diff:\n%s", h.screen())
	}
	if strings.Contains(all, "draft not in diff lib.txt:4") || strings.Contains(all, "draft not in diff lib.txt:2 ") {
		t.Errorf("a comment in a hunk has the flag:\n%s", h.screen())
	}
}

func TestNotInDiffCardHeader(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.answer()
	h := e.harness(140, 60)
	e.open(h)
	h.seed(libComment(e, "outside", 15, 15, false), libComment(e, "inside", 4, 4, false))
	h.openFile("lib.txt")
	s := h.screen()
	if !strings.Contains(s, "draft · L15 · 0s · not in diff") {
		t.Errorf("no flag in the header:\n%s", s)
	}
	if strings.Count(s, "not in diff") != 1 || !strings.Contains(s, "draft · L4 · 0s") {
		t.Errorf("flags:\n%s", s)
	}
}

func TestNotInDiffAbsentInWorktree(t *testing.T) {
	slow(t)
	repo := testutil.NewRepo(t)
	repo.Write("a.txt", seqLines("x", 30))
	repo.Commit("first")
	repo.Write("a.txt", strings.Replace(seqLines("x", 30), "x25\n", "X25\n", 1))
	h := newHarnessConfig(t, repo, 140, 40, testConfig())
	h.seed(wt("a.txt", 1, "far away", "x1"))
	if h.a.notInDiff(h.a.rv.rev.Comments[0].ID) {
		t.Error("flag in a worktree review")
	}
	h.command("review")
	if s := h.screen(); strings.Contains(s, "not in diff") || !strings.Contains(s, "draft") {
		t.Errorf("review table:\n%s", s)
	}
}
