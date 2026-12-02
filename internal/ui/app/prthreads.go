package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/diffview"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	keyPRThreads = "pr.threads"
	keyPRNotIn   = "pr.notindiff"

	threadPrefix   = "thread:"
	threadReadOnly = "This thread is on the forge. g9t does not change it."

	// forgeContext is the number of context lines around a change that a forge accepts a comment on.
	forgeContext = 3
)

// threadState is the part of a pull request context that the forge threads and the flag "not in diff" use.
type threadState struct {
	list   []forge.Thread
	loaded bool
	// failed is true when the last load failed: the list is the one of an earlier load.
	failed bool
	// removeAfter holds the sent inline comments of a submit. The next good load removes those that a thread of the forge shows.
	removeAfter []sentComment
	// files holds the paths of the diff of the pull request, when a diff view listed them.
	files map[string]bool
	// outdated is true when the forge reports another head than the fetched one.
	outdated bool
	// notIn holds the ids of the draft comments that a forge does not accept inline.
	notIn     map[string]bool
	notInSig  string
	notInWant string
}

type threadsResult struct {
	pc    *prContext
	epoch uint64
	list  []forge.Thread
	head  string
	// quiet is true after a submit: a failure must not hide the result of the submit.
	quiet bool
}

// loadThreads runs Forge.Threads in a command. The result is dropped after a switch of the review target.
func (a *Model) loadThreads(pc *prContext) tea.Cmd { return a.loadThreadsMode(pc, false) }

func (a *Model) loadThreadsMode(pc *prContext, quiet bool) tea.Cmd {
	if pc == nil || a.rv == nil {
		return nil
	}
	epoch, f, n := a.rv.epoch, pc.client.f, pc.pr.Number
	return load(a, keyPRThreads, func(ctx context.Context) (threadsResult, error) {
		res := threadsResult{pc: pc, epoch: epoch, quiet: quiet}
		list, err := f.Threads(ctx, n)
		if err != nil {
			return res, err
		}
		res.list = list
		if hr, ok := f.(forge.HeadReporter); ok {
			res.head = hr.LastHead()
		}
		return res, nil
	})
}

// refreshThreads loads the threads again when the top view is the diff of the pull request.
func (a *Model) refreshThreads() tea.Cmd {
	switch d := a.top().(type) {
	case *diffScreen:
		return a.loadThreads(a.prOfDiff(d.pair))
	case *reviewScreen:
		return a.loadThreads(a.stackPR())
	}
	return nil
}

// prOfDiff returns the pull request of the view stack when the pair is its diff.
func (a *Model) prOfDiff(pair git.Pair) *prContext {
	if pc := a.stackPR(); pc != nil && pair == pc.pair() {
		return pc
	}
	return nil
}

func (a *Model) onThreads(m loaded[threadsResult]) tea.Cmd {
	v := m.value
	if !a.current(m.key, m.seq) || a.rv == nil || v.epoch != a.rv.epoch || v.pc != a.stackPR() {
		return nil
	}
	th := &v.pc.th
	if m.err != nil {
		th.failed = true
		if v.quiet {
			return nil
		}
		line, _ := forge.Describe(m.err)
		return a.warn(text.Clean(line))
	}
	th.list, th.loaded, th.failed = v.list, true, false
	th.outdated = v.head != "" && v.head != v.pc.headSHA
	cmd := a.reviewChanged()
	if sent := th.removeAfter; len(sent) > 0 {
		th.removeAfter = nil
		if ids := shownOnForge(sent, th.list); len(ids) > 0 {
			cmd = tea.Batch(cmd, a.removeSentInline(ids))
		}
	}
	if th.outdated {
		return tea.Batch(cmd, a.warn(threadNewHeadText(v.pc.noun())))
	}
	return cmd
}

func threadNewHeadText(noun string) string {
	return "The " + noun + " has new commits. Press <CR> on it in the table to fetch it again."
}

// sentComment is a sent inline comment. A thread shows it when the thread has the same path, side and last line, and its first comment has one of the bodies.
type sentComment struct {
	id     string
	path   string
	side   forge.Side
	line   int
	bodies []string
}

// shownOnForge returns the ids of the sent comments that a thread shows. A comment that no thread shows stays in the draft file.
func shownOnForge(sent []sentComment, threads []forge.Thread) []string {
	var ids []string
	for _, c := range sent {
		for _, t := range threads {
			if t.File || t.Path != c.path || t.Side != c.side || t.Line != c.line || len(t.Comments) == 0 {
				continue
			}
			got := normalBody(t.Comments[0].Body)
			if slices.ContainsFunc(c.bodies, func(b string) bool { return normalBody(b) == got }) {
				ids = append(ids, c.id)
				break
			}
		}
	}
	return ids
}

func normalBody(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// removeSentInline removes the sent comments from the draft file. A draft or a missing comment stays as it is.
func (a *Model) removeSentInline(ids []string) tea.Cmd {
	return a.reviewWrite(nil, func(r *review.Review) error {
		for _, id := range ids {
			if c, ok := r.Find(id); ok && c.State == review.Sent {
				_ = r.Remove(id)
			}
		}
		return nil
	}, nil)
}

func threadID(t forge.Thread, i int) string {
	if t.ID != "" {
		return threadPrefix + t.ID
	}
	return threadPrefix + "#" + strconv.Itoa(i)
}

func isThreadID(id string) bool { return strings.HasPrefix(id, threadPrefix) }

func (a *Model) threadByID(id string) (forge.Thread, bool) {
	pc := a.stackPR()
	if pc == nil || !isThreadID(id) {
		return forge.Thread{}, false
	}
	for i, t := range pc.th.list {
		if threadID(t, i) == id {
			return t, true
		}
	}
	return forge.Thread{}, false
}

// cursorThread returns the thread under the cursor of the diff view or the review table.
func (a *Model) cursorThread() (threadEntry, bool) {
	var id string
	var ok bool
	switch s := a.top().(type) {
	case *diffScreen:
		id, ok = s.dv.CursorCard()
	case *reviewScreen:
		id, ok = s.cursorID()
	}
	if !ok {
		return threadEntry{}, false
	}
	t, ok := a.threadByID(id)
	return threadEntry{id: id, t: t}, ok
}

func (pc *prContext) outdatedThread(t forge.Thread) bool {
	return !t.File && (t.Outdated || pc.th.outdated)
}

// hasCard tells whether the thread shows as a card in the diff body.
func (pc *prContext) hasCard(t forge.Thread) bool {
	return t.Line > 0 && !t.File && !pc.outdatedThread(t) && t.Path != ""
}

func (pc *prContext) stateText(t forge.Thread) string {
	switch {
	case t.File:
		return "thread file"
	case pc.outdatedThread(t):
		return "thread outdated"
	case t.Resolved:
		return "thread resolved"
	}
	return "thread"
}

func threadFirst(t forge.Thread) int {
	if t.StartLine > 0 && t.StartLine < t.Line {
		return t.StartLine
	}
	return t.Line
}

func threadLines(t forge.Thread) string {
	if t.Line <= 0 {
		return ""
	}
	if first := threadFirst(t); first != t.Line {
		return strconv.Itoa(first) + "-" + strconv.Itoa(t.Line)
	}
	return strconv.Itoa(t.Line)
}

func threadWhere(t forge.Thread) string {
	path := text.Clean(t.Path)
	if n := threadLines(t); n != "" {
		return path + ":" + n
	}
	return path
}

func firstAuthor(t forge.Thread) string {
	if len(t.Comments) == 0 {
		return ""
	}
	return text.Clean(t.Comments[0].Author)
}

func threadBody(t forge.Thread, now time.Time) string {
	parts := make([]string, len(t.Comments))
	for i, c := range t.Comments {
		head := text.Clean(c.Author)
		if ag := age(now, c.Created); ag != "" {
			head += " · " + ag
		}
		parts[i] = head + "\n" + strings.TrimSpace(text.CleanKeepNewlines(c.Body))
	}
	return strings.Join(parts, "\n\n")
}

// threadPlain is the text that the yank and the thread view give: each comment with its author.
func threadPlain(t forge.Thread) string {
	parts := make([]string, len(t.Comments))
	for i, c := range t.Comments {
		parts[i] = text.Clean(c.Author) + ":\n" + strings.TrimSpace(text.CleanKeepNewlines(c.Body))
	}
	return strings.Join(parts, "\n\n")
}

func (a *Model) threadCards(rp git.Resolved, f diff.File, path string) []diffview.Card {
	pc := a.prOfDiff(rp.Pair)
	if pc == nil || !pc.th.loaded {
		return nil
	}
	now := a.now()
	var cards []diffview.Card
	for i, t := range pc.th.list {
		if t.Path != path || !pc.hasCard(t) {
			continue
		}
		where := review.OnCompare
		if t.Side == forge.SideOld {
			where = review.OnBase
		}
		first, last, ok := lineSpan(f, review.Comment{StartLine: threadFirst(t), EndLine: t.Line}, where)
		if !ok {
			continue
		}
		label := "thread · L" + threadLines(t)
		if au := firstAuthor(t); au != "" {
			label += " · " + au
		}
		card := diffview.Card{
			ID:       threadID(t, i),
			Start:    first,
			End:      last,
			Label:    label,
			Body:     threadBody(t, now),
			ReadOnly: true,
		}
		if len(t.Comments) > 0 {
			card.Age = age(now, t.Comments[0].Created)
		}
		if t.Resolved {
			card.Flags = []string{"resolved"}
		}
		cards = append(cards, card)
	}
	return cards
}

// threadRange gives the lines of the thread under the cursor, for a new comment on the same lines.
func (a *Model) threadRange(d *diffScreen) (diff.Range, bool) {
	id, ok := d.dv.CursorCard()
	if !ok {
		return diff.Range{}, false
	}
	t, ok := a.threadByID(id)
	if !ok {
		return diff.Range{}, false
	}
	_, f, ok := d.file()
	if !ok {
		return diff.Range{}, false
	}
	where := review.OnCompare
	if t.Side == forge.SideOld {
		where = review.OnBase
	}
	first, last, ok := lineSpan(f, review.Comment{StartLine: threadFirst(t), EndLine: t.Line}, where)
	if !ok {
		return diff.Range{}, false
	}
	return diff.Range{Start: first, End: last + 1}, true
}

func (a *Model) notInDiff(id string) bool {
	pc := a.stackPR()
	return pc != nil && a.rv != nil && a.rv.target.Kind == review.TargetPullRequest && pc.th.notIn[id]
}

// sortedThreads returns the threads with their ids, in the order of the table.
func (pc *prContext) sortedThreads() []threadEntry {
	out := make([]threadEntry, len(pc.th.list))
	for i, t := range pc.th.list {
		out[i] = threadEntry{id: threadID(t, i), t: t}
	}
	slices.SortStableFunc(out, func(x, y threadEntry) int {
		if c := strings.Compare(x.t.Path, y.t.Path); c != 0 {
			return c
		}
		return threadFirst(x.t) - threadFirst(y.t)
	})
	return out
}

type threadEntry struct {
	id string
	t  forge.Thread
}

func (a *Model) threadRows(now time.Time) []table.Row {
	pc := a.stackPR()
	if pc == nil {
		return nil
	}
	var rows []table.Row
	for _, e := range pc.sortedThreads() {
		t := e.t
		ag, comment := "", ""
		if n := len(t.Comments); n > 0 {
			ag = age(now, t.Comments[n-1].Created)
			first, _, _ := strings.Cut(strings.TrimSpace(t.Comments[0].Body), "\n")
			comment = firstAuthor(t) + ": " + text.Clean(first)
			if n > 1 {
				comment += " (+" + strconv.Itoa(n-1) + ")"
			}
		}
		rows = append(rows, table.Row{
			ID:    e.id,
			Cells: []string{pc.stateText(t), threadWhere(t), ag, comment},
			Dim:   t.Resolved || pc.outdatedThread(t),
		})
	}
	return rows
}

func (a *Model) threadCount() int {
	if pc := a.stackPR(); pc != nil {
		return len(pc.th.list)
	}
	return 0
}

// threadText is the content of the thread view.
func (pc *prContext) threadText(t forge.Thread) string {
	head := threadWhere(t)
	if head == "" {
		head = "thread"
	}
	if state := strings.TrimSpace(strings.TrimPrefix(pc.stateText(t), "thread")); state != "" {
		head += " (" + state + ")"
	}
	return head + "\n\n" + threadPlain(t)
}

func (a *Model) showThread(t forge.Thread) tea.Cmd {
	pc := a.stackPR()
	if pc == nil {
		return nil
	}
	return a.push(newTextScreen(a, "thread", "thread", pc.threadText(t)))
}

// openThread opens the diff on the thread, or the text of the thread when it has no place in a diff.
func (a *Model) openThread(e threadEntry) tea.Cmd {
	t := e.t
	pc := a.stackPR()
	if pc == nil {
		return nil
	}
	base, label := pc.labels()
	if pc.th.files != nil && !pc.th.files[pathKey(t.Path)] {
		return a.showThread(t)
	}
	switch {
	case pc.hasCard(t):
		want := &diffWant{path: t.Path, card: e.id}
		if t.Side == forge.SideNew {
			want.line = threadFirst(t)
		}
		return a.showDiffAt(pc.pair(), base, label, modePush, want)
	case t.Path != "" && (t.File || pc.outdatedThread(t)):
		return a.showDiffAt(pc.pair(), base, label, modePush, &diffWant{path: t.Path})
	}
	return a.showThread(t)
}

func threadYankItems() []overlay.MenuItem {
	return []overlay.MenuItem{
		{Key: "t", Desc: "thread as text", ID: "thread"},
		{Key: "f", Desc: "file path", ID: "file"},
	}
}

func (a *Model) copyThreads(ts []forge.Thread, pick string) tea.Cmd {
	var parts []string
	for _, t := range ts {
		if pick == "file" {
			parts = append(parts, a.fileRef(text.Clean(t.Path)))
		} else {
			parts = append(parts, threadPlain(t))
		}
	}
	sep := "\n\n"
	if pick == "file" {
		sep = "\n"
	}
	return a.copy(strings.Join(parts, sep))
}

// draftsSig changes when a draft comment changes in a way that moves its place in the diff.
func draftsSig(drafts []review.Comment) string {
	var b strings.Builder
	for _, c := range drafts {
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%d|%d\n", c.ID, c.Path, c.Source.Kind, c.Source.Hash, c.Source.Ref, c.StartLine, c.EndLine)
	}
	return b.String()
}

// pathKey is the key of a path in the maps of the changes of a pull request. A submodule path can end with "/".
func pathKey(path string) string { return strings.TrimSuffix(path, "/") }

func changesByKey(changes []git.FileChange) map[string]git.FileChange {
	out := make(map[string]git.FileChange, len(changes))
	for _, ch := range changes {
		out[pathKey(ch.Path)] = ch
	}
	return out
}

type notInResult struct {
	pc    *prContext
	epoch uint64
	sig   string
	ids   map[string]bool
}

// notInDiffCheck finds the draft comments that a forge does not accept inline. It runs in a command.
func (a *Model) notInDiffCheck() tea.Cmd {
	rv, pc := a.rv, a.stackPR()
	if rv == nil || pc == nil || rv.target.Kind != review.TargetPullRequest || !rv.loaded || rv.err != nil {
		return nil
	}
	drafts := rv.rev.Drafts()
	sig := draftsSig(drafts)
	if sig == pc.th.notInSig || sig == pc.th.notInWant {
		return nil
	}
	if len(drafts) == 0 {
		pc.th.notIn, pc.th.notInSig, pc.th.notInWant = nil, sig, ""
		return nil
	}
	pc.th.notInWant = sig
	repo, pair, head, epoch := a.repo, pc.pair(), pc.headSHA, rv.epoch
	return load(a, keyPRNotIn, func(ctx context.Context) (notInResult, error) {
		res := notInResult{pc: pc, epoch: epoch, sig: sig, ids: map[string]bool{}}
		rp, err := repo.Resolve(ctx, pair)
		if err != nil {
			return res, err
		}
		files, err := repo.Files(ctx, rp)
		if err != nil {
			return res, err
		}
		changes := changesByKey(files)
		parsed := map[string]diff.File{}
		base := review.SideID{Kind: review.SourceCommit, Hash: rp.BaseRev}
		compare := review.SideID{Kind: review.SourceCommit, Hash: head, Ref: review.RefPRHead}
		for _, c := range drafts {
			where := review.Shows(c, base, compare)
			if where == review.Hidden {
				continue
			}
			f, seen := parsed[c.Path]
			if !seen {
				if ch, ok := changes[pathKey(c.Path)]; ok {
					raw, err := repo.FileDiff(ctx, rp, ch, forgeContext)
					if err != nil {
						continue
					}
					if f, err = diff.Parse(raw); err != nil {
						continue
					}
				}
				parsed[c.Path] = f
			}
			side := review.SideNew
			if where == review.OnBase {
				side = review.SideOld
			}
			if !review.InDiff(f, side, c.StartLine, c.EndLine).InDiff {
				res.ids[c.ID] = true
			}
		}
		return res, nil
	})
}

func (a *Model) onNotInDiff(m loaded[notInResult]) tea.Cmd {
	v := m.value
	if !a.current(m.key, m.seq) || a.rv == nil || v.epoch != a.rv.epoch || v.pc != a.stackPR() {
		return nil
	}
	v.pc.th.notInWant = ""
	if m.err != nil {
		return nil
	}
	v.pc.th.notIn, v.pc.th.notInSig = v.ids, v.sig
	return a.reviewChanged()
}

func (a *Model) threadHelp(s screen) []helpSection {
	if a.stackPR() == nil {
		return nil
	}
	switch s.(type) {
	case *diffScreen:
		return []helpSection{{"Thread card (a thread of the forge, read only)", [][]string{
			{"], [", "Jump to the next or previous card. Thread cards and comment cards are both in the order."},
			{"e, r, <C-x>", "Show a warning. g9t does not change a thread."},
			{"c", "Write a new draft comment on the lines of the thread."},
			{"yt, yf", "Copy the thread with its authors, copy the file path."},
		}}}
	case *reviewScreen:
		return []helpSection{{"Thread rows of the review table", [][]string{
			{"<CR>", "Open the diff on the thread. An outdated thread or a file thread opens its file."},
			{"s", "Show the whole thread as text."},
			{"e, r, <C-x>", "Show a warning. g9t does not change a thread."},
			{"yt, yf", "Copy the thread with its authors, copy the file path."},
		}}}
	}
	return nil
}
