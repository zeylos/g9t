package app

import (
	"context"
	"errors"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	keyActCommit     = "act.commit"
	keyActCommitSave = "act.commit.save"
	keyActAmend      = "act.amend"
	keyActPush       = "act.push"
	keyActForce      = "act.force"

	detachedText    = "HEAD is detached: no branch to push"
	commitTitleMax  = 40
	fetchSummaryMax = 120
)

// step is the part of an action that runs in Update after a read of git ended.
type step func(a *Model) tea.Cmd

// stepRefusal is a good read that ends the flow with a refusal text.
type stepRefusal string

func (r stepRefusal) Error() string { return string(r) }

// readThen reads git in a command. It runs the returned step in Update, unless an input state is open by then.
func (a *Model) readThen(key, label string, read func(ctx context.Context) (step, error)) tea.Cmd {
	return load(a, key, func(ctx context.Context) (step, error) {
		s, err := read(ctx)
		if err != nil {
			var sr stepRefusal
			if errors.As(err, &sr) {
				return func(a *Model) tea.Cmd { return a.warn(string(sr)) }, nil
			}
			if t := refusalOf(err); t != "" {
				return func(a *Model) tea.Cmd { return a.warn(t) }, nil
			}
			return func(a *Model) tea.Cmd { return a.fail(label, err) }, nil
		}
		return func(a *Model) tea.Cmd {
			if a.input != nil {
				return a.cancelledByInput(label)
			}
			return s(a)
		}, nil
	})
}

func (a *Model) onStep(m loaded[step]) tea.Cmd {
	if !a.current(m.key, m.seq) || m.value == nil {
		return nil
	}
	return m.value(a)
}

func (a *Model) commitStart() tea.Cmd {
	if !a.inChangesView() {
		return a.warn(commitViewText)
	}
	if _, loading := a.waiting(); loading || len(a.ahead) > 0 {
		return a.warn(viewLoadingText)
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	return a.readThen(keyActCommit, "Commit", func(ctx context.Context) (step, error) {
		staged, err := a.repo.HasStaged(ctx)
		if err != nil {
			return nil, err
		}
		if !staged {
			return nil, stepRefusal(git.ErrNothingStaged.Error())
		}
		head, err := a.repo.Head(ctx)
		if err != nil {
			return nil, err
		}
		title := "Commit"
		if head.Branch != "" && !head.Detached {
			title += " on " + text.Truncate(text.Clean(head.Branch), commitTitleMax)
		}
		return func(a *Model) tea.Cmd {
			a.openCommitBox(title)
			return nil
		}, nil
	})
}

func (a *Model) openCommitBox(title string) {
	a.openTextBox(title, a.commitDraft, a.commitSave)
	if tb := a.textBox(); tb != nil {
		tb.closed = func(s string) { a.commitDraft = s }
		tb.draft = true
		tb.box.SetAction("<C-a>", "<C-a> amend")
		tb.action = (*Model).amendStart
	}
}

// trimBlankLines removes the blank lines and the trailing spaces at the ends of s.
func trimBlankLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > 0 {
		lines[len(lines)-1] = strings.TrimRight(lines[len(lines)-1], " \t")
	}
	return strings.Join(lines, "\n")
}

func (a *Model) commitSave(raw string) tea.Cmd {
	a.commitDraft = raw
	body := trimBlankLines(raw)
	if body == "" {
		a.commitDraft = ""
		return a.boxRefuse("The commit text is empty")
	}
	if a.opBusy() {
		return a.boxRefuse(opBusyText)
	}
	tb := a.textBox()
	if tb == nil {
		return nil
	}
	tb.pending = true
	tb.key = keyActCommitSave
	repo := a.repo
	return load(a, keyActCommitSave, func(ctx context.Context) (commitCheck, error) {
		staged, err := repo.HasStaged(ctx)
		return commitCheck{body: body, staged: staged}, err
	})
}

// commitCheck is the result of the check of the index that precedes a commit.
type commitCheck struct {
	body   string
	staged bool
}

func (a *Model) onCommitCheck(m loaded[commitCheck]) tea.Cmd {
	if !a.current(m.key, m.seq) {
		return nil
	}
	switch {
	case m.err != nil:
		return tea.Batch(a.boxResult(m.key, m.err), a.fail("Commit", m.err))
	case !m.value.staged:
		return tea.Batch(a.boxResult(m.key, errNothingStaged), a.warn(git.ErrNothingStaged.Error()))
	}
	a.boxResult(m.key, nil)
	return a.commitRun(m.value.body)
}

var errNothingStaged = git.ErrNothingStaged

func (a *Model) commitRun(body string) tea.Cmd {
	return a.startOp(op{
		label:   "Commit",
		refresh: refreshFull,
		run:     func(ctx context.Context) (string, error) { return a.repo.Commit(ctx, body+"\n") },
		success: func(a *Model, out string) tea.Cmd {
			a.commitDraft = ""
			return a.info(committedText(out, body))
		},
	})
}

// amendStart checks the amend with the box open. The box saves while the check runs, so it takes no key.
func (a *Model) amendStart(tb *textBoxState) tea.Cmd {
	if a.opBusy() {
		return a.boxRefuse(opBusyText)
	}
	a.commitDraft = tb.box.Value()
	tb.saving = true
	tb.key = keyActAmend
	repo := a.repo
	return load(a, keyActAmend, repo.AmendCheck)
}

// amendRefusal returns the text of a refusal of the amend, or "" for a failure.
func amendRefusal(err error) string {
	return refusalOf(err)
}

func (a *Model) onAmendCheck(m loaded[git.AmendInfo]) tea.Cmd {
	if !a.current(m.key, m.seq) {
		return nil
	}
	if m.err != nil {
		a.boxResult(m.key, m.err)
		if t := amendRefusal(m.err); t != "" {
			return a.warn(t)
		}
		return a.fail("Amend", m.err)
	}
	a.boxResult(m.key, nil)
	return a.amendRun(m.value)
}

func (a *Model) amendRun(info git.AmendInfo) tea.Cmd {
	repo := a.repo
	short := ""
	return a.startOp(op{
		label:   "Amend",
		refresh: refreshFull,
		run: func(ctx context.Context) (string, error) {
			out, err := repo.AmendRun(ctx, info)
			if errors.Is(err, git.ErrOperationRunning) {
				return out, stepRefusal(amendRefusal(err))
			}
			if err == nil {
				if h, herr := repo.Head(ctx); herr == nil {
					short = h.Short
				}
			}
			return out, err
		},
		success: func(a *Model, _ string) tea.Cmd {
			line := "Amended " + short + " " + text.Clean(info.Subject)
			if short == "" {
				line = "Amended " + text.Clean(info.Subject)
			}
			if info.OnUpstream {
				return a.warn(line + ". The old commit is on the upstream: a normal push will fail.")
			}
			return a.info(line)
		},
	})
}

var commitLine = regexp.MustCompile(`^\[[^\]]* ([0-9a-f]{7,40})\] (.*)$`)

// committedText builds the message of a good commit from the first line of the git output that names the commit.
func committedText(out, body string) string {
	for _, l := range strings.Split(out, "\n") {
		if m := commitLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			return "Committed " + m[1] + " " + m[2]
		}
	}
	return "Committed " + firstTextLine(body)
}

func (a *Model) pushStart(force bool) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	key, label := keyActPush, "Push"
	if force {
		key, label = keyActForce, "Force push"
	}
	return a.readThen(key, label, func(ctx context.Context) (step, error) {
		info, err := a.repo.PushInfo(ctx)
		if err != nil {
			return nil, err
		}
		if t := pushRefusal(info, force); t != "" {
			return nil, stepRefusal(t)
		}
		return func(a *Model) tea.Cmd {
			if force {
				return a.forcePush(info)
			}
			return a.pushBranch(info)
		}, nil
	})
}

// pushRefusal returns the text of a refusal that the read result alone decides, or "" when the push can go on.
func pushRefusal(info git.PushInfo, force bool) string {
	switch {
	case info.Detached || info.Branch == "":
		return detachedText
	case force && !info.HasUpstream:
		return "No upstream: the first push cannot use force"
	case info.HasUpstream:
		if _, ok := info.Target(); !ok {
			if info.PushProblem == "" {
				return "No push target"
			}
			return info.PushProblem
		}
		if force && info.PushTracking == "" {
			return git.NoTrackingText(info.PushDisplay)
		}
	case force:
	case info.AutoSetup && info.PushRemote != "":
	case len(info.Remotes) == 0:
		return "No remote"
	case len(info.Remotes) > 1:
		return "No upstream. Set it with: !push -u <remote> " + info.Branch
	}
	return ""
}

func (a *Model) pushBranch(info git.PushInfo) tea.Cmd {
	branch := info.Branch
	remote := info.PushRemote
	switch {
	case info.HasUpstream:
		target, _ := info.Target()
		return a.startOp(op{
			label:   "Push",
			refresh: refreshFull,
			run:     func(ctx context.Context) (string, error) { return a.repo.Push(ctx, target) },
			success: func(a *Model, _ string) tea.Cmd { return a.info("Pushed " + branch + " to " + info.PushDisplay) },
		})
	case info.AutoSetup && info.PushRemote != "":
	default:
		remote = info.Remotes[0]
	}
	a.confirmOp("Push "+branch+" to "+remote+" and set the upstream?", nil, "Push", op{
		label:   "Push",
		refresh: refreshFull,
		run:     func(ctx context.Context) (string, error) { return a.repo.PushSetUpstream(ctx, remote, branch) },
		success: func(a *Model, _ string) tea.Cmd { return a.info("Pushed " + branch + " to " + remote + "/" + branch) },
	})
	return nil
}

func (a *Model) forcePush(info git.PushInfo) tea.Cmd {
	branch := info.Branch
	target, _ := info.Target()
	a.confirmOp("Force push?", []string{
		branch + " to " + info.PushDisplay,
		"The remote branch gets the local commits.",
		"The push fails when the remote has commits that you did not fetch.",
	}, "Force push", op{
		label:   "Force push",
		refresh: refreshFull,
		run:     func(ctx context.Context) (string, error) { return a.repo.ForcePush(ctx, target) },
		success: func(a *Model, _ string) tea.Cmd {
			return a.info("Force pushed " + branch + " to " + info.PushDisplay)
		},
	})
	return nil
}

func (a *Model) fetchStart() tea.Cmd {
	repo := a.repo
	o := op{
		label:   "Fetch",
		refresh: refreshFull,
		run:     func(ctx context.Context) (string, error) { return repo.Fetch(ctx) },
		success: func(a *Model, out string) tea.Cmd { return a.info(fetchedText(out)) },
	}
	if rs, ok := a.top().(*remotesScreen); ok {
		if rs.firstPending() {
			return a.warn(viewLoadingText)
		}
		if a.opBusy() {
			return a.warn(opBusyText)
		}
		var names []string
		for _, r := range rs.selectedRemotes() {
			if !git.ValidRemoteName(r.Name) {
				return a.warn((&git.BadFetchRemoteNameError{Name: r.Name}).Error())
			}
			names = append(names, r.Name)
		}
		if len(names) == 0 {
			return a.warn(noRemoteText)
		}
		o.run = func(ctx context.Context) (string, error) { return repo.FetchRemotes(ctx, names...) }
		o.success = func(a *Model, out string) tea.Cmd {
			rs.tb.ClearSelection()
			return a.info(fetchedText(out))
		}
		o.failure = func(*Model, string, error) tea.Cmd { rs.tb.ClearSelection(); return nil }
		o.stopped = func(*Model, string) tea.Cmd { rs.tb.ClearSelection(); return nil }
	}
	return a.startOp(o)
}

// fetchedText names the first ref change that git fetch reports. Those lines start with a space. The other lines, such as "From <url>", depend on the language of git.
func fetchedText(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if !strings.HasPrefix(l, " ") {
			continue
		}
		if l = strings.Join(strings.Fields(text.Clean(l)), " "); l != "" {
			return "Fetched: " + text.Truncate(l, fetchSummaryMax)
		}
	}
	return "Fetch: done"
}
