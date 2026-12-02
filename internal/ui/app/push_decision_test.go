package app

import (
	"reflect"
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

// pushDecisionSpec is the expected decision table of pushBranch and forcePush.
func pushDecisionSpec(info git.PushInfo, force bool) pushOutcome {
	branch := info.Branch
	if force {
		switch {
		case info.Detached || branch == "":
			return pushOutcome{kind: "warn", text: detachedText}
		case !info.HasUpstream:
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
	case info.Detached || branch == "":
		return pushOutcome{kind: "warn", text: detachedText}
	case info.HasUpstream:
		if _, ok := info.Target(); !ok {
			return pushOutcome{kind: "warn", text: info.PushProblem}
		}
		return pushOutcome{kind: "start", label: "Push"}
	case info.AutoSetup && info.PushRemote != "":
	case len(info.Remotes) == 0:
		return pushOutcome{kind: "warn", text: "No remote"}
	case len(info.Remotes) > 1:
		return pushOutcome{kind: "warn", text: "No upstream. Set it with: !push -u <remote> " + branch}
	default:
		remote = info.Remotes[0]
	}
	return pushOutcome{kind: "confirm", text: "Push " + branch + " to " + remote + " and set the upstream?", label: "Push"}
}

func pushDecisionOf(h *harness, info git.PushInfo, force bool) pushOutcome {
	a := h.a
	a.input, a.op, a.msg = nil, nil, message{}
	if t := pushRefusal(info, force); t != "" {
		return pushOutcome{kind: "warn", text: t}
	}
	if force {
		a.forcePush(info)
	} else {
		a.pushBranch(info)
	}
	defer func() {
		if a.op != nil {
			a.op.cancel()
		}
		a.input, a.op = nil, nil
	}()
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
										for _, remotes := range [][]string{nil, {"origin"}, {"origin", "up"}} {
											info := git.PushInfo{Branch: branch, Detached: detached, HasUpstream: up, Remotes: remotes,
												PushRemote: pr, PushRef: ref, PushTracking: tracking, PushProblem: problem, AutoSetup: auto}
											if pr != "" {
												info.PushDisplay = pr + "/feat"
											}
											_, ok := info.Target()
											if (!ok && !detached && branch != "" && problem == "" && (up || force)) != emptyProblem {
												continue
											}
											count++
											want := pushDecisionSpec(info, force)
											got := pushDecisionOf(h, info, force)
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
											t.Errorf("force=%v %+v:\n want = %+v\n got = %+v", force, info, want, got)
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
