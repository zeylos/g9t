package app

import (
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"strings"
	"testing"
	"time"
)

func TestBaseCurrentEmptyStashWithMarkHasNoCompareText(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.markRow("refs/heads/feature")
	h.command("stash")
	h.legendHas("Base: feature (marked)")
	if strings.Contains(h.legend(), "working tree") {
		t.Errorf("empty stash table legend shows a compare side: %s", squash(h.legend()))
	}
}

func TestBaseCurrentFilterWithNoMatchAndMark(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.markRow("refs/heads/feature")
	h.keys("/")
	h.typeText("zzz")
	h.has("No matches")
	h.legendHas("Base: feature (marked)")
	if strings.Contains(h.legend(), "working tree") {
		t.Errorf("empty filtered table legend shows a compare side: %s", squash(h.legend()))
	}
}

func TestBaseCurrentEmptyStashWithNoMarkHasNoSides(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.command("stash")
	l := squash(h.legend())
	if strings.Contains(l, "working tree") || strings.Contains(l, "(marked)") {
		t.Errorf("legend: %s", l)
	}
}

func TestBaseCurrentLabelFollowsHeadAfterCheckout(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	h := baseHarness(t, r)
	h.moveTo("refs/heads/feature")
	h.keys("<CR>")
	h.wantPaths("f1.txt", "f2.txt")
	h.poll()
	r.Git("checkout", "-q", "-b", "mid", "feature~1")
	h.poll()
	h.settle()
	h.legendHas("Base: mid", "Compare: feature")
	h.has("Base mid")
	h.hasNot("Base main")
	h.wantPaths("f2.txt")
}

func TestBaseCurrentFailedRefreshKeepsTheOldPair(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	h := baseHarness(t, r)
	h.moveTo("refs/heads/feature")
	h.keys("<CR>")
	h.poll()
	r.Git("checkout", "-q", "feature")
	h.poll()
	h.settle()
	h.wantExactMessage("Base and compare are the same side")
	h.legendHas("Base: main", "Compare: feature")
	h.has("Base main")
	h.wantPaths("f1.txt", "f2.txt")
}

func TestBaseCurrentGoodRefreshAfterFailedOneUpdatesTogether(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	h := baseHarness(t, r)
	h.moveTo("refs/heads/feature")
	h.keys("<CR>")
	h.poll()
	r.Git("checkout", "-q", "feature")
	h.poll()
	h.settle()
	r.Git("checkout", "-q", "topic")
	h.poll()
	h.settle()
	h.legendHas("Base: topic", "Compare: feature")
	h.has("Base topic")
	h.wantPaths("f1.txt", "f2.txt")
}

// The changes view and the staged pair (:diff HEAD INDEX) keep HEAD as the base after a checkout.
func TestBaseCurrentStagedViewFollowsHeadAfterCheckout(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	h := baseHarness(t, r)
	h.moveTo(idChanges)
	h.keys("<CR>")
	h.legendHas("Base: HEAD", "Compare: working tree (main)")
	h.poll()
	r.Git("checkout", "-q", "topic")
	h.poll()
	h.settle()
	h.legendHas("Base: HEAD", "Compare: working tree (topic)")
	h.keys("<Esc>")
	h.settle()
	h.legendHas("Base: HEAD", "Compare: working tree (topic)")
	h.command("diff HEAD INDEX")
	h.legendHas("Base: HEAD", "Compare: index (topic)")
	r.Git("checkout", "-q", "main")
	h.poll()
	h.settle()
	h.legendHas("Base: HEAD", "Compare: index (main)")
}

func TestBaseCurrentDiffCommandKeepsTheTypedRef(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.command("diff HEAD INDEX")
	h.legendHas("Base: HEAD", "Compare: index (main)")
}

func TestBaseCurrentUnbornHeadGivesNoCommonAncestor(t *testing.T) {
	slow(t)
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Commit("root")
	r.Git("branch", "-m", "other")
	r.Git("symbolic-ref", "HEAD", "refs/heads/main")
	h := newTableHarness(t, r, 140, 30)
	h.command("branches")
	h.moveTo("refs/heads/other")
	if pane := h.paneText(); strings.Contains(pane, "a.txt") {
		t.Errorf("preview: %s", pane)
	}
	h.keys("<CR>")
	h.wantExactMessage("No common ancestor")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Error("the table is not the top view")
	}
}

func TestBaseCurrentPreviewFollowsHeadWithNoRefsPoll(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	cfg := testConfig()
	cfg.Refresh.RefsInterval = 0
	h := newHarnessConfig(t, r, 140, 30, cfg)
	h.a.now = func() time.Time { return tableClock }
	h.command("branches")
	h.moveTo("refs/heads/feature")
	if pane := h.paneText(); !strings.Contains(pane, "f1.txt") {
		t.Fatalf("preview before: %s", pane)
	}
	h.send(statusTick{gen: h.a.pollGen})
	r.Git("checkout", "-q", "-b", "mid", "feature~1")
	h.send(statusTick{gen: h.a.pollGen})
	h.settle()
	if pane := h.paneText(); strings.Contains(pane, "f1.txt") || !strings.Contains(pane, "f2.txt") {
		t.Errorf("stale preview: %s", pane)
	}
}

func TestBaseCurrentRefusedOpenKeepsTheMark(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	r.Git("branch", "same", "feature")
	r.Git("checkout", "-q", "--orphan", "orph")
	r.Git("rm", "-rfq", "--cached", ".")
	r.Git("-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "orphan")
	r.Git("checkout", "-q", "-f", "main")
	h := baseHarness(t, r)

	h.markRow("refs/heads/same")
	h.moveTo("refs/heads/feature")
	h.keys("<CR>")
	h.wantExactMessage("feature and same are at the same commit")
	h.keys("b")

	h.markRow("refs/heads/orph")
	for _, id := range []string{idChanges} {
		h.moveTo(id)
		h.keys("<CR>")
		h.wantExactMessage("No common ancestor")
		if h.a.tables.mark.id != "refs/heads/orph" {
			t.Errorf("%s: the mark is %q after a refused open", id, h.a.tables.mark.id)
		}
	}

	h.keys("b")
	h.markRow("refs/heads/topic")
	r.Git("branch", "-q", "-D", "topic")
	h.moveTo(idChanges)
	h.keys("<CR>")
	if got := h.message(); !strings.HasPrefix(got, "Not found: ") {
		t.Errorf("message %q", got)
	}
	if !h.a.tables.mark.set() {
		t.Error("the mark is gone after a refused open")
	}
}

func TestBaseCurrentRawGitVariables(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.moveTo("refs/heads/feature")
	h.keys("<CR>")
	got := map[string]string{}
	h.diff().rawVars(true, func(k, v string) { got[k] = v })
	if got["BASE"] != "HEAD" || got["COMPARE"] != "refs/heads/feature" {
		t.Errorf("vars %v", got)
	}
}

func TestBaseCurrentTableAndViewNameTheHeadAlike(t *testing.T) {
	heads := []git.Head{
		{Branch: "main"},
		{Branch: "main", Short: "abc", Detached: true},
		{Short: "abc"},
		{},
	}
	for _, hd := range heads {
		s := &tableScreen{data: tableData{head: hd}}
		d := &diffScreen{head: hd}
		if s.headName() != d.branchName() {
			t.Errorf("head %+v: table %q, view %q", hd, s.headName(), d.branchName())
		}
	}
}
