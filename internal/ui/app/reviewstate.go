package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

const (
	keyRvStale  = "review.stale"
	keyRvWrite  = "review.write."
	keyRvSubmit = "review.submit"
)

var (
	errNoDraft  = errors.New("no draft comment")
	errSnapshot = errors.New("read only")
)

type fileSig struct {
	mod  int64
	size int64
	ok   bool
}

func statDraft(path string) fileSig {
	fi, err := os.Stat(path)
	if err != nil {
		return fileSig{}
	}
	return fileSig{mod: fi.ModTime().UnixNano(), size: fi.Size(), ok: true}
}

// reviewState is the review of the application: the last loaded draft file and what depends on it.
// The target is the worktree, or the pull request of the view stack. setTarget changes the store.
type reviewState struct {
	target   review.Target
	epoch    uint64
	store    *review.Store
	rev      review.Review
	loaded   bool
	err      error
	sig      fileSig
	stale    map[string]bool
	fullRefs map[string]string
	head     git.Head
	headOK   bool

	checkBusy, checkDirty bool
	staleBusy, staleDirty bool

	gen     uint64
	applied uint64
	order   *atomic.Uint64
	writes  int
	pending map[string]func() tea.Cmd
}

func newReviewState(repo *git.Repo) *reviewState {
	rv := &reviewState{
		target:   review.Target{Kind: review.TargetWorktree},
		stale:    map[string]bool{},
		fullRefs: map[string]string{},
		order:    new(atomic.Uint64),
		pending:  map[string]func() tea.Cmd{},
	}
	if repo != nil {
		rv.store = review.Open(review.LocalPath(repo.GitDir()))
	}
	return rv
}

type rvChecked struct {
	era  uint64
	gen  uint64
	rev  review.Review
	err  error
	sig  fileSig
	same bool
}

type rvWritten struct {
	rev   review.Review
	ord   uint64
	store *review.Store
}

type rvStaleResult struct{ stale map[string]bool }

// sameReview reports whether two targets use the same draft file.
func sameReview(a, b review.Target) bool {
	return a.Kind == b.Kind && a.Forge == b.Forge && a.Remote == b.Remote && a.Number == b.Number && a.Host == b.Host && a.Repo == b.Repo
}

// syncTarget gives the review the target of the view stack: the pull request of its lowest pull request frame, or the worktree.
func (a *Model) syncTarget() tea.Cmd {
	want := review.Target{Kind: review.TargetWorktree}
	if c := a.stackPR(); c != nil {
		want = c.target
	}
	return a.setTarget(want)
}

// setTarget switches the review to the store of the target and loads it in a command.
// A result of the old store arrives later and is dropped: the generation, the epoch and the store tell it.
func (a *Model) setTarget(t review.Target) tea.Cmd {
	rv := a.rv
	if rv.store == nil {
		return nil
	}
	if sameReview(rv.target, t) {
		rv.target = t
		return nil
	}
	rv.target = t
	rv.store = review.StoreFor(a.repo.GitDir(), a.repo.CommonDir(), t)
	rv.rev, rv.loaded, rv.err, rv.sig = review.Review{}, false, nil, fileSig{}
	rv.stale = map[string]bool{}
	rv.gen++
	rv.epoch++
	a.invalidate(keyRvStale)
	rv.staleBusy = false
	return tea.Batch(a.reviewChanged(), a.reviewCheck())
}

// refAliases maps the ref name that a comment stores to the git ref that holds it.
func (a *Model) refAliases() map[string]string {
	if t := a.rv.target; t.Kind == review.TargetPullRequest {
		head := prHeadRef(t.Remote, t.Number)
		if pc := a.stackPR(); pc != nil && sameReview(t, pc.target) {
			head = pc.headSHA
		}
		return map[string]string{review.RefPRHead: head}
	}
	return nil
}

// promptHeader returns the header of an agent prompt for the current target.
func (a *Model) promptHeader() (review.Header, bool) {
	rv := a.rv
	switch {
	case rv.target.Kind == review.TargetPullRequest:
		return rv.target.Header(), true
	case rv.headOK:
		return reviewHeader(rv.head), true
	}
	return review.Header{}, false
}

// reviewCheck loads the draft file when its change time or size changed.
func (a *Model) reviewCheck() tea.Cmd {
	rv := a.rv
	if rv.store == nil {
		return nil
	}
	if rv.checkBusy {
		rv.checkDirty = true
		return nil
	}
	rv.checkBusy = true
	gen, loaded, prev, store, era := rv.gen, rv.loaded, rv.sig, rv.store, a.seqFloor
	return func() tea.Msg {
		sig := statDraft(store.Path())
		if loaded && sig == prev {
			return rvChecked{era: era, same: true}
		}
		r, err := store.Load()
		return rvChecked{era: era, gen: gen, rev: r, err: err, sig: sig}
	}
}

// reviewRefresh checks the draft file. It computes the stale flags again when the change can alter them.
func (a *Model) reviewRefresh(why refreshReason) tea.Cmd {
	cmds := []tea.Cmd{a.reviewCheck()}
	if why != refreshRefs || a.rv.hasRefComment() {
		cmds = append(cmds, a.reviewStale())
	}
	return tea.Batch(cmds...)
}

func (rv *reviewState) hasRefComment() bool {
	for _, c := range rv.rev.Comments {
		if c.Source.Kind == review.SourceCommit && c.Source.Ref != "" {
			return true
		}
	}
	return false
}

// reviewUpdate handles the messages of the review. It returns false for any other message.
func (a *Model) reviewUpdate(msg tea.Msg) (tea.Cmd, bool) {
	rv := a.rv
	switch m := msg.(type) {
	case rvChecked:
		if m.era != a.seqFloor {
			return nil, true
		}
		rv.checkBusy = false
		var cmds []tea.Cmd
		if !m.same && m.gen == rv.gen {
			cmds = append(cmds, a.reviewLoaded(m.rev, m.err, m.sig))
		}
		if rv.checkDirty {
			rv.checkDirty = false
			cmds = append(cmds, a.reviewCheck())
		}
		return tea.Batch(cmds...), true
	case loaded[rvWritten]:
		if !strings.HasPrefix(m.key, keyRvWrite) {
			return nil, false
		}
		done := rv.pending[m.key]
		delete(rv.pending, m.key)
		delete(a.seqs, m.key)
		if m.value.store != rv.store {
			return a.boxResult(m.key, m.err), true
		}
		if m.err != nil {
			return tea.Batch(a.reviewWriteFailed(m.err), a.boxResult(m.key, m.err)), true
		}
		cmds := []tea.Cmd{a.boxResult(m.key, nil)}
		if m.value.ord > rv.applied {
			rv.applied = m.value.ord
			cmds = append(cmds, a.reviewLoaded(m.value.rev, nil, fileSig{}))
		}
		if done != nil {
			cmds = append(cmds, done())
		}
		return tea.Batch(cmds...), true
	case loaded[rvStaleResult]:
		if m.key != keyRvStale {
			return nil, false
		}
		if m.seq <= a.seqFloor {
			return nil, true
		}
		rv.staleBusy = false
		var cmds []tea.Cmd
		if a.current(m.key, m.seq) && m.err == nil && !reflect.DeepEqual(rv.stale, m.value.stale) {
			rv.stale = m.value.stale
			cmds = append(cmds, a.reviewChanged())
		}
		if rv.staleDirty {
			rv.staleDirty = false
			cmds = append(cmds, a.reviewStale())
		}
		return tea.Batch(cmds...), true
	case loaded[submitViewer]:
		if m.key != keyPrViewer {
			return nil, false
		}
		return a.onSubmitViewer(m), true
	case loaded[submitPlanned]:
		if m.key != keyPrPlan {
			return nil, false
		}
		return a.onSubmitPlan(m), true
	case loaded[submitData]:
		if m.key != keyRvSubmit {
			return nil, false
		}
		if !a.current(m.key, m.seq) || (m.err == nil && m.value.epoch != rv.epoch) {
			return nil, true
		}
		if m.err != nil {
			return a.reviewWriteFailed(m.err), true
		}
		return a.copySubmit(m.value), true
	}
	return nil, false
}

func (a *Model) reviewLoaded(rev review.Review, err error, sig fileSig) tea.Cmd {
	rv := a.rv
	rv.gen++
	was := rv.loaded
	rv.loaded, rv.sig = true, sig
	if err != nil {
		rv.err = err
		return a.reviewFail(err)
	}
	rv.err = nil
	same := was && reflect.DeepEqual(rv.rev, rev)
	rv.rev = rev
	if same {
		return nil
	}
	return tea.Batch(a.reviewChanged(), a.reviewStale())
}

func (a *Model) reviewFail(err error) tea.Cmd {
	var mismatch *review.TargetMismatchError
	if errors.As(err, &mismatch) {
		return a.warn(err.Error())
	}
	return a.setMessage(chrome.Failure, "Review: "+firstLine(err))
}

func (a *Model) reviewWriteFailed(err error) tea.Cmd {
	switch {
	case errors.Is(err, review.ErrNotFound):
		return a.warn("The comment does not exist")
	case errors.Is(err, review.ErrNotSent):
		return a.warn("The comment is not sent")
	case errors.Is(err, errNoDraft):
		return a.warn("No draft comment")
	}
	return a.reviewFail(err)
}

// reviewWrite changes the draft file in a command. After the change, done runs with the new state in place.
func (a *Model) reviewWrite(prep func(ctx context.Context) error, fn func(*review.Review) error, done func() tea.Cmd) tea.Cmd {
	rv := a.rv
	if rv.store == nil {
		return a.boxRefuse("No repository")
	}
	rv.writes++
	key := keyRvWrite + strconv.Itoa(rv.writes)
	rv.pending[key] = done
	store, order := rv.store, rv.order
	return load(a, key, func(ctx context.Context) (rvWritten, error) {
		if prep != nil {
			if err := prep(ctx); err != nil {
				return rvWritten{}, err
			}
		}
		var ord uint64
		r, err := store.Update(func(r *review.Review) error {
			ord = order.Add(1)
			return fn(r)
		})
		return rvWritten{rev: r, ord: ord, store: store}, err
	})
}

// reviewChanged gives each screen of the stack the new comments.
func (a *Model) reviewChanged() tea.Cmd {
	var cmds []tea.Cmd
	for _, f := range a.stack {
		switch s := f.scr.(type) {
		case *diffScreen:
			cmds = append(cmds, s.reviewChanged(a))
		case *reviewScreen:
			s.rebuild(a)
		}
	}
	cmds = append(cmds, a.notInDiffCheck())
	return tea.Batch(cmds...)
}

// reviewStale computes the stale flag of each comment.
func (a *Model) reviewStale() tea.Cmd {
	rv := a.rv
	if rv.store == nil {
		return nil
	}
	if rv.staleBusy {
		rv.staleDirty = true
		return nil
	}
	rv.staleBusy = true
	cs := append([]review.Comment(nil), rv.rev.Comments...)
	repo, alias := a.repo, a.refAliases()
	return load(a, keyRvStale, func(ctx context.Context) (rvStaleResult, error) {
		return rvStaleResult{stale: staleSet(ctx, repo, cs, alias)}, nil
	})
}

type staleKey struct {
	kind review.SourceKind
	ref  string
	path string
}

type staleBlob struct {
	data []byte
	ok   bool
}

// staleSet reads each (path, source) once.
func staleSet(ctx context.Context, repo *git.Repo, cs []review.Comment, alias map[string]string) map[string]bool {
	blobs := map[staleKey]staleBlob{}
	refs := map[string]string{}
	out := map[string]bool{}
	for _, c := range cs {
		if c.Source.Kind == review.SourceCommit && c.Source.Ref == "" {
			continue
		}
		k := staleKey{kind: c.Source.Kind, ref: c.Source.Ref, path: c.Path}
		b, seen := blobs[k]
		if !seen {
			b = readSource(ctx, repo, c, refs, alias)
			blobs[k] = b
		}
		if review.IsStale(c, b.data, b.ok) {
			out[c.ID] = true
		}
	}
	return out
}

func readSource(ctx context.Context, repo *git.Repo, c review.Comment, refs, alias map[string]string) staleBlob {
	if !filepath.IsLocal(c.Path) {
		return staleBlob{}
	}
	var side git.Side
	rev := ""
	switch c.Source.Kind {
	case review.SourceWorktree:
		side = git.Worktree()
	case review.SourceIndex:
		side = git.Index()
	case review.SourceCommit:
		hash, seen := refs[c.Source.Ref]
		if !seen {
			var err error
			name := c.Source.Ref
			if to, ok := alias[name]; ok {
				name = to
			}
			if hash, err = repo.ResolveRef(ctx, name); err != nil {
				hash = ""
			}
			refs[c.Source.Ref] = hash
		}
		if hash == "" {
			return staleBlob{}
		}
		side, rev = git.Side{Kind: git.SideRef}, hash
	default:
		return staleBlob{}
	}
	data, err := repo.Blob(ctx, side, rev, c.Path)
	if err != nil {
		return staleBlob{}
	}
	return staleBlob{data: data, ok: true}
}

// sideIDs returns the two sides of a resolved pair as the review sees them.
func (a *Model) sideIDs(rp git.Resolved) (base, compare review.SideID) {
	compare = review.SideID{Kind: review.SourceCommit, Hash: rp.CompareRev, Ref: a.rv.fullRefs[rp.Pair.Compare.Ref]}
	base = review.SideID{Kind: review.SourceCommit, Hash: rp.BaseRev}
	if pc := a.stackPR(); pc != nil && rp.Pair.Kind == git.PairSides && sameReview(a.rv.target, pc.target) &&
		rp.Pair.Compare.Kind == git.SideRef && rp.Pair.Compare.Ref == pc.headSHA {
		compare.Ref = review.RefPRHead
	}
	if rp.Pair.Kind == git.PairSides {
		switch rp.Pair.Compare.Kind {
		case git.SideWorktree:
			compare = review.SideID{Kind: review.SourceWorktree}
		case git.SideIndex:
			compare = review.SideID{Kind: review.SourceIndex}
		}
		switch rp.Pair.Base.Kind {
		case git.SideWorktree:
			base = review.SideID{Kind: review.SourceWorktree}
		case git.SideIndex:
			base = review.SideID{Kind: review.SourceIndex}
		}
	}
	return base, compare
}

// fullBranch returns the full branch name of a compare side, or "".
func fullBranch(ctx context.Context, repo *git.Repo, side git.Side) string {
	if side.Kind != git.SideRef {
		return ""
	}
	name, err := repo.FullRefName(ctx, side.Ref)
	if err != nil || !(strings.HasPrefix(name, "refs/heads/") || strings.HasPrefix(name, "refs/remotes/")) {
		return ""
	}
	return name
}

// noteResolved keeps what the resolve of a diff screen found.
func (a *Model) noteResolved(rp git.Resolved, head git.Head, fullRef string) {
	a.rv.head, a.rv.headOK = head, true
	if rp.Pair.Compare.Kind == git.SideRef {
		a.rv.fullRefs[rp.Pair.Compare.Ref] = fullRef
	}
}

func reviewHeader(head git.Head) review.Header {
	if head.Detached || head.Branch == "" {
		return review.Header{ShortHash: head.Short}
	}
	return review.Header{Branch: head.Branch}
}
