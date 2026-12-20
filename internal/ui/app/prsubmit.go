package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

const (
	keyPrViewer = "pr.submit.viewer"
	keyPrPlan   = "pr.submit.plan"

	submitContext = 3

	textNoContent = "The review has no comment and no text"
	textChecking  = "Checking the login..."
	textPreparing = "Preparing the review..."
	textStopNote  = "The review can already be on the forge. Check it before you submit again."
	textChanged   = "The comments changed. Submit again."
	textSubmit    = "The submit"
	textStopped   = "Submit review: stopped. Nothing was sent."
	labelSubmit   = "Submit review"
)

func unknownResText(noun string) string {
	return "The result is not known. Check the " + noun + " on the forge before you submit again."
}

// unknownCause returns the failure behind an unknown result, or nil when a cancel or a time-out caused it.
func unknownCause(err error) error {
	var left *forge.DraftsLeftError
	if errors.As(err, &left) {
		err = left.Err
	}
	var unknown *forge.UnknownResultError
	if errors.As(err, &unknown) {
		err = unknown.Err
	}
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var errCommentsChanged = errors.New(textChanged)

var submitForgeItems = []overlay.MenuItem{
	{Key: "c", Desc: "Send the draft comments to the forge as a comment", ID: "comment"},
	{Key: "p", Desc: "Send the draft comments to the forge and approve", ID: "approve"},
	{Key: "x", Desc: "Send the draft comments to the forge and request changes", ID: "changes"},
}

func (a *Model) submitMenuItems() []overlay.MenuItem {
	if a.rv.target.Kind == review.TargetPullRequest {
		return append(append([]overlay.MenuItem(nil), submitItems...), submitForgeItems...)
	}
	return submitItems
}

func (a *Model) submitPick(id string) tea.Cmd {
	switch id {
	case "agent":
		return a.submitAgent()
	case "comment":
		return a.submitForge(forge.VerdictComment)
	case "approve":
		return a.submitForge(forge.VerdictApprove)
	case "changes":
		return a.submitForge(forge.VerdictRequestChanges)
	}
	return nil
}

type submitViewer struct {
	pc      *prContext
	verdict forge.Verdict
	login   string
	epoch   uint64
}

type submitPlanned struct {
	pc      *prContext
	verdict forge.Verdict
	plan    review.Plan
	rev     forge.Review
	empty   bool
	epoch   uint64
	store   *review.Store
	text    string
}

// submitForge starts the submit of the draft comments to the forge. It sends nothing before the user confirms.
func (a *Model) submitForge(v forge.Verdict) tea.Cmd {
	rv := a.rv
	pc := a.stackPR()
	switch {
	case a.opBusy():
		return a.warn(opBusyText)
	case pc == nil || rv.target.Kind != review.TargetPullRequest || !sameReview(rv.target, pc.target):
		return a.warn("No " + a.nounNow())
	case rv.err != nil:
		return a.reviewFail(rv.err)
	case !rv.loaded:
		return a.warn(reviewNotLoaded)
	}
	if v == forge.VerdictComment {
		return a.submitText(pc, v)
	}
	if a.input != nil {
		return a.cancelledByInput(textSubmit)
	}
	cl, epoch := pc.client, rv.epoch
	a.input = &checkWaitState{}
	a.setStatus(textChecking)
	return load(a, keyPrViewer, func(ctx context.Context) (submitViewer, error) {
		login, err := cl.f.Viewer(ctx)
		return submitViewer{pc: pc, verdict: v, login: login, epoch: epoch}, err
	})
}

// setStatus shows a text in the message row until a key press or another message replaces it.
func (a *Model) setStatus(text string) {
	a.msg = message{kind: chrome.Info, text: text, id: a.msg.id + 1}
}

func (a *Model) clearStatus(text string) {
	if a.msg.text == text {
		a.msg = message{id: a.msg.id}
	}
}

func (a *Model) onSubmitViewer(m loaded[submitViewer]) tea.Cmd {
	if !a.current(m.key, m.seq) {
		return nil
	}
	a.clearStatus(textChecking)
	if a.checkWait() != nil {
		a.closeInput()
	}
	var cmd tea.Cmd
	switch {
	case m.value.epoch != a.rv.epoch || m.value.pc != a.stackPR():
		cmd = a.warn("The submit was cancelled: the " + m.value.pc.noun() + " view changed.")
	case m.err != nil:
		cmd = a.forgeFail("Login", m.err)
	default:
		cmd = a.submitCheckOwn(m.value.pc, m.value.verdict, m.value.login)
	}
	if a.textBox() == nil {
		return tea.Batch(cmd, a.dropTypedNote())
	}
	return cmd
}

func (a *Model) submitCheckOwn(pc *prContext, v forge.Verdict, login string) tea.Cmd {
	if login != "" && strings.EqualFold(login, pc.pr.Author) {
		if v == forge.VerdictApprove {
			return a.warn("You cannot approve your own " + pc.noun())
		}
		return a.warn("You cannot request changes on your own " + pc.noun())
	}
	return a.submitText(pc, v)
}

// submitText opens the box of the main text. Esc keeps the text for the next submit of this pull request.
// After <C-s> the box stays open until the plan arrives. The confirmation then replaces it.
func (a *Model) submitText(pc *prContext, v forge.Verdict) tea.Cmd {
	t := pc.target
	title := "Review of " + pc.number() + ": " + v.String()
	opened := a.openTextBox(title, a.fg.mainDraft(t), func(body string) tea.Cmd {
		body = strings.TrimSpace(body)
		a.fg.setMainDraft(t, body)
		if body == "" && v != forge.VerdictApprove && len(a.rv.rev.Drafts()) == 0 {
			return a.boxRefuse(textNoContent)
		}
		return a.submitPlanInBox(pc, v, body)
	})
	if !opened {
		return a.cancelledByInput(textSubmit)
	}
	tb := a.textBox()
	tb.closed = func(body string) { a.fg.setMainDraft(t, strings.TrimSpace(body)) }
	tb.keepNote = "The text stays for the next submit."
	return nil
}

// submitPlanInBox starts the plan and keeps the box open in its saving state. <C-c> cancels the plan and returns to the box.
func (a *Model) submitPlanInBox(pc *prContext, v forge.Verdict, body string) tea.Cmd {
	cmd := a.submitPlan(pc, v, body)
	tb := a.textBox()
	if tb == nil {
		return cmd
	}
	tb.pending, tb.key = true, keyPrPlan
	tb.cancel = func(a *Model) tea.Cmd {
		a.invalidate(keyPrPlan)
		tb.saving, tb.key, tb.cancel = false, "", nil
		a.clearStatus(textPreparing)
		msg := "The preparation was cancelled."
		if a.dropTyped() {
			msg = joinNote(msg, textTypedDropped)
		}
		return a.info(msg)
	}
	a.setStatus(textPreparing)
	return cmd
}

// planBox returns the box that waits for the plan, or nil.
func (a *Model) planBox() *textBoxState {
	if tb, ok := a.input.(*textBoxState); ok && tb.saving && tb.key == keyPrPlan {
		return tb
	}
	return nil
}

func (a *Model) submitPlan(pc *prContext, v forge.Verdict, text string) tea.Cmd {
	rv := a.rv
	repo, store, epoch, alias, tpl := a.repo, rv.store, rv.epoch, a.refAliases(), a.cfg.Copy
	return load(a, keyPrPlan, func(ctx context.Context) (submitPlanned, error) {
		fail := func(err error) (submitPlanned, error) { return submitPlanned{pc: pc, epoch: epoch}, err }
		r, err := store.Load()
		if err != nil {
			return fail(err)
		}
		stale := staleSet(ctx, repo, r.Comments, alias)
		sides := review.Sides{Head: pc.headSHA}
		files := map[string]diff.File{}
		if len(r.Drafts()) > 0 {
			var base string
			if files, base, err = submitFiles(ctx, repo, pc, r.Drafts()); err != nil {
				return fail(err)
			}
			sides.Base = base
		}
		plan := review.BuildPlan(r.Comments, files, sides, stale, tpl)
		rev, ok := buildReview(plan, v, text, pc.headSHA)
		return submitPlanned{pc: pc, verdict: v, plan: plan, rev: rev, empty: !ok, epoch: epoch, store: store, text: text}, nil
	})
}

// submitFiles reads the diff of each commented file between the merge base and the fetched head. A file that git cannot diff is left out, so its comments go into the main text.
// The map has the path of the comment as key, as BuildPlan reads it.
func submitFiles(ctx context.Context, repo *git.Repo, pc *prContext, drafts []review.Comment) (map[string]diff.File, string, error) {
	rp, err := repo.Resolve(ctx, git.Pair{Kind: git.PairSides, Base: git.Ref(pc.baseSHA), Compare: git.Ref(pc.headSHA)})
	if err != nil {
		return nil, "", err
	}
	changes, err := repo.Files(ctx, rp)
	if err != nil {
		return nil, "", err
	}
	byKey := changesByKey(changes)
	parsed := map[string]diff.File{}
	tried := map[string]bool{}
	files := map[string]diff.File{}
	for _, c := range drafts {
		key := pathKey(c.Path)
		if !tried[key] {
			tried[key] = true
			if ch, ok := byKey[key]; ok {
				if raw, err := repo.FileDiff(ctx, rp, ch, submitContext); err == nil {
					if f, err := diff.Parse(raw); err == nil {
						parsed[key] = f
					}
				}
			}
		}
		if f, ok := parsed[key]; ok {
			files[c.Path] = f
		}
	}
	return files, rp.BaseRev, nil
}

// buildReview maps a plan to the request. It returns false for a review that has no comment and no text.
func buildReview(plan review.Plan, v forge.Verdict, text, head string) (forge.Review, bool) {
	body := review.JoinMainText(text, plan.MainText)
	if body == "" && v != forge.VerdictApprove {
		if len(plan.Inline) == 0 {
			return forge.Review{}, false
		}
		body = forge.DefaultReviewBody
	}
	r := forge.Review{Verdict: v, Body: body, HeadSHA: head}
	for _, it := range plan.Inline {
		c := forge.InlineComment{
			Path: it.Comment.Path, Side: forge.SideNew, Line: it.EndLine,
			OldLine: it.OldLine, NewLine: it.NewLine, OldPath: it.OldPath, Body: it.Body,
		}
		if it.Side == review.SideOld {
			c.Side = forge.SideOld
		}
		if it.StartLine != it.EndLine {
			c.StartLine = it.StartLine
		}
		r.Comments = append(r.Comments, c)
	}
	return r, true
}

const textAlreadyApprovedOnlyText = "The merge request is already approved. Only the text is sent."

func (a *Model) onSubmitPlan(m loaded[submitPlanned]) tea.Cmd {
	if !a.current(m.key, m.seq) {
		return nil
	}
	p := m.value
	tb := a.planBox()
	if p.pc != a.stackPR() || p.epoch != a.rv.epoch {
		if tb != nil {
			a.closeInput()
		}
		a.clearStatus(textPreparing)
		return a.warn("The submit was cancelled: the " + p.pc.noun() + " view changed.")
	}
	if m.err != nil {
		a.boxResult(keyPrPlan, m.err)
		return a.forgeFail("Review plan", m.err)
	}
	if p.empty {
		a.boxResult(keyPrPlan, errors.New(textNoContent))
		return a.warn(textNoContent)
	}
	pc := p.pc
	kind := pc.client.repo.Kind
	var extra []string
	if p.verdict == forge.VerdictApprove && a.fg.approvedHere(pc) {
		if len(p.rev.Comments) == 0 && strings.TrimSpace(p.rev.Body) == "" {
			a.boxResult(keyPrPlan, errors.New("already approved"))
			a.clearStatus(textPreparing)
			return a.warn("The " + pc.noun() + " is already approved.")
		}
		p.verdict, p.rev.Verdict = forge.VerdictComment, forge.VerdictComment
		if strings.TrimSpace(p.rev.Body) == "" {
			p.rev.Body = forge.DefaultReviewBody
		}
		line := textAlreadyApprovedOnlyText
		if len(p.rev.Comments) > 0 {
			line = "The merge request is already approved. The approval is not sent again."
		}
		extra = append(extra, line)
	}
	if v, ok := pc.client.f.(forge.Validator); ok {
		if err := v.Validate(p.rev); err != nil {
			a.boxResult(keyPrPlan, err)
			a.clearStatus(textPreparing)
			return a.warn(firstTextLine(err.Error()))
		}
	}
	lines := []string{
		kind.Name() + " " + pc.client.repo.Slug() + " " + pc.number() + " " + pc.target.Title,
		"Verdict: " + p.verdict.String(),
		countText(len(p.rev.Comments), "inline comment"),
	}
	if n := len(p.plan.Outside); n == 1 {
		lines = append(lines, "1 comment goes into the main text (not on a diff line)")
	} else if n > 1 {
		lines = append(lines, countText(n, "comment")+" go into the main text (not on a diff line)")
	}
	if kind == forge.GitLab {
		for _, c := range p.rev.Comments {
			if c.StartLine != 0 {
				lines = append(lines, "GitLab gets a range as a comment on its last line.")
				break
			}
		}
	}
	lines = append(lines, extra...)
	var over inputState
	if tb != nil {
		over = tb
	}
	if a.confirmOpOver(over, "Submit the review?", lines, "Submit", a.submitOp(p)) {
		a.clearStatus(textPreparing)
		return a.dropTypedNote()
	}
	if tb != nil && a.input == inputState(tb) {
		a.boxResult(keyPrPlan, errors.New("no confirmation"))
		return nil
	}
	return a.cancelledByInput(textSubmit)
}

// submitDone is what the run function of the submit found. The run function keeps the error out of the runner: the result handler tells each kind of result.
type submitDone struct {
	res     forge.SubmitResult
	err     error
	markErr error
	changed []string
}

func (a *Model) submitOp(p submitPlanned) op {
	pc, store, epoch := p.pc, p.store, p.epoch
	f, number, rev, sent := pc.client.f, pc.pr.Number, p.rev, p.plan.Sent
	now := a.now()
	var d submitDone
	return op{
		label:    labelSubmit,
		refresh:  refreshStatus,
		stopNote: textStopNote,
		run: func(ctx context.Context) (string, error) {
			// The draft file can change between the plan and the request. Nothing is sent when a planned comment differs.
			cur, err := store.Load()
			if err != nil {
				d.err = err
				return "", nil
			}
			if len(cur.ChangedSince(sent)) > 0 {
				d.err = errCommentsChanged
				return "", nil
			}
			if hold := opGate(ctx); hold != nil {
				if err := hold(ctx); err != nil {
					d.err = err
					return "", nil
				}
				ctx = forge.WithWriteGate(ctx, hold)
			}
			d.res, d.err = f.Submit(ctx, number, rev)
			var partial *forge.PartialError
			if d.err == nil || (errors.As(d.err, &partial) && partial.Published) {
				_, d.markErr = store.Update(func(r *review.Review) error {
					d.changed = r.MarkSentIf(sent, now)
					return nil
				})
			}
			return "", nil
		},
		success: func(a *Model, _ string) tea.Cmd {
			return a.submitResult(p, epoch, d)
		},
	}
}

func (a *Model) submitResult(p submitPlanned, epoch uint64, d submitDone) tea.Cmd {
	pc := p.pc
	here := a.rv.epoch == epoch && a.rv.store == p.store
	var partial *forge.PartialError
	isPartial := errors.As(d.err, &partial)
	published := isPartial && partial.Published
	if d.err == nil || published {
		if strings.TrimSpace(a.fg.mainDraft(pc.target)) == strings.TrimSpace(p.text) {
			a.fg.setMainDraft(pc.target, "")
		}
	}
	if isPartial && partial.Approved {
		a.fg.markApproved(pc)
	}
	if d.err == nil && d.res.URL != "" {
		a.fg.setReviewURL(pc.target, d.res.URL)
	}
	var cmds []tea.Cmd
	if d.err == nil || published {
		if here {
			if d.err == nil && d.markErr == nil {
				pc.th.removeAfter = sentInline(p, d.changed)
			}
			cmds = append(cmds, a.reviewCheck(), a.loadThreadsMode(pc, true))
		}
	}
	cmds = append(cmds, a.showOutcome(a.submitOutcomeOf(p, d)))
	return tea.Batch(cmds...)
}

// sentInline returns the inline comments that went to the forge and are now sent, with the place and the text that a thread of the forge must show.
func sentInline(p submitPlanned, changed []string) []sentComment {
	var out []sentComment
	for _, it := range p.plan.Inline {
		if slices.Contains(changed, it.Comment.ID) {
			continue
		}
		c := sentComment{id: it.Comment.ID, path: it.Comment.Path, side: forge.SideNew, line: it.EndLine, bodies: []string{it.Body}}
		if it.Side == review.SideOld {
			c.side = forge.SideOld
		}
		if it.StartLine != it.EndLine {
			c.bodies = append(c.bodies, fmt.Sprintf("Lines %d-%d:\n\n%s", it.StartLine, it.EndLine, it.Body))
		}
		out = append(out, c)
	}
	return out
}

// submitOutcome is the end of a submit: a line for the message row and, unless the submit was a plain full success, the text of a view.
type submitOutcome struct {
	kind chrome.MessageKind
	line string
	view string
}

func (a *Model) submitHead(p submitPlanned) []string {
	pc := p.pc
	lines := []string{
		capital(pc.noun()) + ": " + pc.number() + " " + pc.target.Title,
		"Forge: " + pc.client.repo.Kind.Name() + " " + pc.client.repo.Slug(),
		"Verdict: " + p.verdict.String(),
		"Inline comments: " + strconv.Itoa(len(p.rev.Comments)),
	}
	if n := len(p.plan.Outside); n > 0 {
		lines = append(lines, "Comments in the main text: "+strconv.Itoa(n))
	}
	return lines
}

func sentLine(p submitPlanned, res forge.SubmitResult) string {
	msg := "Review sent: " + p.pc.number() + " " + p.verdict.String()
	if n := len(p.rev.Comments); n > 0 {
		msg += ", " + countText(n, "inline comment")
	}
	if res.URL != "" {
		msg += " " + res.URL
	}
	return msg
}

func (a *Model) submitOutcomeOf(p submitPlanned, d submitDone) submitOutcome {
	pc := p.pc
	noun := pc.noun()
	head := a.submitHead(p)
	view := func(more ...string) string { return strings.Join(append(head, append([]string{""}, more...)...), "\n") }
	err := d.err
	if err == nil {
		line := sentLine(p, d.res)
		o := submitOutcome{kind: chrome.Info, line: line}
		more := []string{"Result: The review is sent."}
		if d.res.URL != "" {
			more = append(more, "URL: "+d.res.URL)
		}
		extra := false
		if note := strings.TrimSpace(d.res.Note); note != "" {
			more = append(more, "Note: "+note)
			extra = true
		}
		if n := len(d.changed); n > 0 {
			t := changedText(n)
			more = append(more, t)
			o.kind, o.line, extra = chrome.Warning, line+". "+t, true
		}
		if d.markErr != nil {
			t := "The draft file did not change: " + firstLine(d.markErr)
			more = append(more, t)
			o.kind, o.line, extra = chrome.Warning, "The review is sent. "+t, true
		}
		if extra {
			o.view = view(more...)
		}
		return o
	}
	var partial *forge.PartialError
	switch {
	case errors.Is(err, errCommentsChanged):
		return submitOutcome{chrome.Warning, textChanged, view("Result: nothing was sent.", "Reason: the comments changed.", "What to do: submit again.")}
	case errors.Is(err, forge.ErrUnknownResult):
		line := unknownResText(noun)
		more := []string{"Result: the result is not known.", "The forge can have the review."}
		if cause := unknownCause(err); cause != nil {
			var api *forge.APIError
			if errors.As(cause, &api) {
				line = api.Error() + ". " + line
			}
			reason, _ := forge.Describe(cause)
			more = append(more, "Reason: "+reason)
		}
		var left *forge.DraftsLeftError
		if errors.As(err, &left) {
			if left.Gone > 0 {
				more = append(more, "The forge did not find the draft notes of g9t. The review is probably public.")
			}
			if left.Left > 0 {
				more = append(more, "g9t could not delete "+countText(left.Left, "draft note")+". Check them on the forge.")
			}
		}
		more = append(more, "What to do:", "- Check the "+noun+" on the forge.", "- Do not submit again before you check.", "g9t does not send the review again.")
		return submitOutcome{chrome.Warning, line, view(more...)}
	case errors.Is(err, forge.ErrStaleHead):
		first, full := forge.Describe(err)
		todo := "Go back to the table and open the " + noun + " again."
		return submitOutcome{chrome.Failure, firstLineOf(first) + " " + todo, view("Result: nothing was sent.", "Reason: "+full, "What to do:", "- "+todo)}
	case errors.Is(err, context.Canceled):
		return submitOutcome{chrome.Warning, textStopped, view("Result: stopped. Nothing was sent.")}
	case errors.As(err, &partial):
		line, _ := forge.Describe(err)
		var more []string
		reason := partial.Err
		if inner := errors.Unwrap(reason); inner != nil && errors.Is(reason, forge.ErrUnknownResult) {
			reason = inner
		}
		why, _ := forge.Describe(reason)
		switch {
		case partial.Published && partial.Unsure:
			more = []string{"Sent: the inline comments and the main text.", "The comments are marked as sent.", "Not known: the result of the approval.", "Reason: " + why,
				"What to do:", "- Check the " + noun + " on the forge.", "- If it is not approved, approve on the web page.", "- Or press <C-s>p again. g9t then sends only the approval."}
		case partial.Published:
			more = []string{"Sent: the inline comments and the main text.", "The comments are marked as sent.", "Failed: the approval.", "Reason: " + why,
				"What to do:", "- Approve on the web page.", "- Or press <C-s>p again. g9t then sends only the approval."}
		case partial.Unsure:
			more = []string{"Sent: the approval.", "Not known: the result of the text.", "Reason: " + why,
				"What to do:", "- Check the " + noun + " on the forge.", "- Do not post the text again before you check.", "- If the text is not there, post it on the web page.", "- Or press <C-s>p again with the text. g9t keeps the text.", "g9t does not send the approval again."}
		default:
			more = []string{"Sent: the approval.", "Failed: the text.", "Reason: " + why,
				"What to do:", "- Post the text on the web page.", "- Or press <C-s>p again with the text.", "g9t does not send the approval again."}
		}
		if d.markErr != nil {
			more = append(more, "The draft file did not change: "+firstLine(d.markErr))
		}
		return submitOutcome{chrome.Failure, firstLineOf(line), view(more...)}
	}
	line, full := forge.Describe(err)
	return submitOutcome{chrome.Failure, firstTextLine(line), view("Result: failed. Nothing was marked as sent.", "Reason: "+strings.TrimSpace(full),
		"What to do: fix the cause and submit again.", "The draft comments did not change.")}
}

// showOutcome shows the end of a submit. While an input is open, it waits until the input closes.
func (a *Model) showOutcome(o submitOutcome) tea.Cmd {
	a.outcomes = append(a.outcomes, o)
	if a.askEnded {
		a.askEnded = false
		a.askNotice(labelSubmit+": ended", []string{o.line})
	}
	return a.releaseOutcomes()
}

// releaseOutcomes shows the waiting outcomes when no input is open. The line stays in the message row until the next key press.
func (a *Model) releaseOutcomes() tea.Cmd {
	if len(a.outcomes) == 0 || a.input != nil {
		return nil
	}
	outs := a.outcomes
	a.outcomes = nil
	for _, o := range outs {
		a.msg = message{kind: o.kind, text: cleanLabel(o.line), id: a.msg.id + 1}
		if o.view == "" {
			continue
		}
		if len(a.held) == heldMax {
			a.held = a.held[1:]
		}
		a.held = append(a.held, heldOutput{label: labelSubmit, view: newTextScreen(a, "output", labelSubmit, o.view)})
	}
	return nil
}

func changedText(n int) string {
	if n == 1 {
		return "1 comment changed during the submit. It stays a draft."
	}
	return strconv.Itoa(n) + " comments changed during the submit. They stay drafts."
}
