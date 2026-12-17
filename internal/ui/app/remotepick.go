package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	remoteKeyGap     = 2
	pushPickerWidth  = 100
	pushPickerMargin = 2
	minURLWidth      = 12
	noPushTarget     = "No push target"
)

// pushRow is one row of the push picker. It carries the action that <CR> runs.
// A row with a problem has no action and no selection.
type pushRow struct {
	remote  git.PushRemote
	problem string
	dest    string
	note    string
	op      op
}

// remotePickState is the choice of a remote. pick runs on <CR> in a row with no problem, while the picker is still open.
type remotePickState struct {
	p      *overlay.Picker
	rows   []pushRow
	opened time.Time
	moved  time.Time
	pick   func(pushRow) tea.Cmd
}

// pushRows builds the row of each remote for the branch of info. Each row knows the action that it runs.
func pushRows(repo *git.Repo, info git.PushInfo, remotes []git.PushRemote, force bool) []pushRow {
	rows := make([]pushRow, len(remotes))
	for i, r := range remotes {
		rows[i] = pushRowFor(repo, info, r, force)
	}
	return rows
}

// pushRowFor maps one remote to the push that it runs. A branch with an upstream pushes to its normal destination
// with PushAt, and to another remote by name. A branch with no upstream pushes by name, and P sets the upstream.
func pushRowFor(repo *git.Repo, info git.PushInfo, r git.PushRemote, force bool) pushRow {
	branch := info.Branch
	row := pushRow{remote: r}
	target, _ := info.Target()
	state := r.State
	var run func(ctx context.Context) (string, error)
	var o op
	switch {
	case info.HasUpstream && r.Name == info.PushRemote:
		row.dest = info.PushDisplay
		if r.Problem != "" && !r.FirstPushOnly {
			row.problem = r.Problem
		} else if force && info.PushTracking == "" {
			row.problem = git.NoTrackingText(info.PushDisplay)
		}
		run = func(ctx context.Context) (string, error) { return repo.PushAt(ctx, target, state) }
		if force {
			run = func(ctx context.Context) (string, error) { return repo.ForcePushAt(ctx, target, state) }
		}
	default:
		row.dest = r.Name + "/" + branch
		if r.Problem != "" {
			row.problem = r.Problem
		} else if force && !r.HasTracking {
			row.problem = git.NoTrackingText(row.dest)
		}
		name := r.Name
		switch {
		case force:
			run = func(ctx context.Context) (string, error) { return repo.ForcePushBranchToAt(ctx, name, branch, state) }
		case info.HasUpstream:
			run = func(ctx context.Context) (string, error) { return repo.PushBranchToAt(ctx, name, branch, state) }
		default:
			run = func(ctx context.Context) (string, error) { return repo.PushSetUpstreamAt(ctx, name, branch, state) }
			o.summary, o.stopText = firstPushSummary, firstPushStopText
		}
		switch {
		case info.HasUpstream:
			row.note = "the upstream stays " + info.Upstream
		case !force && info.PushRemoteSet != "" && info.PushRemoteSet != r.Name:
			row.note = "sets the upstream, the next push goes to " + info.PushRemoteSet
		case !force:
			row.note = "sets the upstream"
		}
	}
	verb := "Pushed"
	o.label = "Push"
	if force {
		verb, o.label = "Force pushed", "Force push"
	}
	dest := row.dest
	o.refresh, o.run = refreshFull, run
	o.success = func(a *Model, _ string) tea.Cmd { return a.info(verb + " " + branch + " to " + dest) }
	row.op = o
	return row
}

// pushLabels builds the label of each row: name, URL, then the destination and the note.
// When a row is wider than room, the URL text gets narrower first, down to minURLWidth. The mark of the other push URLs keeps its room.
func pushLabels(rows []pushRow, room int) []overlay.PickerItem {
	nameW, textW, tailW := 0, 0, 0
	urls := make([]string, len(rows))
	marks := make([]string, len(rows))
	tails := make([]string, len(rows))
	for i, r := range rows {
		nameW = max(nameW, text.Width(text.Clean(r.remote.Name)))
		if r.problem != "" {
			continue
		}
		urls[i], marks[i] = remoteURLParts(r.remote)
		if r.dest != "" {
			tails[i] = "→ " + text.Clean(r.dest)
			if r.note != "" {
				tails[i] += ", " + text.Clean(r.note)
			}
		}
		textW = max(textW, text.Width(urls[i]))
		tailW = max(tailW, text.Width(tails[i]))
	}
	urlCol := func(cut int) int {
		w := 0
		for i := range rows {
			w = max(w, min(text.Width(urls[i]), cut)+text.Width(marks[i]))
		}
		return w
	}
	tailRoom := 0
	if tailW > 0 {
		tailRoom = remoteKeyGap + tailW
	}
	cut := textW
	for cut > min(textW, minURLWidth) && nameW+remoteKeyGap+urlCol(cut)+tailRoom > room {
		cut--
	}
	urlW := urlCol(cut)
	items := make([]overlay.PickerItem, len(rows))
	for i, r := range rows {
		name := text.Clean(r.remote.Name)
		label := name + strings.Repeat(" ", nameW-text.Width(name)+remoteKeyGap)
		if r.problem != "" {
			label += text.Clean(r.problem)
		} else {
			url := text.Truncate(urls[i], cut) + marks[i]
			label += url
			if tailW > 0 {
				label += strings.Repeat(" ", urlW-text.Width(url)+remoteKeyGap) + tails[i]
			}
		}
		items[i] = overlay.PickerItem{ID: r.remote.Name, Label: label}
	}
	return items
}

// remoteURLParts returns the URL of a remote and the mark of its other push URLs. The mark is empty when there are none.
func remoteURLParts(r git.PushRemote) (url, mark string) {
	if r.MoreURLs > 0 {
		mark = " (+" + strconv.Itoa(r.MoreURLs) + ")"
	}
	return text.Clean(r.URL), mark
}

func remoteURLText(r git.PushRemote) string {
	url, mark := remoteURLParts(r)
	return url + mark
}

// pushPickerLimit is the widest picker. A terminal wider than pushPickerWidth plus the margin gives the picker its width less the margin.
func (a *Model) pushPickerLimit() int {
	return max(pushPickerWidth, a.dialogW()-2*pushPickerMargin)
}

// openRemotePicker opens the choice of a remote with the cursor on start. It returns a warning when the picker cannot open.
func (a *Model) openRemotePicker(title, start string, rows []pushRow, pick func(pushRow) tea.Cmd) tea.Cmd {
	if a.input != nil {
		return a.cancelledByInput("The choice of a remote")
	}
	room := overlay.NewPicker(a.th, title, nil, start).WithMaxWidth(a.pushPickerLimit()).LabelRoom(a.dialogW())
	p := overlay.NewPicker(a.th, title, pushLabels(rows, room), start).WithMaxWidth(a.pushPickerLimit()).HideMark()
	if w, h := p.Size(a.dialogW(), a.geo.bodyH); w <= 0 || h <= 0 {
		return a.warn(tooSmallDialog)
	}
	a.input = &remotePickState{p: p, rows: rows, opened: a.now(), pick: pick}
	return nil
}

// relabel builds the labels again for the size of the terminal. The cursor stays on its row.
func (s *remotePickState) relabel(a *Model) {
	s.p.WithMaxWidth(a.pushPickerLimit())
	s.p.SetItems(pushLabels(s.rows, s.p.LabelRoom(a.dialogW())))
}

func (s *remotePickState) fits(a *Model) bool {
	w, h := s.p.Size(a.dialogW(), a.geo.bodyH)
	return w > 0 && h > 0
}

func moveOrChooseKey(name string) bool {
	switch name {
	case "<CR>", "j", "k", "g", "G", "<Down>", "<Up>", "<C-n>", "<C-p>", "<Home>", "<End>":
		return true
	}
	return false
}

func (s *remotePickState) update(a *Model, msg tea.Msg) tea.Cmd {
	k, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		name := keys.Name(k)
		if !s.fits(a) && name != "<Esc>" && name != "q" {
			return a.warn(tooSmallDialog)
		}
		if moveOrChooseKey(name) && a.now().Sub(s.opened) < dialogGrace {
			return nil
		}
	}
	if isKey && keys.Name(k) == "<CR>" && a.now().Sub(s.moved) < pickMoveGrace {
		return nil
	}
	ev := s.p.Update(msg)
	if ev == overlay.PickerMoved {
		s.moved = a.now()
	}
	switch ev {
	case overlay.PickerChosen:
		i := slices.IndexFunc(s.rows, func(r pushRow) bool { return r.remote.Name == s.p.Selected() })
		if i < 0 {
			return nil
		}
		if p := s.rows[i].problem; p != "" {
			return a.warn(text.Clean(p))
		}
		return s.pick(s.rows[i])
	case overlay.PickerCancelled:
		a.closeInput()
	}
	return nil
}
