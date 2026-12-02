package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/testutil"
)

const (
	prRemoteURL = "https://github.com/acme/tool.git"
	prNumberUse = 7
)

// prEnv is a repository whose remote origin has the URL of a forge and the files of a local bare repository.
// The configuration url.<bare>.insteadOf sends each git command of the remote to the bare repository.
type prEnv struct {
	t     *testing.T
	repo  *testutil.Repo
	bare  string
	head  string
	base  string
	mbase string
	fr    *forgetest.FakeRunner
	// cmd is the command that opens the table: pr for GitHub, mr for GitLab.
	cmd string
}

func gitIn(t *testing.T, repo *testutil.Repo, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = repo.Env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newPREnv makes main with a.txt, a pull request 7 with a change of a.txt and a new b.txt, and a later commit on main with c.txt.
func newPREnv(t *testing.T, url string) *prEnv { return newPREnvWith(t, url, "TWO") }

// newPREnvWith is newPREnv with the text of line 2 of a.txt on the pull request.
func newPREnvWith(t *testing.T, url, two string) *prEnv {
	t.Helper()
	repo := testutil.NewRepo(t)
	repo.Git("config", "user.name", "Test User")
	repo.Git("config", "user.email", "test@example.invalid")
	repo.Write("a.txt", "one\ntwo\nthree\n")
	repo.Commit("first")
	bare := t.TempDir()
	gitIn(t, repo, bare, "init", "-q", "--bare", "-b", "main")
	repo.Git("remote", "add", "origin", url)
	repo.Git("config", "url."+bare+".insteadOf", url)
	repo.Git("push", "-q", "origin", "main")
	mbase := repo.Git("rev-parse", "HEAD")
	repo.Git("checkout", "-q", "-b", "feat/login")
	repo.Write("a.txt", "one\n"+two+"\nthree\n")
	repo.Write("b.txt", "new file\n")
	repo.Git("add", "-A")
	head := repo.Commit("Add login")
	repo.Git("push", "-q", "origin", "feat/login:refs/pull/7/head", "feat/login:refs/merge-requests/7/head")
	repo.Git("checkout", "-q", "main")
	repo.Git("branch", "-q", "-D", "feat/login")
	repo.Write("c.txt", "later on main\n")
	repo.Git("add", "-A")
	base := repo.Commit("Later")
	repo.Git("push", "-q", "origin", "main")
	return &prEnv{t: t, repo: repo, bare: bare, head: head, base: base, mbase: mbase, fr: forgetest.NewFakeRunner(t), cmd: "pr"}
}

// newMREnv is newPREnv for a table that the command mr opens.
func newMREnv(t *testing.T, url string) *prEnv {
	e := newPREnv(t, url)
	e.cmd = "mr"
	return e
}

// ghList is a GitHub list answer for pull request 7 and one more.
func (e *prEnv) ghList(head string) string {
	return `[{"author":{"login":"alice"},"baseRefName":"main","headRefName":"feat/login","headRefOid":"` + head +
		`","isCrossRepository":false,"isDraft":false,"number":7,"reviewDecision":"REVIEW_REQUIRED","statusCheckRollup":null,` +
		`"title":"Add login","updatedAt":"2025-12-31T13:00:00Z","url":"https://github.com/acme/tool/pull/7"},` +
		`{"author":{"login":"bob"},"baseRefName":"main","headRefName":"other","headRefOid":"` + strings.Repeat("9", 40) +
		`","isCrossRepository":false,"isDraft":true,"number":8,"reviewDecision":"","statusCheckRollup":null,` +
		`"title":"Other work","updatedAt":"2025-12-30T13:00:00Z","url":"https://github.com/acme/tool/pull/8"}]`
}

func (e *prEnv) ghView(head, body string) string {
	b, _ := jsonString(body)
	return `{"author":{"login":"alice"},"baseRefName":"main","body":` + b + `,"headRefName":"feat/login","headRefOid":"` + head +
		`","isCrossRepository":false,"isDraft":false,"number":7,"reviewDecision":"","statusCheckRollup":null,` +
		`"title":"Add login","updatedAt":"2025-12-31T13:00:00Z","url":"https://github.com/acme/tool/pull/7"}`
}

func jsonString(s string) (string, error) {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

// answerGitHub makes the fake runner answer a login check, the list and the view.
func (e *prEnv) answerGitHub(listHead string) {
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("token\n"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(e.ghList(listHead)))
	e.fr.On(forgetest.Cmd("gh", "pr", "view"), forgetest.Out(e.ghView(e.head, "Adds the login.\n\nFixes #9")))
	e.fr.On(forgetest.Cmd("gh", "api", "graphql"), forgetest.Out(ghThreadsJSON(e.head)))
}

// answerGitLabThreads makes the fake runner answer the thread request of GitLab with an empty list.
// Register it before a rule that answers each glab request, because the first matching rule wins.
func (e *prEnv) answerGitLabThreads() {
	e.fr.On(forgetest.Contains("glab", "discussions"), forgetest.Out(""))
}

// answerToolThreads makes a fake gh script answer the thread request with an empty list.
// Call it before a rule whose glob can match the text of the query.
func (e *prEnv) answerToolThreads(gh *forgetest.FakeTool) {
	gh.Reply("*api graphql*", ghThreadsJSON(e.head))
}

func (e *prEnv) harness(width, height int) *harness {
	e.t.Helper()
	h, start := newHarnessLazy(e.t, e.repo, width, height, testConfig())
	h.a.forgeRunner = e.fr
	h.run(start)
	return h
}

func (e *prEnv) count(m forgetest.Matcher) int { return len(e.fr.CallsMatching(m)) }

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *prEnv) prDraftPath() string {
	return filepath.Join(e.repo.Dir, ".git", "g9t", "pr-origin-7.json")
}

func (h *harness) seedClients() {
	h.a.fg.setClient(&forgeClient{repo: forge.Repo{Kind: forge.GitHub}})
	h.a.fg.setClient(&forgeClient{repo: forge.Repo{Kind: forge.GitLab}})
}

func (h *harness) hasClients() bool { return len(h.a.fg.clients) > 0 }
