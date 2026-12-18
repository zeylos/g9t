package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	keyActTagPush  = "act.tagpush"
	keyActTagForce = "act.tagforce"

	maxTagPush = 20

	tagRemoveNote       = "A tag on a remote is hard to remove."
	tagMoveNote         = "The remote tag moves. Clones that have the old tag keep it."
	fetchURLDiffersText = "The fetch URL and the push URL differ: g9t cannot verify the tag on the remote."
)

// tagPick is a tag row that a push sends. name is the cleaned name for display, ref is what git gets.
type tagPick struct {
	name   string
	ref    git.TagRef
	commit string
	hash   string
}

// tagPush is one run of P or <C-p> in the tags table.
type tagPush struct {
	s     *tableScreen
	tags  []tagPick
	force bool
	// selected is the selection at the key press. A success clears the selection only when it is still the same.
	selected string
	// keys is the key count of the last key that the flow needs. A later key cancels the dialog that opens by itself.
	keys uint64
}

// pushKey runs the push key in the view that is on top. The tags table pushes tags, the other views push the branch.
func (a *Model) pushKey(force bool) tea.Cmd {
	if s, ok := a.top().(*tableScreen); ok && s.kind == kindTags {
		return s.startTagPush(a, force)
	}
	return a.pushStart(force)
}

func (s *tableScreen) tagPicks() []tagPick {
	var out []tagPick
	seen := map[string]bool{}
	for _, r := range s.selectedInfos() {
		if r.kind != rowTag || seen[r.tag.Name] {
			continue
		}
		seen[r.tag.Name] = true
		out = append(out, tagPick{name: r.name, ref: git.TagRef{Name: r.tag.Name, Object: r.tag.Object}, commit: r.tag.Short, hash: r.tag.Hash})
	}
	return out
}

func (s *tableScreen) selectionKey() string {
	var ids []string
	for _, r := range s.tb.Selected() {
		ids = append(ids, r.ID)
	}
	return strings.Join(ids, "\x00")
}

func (p *tagPush) clearSelection(a *Model) {
	if p.s.selectionKey() == p.selected {
		p.s.clearTableSelection(a)
	}
}

func (s *tableScreen) startTagPush(a *Model, force bool) tea.Cmd {
	if _, loading := a.waiting(); loading || len(a.ahead) > 0 {
		return a.warn(viewLoadingText)
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	if hasRemoteRow(s.selectedInfos()) {
		return a.warn("Select local tags only.")
	}
	tags := s.tagPicks()
	if len(tags) == 0 {
		return a.warn(noRowText(kindTags))
	}
	if len(tags) > maxTagPush {
		verb := "Push"
		if force {
			verb = "Force push"
		}
		return a.warn(verb + " works on at most " + strconv.Itoa(maxTagPush) + " tags at one time.")
	}
	if force {
		for _, t := range tags {
			if !git.TrustedTagName(t.ref.Name) {
				return a.warn((&git.UnverifiableTagNameError{Name: titleName(t.name)}).Error())
			}
		}
	}
	p := &tagPush{s: s, tags: tags, force: force, keys: a.keyCount, selected: s.selectionKey()}
	key, label := keyActTagPush, "Push"
	if force {
		key, label = keyActTagForce, "Force push"
	}
	return a.readThen(key, label, func(ctx context.Context) (step, error) {
		info, err := a.repo.PushInfo(ctx)
		if err != nil {
			return nil, err
		}
		remotes, err := a.repo.PushRemotes(ctx)
		if err != nil {
			return nil, err
		}
		if len(remotes) == 0 {
			return nil, stepRefusal(noPushRemote)
		}
		rows := tagRows(remotes, force)
		return func(a *Model) tea.Cmd {
			if a.keyCount != p.keys {
				next := "confirmation"
				if len(rows) > 1 {
					next = "menu"
				}
				return a.warn(label + " was cancelled: a key came before the " + next + ".")
			}
			if len(rows) == 1 {
				return p.choose(a, rows[0])
			}
			return a.openRemotePicker(p.pickerTitle(), startRemote(info, remotes), rows, func(row pushRow) tea.Cmd { return p.choose(a, row) })
		}, nil
	})
}

// tagRows builds the row of each remote. A tag has no upstream, so a row has no destination and no note.
func tagRows(remotes []git.PushRemote, force bool) []pushRow {
	rows := make([]pushRow, len(remotes))
	for i, r := range remotes {
		rows[i] = pushRow{remote: r, problem: tagRemoteProblem(r, force)}
	}
	return rows
}

func tagRemoteProblem(r git.PushRemote, force bool) string {
	switch {
	case r.Problem != "":
		return r.Problem
	case r.MoreURLs > 0:
		return (&git.TagPushURLsError{Remote: r.Name}).Error()
	case force && r.FetchURLDiffers:
		return fetchURLDiffersText
	}
	return ""
}

func (p *tagPush) verb() string {
	if p.force {
		return "Force push"
	}
	return "Push"
}

func (p *tagPush) pickerTitle() string {
	return p.verb() + " " + tagCountText(len(p.tags), titleName(p.tags[0].name)) + ": select the remote"
}

func titleName(name string) string { return text.Truncate(name, commitTitleMax) }

func tagCountText(n int, name string) string {
	if n == 1 {
		return "tag " + name
	}
	return strconv.Itoa(n) + " tags"
}

// choose runs the next step after the choice of a remote, from the picker or at once when the repository has one remote.
func (p *tagPush) choose(a *Model, row pushRow) tea.Cmd {
	if row.problem != "" {
		return a.warn(text.Clean(row.problem))
	}
	p.keys = a.keyCount
	over := a.input
	if p.force {
		if over != nil {
			a.closeInput()
		}
		return p.read(a, row)
	}
	p.confirm(a, over, row)
	return nil
}

func (p *tagPush) refs() []git.TagRef {
	refs := make([]git.TagRef, len(p.tags))
	for i, t := range p.tags {
		refs[i] = t.ref
	}
	return refs
}

func (p *tagPush) confirm(a *Model, over inputState, row pushRow) {
	remote := row.remote.Name
	items := make([]string, len(p.tags))
	for i, t := range p.tags {
		items[i] = t.name + "  " + t.commit
	}
	box := overlay.NewConfirmList(a.th, p.verb()+" "+tagCountText(len(p.tags), titleName(p.tags[0].name))+" to "+remote+"?", []string{"URL: " + remoteURLText(row.remote)}, items, []string{tagRemoveNote}, maxListedFiles).
		WithRequired(len(items), "").
		WithLabels("Push", cancelLabel)
	repo, refs, state := a.repo, p.refs(), row.remote.State
	var res git.TagPushResult
	var url string
	a.confirmOpBoxOver(over, box, op{
		label:    "Push",
		refresh:  refreshStatus,
		stopText: firstPushStopText,
		run: func(ctx context.Context) (string, error) {
			var err error
			res, err = repo.TagPushAt(ctx, remote, refs, state)
			if err == nil && !row.remote.FetchURLDiffers {
				url, _ = repo.FetchURL(ctx, remote)
			}
			return res.Output, err
		},
		success: func(a *Model, _ string) tea.Cmd {
			p.clearSelection(a)
			return tea.Batch(a.info(p.resultText("Pushed", remote, len(p.tags), res)), p.remember(a, remote, res, url))
		},
	}, answerAfterGrace)
}

// shown returns the name of a tag for a message. A long name would push the rest of the message out of the row.
func (p *tagPush) shown(raw string) string { return titleName(p.nameOf(raw)) }

// resultText tells what git reported for a push of sent tags. It counts only the tags that git named.
func (p *tagPush) resultText(verb, remote string, sent int, res git.TagPushResult) string {
	done := append(slices.Clone(res.Pushed), res.Moved...)
	there := res.UpToDate
	var text string
	switch {
	case len(done)+len(there) == 0:
	case len(done) == 0:
		text = alreadyHasText(remote, len(there), p.shown(there[0]))
	case len(there) == 0:
		text = verb + " " + tagCountText(len(done), p.shown(done[0])) + " to " + remote
	default:
		was := "were"
		if len(there) == 1 {
			was = "was"
		}
		text = verb + " " + plural(len(done), "tag", "tags") + " to " + remote + ", " + strconv.Itoa(len(there)) + " " + was + " already there"
	}
	missing := sent - len(done) - len(there)
	switch {
	case missing <= 0:
		return text
	case text == "":
		return "Git did not report " + plural(missing, "tag", "tags") + " for " + remote + ". Fetch to see the state of the remote."
	}
	return text + ". Git did not report " + plural(missing, "tag", "tags") + ". Fetch to see the state of the remote."
}

func alreadyHasText(remote string, n int, name string) string {
	if n == 1 {
		return remote + " already has the tag " + name
	}
	return remote + " already has the " + strconv.Itoa(n) + " tags"
}

// read reads the tags of the remote in a stoppable action. The check of the local tags comes first, so that a stale row gives no dialog.
func (p *tagPush) read(a *Model, row pushRow) tea.Cmd {
	remote, repo, refs := row.remote.Name, a.repo, p.refs()
	store, at := a.tagStore(), a.now()
	var found []git.RemoteTag
	var skipped int
	return a.startOp(op{
		label:   "Reading the tags of " + text.Clean(remote),
		refresh: refreshRefs,
		run: func(ctx context.Context) (string, error) {
			if err := repo.TagPushCheck(ctx, remote, refs); err != nil {
				return "", err
			}
			var err error
			found, skipped, err = repo.RemoteTags(ctx, remote)
			if err == nil {
				if url, uerr := repo.FetchURL(ctx, remote); uerr == nil {
					kept, _ := capRemoteTags(found)
					store.put(repo.Root(), remote, kept, at, url)
					store.forgetAbsent(repo.Root())
				}
			}
			return "", err
		},
		success: func(a *Model, _ string) tea.Cmd { return p.confirmForce(a, row, found, skipped) },
	})
}

// confirmForce opens the dialog after the read. No key came in between and nothing else is open, and the answer keys wait for the grace time.
func (p *tagPush) confirmForce(a *Model, row pushRow, found []git.RemoteTag, skipped int) tea.Cmd {
	const label = "Force push"
	switch {
	case a.keyCount != p.keys:
		return a.warn(label + " was cancelled: a key came before the confirmation.")
	case a.input != nil:
		return a.cancelledByInput(label)
	case a.top() != screen(p.s) || a.stackLocked():
		return a.warn(label + " was cancelled: the view changed.")
	}
	remote := row.remote.Name
	moves, items := p.compare(found)
	if len(moves) == 0 {
		text := alreadyHasText(remote, len(p.tags), titleName(p.tags[0].name))
		if len(found) > remoteTagRowsLimit {
			text = joinNote(text, capNote(remote))
		}
		return a.info(text)
	}
	moved := p.nameOf(moves[0].Name)
	notes := []string{tagMoveNote}
	if skipped > 0 {
		notes = []string{"The read ignored " + plural(skipped, "tag name", "tag names") + " of the remote.", tagMoveNote}
	}
	if len(found) > remoteTagRowsLimit {
		notes = slices.Insert(notes, len(notes)-1, capNote(remote))
	}
	box := overlay.NewConfirmList(a.th, label+" "+tagCountText(len(moves), titleName(moved))+" to "+remote+"?", []string{"URL: " + remoteURLText(row.remote)}, items, notes, maxListedFiles).
		WithRequired(len(moves), "more with no change").
		WithLabels(label, cancelLabel)
	repo, state := a.repo, row.remote.State
	var res git.TagPushResult
	var url string
	a.confirmOpBoxOver(nil, box, op{
		label:    label,
		refresh:  refreshStatus,
		stopText: firstPushStopText,
		run: func(ctx context.Context) (string, error) {
			var err error
			res, err = repo.TagForcePushAt(ctx, remote, moves, state)
			if err == nil && !row.remote.FetchURLDiffers {
				url, _ = repo.FetchURL(ctx, remote)
			}
			return res.Output, err
		},
		success: func(a *Model, _ string) tea.Cmd {
			p.clearSelection(a)
			return tea.Batch(a.info(p.resultText("Force pushed", remote, len(moves), res)), p.remember(a, remote, res, url))
		},
	}, answerAfterGrace)
	return nil
}

// remember adds the pushed tags to the rows of the remote with no new read: git said that the remote has them.
func (p *tagPush) remember(a *Model, remote string, res git.TagPushResult, url string) tea.Cmd {
	sent := slices.Concat(res.Pushed, res.Moved, res.UpToDate)
	var add []git.RemoteTag
	for _, t := range p.tags {
		if slices.Contains(sent, t.ref.Name) {
			add = append(add, git.RemoteTag{Name: t.ref.Name, Object: t.ref.Object, Commit: t.hash})
		}
	}
	if len(add) == 0 || url == "" {
		return nil
	}
	a.tagStore().merge(a.repo.Root(), remote, add, url)
	return a.refreshAll(refreshRefs)
}

func (p *tagPush) nameOf(raw string) string {
	for _, t := range p.tags {
		if t.ref.Name == raw {
			return t.name
		}
	}
	return raw
}

// compare matches the local tags with the tags of the remote by object hash. It returns the moves to send and one dialog line for each tag.
// The lines that the push sends come first: the moved tags, then the new tags. The tags with no change come last, so that a short box hides only them.
func (p *tagPush) compare(found []git.RemoteTag) (moves []git.TagMove, items []string) {
	remote := map[string]git.RemoteTag{}
	for _, rt := range found {
		remote[rt.Name] = rt
	}
	var movedMoves, newMoves []git.TagMove
	var movedItems, newItems, sameItems []string
	for _, t := range p.tags {
		rt, has := remote[t.ref.Name]
		switch {
		case !has:
			newMoves = append(newMoves, git.TagMove{Name: t.ref.Name, Object: t.ref.Object})
			newItems = append(newItems, t.name+"  new")
		case rt.Object == t.ref.Object:
			sameItems = append(sameItems, t.name+"  no change")
		default:
			movedMoves = append(movedMoves, git.TagMove{Name: t.ref.Name, Object: t.ref.Object, Expect: rt.Object})
			movedItems = append(movedItems, t.name+"  "+oldToNew(t, rt))
		}
	}
	moves = append(movedMoves, newMoves...)
	items = append(append(movedItems, newItems...), sameItems...)
	return moves, items
}

// oldToNew shows the commits of the two tags. When the commit is the same, the objects differ, so it shows the objects.
func oldToNew(t tagPick, rt git.RemoteTag) string {
	n := len(t.commit)
	cut := func(h string) string { return h[:min(n, len(h))] }
	if cut(rt.Commit) == t.commit {
		return cut(rt.Object) + " -> " + cut(t.ref.Object) + " (tag object)"
	}
	return cut(rt.Commit) + " -> " + t.commit
}

// tagPushRefusal returns the text of a refusal of a tag push, or "" for another error.
func tagPushRefusal(err error) string {
	var exists *git.RemoteTagExistsError
	var lease *git.TagLeaseError
	var badExpect *git.BadTagExpectError
	var changed *git.TagChangedError
	var urls *git.TagPushURLsError
	var sign *git.PushSignError
	var unsupported *git.TagSignUnsupportedError
	var unverifiable *git.UnverifiableTagNameError
	var noURL *git.RemoteNoURLError
	var helper *git.RemoteHelperError
	var badName *git.BadPushNameError
	switch {
	case errors.As(err, &exists):
		short := *exists
		short.Names = shortNames(exists.Names)
		if len(exists.Names) > 1 {
			return short.Error() + " Use <C-p> to move them."
		}
		return short.Error() + " Use <C-p> to move it."
	case errors.As(err, &lease):
		short := *lease
		short.Names = shortNames(lease.Names)
		return short.Error()
	case errors.As(err, &badExpect):
		return (&git.BadTagExpectError{Name: titleName(badExpect.Name)}).Error()
	case errors.As(err, &changed):
		return (&git.TagChangedError{Name: titleName(changed.Name)}).Error()
	case errors.As(err, &urls):
		return urls.Error()
	case errors.As(err, &sign):
		return sign.Error()
	case errors.As(err, &unsupported):
		return unsupported.Error()
	case errors.Is(err, git.ErrNoTagSelected):
		return git.ErrNoTagSelected.Error()
	case errors.Is(err, git.ErrRemoteTagsTooLarge):
		return git.ErrRemoteTagsTooLarge.Error()
	case errors.As(err, &unverifiable):
		return (&git.UnverifiableTagNameError{Name: titleName(text.Clean(unverifiable.Name))}).Error()
	case errors.As(err, &noURL):
		return noURL.Error()
	case errors.As(err, &helper):
		return helper.Error()
	case errors.As(err, &badName):
		return (&git.BadPushNameError{Name: titleName(text.Clean(badName.Name))}).Error()
	}
	return ""
}

func shortNames(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = titleName(n)
	}
	return out
}
