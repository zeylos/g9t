package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

const (
	maxListedRefs = 5

	onlyHereTail   = "No other branch or tag has the commits that are only here."
	localTagTail   = "g9t deletes the local tag only. A tag on a remote stays."
	staleLeaseNote = `When git reports "stale info", the branch changed on the remote. Fetch, then try again.`
	deletedBefore  = "Deleted before the failure:"
)

// deleteCheck is the result of the check that precedes a delete. It holds the entries that the confirmation shows and that the run deletes.
type deleteCheck struct {
	kind   string
	items  []git.DeleteItem
	remote []git.RemoteBranch
	counts map[string]int
	// keys is the key count at <C-x>. A different count at the result means that the user typed a key since.
	keys uint64
}

// deletedRef is one entry that a delete removed.
// entry is the label of the output view. It is empty when name serves.
type deletedRef struct{ id, name, hash, short, entry string }

func (d deletedRef) line() string { return cmp.Or(d.entry, d.name) + "  " + d.hash }

// partialError marks a refusal that came after a first part of a delete had run. The message row then shows it as a failure, with the output view.
type partialError struct{ err error }

func (e partialError) Error() string { return e.err.Error() }

func deleteWords(kind string) (flow, past, one, many string) {
	switch kind {
	case kindStash:
		return "Drop", "Dropped", "stash entry", "stash entries"
	case kindTags:
		return "Delete", "Deleted", "tag", "tags"
	}
	return "Delete", "Deleted", "branch", "branches"
}

func noRowText(kind string) string {
	switch kind {
	case kindStash:
		return "No stash entry under the cursor"
	case kindTags:
		return "No tag under the cursor"
	}
	return "No branch under the cursor"
}

func deleteAction(kind string) keys.Action {
	switch kind {
	case kindStash:
		return keys.DropStash
	case kindTags:
		return keys.DeleteTag
	}
	return keys.DeleteBranch
}

func (s *tableScreen) startDelete(a *Model, act keys.Action) tea.Cmd {
	if s.kind == kindCommits || act != deleteAction(s.kind) {
		return nil
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	rows := s.selectedInfos()
	if len(rows) == 0 {
		return a.warn(noRowText(s.kind))
	}
	wants := make([]git.RefAt, len(rows))
	for i, r := range rows {
		if r.kind == rowUnstaged || r.kind == rowStaged {
			return a.warn(r.name + " is not a branch. g9t does not delete it.")
		}
		if r.kind == rowRemoteTag {
			return a.warn(remoteTagRefusal(r))
		}
		wants[i] = git.RefAt{Ref: r.ref, Hash: r.hash}
	}
	kind, repo, keyCount := s.kind, a.repo, a.keyCount
	return load(a, s.key("delete"), func(ctx context.Context) (deleteCheck, error) {
		c, err := readDeleteCheck(ctx, repo, kind, wants)
		c.keys = keyCount
		return c, err
	})
}

func readDeleteCheck(ctx context.Context, repo *git.Repo, kind string, wants []git.RefAt) (deleteCheck, error) {
	c := deleteCheck{kind: kind}
	var refs []string
	switch kind {
	case kindStash:
		hashes := make([]string, len(wants))
		for i, w := range wants {
			hashes[i] = w.Hash
		}
		items, err := repo.StashDropCheck(ctx, hashes)
		c.items = items
		return c, err
	case kindTags:
		items, err := repo.TagDeleteCheck(ctx, wants)
		if err != nil {
			return c, err
		}
		c.items = items
		for _, it := range items {
			refs = append(refs, it.Ref)
		}
	default:
		var local, remote []git.RefAt
		for _, w := range wants {
			if strings.HasPrefix(w.Ref, "refs/remotes/") {
				remote = append(remote, w)
			} else {
				local = append(local, w)
			}
		}
		if len(local) > 0 {
			items, err := repo.BranchDeleteCheck(ctx, local)
			if err != nil {
				return c, err
			}
			c.items = items
			for _, it := range items {
				refs = append(refs, it.Ref)
			}
		}
		if len(remote) > 0 {
			branches, err := repo.RemoteBranchDeleteCheck(ctx, remote)
			if err != nil {
				return c, err
			}
			c.remote = branches
			for _, b := range branches {
				refs = append(refs, b.Tracking)
			}
		}
	}
	counts, err := repo.OnlyReachable(ctx, refs)
	c.counts = counts
	return c, err
}

func (s *tableScreen) onDeleteCheck(a *Model, m loaded[deleteCheck]) tea.Cmd {
	flow, _, _, _ := deleteWords(s.kind)
	if m.value.keys != a.keyCount {
		return a.warn(flow + " was cancelled: a key came before the confirmation.")
	}
	if a.top() != screen(s) {
		return a.warn(flow + " was cancelled: the view changed.")
	}
	if a.input != nil {
		return a.cancelledByInput(flow)
	}
	if m.err != nil {
		if t := refusalOf(m.err); t != "" {
			return a.warn(t)
		}
		return s.loadFailed(a, m.err)
	}
	s.confirmDelete(a, m.value)
	return nil
}

func (c deleteCheck) total() int { return len(c.items) + len(c.remote) }

func (c deleteCheck) title() string {
	flow, _, one, many := deleteWords(c.kind)
	n := c.total()
	switch {
	case n == 1 && len(c.remote) == 1:
		return "Delete the branch on the remote?"
	case len(c.items) == 0 && len(c.remote) > 0:
		return fmt.Sprintf("Delete %d branches on the remote?", n)
	case n == 1:
		return flow + " the " + one + "?"
	}
	return fmt.Sprintf("%s %d %s?", flow, n, many)
}

func (c deleteCheck) remotes() []string {
	var names []string
	for _, b := range c.remote {
		if !slices.Contains(names, b.Remote) {
			names = append(names, b.Remote)
		}
	}
	return names
}

func (c deleteCheck) head() []string {
	if len(c.remote) == 0 {
		return nil
	}
	names := c.remotes()
	var head string
	switch {
	case len(c.remote) == 1:
		head = "This deletes " + c.remote[0].Name + " on the remote " + names[0] + "."
	case len(names) == 1:
		head = fmt.Sprintf("This deletes %d branches on the remote %s.", len(c.remote), names[0])
	default:
		head = fmt.Sprintf("This deletes %d branches on the remotes %s.", len(c.remote), strings.Join(names, ", "))
	}
	lines := []string{head}
	for _, name := range names {
		for _, b := range c.remote {
			if b.Remote == name {
				if b.PushURL != "" {
					lines = append(lines, "The push URL of "+name+" is "+b.PushURL+".")
				}
				break
			}
		}
	}
	return lines
}

func (c deleteCheck) countText(ref string) string {
	n := c.counts[ref]
	if n <= 0 {
		return ""
	}
	return plural(n, "commit", "commits") + " only here"
}

func (c deleteCheck) entries() []string {
	line := func(parts ...string) string {
		var keep []string
		for _, p := range parts {
			if p != "" {
				keep = append(keep, p)
			}
		}
		return "  " + strings.Join(keep, "  ")
	}
	var out []string
	for _, it := range c.items {
		switch c.kind {
		case kindStash:
			out = append(out, line(it.Name, it.Short, it.Subject))
		default:
			out = append(out, line(it.Name, it.Short, c.countText(it.Ref)))
		}
	}
	for _, b := range c.remote {
		out = append(out, line(b.Name, b.Short, c.countText(b.Tracking)))
	}
	return out
}

func (c deleteCheck) anyCount() bool {
	for _, n := range c.counts {
		if n > 0 {
			return true
		}
	}
	return false
}

func (c deleteCheck) tail() []string {
	var out []string
	if c.kind != kindStash && c.anyCount() {
		out = append(out, onlyHereTail)
	}
	if c.kind == kindTags {
		out = append(out, localTagTail)
	}
	return out
}

func deletedItems(kind string, items []git.DeleteItem) []deletedRef {
	out := make([]deletedRef, len(items))
	for i, it := range items {
		out[i] = deletedRef{id: it.Ref, name: it.Name, hash: it.Hash, short: cmp.Or(it.ObjectShort, it.Short)}
		if kind == kindStash {
			out[i].id = it.Hash
		}
	}
	return out
}

func deletedRemotes(branches []git.RemoteBranch) []deletedRef {
	out := make([]deletedRef, len(branches))
	for i, b := range branches {
		out[i] = deletedRef{id: b.Tracking, name: b.Name, hash: b.Hash, short: b.Short,
			entry: b.Remote + "  " + strings.TrimPrefix(b.Ref, "refs/heads/")}
	}
	return out
}

// message tells what the run deleted. The names come from the run, which can differ from the names of the check.
func (c deleteCheck) message(done []deletedRef) string {
	_, past, one, many := deleteWords(c.kind)
	n := len(done)
	if n != 1 {
		return fmt.Sprintf("%s %d %s", past, n, many)
	}
	d := done[0]
	name, was := cleanLabel(d.name), cmp.Or(d.short, shortHash(d.hash))
	switch {
	case c.kind == kindStash:
		return fmt.Sprintf("%s %s (%s)", past, name, was)
	case strings.HasPrefix(d.id, "refs/remotes/"):
		return fmt.Sprintf("%s the %s %s on the remote (was %s)", past, one, name, was)
	}
	return fmt.Sprintf("%s the %s %s (was %s)", past, one, name, was)
}

// recoveryText returns the lines of the output view after a delete of more than one entry that leaves commits with no ref. It returns "" when the view is not needed.
func (c deleteCheck) recoveryText(done []deletedRef) string {
	if len(done) < 2 || (c.kind != kindStash && !c.anyCount()) {
		return ""
	}
	var b strings.Builder
	for _, d := range done {
		b.WriteString(d.line() + "\n")
	}
	switch c.kind {
	case kindStash:
		b.WriteString(`To get an entry back: git stash store -m "<text>" <hash>`)
	case kindTags:
		b.WriteString("To get a tag back: git tag <name> <hash>")
	default:
		if len(c.items) > 0 {
			b.WriteString("To get a branch back: git branch <name> <hash>\n")
		}
		if len(c.remote) > 0 {
			b.WriteString("To get a branch back on the remote: git push <remote> <hash>:refs/heads/<branch>\n")
		}
		return strings.TrimRight(b.String(), "\n")
	}
	return b.String()
}

func (s *tableScreen) confirmDelete(a *Model, c deleteCheck) tea.Cmd {
	flow, _, _, _ := deleteWords(c.kind)
	box := overlay.NewConfirmList(a.th, c.title(), c.head(), c.entries(), c.tail(), maxListedRefs).WithLabels(flow, cancelLabel)
	repo := a.repo
	var done []deletedRef
	var interrupted, gitOut string
	o := op{
		label:   flow,
		refresh: refreshRefs,
		run: func(ctx context.Context) (string, error) {
			var out string
			var err error
			done, gitOut, out, err = c.runRaw(ctx, repo)
			var pe *git.PushInterruptedError
			if errors.As(err, &pe) {
				interrupted = pe.Remote
			}
			return out, err
		},
		success: func(a *Model, _ string) tea.Cmd {
			s.clearTableSelection(a)
			cmds := []tea.Cmd{a.info(c.message(done)), s.dropMark(a, done)}
			if view := c.recoveryText(done); view != "" {
				cmds = append(cmds, a.holdOutput(flow, flow+": done", view))
			}
			return tea.Batch(cmds...)
		},
		failure: func(a *Model, _ string, _ error) tea.Cmd {
			s.clearTableSelection(a)
			return s.dropMark(a, done)
		},
		stopped: func(a *Model, _ string) tea.Cmd {
			s.clearTableSelection(a)
			cmds := []tea.Cmd{s.dropMark(a, done)}
			view := c.stopText(done, interrupted)
			if raw := prepareFailure(op{}, gitOut, context.Canceled).out; raw != "" {
				view = strings.TrimLeft(view+"\n"+raw, "\n")
			}
			if view != "" {
				cmds = append(cmds, a.holdOutput(flow, flow+": stopped", view))
			}
			return tea.Batch(cmds...)
		},
	}
	if len(c.remote) > 0 {
		o.note = staleLeaseNote
	}
	a.confirmOpBox(box, o)
	return nil
}

// stopText tells what a stopped delete did. The remote that interrupted names the push that git did not finish: its state is unknown, unless all its branches are in done.
func (c deleteCheck) stopText(done []deletedRef, interrupted string) string {
	var b strings.Builder
	if len(done) > 0 {
		b.WriteString("Deleted before the stop:\n")
		for _, d := range done {
			b.WriteString(d.line() + "\n")
		}
	}
	if interrupted != "" {
		unfinished := slices.ContainsFunc(c.remote, func(rb git.RemoteBranch) bool {
			return rb.Remote == interrupted && !slices.ContainsFunc(done, func(d deletedRef) bool { return d.id == rb.Tracking })
		})
		if unfinished {
			b.WriteString("The result of the push to " + interrupted + " is not known. Fetch to see the state of the remote.\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// dropMark removes the base mark when its row is among the deleted entries.
func (s *tableScreen) dropMark(a *Model, gone []deletedRef) tea.Cmd {
	for _, d := range gone {
		if a.tables.mark.id == d.id {
			return a.setMark(tableMark{})
		}
	}
	return nil
}

// runRaw deletes the entries. On a failure it returns what it deleted before the failure.
// raw is the output of git alone. out adds the list of the entries that were deleted before a failure.
func (c deleteCheck) runRaw(ctx context.Context, repo *git.Repo) (done []deletedRef, raw, out string, err error) {
	var outs []string
	finish := func(err error) ([]deletedRef, string, string, error) {
		raw := strings.Join(outs, "\n")
		out := raw
		if err == nil || len(done) == 0 {
			return done, raw, out, err
		}
		var b strings.Builder
		b.WriteString(deletedBefore + "\n")
		for _, d := range done {
			b.WriteString(d.line() + "\n")
		}
		if out != "" {
			b.WriteString("\n" + out)
		}
		if refusalOf(err) != "" {
			err = partialError{err}
		}
		return done, raw, strings.TrimRight(b.String(), "\n"), err
	}
	add := func(text string) {
		if text != "" {
			outs = append(outs, text)
		}
	}
	switch c.kind {
	case kindStash:
		items, text, err := repo.StashDropRun(ctx, c.items)
		done = deletedItems(c.kind, items)
		add(text)
		return finish(err)
	case kindTags:
		items, text, err := repo.TagDeleteRun(ctx, c.items)
		done = deletedItems(c.kind, items)
		add(text)
		return finish(err)
	}
	if len(c.items) > 0 {
		wants := make([]git.RefAt, len(c.items))
		for i, it := range c.items {
			wants[i] = git.RefAt{Ref: it.Ref, Hash: it.Hash}
		}
		if _, err := repo.BranchDeleteCheck(ctx, wants); err != nil {
			return nil, "", "", err
		}
	}
	if len(c.remote) > 0 {
		branches, text, err := repo.RemoteBranchDeleteRun(ctx, c.remote)
		done = append(done, deletedRemotes(branches)...)
		add(text)
		if err != nil {
			return finish(err)
		}
		if err := ctx.Err(); err != nil {
			return finish(err)
		}
	}
	if len(c.items) > 0 {
		items, text, err := repo.BranchDeleteRun(ctx, c.items)
		done = append(done, deletedItems(c.kind, items)...)
		add(text)
		return finish(err)
	}
	return finish(nil)
}

func deleteRefusalOf(err error) string {
	var current *git.CurrentBranchError
	var worktree *git.WorktreeBranchError
	var badRef *git.BadRefError
	var unknown *git.UnknownRemoteError
	var notBranch *git.NotBranchError
	var defaultBranch *git.DefaultBranchError
	var noURL *git.NoRemoteURLError
	var pushURLs *git.PushURLCountError
	var badRemote *git.BadRemoteNameError
	var outside *git.RemoteOutsideConfigError
	switch {
	case errors.Is(err, git.ErrStashChanged), errors.Is(err, git.ErrBranchesChanged), errors.Is(err, git.ErrTagsChanged), errors.Is(err, git.ErrRemotesChanged),
		errors.Is(err, git.ErrNothingToDelete), errors.Is(err, git.ErrDeleteDuplicate),
		errors.Is(err, git.ErrNothingToRemove), errors.Is(err, git.ErrRemoveDuplicate),
		errors.As(err, &current), errors.As(err, &worktree), errors.As(err, &badRef),
		errors.As(err, &unknown), errors.As(err, &notBranch), errors.As(err, &defaultBranch),
		errors.As(err, &noURL), errors.As(err, &pushURLs), errors.As(err, &badRemote), errors.As(err, &outside):
		return err.Error()
	}
	return ""
}
