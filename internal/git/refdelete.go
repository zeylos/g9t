package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	ErrNothingToDelete = errors.New("Nothing is selected. g9t deletes nothing.")
	ErrDeleteDuplicate = errors.New("The same entry is selected two times. g9t deletes nothing.")
)

// CurrentBranchError means that a delete request names the current branch.
type CurrentBranchError struct{ Name string }

func (e *CurrentBranchError) Error() string {
	return e.Name + " is the current branch. g9t does not delete it."
}

// WorktreeBranchError means that a worktree uses a branch of a delete request.
type WorktreeBranchError struct{ Name string }

func (e *WorktreeBranchError) Error() string {
	return "A worktree uses the branch " + e.Name + ". g9t does not delete it."
}

// BadRefError means that a delete request has a ref that g9t does not delete.
type BadRefError struct{ Ref string }

func (e *BadRefError) Error() string {
	return "The ref " + strconv.Quote(e.Ref) + " is not a valid local ref. g9t does not delete it."
}

// DeleteItem is one entry that a delete removes.
type DeleteItem struct {
	Ref   string // full ref name; for a stash entry the name at check time, "stash@{2}"
	Name  string // short name, or "stash@{2}"
	Hash  string // full hash of the object that the ref names; the run compares it
	Short string // short form of the commit hash that the table shows
	// ObjectShort is the short form of Hash, the object that the ref names. For an annotated tag it is the tag object. Tags only.
	ObjectShort string
	Subject     string
	Annotated   bool // tags only
}

func checkDeleteRefs(want []RefAt, prefix string) error {
	if len(want) == 0 {
		return ErrNothingToDelete
	}
	seen := make(map[string]bool, len(want))
	for _, w := range want {
		name, ok := strings.CutPrefix(w.Ref, prefix)
		if !ok || badName(name) {
			return &BadRefError{Ref: w.Ref}
		}
		if seen[w.Ref] {
			return ErrDeleteDuplicate
		}
		seen[w.Ref] = true
	}
	return nil
}

// readRef returns the object that ref names, or "" when the ref does not exist.
func (r *Repo) readRef(ctx context.Context, ref string) (string, error) {
	args := []string{"rev-parse", "--verify", "--quiet", "--end-of-options", ref}
	res, err := r.result(ctx, args...)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", nil
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// refGone tells if the ref does not exist: git exits with 1 and prints nothing. Each other answer is "not known".
func (r *Repo) refGone(ctx context.Context, ref string) (bool, error) {
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", "--end-of-options", ref)
	if err != nil {
		return false, err
	}
	return res.ExitCode == 1 && len(res.Stdout) == 0 && len(res.Stderr) == 0, nil
}

func (r *Repo) deleteEach(ctx context.Context, items []DeleteItem, changed error, del func(DeleteItem) []string) (done []DeleteItem, out string, err error) {
	var outs []string
	for _, it := range items {
		cur, rerr := r.readRef(ctx, it.Ref)
		if rerr != nil {
			return done, strings.Join(outs, "\n"), rerr
		}
		if cur == "" || cur != it.Hash {
			return done, strings.Join(outs, "\n"), changed
		}
		// A short window stays between the last check and the command.
		text, werr := r.runWrite(ctx, "", nil, del(it)...)
		if text != "" {
			outs = append(outs, text)
		}
		if werr != nil {
			if ctx.Err() != nil {
				rctx, cancel := rereadContext(ctx)
				gone, rerr := r.refGone(rctx, it.Ref)
				cancel()
				if rerr == nil && gone {
					done = append(done, it)
				}
			} else if cur, rerr := r.readRef(ctx, it.Ref); rerr == nil && cur != it.Hash {
				werr = changed
			}
			return done, strings.Join(outs, "\n"), werr
		}
		done = append(done, it)
	}
	return done, strings.Join(outs, "\n"), nil
}

// rereadContext returns a context for a read after a stop. The stop context is cancelled, and git can have made the change before it stopped.
func rereadContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), rereadTimeout)
}

const rereadTimeout = 5 * time.Second

type stashRow struct{ name, hash, short, subject string }

func (r *Repo) stashRows(ctx context.Context) ([]stashRow, error) {
	out, err := r.run(ctx, "stash", "list", "-z", "--format=%gd%x00%H%x00%h%x00%gs")
	if err != nil {
		return nil, err
	}
	recs, err := records(out, 4)
	if err != nil {
		return nil, err
	}
	rows := make([]stashRow, len(recs))
	for i, f := range recs {
		rows[i] = stashRow{f[0], f[1], f[2], f[3]}
	}
	return rows, nil
}

func stashIndex(name string) (int, bool) {
	n, ok := strings.CutPrefix(name, "stash@{")
	if !ok {
		return 0, false
	}
	n, ok = strings.CutSuffix(n, "}")
	if !ok {
		return 0, false
	}
	i, err := strconv.Atoi(n)
	return i, err == nil && i >= 0
}

func checkStashHashes(hashes []string) error {
	if len(hashes) == 0 {
		return ErrNothingToDelete
	}
	seen := make(map[string]bool, len(hashes))
	for _, h := range hashes {
		if seen[h] {
			return ErrDeleteDuplicate
		}
		seen[h] = true
	}
	return nil
}

// stashPlan maps each hash to its present row. A hash that is missing or that the list has two times gives ErrStashChanged.
func (r *Repo) stashPlan(ctx context.Context, hashes []string) ([]stashRow, error) {
	if err := checkStashHashes(hashes); err != nil {
		return nil, err
	}
	rows, err := r.stashRows(ctx)
	if err != nil {
		return nil, err
	}
	plan := make([]stashRow, 0, len(hashes))
	for _, h := range hashes {
		var found []stashRow
		for _, row := range rows {
			if row.hash == h {
				found = append(found, row)
			}
		}
		if len(found) != 1 {
			return nil, ErrStashChanged
		}
		plan = append(plan, found[0])
	}
	return plan, nil
}

// StashDropCheck describes the stash entries with the hashes. It runs no write command.
func (r *Repo) StashDropCheck(ctx context.Context, hashes []string) ([]DeleteItem, error) {
	plan, err := r.stashPlan(ctx, hashes)
	if err != nil {
		return nil, err
	}
	items := make([]DeleteItem, len(plan))
	for i, row := range plan {
		items[i] = DeleteItem{Ref: row.name, Name: row.name, Hash: row.hash, Short: row.short, Subject: row.subject}
	}
	return items, nil
}

// StashDropRun drops the entries, the highest index first. The hash decides, not the name that the check gave.
func (r *Repo) StashDropRun(ctx context.Context, items []DeleteItem) (done []DeleteItem, out string, err error) {
	hashes := make([]string, len(items))
	for i, it := range items {
		hashes[i] = it.Hash
	}
	plan, err := r.stashPlan(ctx, hashes)
	if err != nil {
		return nil, "", err
	}
	order := make([]int, len(items))
	index := make([]int, len(items))
	for i, row := range plan {
		n, ok := stashIndex(row.name)
		if !ok {
			return nil, "", fmt.Errorf("unexpected stash name %q", row.name)
		}
		order[i], index[i] = i, n
	}
	slices.SortFunc(order, func(a, b int) int { return index[b] - index[a] })
	deleted := make(map[int]bool, len(items))
	var outs []string
	finish := func(err error) ([]DeleteItem, string, error) {
		for i, it := range items {
			if deleted[i] {
				// The name that the entry had when it was dropped, not the name of the check.
				it.Name, it.Ref = plan[i].name, plan[i].name
				done = append(done, it)
			}
		}
		return done, strings.Join(outs, "\n"), err
	}
	for _, i := range order {
		name := plan[i].name
		cur, rerr := r.readRef(ctx, name)
		if rerr != nil {
			return finish(rerr)
		}
		if cur != items[i].Hash {
			return finish(ErrStashChanged)
		}
		text, werr := r.runWrite(ctx, "", nil, "stash", "drop", "--end-of-options", name)
		if text != "" {
			outs = append(outs, text)
		}
		if werr != nil {
			if ctx.Err() != nil {
				rctx, cancel := rereadContext(ctx)
				rows, rerr := r.stashRows(rctx)
				cancel()
				if rerr == nil && !slices.ContainsFunc(rows, func(row stashRow) bool { return row.hash == items[i].Hash }) {
					deleted[i] = true
				}
			}
			return finish(werr)
		}
		deleted[i] = true
	}
	return finish(nil)
}

// worktreeBranches returns the full refs that the worktrees have checked out.
func (r *Repo) worktreeBranches(ctx context.Context) (map[string]bool, error) {
	out, err := r.run(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if ref, ok := strings.CutPrefix(line, "branch "); ok {
			used[ref] = true
		}
	}
	return used, nil
}

// BranchDeleteCheck describes the local branches that a delete removes. It runs no write command.
func (r *Repo) BranchDeleteCheck(ctx context.Context, want []RefAt) ([]DeleteItem, error) {
	if err := checkDeleteRefs(want, "refs/heads/"); err != nil {
		return nil, err
	}
	current, err := r.headRef(ctx)
	if err != nil {
		return nil, err
	}
	used, err := r.worktreeBranches(ctx)
	if err != nil {
		return nil, err
	}
	for _, w := range want {
		name := strings.TrimPrefix(w.Ref, "refs/heads/")
		if w.Ref == current {
			return nil, &CurrentBranchError{Name: name}
		}
		if used[w.Ref] {
			return nil, &WorktreeBranchError{Name: name}
		}
	}
	out, err := r.run(ctx, "for-each-ref", "--format="+branchFormat, "refs/heads")
	if err != nil {
		return nil, err
	}
	recs, err := records(out, 8)
	if err != nil {
		return nil, err
	}
	rows := make(map[string][]string, len(recs))
	for _, f := range recs {
		rows[f[0]] = f
	}
	items := make([]DeleteItem, len(want))
	for i, w := range want {
		f, ok := rows[w.Ref]
		if !ok || f[6] != "" || w.Hash == "" || f[1] != w.Hash {
			return nil, ErrBranchesChanged
		}
		items[i] = DeleteItem{Ref: w.Ref, Name: strings.TrimPrefix(w.Ref, "refs/heads/"), Hash: f[1], Short: f[2], Subject: f[7]}
	}
	return items, nil
}

// BranchDeleteRun deletes the branches with git branch -D after a new check of the whole request.
func (r *Repo) BranchDeleteRun(ctx context.Context, items []DeleteItem) (done []DeleteItem, out string, err error) {
	want := make([]RefAt, len(items))
	for i, it := range items {
		want[i] = RefAt{Ref: it.Ref, Hash: it.Hash}
	}
	if _, err := r.BranchDeleteCheck(ctx, want); err != nil {
		return nil, "", err
	}
	return r.deleteEach(ctx, items, ErrBranchesChanged, func(it DeleteItem) []string {
		return []string{"branch", "-D", "--end-of-options", strings.TrimPrefix(it.Ref, "refs/heads/")}
	})
}

type tagRow struct {
	item   DeleteItem
	commit string
}

func (r *Repo) tagRows(ctx context.Context) (map[string]tagRow, error) {
	out, err := r.run(ctx, "for-each-ref", "--format="+tagFormat, "refs/tags")
	if err != nil {
		return nil, err
	}
	recs, err := records(out, 9)
	if err != nil {
		return nil, err
	}
	rows := make(map[string]tagRow, len(recs))
	for _, f := range recs {
		it := DeleteItem{Ref: f[0], Name: strings.TrimPrefix(f[0], "refs/tags/"), Hash: f[2], Subject: f[8]}
		var commit string
		switch {
		case f[1] == "commit":
			commit, it.Short, it.ObjectShort = f[2], f[3], f[3]
		case f[1] == "tag" && f[4] == "commit":
			commit, it.Short, it.Annotated, it.ObjectShort = f[5], f[6], true, f[3]
		default:
			continue
		}
		rows[f[0]] = tagRow{item: it, commit: commit}
	}
	return rows, nil
}

// TagDeleteCheck describes the local tags that a delete removes. It runs no write command.
func (r *Repo) TagDeleteCheck(ctx context.Context, want []RefAt) ([]DeleteItem, error) {
	if err := checkDeleteRefs(want, "refs/tags/"); err != nil {
		return nil, err
	}
	rows, err := r.tagRows(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]DeleteItem, len(want))
	for i, w := range want {
		row, ok := rows[w.Ref]
		if !ok || w.Hash == "" || row.commit != w.Hash {
			return nil, ErrTagsChanged
		}
		items[i] = row.item
	}
	return items, nil
}

// TagDeleteRun deletes the tags with git update-ref -d, which compares the old value and deletes in one step, after a new check of the whole request.
func (r *Repo) TagDeleteRun(ctx context.Context, items []DeleteItem) (done []DeleteItem, out string, err error) {
	want := make([]RefAt, len(items))
	for i, it := range items {
		want[i] = RefAt{Ref: it.Ref}
	}
	if err := checkDeleteRefs(want, "refs/tags/"); err != nil {
		return nil, "", err
	}
	rows, err := r.tagRows(ctx)
	if err != nil {
		return nil, "", err
	}
	for _, it := range items {
		row, ok := rows[it.Ref]
		if !ok || row.item.Hash != it.Hash || row.item.Annotated != it.Annotated {
			return nil, "", ErrTagsChanged
		}
	}
	return r.deleteEach(ctx, items, ErrTagsChanged, func(it DeleteItem) []string {
		return []string{"update-ref", "-d", "--no-deref", "--end-of-options", it.Ref, it.Hash}
	})
}

// reachesAsked tells if a chain of symbolic refs that starts at target ends in an asked ref. An empty target is not a symbolic ref. A cycle gives false.
func reachesAsked(asked map[string]bool, symrefs map[string]string, target string) bool {
	var visited map[string]bool
	for target != "" {
		if asked[target] {
			return true
		}
		if visited[target] {
			return false
		}
		if visited == nil {
			visited = map[string]bool{}
		}
		visited[target] = true
		target = symrefs[target]
	}
	return false
}

// OnlyReachable returns, for each ref of refs, the number of commits that the ref reaches and that no ref outside refs reaches.
// The other refs are each ref of the repository that is not in refs, and HEAD. A symbolic ref to a ref of refs is not an other ref.
func (r *Repo) OnlyReachable(ctx context.Context, refs []string) (map[string]int, error) {
	if len(refs) == 0 {
		return nil, ErrNothingToDelete
	}
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(symref)%00")
	if err != nil {
		return nil, err
	}
	recs, err := records(out, 3)
	if err != nil {
		return nil, err
	}
	symrefs := make(map[string]string, len(recs))
	for _, f := range recs {
		symrefs[f[0]] = f[2]
	}
	asked := make(map[string]bool, len(refs))
	for _, ref := range refs {
		asked[ref] = true
	}
	hashes := make(map[string]string, len(refs))
	var others strings.Builder
	seen := map[string]bool{}
	addOther := func(hash string) {
		if !seen[hash] {
			seen[hash] = true
			others.WriteString(hash + "\n")
		}
	}
	for _, f := range recs {
		if asked[f[0]] {
			hashes[f[0]] = f[1]
		} else if !reachesAsked(asked, symrefs, f[2]) {
			addOther(f[1])
		}
	}
	if head, err := r.readRef(ctx, "HEAD"); err != nil {
		return nil, err
	} else if head != "" {
		addOther(head)
	}
	counts := make(map[string]int, len(refs))
	for _, ref := range refs {
		hash, ok := hashes[ref]
		if !ok {
			return nil, &RefNotFoundError{Name: ref}
		}
		stdin := hash + "\n--not\n" + others.String()
		// Replace refs and grafts would hide commits. A ref with a missing object would stop the count.
		args := []string{"--no-replace-objects", "rev-list", "--count", "--ignore-missing", "--stdin"}
		res, err := r.result(withStdin(ctx, stdin), args...)
		if err != nil {
			return nil, err
		}
		if res.ExitCode != 0 {
			return nil, newError(args, res)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(res.Stdout)))
		if err != nil {
			return nil, fmt.Errorf("unexpected output of git rev-list: %q", res.Stdout)
		}
		counts[ref] = n
	}
	return counts, nil
}
