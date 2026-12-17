package app

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/text"
)

// prContext describes the pull request that a group of views of the stack belongs to.
// The first view of the group has it in frame.pr. Get it with Model.stackPR.
type prContext struct {
	client *forgeClient
	// pr is the pull request as the forge reported it. Its texts are not cleaned.
	pr forge.PR
	// target is the review target, with cleaned texts.
	target review.Target
	// headRef and baseRef are the local refs that the fetch wrote. Only headRef keeps the objects alive: every read uses a hash.
	headRef, baseRef string
	// headSHA and baseSHA are the commits that headRef and baseRef had after the fetch.
	headSHA, baseSHA string
	// th holds the threads of the forge and the flags "not in diff".
	th threadState
}

func newPRContext(cl *forgeClient, pr forge.PR, headSHA, baseSHA string) *prContext {
	r := cl.repo
	return &prContext{
		client:  cl,
		pr:      pr,
		headRef: prHeadRef(r.Remote, pr.Number),
		baseRef: "refs/remotes/" + r.Remote + "/" + pr.BaseBranch,
		headSHA: headSHA,
		baseSHA: baseSHA,
		target: review.Target{
			Kind:       review.TargetPullRequest,
			Remote:     r.Remote,
			Number:     pr.Number,
			Forge:      string(r.Kind),
			Host:       r.Host,
			Repo:       r.Path,
			HeadBranch: text.Clean(pr.HeadBranch),
			BaseBranch: text.Clean(pr.BaseBranch),
			Title:      text.Clean(pr.Title),
		},
	}
}

// noun returns "pull request" or "merge request".
func (c *prContext) noun() string { return c.client.repo.Kind.Noun() }

// number returns "#12" or "!12".
func (c *prContext) number() string { return c.client.repo.Ref(c.pr.Number) }

func (c *prContext) pair() git.Pair {
	return git.Pair{Kind: git.PairSides, Base: git.Ref(c.baseSHA), Compare: git.Ref(c.headSHA)}
}

// labels returns the Base and Compare texts of the legend.
func (c *prContext) labels() (base, compare string) {
	return c.target.BaseBranch, c.number() + " " + c.target.HeadBranch
}

// stackPR returns the pull request of the view stack: the one of the lowest frame that has one.
func (a *Model) stackPR() *prContext {
	for _, f := range a.stack {
		if f.pr != nil {
			return f.pr
		}
	}
	return nil
}

// pushKeysAllowed tells whether the push keys work: no screen of a pull request group has them.
func (a *Model) pushKeysAllowed() bool { return a.stackPR() == nil }

type prFetched struct {
	head, base string
	pr         forge.PR
	retargeted bool
}

func retargetedText(noun string) string {
	return "The " + noun + " has a new target branch. Open it again."
}

// fetchPR runs the fetch of the head and the target branch as a write action. On success, then gets the context of the pull request.
func (a *Model) fetchPR(from screen, cl *forgeClient, pr forge.PR, then func(a *Model, c *prContext) tea.Cmd) tea.Cmd {
	if !git.ValidBranchName(pr.BaseBranch) {
		return a.warn("The target branch name is not valid")
	}
	remote, number := cl.repo.Remote, pr.Number
	ref := cl.repo.Ref(number)
	headRef := prHeadRef(remote, number)
	baseRef := "refs/remotes/" + remote + "/" + pr.BaseBranch
	specs := []string{
		"+" + cl.f.HeadRef(number) + ":" + headRef,
		"+refs/heads/" + pr.BaseBranch + ":" + baseRef,
	}
	var res prFetched
	return a.startOp(op{
		label:   "Fetch " + ref,
		refresh: refreshRefs,
		run: func(ctx context.Context) (string, error) {
			out, err := a.repo.FetchRefs(ctx, remote, specs...)
			if err != nil {
				return out, err
			}
			head, err := a.repo.ResolveRef(ctx, headRef)
			if err != nil {
				return out, err
			}
			base, err := a.repo.ResolveRef(ctx, baseRef)
			if err != nil {
				return out, err
			}
			res = prFetched{head: head, base: base, pr: pr}
			if head != pr.HeadSHA {
				if fresh, gerr := cl.f.Get(ctx, number); gerr == nil {
					res.pr = fresh
					res.retargeted = fresh.BaseBranch != pr.BaseBranch
				}
			}
			return out, nil
		},
		summary: func(out string, _ error) string {
			// The text of git depends on the language. The name of the missing ref does not.
			switch {
			case strings.Contains(out, cl.f.HeadRef(number)):
				return "The remote has no head for " + ref
			case strings.Contains(out, "refs/heads/"+pr.BaseBranch):
				return "The remote has no branch " + pr.BaseBranch
			}
			return ""
		},
		success: func(a *Model, _ string) tea.Cmd {
			if res.retargeted {
				cmd := a.warn(retargetedText(cl.repo.Kind.Noun()))
				if ps, ok := from.(*prScreen); ok && a.top() == from && !a.stackLocked() {
					cmd = tea.Batch(cmd, ps.reloadRows(a))
				}
				return cmd
			}
			if a.top() != from || a.stackLocked() {
				return a.info("Fetched " + ref)
			}
			return then(a, newPRContext(cl, res.pr, res.head, res.base))
		},
	})
}

// showPRDiff pushes the diff view of the pull request. The pair is the target branch against the fetched head.
func (a *Model) showPRDiff(c *prContext) tea.Cmd {
	base, compare := c.labels()
	cmd := a.showDiffAt(c.pair(), base, compare, modePush, nil)
	a.opening.pr = c
	return cmd
}

// showPRCommits pushes the commit table of the commits that are in the pull request and not in the target branch.
func (a *Model) showPRCommits(c *prContext) tea.Cmd {
	s := newTableScreen(a, kindCommits, c.headSHA, c.number())
	s.exclude = c.baseSHA
	return a.pushPR(s, c)
}
