package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const glContentType = "Content-Type: application/json"

// PartialError says that a step of the submit failed after another step succeeded.
// Published is true when the inline comments and the main text are public: the caller must mark the draft comments as sent.
// Approved is true when the approval is done but the text is not posted.
// Unsure is true when the failed step has no proof of failure, so it can have worked.
// Err is the failed step. It has no Unwrap, so that Describe shows the full text.
type PartialError struct {
	Published bool
	Approved  bool
	Unsure    bool
	Err       error
}

func (e *PartialError) Error() string {
	line, _ := Describe(stripUnknown(e.Err))
	cause := strings.TrimSuffix(line, ".")
	switch {
	case e.Published && e.Unsure:
		return "The comments are published. The result of the approval is not known: " + cause + ". Check the merge request on GitLab. Then approve on the web page or press <C-s>p again."
	case e.Published:
		return "The comments are published. The approval failed: " + cause + ". Approve on the web page or press <C-s>p again."
	case e.Approved && e.Unsure:
		return "The merge request is approved. The result of the text is not known: " + cause + ". Check the merge request on GitLab before you post the text again."
	case e.Approved:
		return "The merge request is approved. The text was not posted: " + cause + ". Post the text on the web page."
	}
	return cause
}

// DraftsLeftError says that a step failed and that g9t could not delete all its draft notes.
// Unknown is true when g9t could not list the draft notes, so more notes can stay.
// Unsure is true when the publish can have worked: the error then matches ErrUnknownResult. Gone counts the deletes that answered 404.
// Late is true when a create request ended with no proof and the list showed no matching draft: GitLab can store the draft later.
// It has no Unwrap, so that Describe shows the full text.
type DraftsLeftError struct {
	Err     error
	Left    int
	Unknown bool
	Unsure  bool
	Gone    int
	Late    bool
	// Lead starts the text of the cause, so that Describe does not hide it.
	Lead string
}

func (e *DraftsLeftError) Is(target error) bool { return e.Unsure && target == ErrUnknownResult }

func (e *DraftsLeftError) Error() string {
	line, _ := Describe(e.Err)
	cause := e.Lead + strings.TrimSuffix(line, ".")
	var pending *PendingDraftsError
	if e.Left > 0 && !e.Unsure && !e.Unknown && errors.As(e.Err, &pending) {
		return e.pendingText(pending)
	}
	stay := strconv.Itoa(e.Left) + " draft notes stay on GitLab. Delete them in the merge request."
	if e.Left == 1 {
		stay = "1 draft note stays on GitLab. Delete it in the merge request."
	}
	if e.Unsure {
		text := e.Err.Error()
		if !errors.Is(e.Err, ErrUnknownResult) {
			text = cause + ". The result is not known. Check the merge request on GitLab before you submit again."
		}
		if e.Gone > 0 {
			text += " GitLab did not find the draft notes, so the review is probably public."
		}
		if e.Left > 0 {
			text += " " + stay
		}
		return text
	}
	if e.Unknown {
		return cause + ". Some draft notes can stay on GitLab. Delete them in the merge request."
	}
	if e.Late && e.Left > 0 {
		verb, them := "stays", "it"
		if e.Left != 1 {
			verb, them = "stay", "them"
		}
		return cause + ". " + strconv.Itoa(e.Left) + " draft " + noteNoun(e.Left) + " " + verb + " on GitLab. One more draft note of the lost request can show later. Delete " + them + " in the merge request."
	}
	if e.Late {
		return cause + ". A draft note can stay on GitLab. Delete it in the merge request."
	}
	return cause + ". " + stay
}

func noteNoun(n int) string {
	if n == 1 {
		return "note"
	}
	return "notes"
}

func (e *DraftsLeftError) pendingText(p *PendingDraftsError) string {
	verb, them := "stays", "it"
	if e.Left != 1 {
		verb, them = "stay", "them"
	}
	return strings.TrimSuffix(p.Error(), " Publish or delete them on the web page, then submit again.") +
		" " + strconv.Itoa(e.Left) + " draft " + noteNoun(e.Left) + " " + verb + " on GitLab, and g9t sent " + them +
		". Do not publish the draft comments on the web page: GitLab then publishes " + them + " too." +
		" Delete the draft " + noteNoun(e.Left) + " of g9t, or delete all the draft notes. Then submit again."
}

// PendingDraftsError says that the user has draft notes on the merge request before the submit.
// bulk_publish would publish them too, so g9t sends nothing. The caller keeps its comments and tells the user to act on the web page.
type PendingDraftsError struct{ Count int }

func (e *PendingDraftsError) Error() string {
	noun := "draft comments"
	if e.Count == 1 {
		noun = "draft comment"
	}
	return "You have " + strconv.Itoa(e.Count) + " pending " + noun + " on this merge request on GitLab. Publish or delete them on the web page, then submit again."
}

var errGitLabStale error = glStaleError{}

type glStaleError struct{}

func (glStaleError) Error() string { return "The merge request has new commits. Fetch it again." }

func (glStaleError) Is(target error) bool { return target == ErrStaleHead }

type gitlab struct {
	repo Repo
	run  Runner

	mu   sync.Mutex
	head string
}

var (
	_ HeadReporter = (*gitlab)(nil)
	_ Validator    = (*gitlab)(nil)
)

func (g *gitlab) LastHead() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.head
}

func (g *gitlab) setHead(h string) {
	g.mu.Lock()
	g.head = h
	g.mu.Unlock()
}

func (g *gitlab) Validate(r Review) error { return glValidate(r) }

var newGitLab = func(repo Repo, r Runner) (Forge, error) {
	return &gitlab{repo: repo, run: r}, nil
}

type glUser struct {
	Username string `json:"username"`
}

type glMR struct {
	IID                 int     `json:"iid"`
	Title               string  `json:"title"`
	Description         string  `json:"description"`
	Author              *glUser `json:"author"`
	SourceBranch        string  `json:"source_branch"`
	TargetBranch        string  `json:"target_branch"`
	SHA                 string  `json:"sha"`
	Draft               bool    `json:"draft"`
	WorkInProgress      bool    `json:"work_in_progress"`
	UpdatedAt           string  `json:"updated_at"`
	WebURL              string  `json:"web_url"`
	SourceProjectID     int     `json:"source_project_id"`
	TargetProjectID     int     `json:"target_project_id"`
	DetailedMergeStatus string  `json:"detailed_merge_status"`
	HeadPipeline        *struct {
		Status string `json:"status"`
	} `json:"head_pipeline"`
	DiffRefs *glDiffRefs `json:"diff_refs"`
}

type glDiffRefs struct {
	BaseSHA  string `json:"base_sha"`
	StartSHA string `json:"start_sha"`
	HeadSHA  string `json:"head_sha"`
}

func (m glMR) pr() PR {
	pr := PR{
		Number:     m.IID,
		Title:      m.Title,
		HeadBranch: m.SourceBranch,
		BaseBranch: m.TargetBranch,
		HeadSHA:    m.SHA,
		Draft:      m.Draft || m.WorkInProgress,
		Updated:    glTime(m.UpdatedAt),
		URL:        m.WebURL,
		Fork:       m.SourceProjectID != m.TargetProjectID,
	}
	if m.Author != nil {
		pr.Author = m.Author.Username
	}
	switch m.DetailedMergeStatus {
	case "requested_changes":
		pr.Review = ReviewChanges
	case "not_approved":
		pr.Review = ReviewPending
	case "approved":
		pr.Review = ReviewApproved
	}
	if m.HeadPipeline != nil {
		switch m.HeadPipeline.Status {
		case "success":
			pr.Checks = ChecksPass
		case "failed":
			pr.Checks = ChecksFail
		case "created", "pending", "running", "waiting_for_resource", "preparing", "scheduled":
			pr.Checks = ChecksPending
		}
	}
	if m.DiffRefs != nil {
		pr.BaseSHA, pr.StartSHA = m.DiffRefs.BaseSHA, m.DiffRefs.StartSHA
		if pr.HeadSHA == "" {
			pr.HeadSHA = m.DiffRefs.HeadSHA
		}
	}
	return pr
}

func glTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func (g *gitlab) Repo() Repo { return g.repo }

func (g *gitlab) project() string { return "projects/" + g.repo.EscapedPath() }

func (g *gitlab) mrPath(n int) string { return g.project() + "/merge_requests/" + strconv.Itoa(n) }

func (g *gitlab) call(ctx context.Context, args []string, stdin []byte, write bool) ([]byte, error) {
	host := g.repo.Host
	// Never set GITLAB_HOST: glab trusts the default host with the tokens of the environment.
	full := append([]string{"api", "--hostname", host}, args...)
	req := Request{
		Tool:  "glab",
		Args:  full,
		Stdin: stdin,
		Write: write,
	}
	stdout, _, err := g.run.Run(ctx, req)
	if err != nil {
		return stdout, Classify(host, err)
	}
	return stdout, nil
}

func (g *gitlab) get(ctx context.Context, endpoint string, extra ...string) ([]byte, error) {
	return g.call(ctx, append([]string{endpoint}, extra...), nil, false)
}

func (g *gitlab) send(ctx context.Context, method, endpoint string, body any) ([]byte, error) {
	args := []string{"-X", method}
	var stdin []byte
	if body != nil {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(body); err != nil {
			return nil, err
		}
		stdin = bytes.TrimRight(buf.Bytes(), "\n")
		args = append(args, "-H", glContentType, endpoint, "--input", "-")
	} else {
		args = append(args, endpoint)
	}
	return g.call(ctx, args, stdin, true)
}

func (g *gitlab) Check(ctx context.Context) error {
	out, err := g.get(ctx, "user")
	var api *APIError
	var exit *ExitError
	switch {
	case err == nil:
		if len(bytes.TrimSpace(out)) > 0 && !json.Valid(out) {
			return &WrongKindError{Tool: "glab", Err: &OutputError{Tool: "glab", Err: errors.New("not JSON"), Snippet: Snippet(out)}}
		}
		return nil
	case errors.As(err, &api) && api.Status == http.StatusUnauthorized:
		return &LoginError{Tool: "glab", Host: g.repo.Host, Text: api.Error()}
	case errors.As(err, &api) && api.Status == http.StatusNotFound:
		return &WrongKindError{Tool: "glab", Err: err}
	case errors.As(err, &exit) && len(bytes.TrimSpace(exit.Stdout)) > 0 && !json.Valid(exit.Stdout):
		return &WrongKindError{Tool: "glab", Err: err}
	}
	return err
}

func (g *gitlab) Viewer(ctx context.Context) (string, error) {
	out, err := g.get(ctx, "user")
	if err != nil {
		return "", err
	}
	var u glUser
	if err := DecodeJSON("glab", out, &u); err != nil {
		return "", err
	}
	if u.Username == "" {
		return "", fmt.Errorf("glab: the answer for the user has no username")
	}
	return u.Username, nil
}

func (g *gitlab) List(ctx context.Context) ([]PR, error) {
	out, err := g.get(ctx, g.project()+"/merge_requests?state=opened&order_by=updated_at&sort=desc&per_page=100")
	if err != nil {
		return nil, err
	}
	var items []glMR
	if err := DecodeJSON("glab", out, &items); err != nil {
		return nil, err
	}
	prs := make([]PR, 0, len(items))
	for _, m := range items {
		prs = append(prs, m.pr())
	}
	return prs, nil
}

func (g *gitlab) getMR(ctx context.Context, n int) (glMR, error) {
	out, err := g.get(ctx, g.mrPath(n))
	if err != nil {
		return glMR{}, err
	}
	var m glMR
	if err := DecodeJSON("glab", out, &m); err != nil {
		return glMR{}, err
	}
	return m, nil
}

func (g *gitlab) Get(ctx context.Context, n int) (PR, error) {
	m, err := g.getMR(ctx, n)
	if err != nil {
		return PR{}, err
	}
	pr := m.pr()
	pr.Body = m.Description
	return pr, nil
}

func (g *gitlab) HeadRef(n int) string { return "refs/merge-requests/" + strconv.Itoa(n) + "/head" }

type glRangePoint struct {
	Type    string `json:"type"`
	OldLine int    `json:"old_line"`
	NewLine int    `json:"new_line"`
}

func (p *glRangePoint) number(side Side) int {
	if p == nil {
		return 0
	}
	if side == SideOld {
		return p.OldLine
	}
	return p.NewLine
}

type glNotePosition struct {
	PositionType string `json:"position_type"`
	HeadSHA      string `json:"head_sha"`
	OldPath      string `json:"old_path"`
	NewPath      string `json:"new_path"`
	OldLine      int    `json:"old_line"`
	NewLine      int    `json:"new_line"`
	LineRange    *struct {
		Start *glRangePoint `json:"start"`
		End   *glRangePoint `json:"end"`
	} `json:"line_range"`
}

type glNote struct {
	Body       string          `json:"body"`
	System     bool            `json:"system"`
	Resolvable bool            `json:"resolvable"`
	Resolved   bool            `json:"resolved"`
	CreatedAt  string          `json:"created_at"`
	Author     *glUser         `json:"author"`
	Position   *glNotePosition `json:"position"`
}

type glDiscussion struct {
	ID    string   `json:"id"`
	Notes []glNote `json:"notes"`
}

func (g *gitlab) Threads(ctx context.Context, n int) ([]Thread, error) {
	out, err := g.get(ctx, g.mrPath(n)+"/discussions?per_page=100", "--paginate", "--output", "ndjson")
	if err != nil {
		return nil, err
	}
	items, err := DecodeStream[glDiscussion]("glab", out)
	if err != nil {
		return nil, err
	}
	var diff []glDiscussion
	for _, d := range items {
		if len(d.Notes) == 0 {
			continue
		}
		first := d.Notes[0]
		if first.System || first.Position == nil || first.Position.PositionType != "text" {
			continue
		}
		diff = append(diff, d)
	}
	threads := []Thread{}
	if len(diff) == 0 {
		g.setHead("")
		return threads, nil
	}
	mr, err := g.getMR(ctx, n)
	if err != nil {
		return nil, err
	}
	head := mr.SHA
	if mr.DiffRefs != nil && mr.DiffRefs.HeadSHA != "" {
		head = mr.DiffRefs.HeadSHA
	}
	g.setHead(head)
	for _, d := range diff {
		threads = append(threads, glThread(d, head))
	}
	return threads, nil
}

func glThread(d glDiscussion, head string) Thread {
	pos := d.Notes[0].Position
	t := Thread{ID: d.ID, Outdated: head != "" && pos.HeadSHA != head}
	t.Side, t.Line = SideNew, pos.NewLine
	if t.Line == 0 {
		t.Side, t.Line = SideOld, pos.OldLine
	}
	if r := pos.LineRange; r != nil && r.Start != nil && r.End != nil {
		end, start := r.End.number(t.Side), r.Start.number(t.Side)
		if start > 0 && end > start {
			t.Line, t.StartLine = end, start
		}
	}
	paths := [2]string{pos.NewPath, pos.OldPath}
	if t.Side == SideOld {
		paths = [2]string{pos.OldPath, pos.NewPath}
	}
	t.Path = paths[0]
	if t.Path == "" {
		t.Path = paths[1]
	}
	resolvable, open := false, false
	for _, note := range d.Notes {
		if note.System {
			continue
		}
		if note.Resolvable {
			resolvable = true
			open = open || !note.Resolved
		}
		c := ThreadComment{Body: note.Body, Created: glTime(note.CreatedAt)}
		if note.Author != nil {
			c.Author = note.Author.Username
		}
		t.Comments = append(t.Comments, c)
	}
	t.Resolved = resolvable && !open
	return t
}

type glPosition struct {
	PositionType string `json:"position_type"`
	BaseSHA      string `json:"base_sha"`
	StartSHA     string `json:"start_sha"`
	HeadSHA      string `json:"head_sha"`
	OldPath      string `json:"old_path"`
	NewPath      string `json:"new_path"`
	OldLine      int    `json:"old_line,omitempty"`
	NewLine      int    `json:"new_line,omitempty"`
}

type glDraft struct {
	Note     string     `json:"note"`
	Position glPosition `json:"position"`
}

type glPublish struct {
	Note          string `json:"note,omitempty"`
	ReviewerState string `json:"reviewer_state"`
}

func glQuickAction(text string) bool {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "/") {
			return true
		}
	}
	return false
}

// glLineNumbers keeps both numbers of an unchanged line, the new one of an added line and the old one of a removed line.
func glLineNumbers(c InlineComment) (oldLine, newLine int) {
	oldLine, newLine = c.OldLine, c.NewLine
	if oldLine == 0 && newLine == 0 {
		if c.Side == SideOld {
			return c.Line, 0
		}
		return 0, c.Line
	}
	if c.Side == SideNew && newLine == 0 {
		newLine = c.Line
	}
	if c.Side == SideOld && oldLine == 0 {
		oldLine = c.Line
	}
	return oldLine, newLine
}

func glValidate(r Review) error {
	if r.HeadSHA == "" {
		return errors.New("The review has no head hash.")
	}
	blank := strings.TrimSpace(r.Body) == ""
	if len(r.Comments) == 0 && blank && r.Verdict != VerdictApprove {
		return errors.New("The review has no comment and no text.")
	}
	if glQuickAction(r.Body) {
		return errors.New(`The main text has a line that starts with "/". GitLab runs such a line as a command. Change the text.`)
	}
	for i, c := range r.Comments {
		if c.Path == "" {
			return fmt.Errorf("Comment %d has no file path.", i+1)
		}
		oldLine, newLine := glLineNumbers(c)
		where := c.Path + ":" + strconv.Itoa(max(oldLine, newLine))
		if oldLine == 0 && newLine == 0 {
			return fmt.Errorf("The comment on %s has no line.", c.Path)
		}
		if strings.TrimSpace(c.Body) == "" {
			return fmt.Errorf("The comment on %s has no text.", where)
		}
		if glQuickAction(c.Body) {
			return fmt.Errorf(`The comment on %s has a line that starts with "/". GitLab runs such a line as a command. Change the comment.`, where)
		}
	}
	return nil
}

func (g *gitlab) Submit(ctx context.Context, n int, r Review) (SubmitResult, error) {
	if err := glValidate(r); err != nil {
		return SubmitResult{}, err
	}
	var res SubmitResult
	if r.Verdict == VerdictRequestChanges {
		res.Note = `GitLab can store "request changes" as "reviewed". The Free tier has no request for changes. Check the merge request.`
	}
	if len(r.Comments) == 0 {
		return g.submitPlain(ctx, n, r, res)
	}

	mr, err := g.getMR(ctx, n)
	if err != nil {
		return SubmitResult{}, err
	}
	res.URL = mr.WebURL
	refs, err := glCheckRefs(mr, r)
	if err != nil {
		return SubmitResult{}, err
	}

	pending, err := g.listDrafts(ctx, n)
	if err != nil {
		return SubmitResult{}, err
	}
	if len(pending) > 0 {
		return SubmitResult{}, &PendingDraftsError{Count: len(pending)}
	}

	if err := writeGate(ctx); err != nil {
		return SubmitResult{}, err
	}
	s := &glSubmit{g: g, n: n}
	if err := s.postDrafts(ctx, r, refs); err != nil {
		return SubmitResult{}, err
	}
	if err := s.publish(ctx, r); err != nil {
		return SubmitResult{}, err
	}
	if r.Verdict == VerdictApprove {
		if err := g.approve(ctx, n, r.HeadSHA); err != nil {
			return SubmitResult{}, &PartialError{Published: true, Unsure: !definiteFailure(err), Err: err}
		}
	}
	return res, nil
}

func glCheckRefs(mr glMR, r Review) (*glDiffRefs, error) {
	refs := mr.DiffRefs
	if refs == nil || refs.BaseSHA == "" || refs.StartSHA == "" || refs.HeadSHA == "" {
		return nil, errors.New("GitLab gave no diff hashes for the merge request. Try again later.")
	}
	if refs.HeadSHA != r.HeadSHA || (mr.SHA != "" && mr.SHA != r.HeadSHA) {
		return nil, errGitLabStale
	}
	return refs, nil
}

type glSubmit struct {
	g      *gitlab
	n      int
	ids    []int
	unsent *glDraft
}

func (s *glSubmit) fail(ctx context.Context, err error) error {
	g := s.g
	dctx, cancel := detach(ctx)
	defer cancel()
	found, lerr := g.listDrafts(dctx, s.n)
	own := g.ownDrafts(found, s.ids, s.unsent)
	matched := own.doubt || slices.ContainsFunc(own.ids, func(id int) bool { return !slices.Contains(s.ids, id) })
	cerr := g.cleanup(dctx, s.n, found, lerr, s.ids, s.unsent, err, false)
	var left *DraftsLeftError
	late := s.unsent != nil && lerr == nil && !matched && !errors.Is(err, context.Canceled)
	switch {
	case !late:
	case !errors.As(cerr, &left):
		cerr = &DraftsLeftError{Err: cerr, Late: true}
	case !left.Unsure && !left.Unknown:
		left.Late = true
	}
	return cerr
}

func glDraftFor(c InlineComment, refs *glDiffRefs) glDraft {
	oldLine, newLine := glLineNumbers(c)
	oldPath := c.OldPath
	if oldPath == "" {
		oldPath = c.Path
	}
	note := c.Body
	if c.StartLine > 0 && c.StartLine < c.Line {
		note = fmt.Sprintf("Lines %d-%d:\n\n%s", c.StartLine, c.Line, c.Body)
	}
	return glDraft{
		Note: note,
		Position: glPosition{
			PositionType: "text",
			BaseSHA:      refs.BaseSHA,
			StartSHA:     refs.StartSHA,
			HeadSHA:      refs.HeadSHA,
			OldPath:      oldPath,
			NewPath:      c.Path,
			OldLine:      oldLine,
			NewLine:      newLine,
		},
	}
}

func (s *glSubmit) postDrafts(ctx context.Context, r Review, refs *glDiffRefs) error {
	for _, c := range r.Comments {
		draft := glDraftFor(c, refs)
		out, err := s.g.send(ctx, "POST", s.g.mrPath(s.n)+"/draft_notes", draft)
		if err != nil {
			if !definiteFailure(err) {
				s.unsent = &draft
			}
			return s.fail(ctx, err)
		}
		created, err := DecodeStream[struct {
			ID int `json:"id"`
		}]("glab", out)
		if err == nil && (len(created) == 0 || created[0].ID == 0) {
			err = errors.New("glab: the answer for the draft note has no id")
		}
		if err != nil {
			s.unsent = &draft
			return s.fail(ctx, err)
		}
		s.ids = append(s.ids, created[0].ID)
	}
	return nil
}

func (s *glSubmit) publish(ctx context.Context, r Review) error {
	g, n, ids := s.g, s.n, s.ids
	dctx, cancel := detach(ctx)
	defer cancel()
	found, lerr := g.listDrafts(dctx, n)
	if lerr != nil {
		cerr := g.cleanup(dctx, n, nil, lerr, ids, nil, lerr, false)
		var left *DraftsLeftError
		if errors.As(cerr, &left) {
			left.Lead = "g9t could not check the draft notes and sent nothing: "
		}
		return cerr
	}
	if foreign := countForeign(found, ids); foreign > 0 {
		return g.cleanup(dctx, n, found, nil, ids, nil, &PendingDraftsError{Count: foreign}, false)
	}

	state := "reviewed"
	if r.Verdict == VerdictRequestChanges {
		state = "requested_changes"
	}
	pub := glPublish{ReviewerState: state}
	if strings.TrimSpace(r.Body) != "" {
		pub.Note = r.Body
	}
	_, err := g.send(ctx, "POST", g.mrPath(n)+"/draft_notes/bulk_publish", pub)
	if err == nil {
		return nil
	}
	if definiteFailure(err) {
		return s.fail(ctx, err)
	}
	// With no answer of the forge, no draft of this submit left means that the publish worked. An error answer gives no such proof.
	dctx, cancel = detach(ctx)
	defer cancel()
	found, lerr = g.listDrafts(dctx, n)
	var api *APIError
	if lerr != nil || len(g.ownDrafts(found, ids, nil).ids) > 0 || errors.As(err, &api) {
		return g.cleanup(dctx, n, found, lerr, ids, nil, err, true)
	}
	return nil
}

// submitPlain sends the approval first, so that a failed approval publishes nothing.
func (g *gitlab) submitPlain(ctx context.Context, n int, r Review, res SubmitResult) (SubmitResult, error) {
	if err := writeGate(ctx); err != nil {
		return SubmitResult{}, err
	}
	approved := false
	if r.Verdict == VerdictApprove {
		if err := g.approve(ctx, n, r.HeadSHA); err != nil {
			return SubmitResult{}, unknownIfUnsure(err)
		}
		approved = true
	}
	if strings.TrimSpace(r.Body) != "" {
		if _, err := g.send(ctx, "POST", g.mrPath(n)+"/notes", map[string]string{"body": r.Body}); err != nil {
			if approved {
				return SubmitResult{}, &PartialError{Approved: true, Unsure: !definiteFailure(err), Err: err}
			}
			return SubmitResult{}, unknownIfUnsure(err)
		}
		if r.Verdict == VerdictRequestChanges {
			res.Note = `GitLab has no request for changes without an inline comment. g9t sent the text as a plain comment.`
		}
	}
	return res, nil
}

func (g *gitlab) approve(ctx context.Context, n int, sha string) error {
	_, err := g.send(ctx, "POST", g.mrPath(n)+"/approve", map[string]string{"sha": sha})
	return err
}

// detach gives a context that ignores the cancel of the caller, with its own time limit.
func detach(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
}

type glListed struct {
	ID       int             `json:"id"`
	Note     string          `json:"note"`
	Position *glNotePosition `json:"position"`
}

func (g *gitlab) listDrafts(ctx context.Context, n int) ([]glListed, error) {
	out, err := g.get(ctx, g.mrPath(n)+"/draft_notes?per_page=100", "--paginate", "--output", "ndjson")
	if err != nil {
		return nil, err
	}
	return DecodeStream[glListed]("glab", out)
}

func countForeign(found []glListed, ids []int) int {
	count := 0
	for _, it := range found {
		if !slices.Contains(ids, it.ID) {
			count++
		}
	}
	return count
}

func glNormalNote(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
}

func (l glListed) matches(d glDraft) bool {
	if glNormalNote(l.Note) != glNormalNote(d.Note) {
		return false
	}
	p := l.Position
	if p == nil || d.Position == (glPosition{}) {
		return p == nil && d.Position == (glPosition{})
	}
	return (p.NewPath == d.Position.NewPath && p.OldPath == d.Position.OldPath && p.NewLine == d.Position.NewLine && p.OldLine == d.Position.OldLine)
}

type glOwn struct {
	ids   []int
	doubt bool
}

// ownDrafts picks the listed drafts of this submit: the known ids, and the one draft that matches the unsent create request.
func (g *gitlab) ownDrafts(found []glListed, known []int, unsent *glDraft) glOwn {
	var own glOwn
	var unknown []int
	for _, it := range found {
		switch {
		case slices.Contains(known, it.ID):
			own.ids = append(own.ids, it.ID)
		case unsent != nil && it.matches(*unsent):
			unknown = append(unknown, it.ID)
		}
	}
	switch len(unknown) {
	case 0:
	case 1:
		own.ids = append(own.ids, unknown[0])
	default:
		own.doubt = true
	}
	return own
}

// cleanup deletes the draft notes of this submit and returns orig, or a *DraftsLeftError when notes stay.
func (g *gitlab) cleanup(ctx context.Context, n int, found []glListed, listErr error, known []int, unsent *glDraft, orig error, unsure bool) error {
	targets := known
	var own glOwn
	if listErr == nil {
		own = g.ownDrafts(found, known, unsent)
		targets = own.ids
	}
	left, gone := 0, 0
	if own.doubt {
		left++
	}
	for _, id := range targets {
		_, err := g.send(ctx, "DELETE", g.mrPath(n)+"/draft_notes/"+strconv.Itoa(id), nil)
		var api *APIError
		switch {
		case err == nil:
		case errors.As(err, &api) && api.Status == http.StatusNotFound:
			gone++
		default:
			left++
		}
	}
	if !unsure {
		orig = stripUnknown(orig)
	}
	if left == 0 && listErr == nil && !unsure {
		return orig
	}
	return &DraftsLeftError{Err: orig, Left: left, Unknown: listErr != nil, Unsure: unsure, Gone: gone}
}
