package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	removeFlow       = "Remove"
	removeTail       = "The repository at the URL does not change."
	removedBefore    = "Removed before the failure:"
	removedAddHint   = "To add a remote again: git remote add <name> <url>"
	removedStopTitle = "Removed before the stop:"
)

// remoteCheck is the result of the check that precedes a remove.
type remoteCheck struct {
	items []git.RemoteItem
	// keys is the key count at <C-x>. A different count at the result means that the user typed a key since.
	keys uint64
}

func (s *remotesScreen) startRemove(a *Model) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	rows := s.selectedRemotes()
	if len(rows) == 0 {
		return a.warn(noRemoteText)
	}
	wants := make([]git.RemoteWant, len(rows))
	for i, r := range rows {
		wants[i] = git.RemoteWant{Name: r.Name, State: r.State}
	}
	repo, keyCount := a.repo, a.keyCount
	return load(a, s.key("remove"), func(ctx context.Context) (remoteCheck, error) {
		items, err := repo.RemoteRemoveCheck(ctx, wants)
		return remoteCheck{keys: keyCount, items: items}, err
	})
}

func (s *remotesScreen) onRemoveCheck(a *Model, m loaded[remoteCheck]) tea.Cmd {
	switch {
	case m.value.keys != a.keyCount:
		return a.warn(removeFlow + " was cancelled: a key came before the confirmation.")
	case a.top() != screen(s):
		return a.warn(removeFlow + " was cancelled: the view changed.")
	case a.input != nil:
		return a.cancelledByInput(removeFlow)
	case m.err != nil:
		if t := refusalOf(m.err); t != "" {
			return a.warn(t)
		}
		return s.loadFailed(a, m.err)
	}
	s.confirmRemove(a, m.value)
	return nil
}

func (c remoteCheck) title() string {
	if len(c.items) == 1 {
		return "Remove the remote?"
	}
	return fmt.Sprintf("Remove %d remotes?", len(c.items))
}

func (c remoteCheck) entries() []string {
	out := make([]string, len(c.items))
	for i, it := range c.items {
		out[i] = "  " + strings.TrimSpace(it.Name+"  "+remoteURLCell(it.URLs))
	}
	return out
}

func (c remoteCheck) tail() []string {
	var out []string
	branches := 0
	var locals []string
	for _, it := range c.items {
		branches += it.Branches
		locals = append(locals, it.LocalBranches...)
	}
	switch branches {
	case 0:
	case 1:
		out = append(out, "Git also removes 1 remote branch from this repository.")
	default:
		out = append(out, fmt.Sprintf("Git also removes %d remote branches from this repository.", branches))
	}
	switch len(locals) {
	case 0:
	case 1:
		out = append(out, "The local branch "+text.Clean(locals[0])+" loses its upstream.")
	default:
		out = append(out, fmt.Sprintf("%d local branches lose their upstream.", len(locals)))
	}
	return append(out, removeTail)
}

func removedMessage(done []git.RemoteItem) string {
	if len(done) != 1 {
		return fmt.Sprintf("Removed %d remotes", len(done))
	}
	msg := "Removed the remote " + cleanLabel(done[0].Name)
	if len(done[0].URLs) > 0 {
		msg += " (was " + cleanLabel(done[0].URLs[0]) + ")"
	}
	return msg
}

// removedLines lists each URL and push URL of the removed remotes. A remote with none has a line with its name.
func removedLines(done []git.RemoteItem) []string {
	var lines []string
	for _, it := range done {
		name := cleanLabel(it.Name)
		for _, u := range it.URLs {
			lines = append(lines, name+"  "+cleanLabel(u))
		}
		for _, u := range it.PushURLs {
			lines = append(lines, name+"  push  "+cleanLabel(u))
		}
		if len(it.URLs)+len(it.PushURLs) == 0 {
			lines = append(lines, name)
		}
	}
	return lines
}

func removedText(title string, done []git.RemoteItem) string {
	return title + "\n" + strings.Join(removedLines(done), "\n") + "\n\n" + removedAddHint
}

// needsRemovedView reports whether the output view must follow a remove: more than one remote, or a remote with a push URL or more than one URL.
func needsRemovedView(done []git.RemoteItem) bool {
	return len(done) > 1 || slices.ContainsFunc(done, func(it git.RemoteItem) bool {
		return len(it.PushURLs) > 0 || len(it.URLs) > 1
	})
}

const (
	removeListHeader = "g9t cannot read the list of the remotes. These remotes can already be removed:"
	removeStoppedFmt = "The remove of %s was stopped."
	removeFailedFmt  = "The remove of %s failed."
	removeFailedNote = "Git can already have removed its remote branches and the upstream of local branches. Fetch to get the remote branches back."
)

// causeLine returns the first line of the error for the output view. It returns "" for a bare error and for a line that the output of git has already.
func causeLine(err error, raw string) string {
	cause := firstLineOf(err.Error())
	if bareError(err) || strings.Contains(raw, cause) {
		return ""
	}
	return cause
}

// removeFailureText builds the output view of a failure. A stop has its own view: stoppedText.
// The view lists the removed remotes, then the output of git, then the cause, and ends with the two lines for a failed remove.
func removeFailureText(done []git.RemoteItem, raw string, err error) string {
	var le *git.RemoteListError
	if errors.As(err, &le) {
		return listFailureText(le, raw)
	}
	var parts []string
	if len(done) > 0 {
		parts = append(parts, removedBefore+"\n"+strings.Join(removedLines(done), "\n")+"\n\n"+removedAddHint)
	}
	if raw != "" {
		parts = append(parts, raw)
	}
	var re *git.RemoteRemoveError
	if !errors.As(err, &re) {
		return strings.Join(parts, "\n\n")
	}
	if cause := causeLine(err, raw); cause != "" {
		parts = append(parts, cause)
	}
	return strings.Join(append(parts, fmt.Sprintf(removeFailedFmt, cleanLabel(re.Name))+"\n"+removeFailedNote), "\n\n")
}

// listBlock names the remotes that the Run tried: they can be removed already.
func listBlock(le *git.RemoteListError) string {
	lines := []string{removeListHeader}
	for _, name := range le.Tried {
		lines = append(lines, cleanLabel(name))
	}
	return strings.Join(lines, "\n")
}

// listFailureText builds the view for a failed last read of the remotes.
func listFailureText(le *git.RemoteListError, raw string) string {
	parts := []string{listBlock(le)}
	if raw != "" {
		parts = append(parts, raw)
	}
	if cause := firstLineOf(le.Err.Error()); !strings.Contains(raw, cause) {
		parts = append(parts, cause)
	}
	if le.Run != nil {
		if cause := causeLine(le.Run, raw); cause != "" {
			parts = append(parts, cause)
		}
		var re *git.RemoteRemoveError
		if errors.As(le.Run, &re) {
			parts = append(parts, fmt.Sprintf(removeFailedFmt, cleanLabel(re.Name))+"\n"+removeFailedNote)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}

// removeSummary gives the line of the message row for a remote that stays after a good exit.
func removeSummary(_ string, err error) string {
	var re *git.RemoteRemoveError
	if errors.As(err, &re) && errors.Is(re.Err, git.ErrRemoteStillThere) {
		return "The remote " + re.Name + " is still there."
	}
	return ""
}

// runRemoteRemove removes the remotes. On a failure it returns what it removed before the failure.
// raw is the output of git alone. out is the output view of a failure.
// interrupted is the remote whose remove was in work when a stop came.
// A refusal after some removes is a failure, because the repository changed.
func runRemoteRemove(ctx context.Context, repo *git.Repo, items []git.RemoteItem) (done []git.RemoteItem, raw, out, interrupted string, err error) {
	done, raw, err = repo.RemoteRemoveRun(ctx, items)
	out = raw
	if err == nil || (len(done) == 0 && refusalOf(err) != "") {
		return done, raw, out, "", err
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		var re *git.RemoteRemoveError
		var le *git.RemoteListError
		switch {
		case errors.As(err, &re):
			interrupted = re.Name
		case errors.As(err, &le) && errors.As(le.Run, &re):
			interrupted = re.Name
		}
		return done, raw, out, interrupted, err
	}
	out = removeFailureText(done, raw, err)
	if len(done) > 0 && refusalOf(err) != "" {
		err = partialError{err}
	}
	return done, raw, out, "", err
}

// stoppedText tells what a stopped remove did. The remote that was in work can be partly removed: git can have removed its remote branches already.
// A failed last read gives the list of the tried remotes: the view is never empty when the Run tried a remove.
func stoppedText(done []git.RemoteItem, list *git.RemoteListError, interrupted, raw string) string {
	var parts []string
	if list != nil {
		parts = append(parts, listBlock(list))
		if cause := firstLineOf(list.Err.Error()); !strings.Contains(raw, cause) {
			parts = append(parts, cause)
		}
	}
	if len(done) > 0 {
		parts = append(parts, removedText(removedStopTitle, done))
	}
	if interrupted != "" && !slices.ContainsFunc(done, func(it git.RemoteItem) bool { return it.Name == interrupted }) {
		parts = append(parts, fmt.Sprintf(removeStoppedFmt, cleanLabel(interrupted))+"\n"+removeFailedNote)
	}
	if raw != "" {
		parts = append(parts, raw)
	}
	return strings.Join(parts, "\n\n")
}

func (s *remotesScreen) confirmRemove(a *Model, c remoteCheck) {
	box := overlay.NewConfirmList(a.th, c.title(), nil, c.entries(), c.tail(), maxListedRefs).WithLabels(removeFlow, cancelLabel)
	repo := a.repo
	var done []git.RemoteItem
	var gitOut, interrupted string
	var listErr *git.RemoteListError
	finish := func(a *Model) tea.Cmd {
		s.tb.ClearSelection()
		a.fg.dropAllClients()
		return s.dropMark(a, done)
	}
	a.confirmOpBox(box, op{
		label:   removeFlow,
		refresh: refreshRefs,
		summary: removeSummary,
		run: func(ctx context.Context) (string, error) {
			var out string
			var err error
			done, gitOut, out, interrupted, err = runRemoteRemove(ctx, repo, c.items)
			errors.As(err, &listErr)
			return out, err
		},
		success: func(a *Model, _ string) tea.Cmd {
			cmds := []tea.Cmd{a.info(removedMessage(done)), finish(a)}
			if needsRemovedView(done) {
				cmds = append(cmds, a.holdOutput(removeFlow, removeFlow+": done", removedText("Removed:", done)))
			}
			return tea.Batch(cmds...)
		},
		failure: func(a *Model, _ string, _ error) tea.Cmd { return finish(a) },
		stopped: func(a *Model, _ string) tea.Cmd {
			cmds := []tea.Cmd{finish(a)}
			raw := prepareFailure(op{}, gitOut, context.Canceled).out
			if view := stoppedText(done, listErr, interrupted, raw); view != "" {
				cmds = append(cmds, a.holdOutput(removeFlow, removeFlow+": stopped", view))
			}
			return tea.Batch(cmds...)
		},
	})
}

// dropMark removes the base mark when its ref belongs to a removed remote.
func (s *remotesScreen) dropMark(a *Model, done []git.RemoteItem) tea.Cmd {
	for _, it := range done {
		if slices.Contains(it.Owned, a.tables.mark.ref) {
			return a.setMark(tableMark{})
		}
	}
	return nil
}
