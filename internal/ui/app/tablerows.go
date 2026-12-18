package app

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/table"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	idUnstaged = "pseudo:unstaged"
	idStaged   = "pseudo:staged"
)

type rowKind int

const (
	rowUnstaged rowKind = iota
	rowStaged
	rowBranch
	rowTag
	rowCommit
	rowStash
	rowRemoteTag
)

// rowInfo is the data behind one table row. ref is the name that git gets; it is empty for the two first rows.
type rowInfo struct {
	kind    rowKind
	id      string
	ref     string
	name    string
	hash    string
	subject string
	current bool
	commit  git.Commit
	tag     git.Tag
	cells   []string
	dim     bool
	pushed  bool
	// missing is true for a remote tag row whose commit is not in the repository.
	missing bool
}

type tableData struct {
	head     git.Head
	branches []git.Branch
	tags     []git.Tag
	commits  []git.Commit
	stashes  []git.Stash
	limit    int
	scoped   bool
	signs    bool
	push     pushState
	// remoteTags are the tags of the remotes that g9t read. remoteRead is the oldest read time among them.
	remoteTags []remoteTagItem
	remoteRead time.Time
	// remoteUnread are the configured remotes with no read time.
	remoteUnread []string
}

func buildRows(kind string, d tableData, now time.Time) []rowInfo {
	var out []rowInfo
	switch kind {
	case kindBranches:
		if !d.scoped {
			out = append(out,
				rowInfo{kind: rowUnstaged, id: idUnstaged, name: "Unstaged changes", dim: true,
					cells: []string{"", "Unstaged changes", "", "", "Working tree against the index"}},
				rowInfo{kind: rowStaged, id: idStaged, name: "Staged changes", dim: true,
					cells: []string{"", "Staged changes", "", "", "Index against HEAD"}},
			)
		}
		for _, b := range d.branches {
			cur := ""
			if b.Current {
				cur = "*"
			}
			out = append(out, rowInfo{
				kind: rowBranch, id: b.Ref, ref: b.Ref, name: text.Clean(b.Name), hash: b.Hash, subject: b.Subject, current: b.Current,
				cells: []string{cur, b.Name, b.Upstream, age(now, b.Time), b.Subject},
			})
		}
	case kindTags:
		for _, t := range d.tags {
			out = append(out, rowInfo{
				kind: rowTag, id: t.Ref, ref: t.Ref, name: text.Clean(t.Name), hash: t.Hash, subject: t.Subject, tag: t,
				cells: []string{t.Name, t.Short, age(now, t.Time), t.Subject},
			})
		}
		for _, it := range d.remoteTags {
			out = append(out, remoteTagRow(it, now))
		}
	case kindCommits:
		for _, c := range d.commits {
			out = append(out, rowInfo{
				kind: rowCommit, id: c.Hash, ref: c.Hash, name: text.Clean(c.Short), hash: c.Hash, subject: c.Subject, commit: c,
				cells: []string{c.Short, c.Author, age(now, c.Time), c.Subject}, pushed: d.push.pushed(c.Hash),
			})
		}
	case kindStash:
		for _, st := range d.stashes {
			out = append(out, rowInfo{
				kind: rowStash, id: st.Hash, ref: st.Hash, name: text.Clean(st.Name), hash: st.Hash, subject: st.Subject,
				cells: []string{st.Name, st.Branch, age(now, st.Time), st.Subject},
			})
		}
	}
	return out
}

func tableRows(infos []rowInfo, th *theme.Theme) []table.Row {
	rows := make([]table.Row, len(infos))
	pushed := map[int]lipgloss.Style{0: th.TablePushed}
	for i, r := range infos {
		rows[i] = table.Row{ID: r.id, Cells: r.cells, Dim: r.dim}
		if r.pushed {
			rows[i].CellStyles = pushed
		}
	}
	return rows
}

func tableColumns(kind string, th *theme.Theme) []table.Column {
	ageCol := table.Column{Title: "AGE", Style: th.TableDim}
	subject := table.Column{Title: "SUBJECT"}
	switch kind {
	case kindBranches:
		return []table.Column{
			{Style: th.TableCurrent},
			{Title: "BRANCH", Max: 40, Style: th.TableName},
			{Title: "UPSTREAM", Max: 30, Style: th.TableDim},
			ageCol, subject,
		}
	case kindTags:
		return []table.Column{
			{Title: "TAG", Max: 40, Style: th.TableName},
			{Title: "HASH", Style: th.TableID},
			ageCol, subject,
		}
	case kindCommits:
		return []table.Column{
			{Title: "HASH", Style: th.TableID},
			{Title: "AUTHOR", Max: 20, Style: th.TableName},
			ageCol, subject,
		}
	}
	return []table.Column{
		{Title: "STASH", Style: th.TableName},
		{Title: "BRANCH", Max: 40, Style: th.TableDim},
		ageCol, subject,
	}
}

func emptyText(kind string) string {
	switch kind {
	case kindBranches:
		return "No branches"
	case kindTags:
		return "No tags"
	case kindCommits:
		return "No commits"
	}
	return "No stash entries"
}

// target is the diff that <CR> on a row opens. bl and cl are the labels for the diff view; an empty label means its default.
type target struct {
	pair     git.Pair
	bl, cl   string
	usesMark bool
	headBase bool // the base is HEAD: the legend shows the live name of the current branch
	// check lists the commits of remote rows that the preview needs: the load asks git for them first.
	check []string
}

func sidesPair(base, compare git.Side) git.Pair {
	return git.Pair{Kind: git.PairSides, Base: base, Compare: compare}
}

func (r *rowInfo) compareLabel() string {
	switch r.kind {
	case rowCommit:
		return commitLabel(r.commit)
	case rowStash:
		return strings.TrimSpace(r.name + " " + text.Clean(r.subject))
	}
	return r.name
}

func commitLabel(c git.Commit) string {
	return strings.TrimSpace(text.Clean(c.Short) + " " + text.Clean(c.Subject))
}

func parentLabel(c git.Commit) string {
	if len(c.Parents) == 0 {
		return "root"
	}
	p := c.Parents[0]
	return p[:min(max(len(c.Short), 7), len(p))]
}

func rowTarget(r *rowInfo, mark tableMark) target {
	switch r.kind {
	case rowUnstaged:
		if mark.set() {
			return target{pair: sidesPair(git.Ref(mark.ref), git.Worktree()), bl: mark.label, usesMark: true}
		}
		return target{pair: sidesPair(git.Index(), git.Worktree())}
	case rowStaged:
		if mark.set() {
			return target{pair: sidesPair(git.Ref(mark.ref), git.Index()), bl: mark.label, usesMark: true}
		}
		return target{pair: sidesPair(git.Ref("HEAD"), git.Index()), headBase: true}
	}
	if mark.set() {
		return target{pair: sidesPair(git.Ref(mark.ref), git.Ref(r.ref)), bl: mark.label, cl: r.compareLabel(), usesMark: true}
	}
	switch r.kind {
	case rowBranch:
		if r.current {
			return target{pair: sidesPair(git.Ref("HEAD"), git.Worktree()), headBase: true}
		}
		return target{pair: sidesPair(git.Ref("HEAD"), git.Ref(r.ref)), headBase: true, cl: r.name}
	case rowTag, rowRemoteTag:
		return target{pair: sidesPair(git.Ref(r.ref), git.Worktree()), bl: r.name}
	case rowCommit:
		return target{
			pair: git.Pair{Kind: git.PairCommit, Compare: git.Ref(r.hash)},
			bl:   parentLabel(r.commit), cl: commitLabel(r.commit),
		}
	}
	return target{
		pair: git.Pair{Kind: git.PairStash, Compare: git.Ref(r.hash)},
		bl:   r.name + "^1", cl: r.compareLabel(),
	}
}

// rangeTarget is the diff of the commits that the selection covers. Rows are newest first, so the last one is the oldest.
func rangeTarget(rows []*rowInfo) target {
	newest, oldest := rows[0], rows[len(rows)-1]
	return target{
		pair: git.Pair{Kind: git.PairCommit, Base: git.Ref(oldest.hash), Compare: git.Ref(newest.hash)},
		bl:   parentLabel(oldest.commit), cl: commitLabel(newest.commit),
	}
}

func pairKey(p git.Pair) string {
	side := func(s git.Side) string { return string(rune('0'+s.Kind)) + s.Ref }
	return string(rune('0'+p.Kind)) + "|" + side(p.Base) + "|" + side(p.Compare)
}
