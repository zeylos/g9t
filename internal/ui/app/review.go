package app

import (
	"cmp"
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
	"github.com/zeylos/g9t/internal/ui/diffview"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

const confirmLines = 5

func (a *Model) reviewSummary() string {
	rv := a.rv
	if rv == nil {
		return ""
	}
	prefix := ""
	if t := rv.target; t.Kind == review.TargetPullRequest {
		prefix = prNumber(t)
	}
	if rv.err != nil {
		if prefix != "" {
			return prefix + ": draft file error"
		}
		return "draft file error"
	}
	draft, sent, stale := review.Counts(rv.rev.Comments, rv.stale)
	var parts []string
	for _, p := range []struct {
		n    int
		word string
	}{{draft, "draft"}, {sent, "sent"}, {stale, "stale"}} {
		if p.n > 0 {
			parts = append(parts, strconv.Itoa(p.n)+" "+p.word)
		}
	}
	if n := a.threadCount(); n > 0 && prefix != "" {
		t := countText(n, "thread")
		if pc := a.stackPR(); pc != nil && pc.th.failed {
			t += " (not current)"
		}
		parts = append(parts, t)
	}
	switch {
	case prefix == "":
		return strings.Join(parts, ", ")
	case len(parts) == 0:
		return prefix
	}
	return prefix + ": " + strings.Join(parts, ", ")
}

func commentLabel(c review.Comment) string {
	if c.StartLine == c.EndLine {
		return "L" + strconv.Itoa(c.StartLine)
	}
	return "L" + strconv.Itoa(c.StartLine) + "-" + strconv.Itoa(c.EndLine)
}

func (a *Model) commentRef(c review.Comment) string {
	return text.Clean(review.Reference(a.cfg.Copy, c))
}

// lineSpan returns the index range in f.Lines of the lines of a comment.
func lineSpan(f diff.File, c review.Comment, where review.Where) (first, last int, ok bool) {
	first, last = -1, -1
	for i, l := range f.Lines {
		n := l.New
		if where == review.OnBase {
			n = l.Old
		}
		if l.Kind == diff.Gap || n == 0 || n < c.StartLine || n > c.EndLine {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	return first, last, first >= 0
}

func (a *Model) cardsFor(pair git.Resolved, f diff.File, path string) []diffview.Card {
	rv := a.rv
	if rv == nil {
		return nil
	}
	base, compare := a.sideIDs(pair)
	var mine []review.Comment
	for _, c := range rv.rev.Comments {
		if c.Path == path {
			mine = append(mine, c)
		}
	}
	slices.SortStableFunc(mine, func(x, y review.Comment) int {
		return cmp.Or(x.StartLine-y.StartLine, x.EndLine-y.EndLine, x.CreatedAt.Compare(y.CreatedAt))
	})
	now := a.now()
	cards := a.threadCards(pair, f, path)
	for _, c := range mine {
		where := review.Shows(c, base, compare)
		if where == review.Hidden {
			continue
		}
		first, last, ok := lineSpan(f, c, where)
		if !ok {
			continue
		}
		card := diffview.Card{
			ID:    c.ID,
			Start: first,
			End:   last,
			Label: commentLabel(c),
			Age:   age(now, c.CreatedAt),
			State: c.State,
			Body:  text.CleanKeepNewlines(c.Body),
		}
		if rv.stale[c.ID] {
			card.Flags = append(card.Flags, "stale")
		}
		if a.notInDiff(c.ID) {
			card.Flags = append(card.Flags, "not in diff")
		}
		cards = append(cards, card)
	}
	return cards
}

func (a *Model) reviewAction(act keys.Action) (bool, tea.Cmd) {
	switch act {
	case keys.EditComment, keys.ResolveComment, keys.DeleteComment:
		if _, ok := a.cursorThread(); ok {
			return true, a.warn(threadReadOnly)
		}
	}
	switch act {
	case keys.Comment:
		return true, a.commentStart()
	case keys.EditComment:
		return true, a.commentEdit()
	case keys.ResolveComment:
		return true, a.commentResolve()
	case keys.DeleteComment:
		return true, a.commentDelete()
	case keys.Submit:
		return true, a.submitMenu()
	}
	return false, nil
}

func sourceOf(id review.SideID) review.Source {
	if id.Kind == review.SourceCommit {
		return review.Source{Kind: id.Kind, Hash: id.Hash, Ref: id.Ref}
	}
	return review.Source{Kind: id.Kind}
}

// pickLines returns the lines that a comment on the range covers and the side that they belong to.
func pickLines(f diff.File, r diff.Range) (lines []diff.Line, onBase bool) {
	var added, removed []diff.Line
	for i := r.Start; i < r.End && i < len(f.Lines); i++ {
		switch l := f.Lines[i]; l.Kind {
		case diff.Context, diff.Added:
			added = append(added, l)
		case diff.Removed:
			removed = append(removed, l)
		}
	}
	if len(added) > 0 {
		return added, false
	}
	return removed, true
}

func number(l diff.Line, onBase bool) int {
	if onBase {
		return l.Old
	}
	return l.New
}

func (a *Model) commentStart() tea.Cmd {
	d, ok := a.top().(*diffScreen)
	if !ok {
		return nil
	}
	if a.rv.err != nil {
		return a.reviewFail(a.rv.err)
	}
	rp, f, ok := d.file()
	r, sel := d.dv.Selection()
	if !sel {
		r, sel = a.threadRange(d)
	}
	if !sel {
		if d.onCard() {
			return a.warn("The cursor is on a comment")
		}
		return a.warn("No line to comment on")
	}
	if !ok {
		return a.warn("No line to comment on")
	}
	lines, onBase := pickLines(f, r)
	if len(lines) == 0 {
		return a.warn("No line to comment on")
	}
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.Text
		if i > 0 && number(l, onBase) != number(lines[i-1], onBase)+1 {
			return a.warn("The selection has hidden lines")
		}
	}
	baseID, compareID := a.sideIDs(rp)
	side := compareID
	if onBase {
		side = baseID
	}
	c := review.Comment{
		Path:      d.path,
		Source:    sourceOf(side),
		StartLine: number(lines[0], onBase),
		EndLine:   number(lines[len(lines)-1], onBase),
		LineText:  texts,
	}
	if a.input == nil && a.boxFitsBelow() {
		d.dv.ShowLineEnd(r.End-1, boxMinRows)
	}
	a.openTextBoxAt("Comment on "+a.commentRef(c), "", linesAnchor(d, nil, r.Start, r.End), func(body string) tea.Cmd {
		body = strings.TrimSpace(body)
		if body == "" {
			return a.boxRefuse("The comment has no text")
		}
		c.Body = body
		var created review.Comment
		now := a.now()
		return a.reviewWrite(nil, func(r *review.Review) error {
			created = r.Add(c, now)
			return nil
		}, func() tea.Cmd {
			d.dv.ClearSelection()
			d.dv.GoToCard(created.ID)
			return nil
		})
	})
	return nil
}

// linesAnchor gives the body rows of the lines [start, end) of the diff screen, with the rows of the card when card is set.
func linesAnchor(d *diffScreen, card *string, start, end int) func() (rowSpan, bool) {
	return func() (rowSpan, bool) {
		var span rowSpan
		found := false
		add := func(first, last int) {
			if !found {
				span, found = rowSpan{first, last}, true
				return
			}
			span.first, span.last = min(span.first, first), max(span.last, last)
		}
		for i := start; i < end; i++ {
			if y, h, ok := d.dv.LineScreenRows(i); ok {
				add(y, y+h-1)
			}
		}
		if card != nil {
			if y, h, ok := d.dv.CardScreenRows(*card); ok {
				add(y, y+h-1)
			}
		}
		return span, found
	}
}

// cardAnchor is the anchor of the edit of a comment: its lines and its card. It is nil outside a diff screen.
func (a *Model) cardAnchor(c review.Comment) func() (rowSpan, bool) {
	d, ok := a.top().(*diffScreen)
	if !ok {
		return nil
	}
	rp, f, ok := d.file()
	if !ok {
		return nil
	}
	base, compare := a.sideIDs(rp)
	first, last, ok := lineSpan(f, c, review.Shows(c, base, compare))
	if !ok {
		first, last = 0, -1
	}
	id := c.ID
	return linesAnchor(d, &id, first, last+1)
}

func (a *Model) cursorIDs() []string {
	switch s := a.top().(type) {
	case *diffScreen:
		if id, ok := s.dv.CursorCard(); ok {
			return []string{id}
		}
	case *reviewScreen:
		return s.selectedIDs()
	}
	return nil
}

func (a *Model) cursorID() (string, bool) {
	switch s := a.top().(type) {
	case *diffScreen:
		return s.dv.CursorCard()
	case *reviewScreen:
		return s.cursorID()
	}
	return "", false
}

// afterEdit keeps the cursor of a diff screen on the card of the comment.
func (a *Model) afterEdit(id string) func() tea.Cmd {
	d, ok := a.top().(*diffScreen)
	if !ok {
		return nil
	}
	return func() tea.Cmd {
		d.dv.GoToCard(id)
		return nil
	}
}

func (a *Model) commentEdit() tea.Cmd {
	id, ok := a.cursorID()
	if !ok {
		return a.warn("No comment under the cursor")
	}
	if a.rv.err != nil {
		return a.reviewFail(a.rv.err)
	}
	c, ok := a.rv.rev.Find(id)
	if !ok {
		return a.warn("The comment does not exist")
	}
	after := a.afterEdit(id)
	a.openTextBoxAt("Edit the comment on "+a.commentRef(c), c.Body, a.cardAnchor(c), func(body string) tea.Cmd {
		body = strings.TrimSpace(body)
		if body == "" {
			return a.boxRefuse("The comment has no text")
		}
		now := a.now()
		return a.reviewWrite(nil, func(r *review.Review) error { return r.Edit(id, body, now) }, after)
	})
	return nil
}

func (a *Model) commentResolve() tea.Cmd {
	ids := a.cursorIDs()
	if len(ids) == 0 {
		return a.warn("No comment under the cursor")
	}
	if a.rv.err != nil {
		return a.reviewFail(a.rv.err)
	}
	var skipped int
	return a.reviewWrite(nil, func(r *review.Review) error {
		skipped = 0
		removed := 0
		for _, id := range ids {
			switch err := r.Resolve(id); {
			case err == nil:
				removed++
			case errors.Is(err, review.ErrNotSent):
				skipped++
			case errors.Is(err, review.ErrNotFound):
			default:
				return err
			}
		}
		if removed == 0 && skipped > 0 {
			return review.ErrNotSent
		}
		return nil
	}, func() tea.Cmd {
		a.clearTableSelection()
		if skipped > 0 {
			return a.warn(countText(skipped, "comment") + " not sent")
		}
		return nil
	})
}

func (a *Model) clearTableSelection() {
	if s, ok := a.top().(*reviewScreen); ok {
		s.tbl.ClearSelection()
	}
}

func countText(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func (a *Model) commentDelete() tea.Cmd {
	ids := a.cursorIDs()
	if len(ids) == 0 {
		return a.warn("No comment under the cursor")
	}
	if a.rv.err != nil {
		return a.reviewFail(a.rv.err)
	}
	var lines []string
	for i, id := range ids {
		c, ok := a.rv.rev.Find(id)
		if !ok {
			continue
		}
		if i == confirmLines {
			lines = append(lines, "and "+strconv.Itoa(len(ids)-i)+" more")
			break
		}
		first, _, _ := strings.Cut(strings.TrimSpace(c.Body), "\n")
		if len(ids) == 1 {
			lines = append(lines, a.commentRef(c), text.Clean(first))
		} else {
			lines = append(lines, a.commentRef(c)+" "+text.Clean(first))
		}
	}
	if len(lines) == 0 {
		return a.warn("The comment does not exist")
	}
	title := "Delete the comment"
	if len(ids) > 1 {
		title = "Delete " + countText(len(ids), "comment")
	}
	a.askConfirm(title, lines, "Delete", func() tea.Cmd {
		return a.reviewWrite(nil, func(r *review.Review) error {
			for _, id := range ids {
				if err := r.Remove(id); err != nil && !errors.Is(err, review.ErrNotFound) {
					return err
				}
			}
			return nil
		}, func() tea.Cmd {
			a.clearTableSelection()
			return nil
		})
	})
	return nil
}

var submitItems = []overlay.MenuItem{{Key: "a", Desc: "Copy the draft comments for an agent", ID: "agent"}}

func (a *Model) submitMenu() tea.Cmd {
	a.openMenu(overlay.Menu{Title: "Submit", Items: a.submitMenuItems()}, a.submitPick)
	a.input.(*menuState).submit = true
	return nil
}

type submitData struct {
	prompt string
	ids    []string
	epoch  uint64
}

// submitAgent copies the prompt first. The comments change to sent only after a copy that counts as done.
func (a *Model) submitAgent() tea.Cmd {
	rv := a.rv
	switch {
	case rv.err != nil:
		return a.reviewFail(rv.err)
	case !rv.loaded:
		return a.warn(reviewNotLoaded)
	case len(rv.rev.Drafts()) == 0:
		return a.warn("No draft comment")
	}
	tpl, store, repo, alias, target, epoch := a.cfg.Copy, rv.store, a.repo, a.refAliases(), rv.target, rv.epoch
	return load(a, keyRvSubmit, func(ctx context.Context) (submitData, error) {
		header := target.Header()
		if target.Kind != review.TargetPullRequest {
			head, err := repo.Head(ctx)
			if err != nil {
				return submitData{}, err
			}
			header = reviewHeader(head)
		}
		var drafts []review.Comment
		_, err := store.Update(func(r *review.Review) error {
			drafts = r.Drafts()
			if len(drafts) == 0 {
				return errNoDraft
			}
			return errSnapshot
		})
		if err != nil && !errors.Is(err, errSnapshot) {
			return submitData{}, err
		}
		stale := staleSet(ctx, repo, drafts, alias)
		ids := make([]string, len(drafts))
		for i, c := range drafts {
			ids[i] = c.ID
		}
		return submitData{prompt: review.Prompt(header, drafts, stale, tpl), ids: ids, epoch: epoch}, nil
	})
}

func (a *Model) copySubmit(d submitData) tea.Cmd {
	now := a.now()
	return a.copyThen(d.prompt, func(err error) tea.Cmd {
		if err != nil {
			return a.fail("Copy", err)
		}
		mark := a.reviewWrite(nil, func(r *review.Review) error {
			r.MarkSent(d.ids, now)
			return nil
		}, nil)
		return tea.Batch(mark, a.info(copyText(d.prompt)))
	})
}

// commentPrompt returns the agent prompt of one comment.
func (a *Model) commentPrompt(id string) (string, bool) {
	rv := a.rv
	if rv == nil {
		return "", false
	}
	header, ok := a.promptHeader()
	if !ok {
		return "", false
	}
	c, ok := rv.rev.Find(id)
	if !ok {
		return "", false
	}
	return review.Prompt(header, []review.Comment{c}, rv.stale, a.cfg.Copy), true
}

func (a *Model) openReview(args []string) tea.Cmd {
	if len(args) == 0 {
		return a.resetPR(newReviewScreen(a), a.stackPR())
	}
	rv := a.rv
	if rv.err != nil {
		return a.reviewFail(rv.err)
	}
	all := len(args) == 2
	n := len(rv.rev.Comments)
	title, none := "Remove all comments", "No comments"
	if !all {
		n, title, none = 0, "Remove the sent comments", "No sent comment"
		for _, c := range rv.rev.Comments {
			if c.State == review.Sent {
				n++
			}
		}
	}
	if n == 0 {
		return a.warn(none)
	}
	a.askConfirm(title, []string{countText(n, "comment")}, "Remove", func() tea.Cmd {
		removed := 0
		return a.reviewWrite(nil, func(r *review.Review) error {
			if all {
				removed = r.ClearAll()
			} else {
				removed = r.ClearSent()
			}
			return nil
		}, func() tea.Cmd { return a.info(fmt.Sprintf("Removed %s", countText(removed, "comment"))) })
	})
	return nil
}

func (a *Model) pathHasComment(rp git.Resolved, path string) bool {
	rv := a.rv
	if rv == nil {
		return false
	}
	base, compare := a.sideIDs(rp)
	for _, c := range rv.rev.Comments {
		if c.Path == path && review.Shows(c, base, compare) != review.Hidden {
			return true
		}
	}
	pc := a.prOfDiff(rp.Pair)
	if pc == nil || !pc.th.loaded {
		return false
	}
	return slices.ContainsFunc(pc.th.list, func(t forge.Thread) bool { return t.Path == path && pc.hasCard(t) })
}
