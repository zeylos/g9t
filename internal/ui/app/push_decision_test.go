package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/git"
)

// pushOutcome is the visible decision of a push key: a warning, a started action, or a confirmation.
type pushOutcome struct {
	kind  string
	text  string
	lines string
	label string
}

// pushDecisionSpec is the expected decision table of a push key.
// With more than one remote, the picker always opens, and each row has its own outcome. Else the decision does not ask for a remote.
func pushDecisionSpec(info git.PushInfo, remotes []git.PushRemote, force bool) pushOutcome {
	branch := info.Branch
	if info.Detached || branch == "" {
		return pushOutcome{kind: "warn", text: detachedText}
	}
	if len(info.Remotes) > 1 {
		return specPicker(info, remotes, force)
	}
	if force {
		if !info.HasUpstream {
			return pushOutcome{kind: "warn", text: "No upstream: the first push cannot use force"}
		}
		if _, ok := info.Target(); !ok {
			return pushOutcome{kind: "warn", text: info.PushProblem}
		}
		if info.PushTracking == "" {
			return pushOutcome{kind: "warn", text: git.NoTrackingText(info.PushDisplay)}
		}
		return pushOutcome{kind: "confirm", text: "Force push?", lines: strings.Join([]string{
			branch + " to " + info.PushDisplay,
			"The remote branch gets the local commits.",
			"The push fails when the remote has commits that you did not fetch.",
		}, "|"), label: "Force push"}
	}
	remote := info.PushRemote
	switch {
	case info.HasUpstream:
		if _, ok := info.Target(); !ok {
			return pushOutcome{kind: "warn", text: info.PushProblem}
		}
		return pushOutcome{kind: "start", label: "Push"}
	case info.AutoSetup && info.PushRemote != "":
	case len(info.Remotes) == 0:
		return pushOutcome{kind: "warn", text: "No remote"}
	default:
		remote = info.Remotes[0]
	}
	return pushOutcome{kind: "confirm", text: "Push " + branch + " to " + remote + " and set the upstream?", label: "Push"}
}

// specPicker is the picker of a push with more than one remote: the title, the start item, and the outcome of each row.
// A row with a problem cannot be selected. A selectable row names the destination, the note and the result text.
func specPicker(info git.PushInfo, remotes []git.PushRemote, force bool) pushOutcome {
	branch := info.Branch
	title, verb, label := "Push "+branch+": select the remote", "Pushed", "Push"
	if force {
		title, verb, label = "Force push "+branch+": select the remote", "Force pushed", "Force push"
	}
	start := remotes[0].Name
	names := make([]string, len(remotes))
	for i, r := range remotes {
		names[i] = r.Name
	}
	switch {
	case slices.Contains(names, info.PushRemote):
		start = info.PushRemote
	case slices.Contains(names, "origin"):
		start = "origin"
	}
	var rows []string
	for _, r := range remotes {
		var dest, note, problem string
		if info.HasUpstream && r.Name == info.PushRemote {
			dest = info.PushDisplay
			switch {
			case r.Problem != "" && !r.FirstPushOnly:
				problem = r.Problem
			case force && info.PushTracking == "":
				problem = git.NoTrackingText(dest)
			}
		} else {
			dest = r.Name + "/" + branch
			switch {
			case r.Problem != "":
				problem = r.Problem
			case force && !r.HasTracking:
				problem = git.NoTrackingText(dest)
			}
			switch {
			case info.HasUpstream:
				note = "the upstream stays " + info.Upstream
			case force:
			case info.PushRemoteSet != "" && info.PushRemoteSet != r.Name:
				note = "sets the upstream, the next push goes to " + info.PushRemoteSet
			default:
				note = "sets the upstream"
			}
		}
		if problem != "" {
			rows = append(rows, r.Name+"|problem|"+problem)
			continue
		}
		rows = append(rows, strings.Join([]string{r.Name, "ok", label, verb + " " + branch + " to " + dest, dest, note}, "|"))
	}
	return pushOutcome{kind: "pick", text: title, lines: start + "#" + strings.Join(rows, "#")}
}

// grid rows: the variant gives each remote a fit state, a tracking ref, or a problem.
func gridRemotes(names []string, variant int) []git.PushRemote {
	rows := make([]git.PushRemote, len(names))
	for i, n := range names {
		r := git.PushRemote{Name: n, URL: "u", State: "s", HasTracking: true}
		switch (variant + i) % 4 {
		case 1:
			r.HasTracking = false
		case 2:
			r.Problem, r.State = "bad "+n, ""
		case 3:
			r.Problem, r.FirstPushOnly = "first "+n, true
		}
		rows[i] = r
	}
	return rows
}

func pushDecisionOf(h *harness, info git.PushInfo, remotes []git.PushRemote, force bool) pushOutcome {
	a := h.a
	a.input, a.op, a.msg = nil, nil, message{}
	if t := pushRefusal(info, force); t != "" {
		return pushOutcome{kind: "warn", text: t}
	}
	a.pushOpen(info, remotes, force)
	defer func() {
		if a.op != nil {
			a.op.cancel()
		}
		a.input, a.op = nil, nil
	}()
	if ps, ok := a.input.(*remotePickState); ok {
		rows := make([]string, len(ps.rows))
		for i, r := range ps.rows {
			if r.problem != "" {
				rows[i] = r.remote.Name + "|problem|" + r.problem
				continue
			}
			a.msg = message{}
			r.op.success(a, "")
			rows[i] = strings.Join([]string{r.remote.Name, "ok", r.op.label, a.msg.text, r.dest, r.note}, "|")
		}
		return pushOutcome{kind: "pick", text: reflect.ValueOf(ps.p).Elem().FieldByName("title").String(), lines: ps.p.Selected() + "#" + strings.Join(rows, "#")}
	}
	if cs, ok := a.input.(*confirmState); ok {
		c := reflect.ValueOf(cs.c).Elem()
		var lines []string
		for i := 0; i < c.FieldByName("lines").Len(); i++ {
			lines = append(lines, c.FieldByName("lines").Index(i).String())
		}
		cs.yes()
		label := ""
		if a.op != nil {
			label = a.op.op.label
		}
		return pushOutcome{kind: "confirm", text: c.FieldByName("title").String(), lines: strings.Join(lines, "|"), label: label}
	}
	if a.op != nil {
		return pushOutcome{kind: "start", label: a.op.op.label}
	}
	if a.msg.text != "" {
		return pushOutcome{kind: "warn", text: a.msg.text}
	}
	return pushOutcome{kind: "none"}
}

// Each combination of the read result gives the decision of pushDecisionSpec.
func TestPushDecisionTable(t *testing.T) { pushGrid(t, false) }

// A read result with no target and no problem text gives the warning "No push target".
// git.PushInfo never gives such a result (TestRealPushInfoProblemIsNeverEmpty), and Repo.Push refuses an empty name, so no write follows.
func TestPushWithNoTargetAndNoProblemWarns(t *testing.T) { pushGrid(t, true) }

func pushGrid(t *testing.T, emptyProblem bool) {
	r, _ := remoteRepo(t, true)
	h := newHarness(t, r, 160, 40)
	bools := []bool{false, true}
	count := 0
	for _, force := range bools {
		for _, detached := range bools {
			for _, branch := range []string{"", "main"} {
				for _, up := range bools {
					for _, pr := range []string{"", "up"} {
						for _, ref := range []string{"", "refs/heads/feat"} {
							for _, problem := range []string{"", "P"} {
								for _, tracking := range []string{"", "refs/remotes/up/feat"} {
									for _, auto := range bools {
										for _, names := range [][]string{nil, {"origin"}, {"origin", "up"}, {"beta", "alpha"}, {"up", "beta"}, {"a", "b", "c"}} {
											for variant := range 4 {
												if variant > 0 && len(names) < 2 {
													continue
												}
												info := git.PushInfo{Branch: branch, Detached: detached, HasUpstream: up, Remotes: names,
													PushRemote: pr, PushRef: ref, PushTracking: tracking, PushProblem: problem, AutoSetup: auto}
												if pr != "" {
													info.PushDisplay = pr + "/feat"
												}
												if up {
													info.Upstream = "origin/main"
												}
												if auto {
													info.PushRemoteSet = "up"
												}
												_, ok := info.Target()
												// PushInfo gives a push remote only together with a ref, so the picker has no row for this case.
												if up && pr != "" && ref == "" && len(names) > 1 {
													continue
												}
												if (!ok && !detached && branch != "" && problem == "" && (up || force)) != emptyProblem {
													continue
												}
												remotes := gridRemotes(names, variant)
												count++
												want := pushDecisionSpec(info, remotes, force)
												got := pushDecisionOf(h, info, remotes, force)
												if want == got {
													continue
												}
												if want.kind == "warn" && want.text == "" {
													if got == (pushOutcome{kind: "warn", text: "No push target"}) {
														continue
													}
													t.Errorf("force=%v %+v: want = the warning \"No push target\", got = %+v", force, info, got)
													continue
												}
												t.Errorf("force=%v variant=%d %+v:\n want = %+v\n got = %+v", force, variant, info, want, got)
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
	if count == 0 {
		t.Fatal("no case")
	}
	t.Logf("%d cases", count)
}

// The real read result of git: a Target that fails always has a problem text, so the empty-warning case above cannot come from PushInfo.
func TestRealPushInfoProblemIsNeverEmpty(t *testing.T) {
	for _, track := range []bool{false, true} {
		r, _ := remoteRepo(t, track)
		for _, cfg := range [][]string{nil, {"push.default", "nothing"}, {"push.default", "upstream"}, {"push.default", "current"}, {"push.default", "simple"}, {"push.autoSetupRemote", "true"}, {"remote.pushDefault", "nope"}} {
			if cfg != nil {
				r.Git("config", cfg[0], cfg[1])
			}
			h := newHarness(t, r, 120, 36)
			info, err := h.a.repo.PushInfo(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := info.Target(); !ok && info.PushProblem == "" && !info.Detached {
				t.Errorf("track=%v cfg=%v: no target and no problem: %+v", track, cfg, info)
			}
			if cfg != nil {
				r.Git("config", "--unset", cfg[0])
			}
		}
	}
}
