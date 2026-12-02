package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ghTool    = "gh"
	ghListMax = 100
)

const ghPRFields = "number,title,author,headRefName,baseRefName,headRefOid,isDraft,reviewDecision,updatedAt,url,statusCheckRollup,isCrossRepository"

// The query has one pageInfo, on the outer connection: gh --paginate reads the first pageInfo in the answer.
const ghThreadsQuery = `query ReviewThreads($owner: String!, $name: String!, $number: Int!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      headRefOid
      reviewThreads(first: 100, after: $endCursor) {
        pageInfo { hasNextPage endCursor }
        nodes {
          id
          isResolved
          isOutdated
          path
          line
          startLine
          diffSide
          subjectType
          comments(first: 100) {
            totalCount
            nodes {
              author { login }
              body
              createdAt
            }
          }
        }
      }
    }
  }
}`

type github struct {
	repo  Repo
	run   Runner
	owner string
	name  string

	mu   sync.Mutex
	head string
}

var _ HeadReporter = (*github)(nil)

func (g *github) LastHead() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.head
}

// ghEnterpriseTokenEnv holds the variables that gh sends to each host that is not github.com or a ghe.com tenant.
var ghEnterpriseTokenEnv = []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

func ghIsCloudHost(host string) bool {
	return host == "github.com" || strings.HasSuffix(host, ".ghe.com")
}

func (g *github) request(stdin []byte, write bool, args ...string) Request {
	req := Request{Tool: ghTool, Args: args, Stdin: stdin, Write: write}
	if !ghIsCloudHost(g.repo.Host) {
		req.Unset = ghEnterpriseTokenEnv
	}
	return req
}

var newGitHub = func(repo Repo, r Runner) (Forge, error) {
	owner, name, ok := strings.Cut(repo.Path, "/")
	if repo.Host == "" || !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return nil, fmt.Errorf("github: bad repository %q on host %q", repo.Path, repo.Host)
	}
	return &github{repo: repo, run: r, owner: owner, name: name}, nil
}

func (g *github) Repo() Repo { return g.repo }

func (g *github) HeadRef(number int) string { return "refs/pull/" + strconv.Itoa(number) + "/head" }

func (g *github) exec(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	return g.execReq(ctx, g.request(stdin, false, args...))
}

func (g *github) execReq(ctx context.Context, req Request) ([]byte, error) {
	stdout, _, err := g.run.Run(ctx, req)
	if err != nil {
		return stdout, Classify(g.repo.Host, err)
	}
	return stdout, nil
}

func (g *github) Check(ctx context.Context) error {
	req := g.request(nil, false, "auth", "token", "--hostname", g.repo.Host)
	req.DiscardStdout = true
	_, stderr, err := g.run.Run(ctx, req)
	if err == nil {
		return nil
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		return &LoginError{Tool: ghTool, Host: g.repo.Host, Text: string(stderr)}
	}
	return err
}

func (g *github) Viewer(ctx context.Context) (string, error) {
	out, err := g.exec(ctx, nil, "api", "--hostname", g.repo.Host, "user", "--jq", ".login")
	if err != nil {
		return "", err
	}
	login := strings.TrimSpace(string(out))
	if login == "" {
		return "", &OutputError{Tool: ghTool, Err: errors.New("no login in the answer"), Snippet: "(empty)"}
	}
	return login, nil
}

type ghAuthor struct {
	Login string `json:"login"`
}

type ghCheck struct {
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
}

type ghPR struct {
	Number            int       `json:"number"`
	Title             string    `json:"title"`
	Body              string    `json:"body"`
	Author            ghAuthor  `json:"author"`
	HeadRefName       string    `json:"headRefName"`
	BaseRefName       string    `json:"baseRefName"`
	HeadRefOid        string    `json:"headRefOid"`
	IsDraft           bool      `json:"isDraft"`
	ReviewDecision    string    `json:"reviewDecision"`
	UpdatedAt         time.Time `json:"updatedAt"`
	URL               string    `json:"url"`
	StatusCheckRollup []ghCheck `json:"statusCheckRollup"`
	IsCrossRepository bool      `json:"isCrossRepository"`
}

func (p ghPR) toPR() PR {
	author := p.Author.Login
	if author == "" || author == "app/" {
		author = "ghost"
	}
	return PR{
		Number:     p.Number,
		Title:      p.Title,
		Author:     author,
		HeadBranch: p.HeadRefName,
		BaseBranch: p.BaseRefName,
		HeadSHA:    p.HeadRefOid,
		Draft:      p.IsDraft,
		Review:     ghReview(p.ReviewDecision),
		Checks:     ghChecks(p.StatusCheckRollup),
		Updated:    p.UpdatedAt,
		URL:        p.URL,
		Body:       p.Body,
		Fork:       p.IsCrossRepository,
	}
}

func ghReview(decision string) string {
	switch decision {
	case "APPROVED":
		return ReviewApproved
	case "CHANGES_REQUESTED":
		return ReviewChanges
	case "REVIEW_REQUIRED":
		return ReviewPending
	}
	return ReviewNone
}

// ghChecks applies the reduction of "gh pr checks", then folds the entries into one value.
func ghChecks(entries []ghCheck) string {
	if len(entries) == 0 {
		return ChecksNone
	}
	pending := false
	for _, e := range entries {
		state := e.State
		if state == "" {
			if e.Status == "COMPLETED" {
				state = e.Conclusion
			} else {
				state = e.Status
			}
		}
		switch state {
		case "SUCCESS", "SKIPPED", "NEUTRAL":
		case "ERROR", "FAILURE", "TIMED_OUT", "ACTION_REQUIRED", "CANCELLED":
			return ChecksFail
		default:
			pending = true
		}
	}
	if pending {
		return ChecksPending
	}
	return ChecksPass
}

func (g *github) List(ctx context.Context) ([]PR, error) {
	out, err := g.exec(ctx, nil, "pr", "list", "-R", g.repo.Slug(), "--state", "open", "-L", strconv.Itoa(ghListMax), "--json", ghPRFields)
	if err != nil {
		return nil, err
	}
	var raw []ghPR
	if err := DecodeJSON(ghTool, out, &raw); err != nil {
		return nil, err
	}
	prs := make([]PR, 0, len(raw))
	for _, p := range raw {
		prs = append(prs, p.toPR())
	}
	// gh sorts by creation date and has no sort by update date.
	slices.SortStableFunc(prs, func(a, b PR) int { return b.Updated.Compare(a.Updated) })
	return prs, nil
}

func (g *github) Get(ctx context.Context, number int) (PR, error) {
	out, err := g.exec(ctx, nil, "pr", "view", strconv.Itoa(number), "-R", g.repo.Slug(), "--json", ghPRFields+",body")
	if err != nil {
		return PR{}, err
	}
	var raw ghPR
	if err := DecodeJSON(ghTool, out, &raw); err != nil {
		return PR{}, err
	}
	return raw.toPR(), nil
}

type ghThreadPage struct {
	Data *struct {
		Repository *struct {
			PullRequest *struct {
				HeadRefOid    string `json:"headRefOid"`
				ReviewThreads struct {
					Nodes []ghThread `json:"nodes"`
				} `json:"reviewThreads"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type ghThread struct {
	ID          string `json:"id"`
	IsResolved  bool   `json:"isResolved"`
	IsOutdated  bool   `json:"isOutdated"`
	Path        string `json:"path"`
	Line        *int   `json:"line"`
	StartLine   *int   `json:"startLine"`
	DiffSide    string `json:"diffSide"`
	SubjectType string `json:"subjectType"`
	Comments    struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			Author  *ghAuthor `json:"author"`
			Body    string    `json:"body"`
			Created time.Time `json:"createdAt"`
		} `json:"nodes"`
	} `json:"comments"`
}

func (t ghThread) toThread() Thread {
	th := Thread{
		ID:       t.ID,
		Path:     t.Path,
		Resolved: t.IsResolved,
		Outdated: t.IsOutdated || t.Line == nil,
	}
	if t.SubjectType == "FILE" {
		th.File, th.Outdated = true, false
	}
	if t.DiffSide == "LEFT" {
		th.Side = SideOld
	}
	if t.Line != nil && !th.File {
		th.Line = *t.Line
	}
	if t.StartLine != nil && !th.File {
		th.StartLine = *t.StartLine
	}
	for _, c := range t.Comments.Nodes {
		author := "ghost"
		if c.Author != nil && c.Author.Login != "" {
			author = c.Author.Login
		}
		th.Comments = append(th.Comments, ThreadComment{Author: author, Body: c.Body, Created: c.Created})
	}
	if more := t.Comments.TotalCount - len(t.Comments.Nodes); more > 0 {
		th.Comments = append(th.Comments, ThreadComment{Body: "(" + strconv.Itoa(more) + " more comments on GitHub)"})
	}
	return th
}

func (g *github) Threads(ctx context.Context, number int) ([]Thread, error) {
	out, err := g.threadsQuery(ctx, number, ghThreadsQuery)
	var api *APIError
	if errors.As(err, &api) && strings.Contains(api.Error(), "subjectType") {
		// Old GitHub Enterprise Server hosts have no subjectType.
		out, err = g.threadsQuery(ctx, number, strings.Replace(ghThreadsQuery, "          subjectType\n", "", 1))
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, DecodeJSON(ghTool, out, new(ghThreadPage))
	}
	pages, err := DecodeStream[ghThreadPage](ghTool, out)
	if err != nil {
		return nil, err
	}
	threads := []Thread{}
	head := ""
	for _, p := range pages {
		if len(p.Errors) > 0 {
			msgs := make([]string, 0, len(p.Errors))
			for _, e := range p.Errors {
				msgs = append(msgs, oneLine(e.Message))
			}
			return nil, &APIError{Tool: ghTool, Message: "GraphQL error", Details: msgs}
		}
		if p.Data == nil || p.Data.Repository == nil || p.Data.Repository.PullRequest == nil {
			return nil, &APIError{Tool: ghTool, Status: 404, Message: "Pull request " + strconv.Itoa(number) + " not found"}
		}
		head = p.Data.Repository.PullRequest.HeadRefOid
		for _, t := range p.Data.Repository.PullRequest.ReviewThreads.Nodes {
			threads = append(threads, t.toThread())
		}
	}
	g.mu.Lock()
	g.head = head
	g.mu.Unlock()
	return threads, nil
}

func (g *github) threadsQuery(ctx context.Context, number int, query string) ([]byte, error) {
	return g.exec(ctx, nil, "api", "graphql", "--hostname", g.repo.Host, "--paginate",
		"-f", "owner="+g.owner, "-f", "name="+g.name, "-F", "number="+strconv.Itoa(number),
		"-f", "query="+query)
}

type ghReviewComment struct {
	Path      string `json:"path"`
	Body      string `json:"body"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide string `json:"start_side,omitempty"`
}

type ghReviewBody struct {
	CommitID string            `json:"commit_id"`
	Event    string            `json:"event"`
	Body     string            `json:"body,omitempty"`
	Comments []ghReviewComment `json:"comments,omitempty"`
}

func ghSide(s Side) string {
	if s == SideOld {
		return "LEFT"
	}
	return "RIGHT"
}

func ghEvent(v Verdict) (string, bool) {
	switch v {
	case VerdictComment:
		return "COMMENT", true
	case VerdictApprove:
		return "APPROVE", true
	case VerdictRequestChanges:
		return "REQUEST_CHANGES", true
	}
	return "", false
}

func ghValidate(r Review) (ghReviewBody, error) {
	event, ok := ghEvent(r.Verdict)
	if !ok {
		return ghReviewBody{}, fmt.Errorf("unknown review verdict %d", int(r.Verdict))
	}
	if strings.TrimSpace(r.HeadSHA) == "" {
		return ghReviewBody{}, errors.New("The review has no head commit hash.")
	}
	body := ghReviewBody{CommitID: r.HeadSHA, Event: event, Body: r.Body}
	for i, c := range r.Comments {
		where := "Inline comment " + strconv.Itoa(i+1)
		switch {
		case strings.TrimSpace(c.Path) == "":
			return ghReviewBody{}, fmt.Errorf("%s has no file path.", where)
		case strings.TrimSpace(c.Body) == "":
			return ghReviewBody{}, fmt.Errorf("%s (%s) has an empty text.", where, c.Path)
		case c.Line < 1:
			return ghReviewBody{}, fmt.Errorf("%s (%s) has a line number below 1.", where, c.Path)
		case c.StartLine < 0 || (c.StartLine > 0 && c.StartLine >= c.Line):
			return ghReviewBody{}, fmt.Errorf("%s (%s) has a range that does not start below its end (%d-%d).", where, c.Path, c.StartLine, c.Line)
		}
		rc := ghReviewComment{Path: c.Path, Body: c.Body, Line: c.Line, Side: ghSide(c.Side)}
		if c.StartLine > 0 {
			rc.StartLine, rc.StartSide = c.StartLine, rc.Side
		}
		body.Comments = append(body.Comments, rc)
	}
	if r.Verdict != VerdictApprove && strings.TrimSpace(r.Body) == "" {
		if len(r.Comments) == 0 {
			return ghReviewBody{}, fmt.Errorf("A review with the verdict %q needs a main text or an inline comment.", r.Verdict)
		}
		return ghReviewBody{}, fmt.Errorf("GitHub needs a main text for the verdict %q, also with inline comments.", r.Verdict)
	}
	return body, nil
}

var ghHints = []struct{ match, hint string }{
	{"must be part of the diff", "Hint: a comment is on a line that is not in the diff of the pull request on GitHub. Remove it or move it to the main text."},
	{"your own pull request", "Hint: GitHub does not let you approve or request changes on your own pull request. Use the verdict comment."},
	{"one pending review", "Hint: you have a pending review on this pull request. Open the pull request on the web page, then submit or discard the pending review (Files changed, Review changes), and try again."},
}

func ghAddHints(err error) error {
	var api *APIError
	if !errors.As(err, &api) {
		return err
	}
	text := strings.ToLower(api.Message + "\n" + strings.Join(api.Details, "\n"))
	for _, h := range ghHints {
		if strings.Contains(text, h.match) {
			api.Details = append(api.Details, h.hint)
		}
	}
	return err
}

var _ Validator = (*github)(nil)

func (g *github) Validate(r Review) error {
	_, err := ghValidate(r)
	return err
}

func (g *github) Submit(ctx context.Context, number int, r Review) (SubmitResult, error) {
	body, err := ghValidate(r)
	if err != nil {
		return SubmitResult{}, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return SubmitResult{}, err
	}
	current, err := g.exec(ctx, nil, "pr", "view", strconv.Itoa(number), "-R", g.repo.Slug(), "--json", "headRefOid")
	if err != nil {
		return SubmitResult{}, err
	}
	var head struct {
		HeadRefOid string `json:"headRefOid"`
	}
	if err := DecodeJSON(ghTool, current, &head); err != nil {
		return SubmitResult{}, err
	}
	if !strings.EqualFold(head.HeadRefOid, r.HeadSHA) {
		return SubmitResult{}, ErrStaleHead
	}
	if err := writeGate(ctx); err != nil {
		return SubmitResult{}, err
	}
	// One attempt only: a retry of a write can send the review twice.
	out, err := g.execReq(ctx, g.request(bytes.TrimSpace(buf.Bytes()), true,
		"api", "--hostname", g.repo.Host, "-X", "POST",
		"repos/"+g.owner+"/"+g.name+"/pulls/"+strconv.Itoa(number)+"/reviews",
		"-H", "Content-Type: application/json", "--input", "-"))
	if err != nil {
		return SubmitResult{}, unknownIfUnsure(ghAddHints(err))
	}
	var resp struct {
		HTMLURL string `json:"html_url"`
	}
	if err := DecodeJSON(ghTool, out, &resp); err != nil {
		return SubmitResult{Note: "GitHub accepted the review, but its answer is not readable."}, nil
	}
	return SubmitResult{URL: resp.HTMLURL}, nil
}
