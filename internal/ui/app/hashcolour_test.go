package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func styleFG(st lipgloss.Style) string { return themetest.Runs(st.Render("x"))[0].FG }

// hashFG returns the foreground colour of the hash cell in the table, below the header.
func hashFG(h *harness, short string) string {
	h.t.Helper()
	raw, plain := strings.Split(h.raw(), "\n"), h.lines()
	header := slices.IndexFunc(plain, func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "HASH") })
	if header < 0 {
		h.t.Fatalf("the screen has no table header:\n%s", h.screen())
	}
	for _, line := range raw[header+1:] {
		for _, run := range themetest.Runs(line) {
			if strings.Contains(run.Text, short) {
				return run.FG
			}
		}
	}
	h.t.Fatalf("the table has no hash %s:\n%s", short, h.screen())
	return ""
}

// classify returns "pushed", "plain" or "other" for the hash of each commit row, in the order of the table.
func classify(h *harness, fg func(short string) string) []string {
	h.t.Helper()
	s, th := h.table(), h.a.th
	cursor := h.cursorID()
	var out []string
	for _, r := range s.rows {
		on := r.id == cursor
		switch fg(r.commit.Short) {
		case styleFG(th.RowStyle(th.TablePushed, on, false)):
			out = append(out, "pushed")
		case styleFG(th.RowStyle(th.TableID, on, false)):
			out = append(out, "plain")
		default:
			out = append(out, "other")
		}
	}
	return out
}

func hashColours(h *harness) []string {
	h.t.Helper()
	return classify(h, func(short string) string { return hashFG(h, short) })
}

// tableColours reads the colours from the table itself, so that a dialog over the table does not hide a row.
func tableColours(h *harness) []string {
	h.t.Helper()
	lines := strings.Split(h.table().tb.View(), "\n")
	return classify(h, func(short string) string {
		for _, line := range lines {
			for _, run := range themetest.Runs(line) {
				if strings.Contains(run.Text, short) {
					return run.FG
				}
			}
		}
		h.t.Fatalf("the table has no hash %s", short)
		return ""
	})
}

func wantColours(t *testing.T, h *harness, want ...string) {
	t.Helper()
	if got := hashColours(h); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("hash colours are %v, want %v", got, want)
	}
}

func repeat(word string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = word
	}
	return out
}

func TestHashColumnFirst(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	for name, h := range map[string]*harness{"with upstream": historyHarness(t, r), "no upstream": historyHarness(t, historyRepo(t, 3))} {
		for _, row := range h.table().rows {
			if len(row.cells) != 4 || row.cells[0] != row.commit.Short {
				t.Errorf("%s: cells are %q", name, row.cells)
			}
		}
		if !slices.ContainsFunc(h.lines(), func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "HASH  ") }) {
			t.Errorf("%s: the table has no header that starts with HASH", name)
		}
		h.hasNot("↑")
	}
}

func TestHashColourNoUpstream(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	wantColours(t, h, repeat("plain", 3)...)
}

func TestHashColourAfterPushAndNewCommit(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	h := historyHarness(t, r)
	wantColours(t, h, repeat("pushed", 3)...)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	h.keys("<C-l>")
	h.settle()
	h.keys("j")
	wantColours(t, h, "plain", "pushed", "pushed", "pushed")
}

func TestHashColourFollowsFetch(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	// The remote takes the commit itself, so that no git version moves origin/main before the fetch.
	r.Git("--git-dir", r.Git("remote", "get-url", "origin"), "fetch", "-q", r.Dir, "main:main")
	h := historyHarness(t, r)
	h.keys("j")
	wantColours(t, h, "plain", "pushed", "pushed")
	r.Git("fetch", "-q", "origin")
	h.keys("<C-l>")
	h.settle()
	h.keys("j")
	wantColours(t, h, "pushed", "pushed", "pushed")
}

func TestHashColourUpstreamGone(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	addRemote(t, r)
	r.Git("--git-dir", r.Git("remote", "get-url", "origin"), "branch", "-m", "main", "renamed")
	r.Git("fetch", "-q", "--prune", "origin")
	wantColours(t, historyHarness(t, r), "plain", "plain")
}

func TestHashColourOtherTables(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Git("branch", "feature")
	r.Git("tag", "v1")
	for _, ref := range []string{"feature", "v1", "origin/main", "refs/remotes/origin/main"} {
		h := newTableHarness(t, r, 120, 36)
		h.command("commits " + ref)
		h.table()
		wantColours(t, h, repeat("plain", 3)...)
	}
	h := newTableHarness(t, r, 120, 36)
	h.command("commits main")
	wantColours(t, h, repeat("pushed", 3)...)
}

func TestHashColourDetachedHead(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Git("checkout", "-q", "--detach")
	wantColours(t, historyHarness(t, r), repeat("plain", 3)...)
}

func TestHashColourSecondPage(t *testing.T) {
	t.Parallel()
	const old, fresh = 20, commitPage + 10
	r := historyRepo(t, old)
	addRemote(t, r)
	for i := range fresh {
		r.Git("commit", "-q", "--allow-empty", "-m", fmt.Sprintf("fresh %d", i))
	}
	h := newTableHarness(t, r, 120, old+fresh+10)
	h.command("commits")
	h.table()
	h.keys("G")
	h.settle()
	if got := len(h.table().rows); got != old+fresh {
		t.Fatalf("the table has %d rows, want %d", got, old+fresh)
	}
	h.keys("gg")
	wantColours(t, h, append(repeat("plain", fresh), repeat("pushed", old)...)...)
}

func TestHashColourMarkedRow(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	h := historyHarness(t, r)
	h.keys("j", "b", "k")
	s := h.table()
	marked := styleFG(h.a.th.RowStyle(h.a.th.Marked, false, false))
	got := hashFG(h, s.rows[1].commit.Short)
	if got != marked || got == styleFG(h.a.th.RowStyle(h.a.th.TablePushed, false, false)) {
		t.Errorf("marked hash colour is %q, want %q", got, marked)
	}
}

func TestHashColourSelectionRows(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	h := historyHarness(t, r)
	h.command("theme github light")
	h.keys("V", "j", "j")
	th, rows := h.a.th, h.table().rows
	want := []string{
		styleFG(th.RowStyle(th.TableID, false, true)),
		styleFG(th.RowStyle(th.TablePushed, false, true)),
		styleFG(th.RowStyle(th.TablePushed, true, true)),
	}
	if want[1] == styleFG(th.RowStyle(th.TablePushed, false, false)) || want[1] == want[2] || want[0] == styleFG(th.RowStyle(th.TableID, false, false)) || want[0] == want[1] {
		t.Fatalf("the row states have the same colour: %v", want)
	}
	for i, w := range want {
		if got := hashFG(h, rows[i].commit.Short); got != w {
			t.Errorf("row %d has the colour %q, want %q", i, got, w)
		}
	}
}

func TestHashColourFollowsTheme(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	h := historyHarness(t, r)
	h.keys("j")
	old := styleFG(h.a.th.TablePushed)
	h.command("theme opencode light")
	if styleFG(h.a.th.TablePushed) == old {
		t.Fatal("the two themes have the same pushed colour")
	}
	wantColours(t, h, "plain", "pushed", "pushed")
	h.command("theme github dark")
	wantColours(t, h, "plain", "pushed", "pushed")
}

func TestHashColourHelp(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	h := historyHarness(t, r)
	help := h.a.helpText()
	for _, want := range []string{"Colours of the commit table", "green hash  on the upstream", "other hash  not on the upstream, or no upstream"} {
		if !strings.Contains(help, want) {
			t.Errorf("help has no %q", want)
		}
	}
	if strings.Contains(help, "Signs of the commit table") || strings.Contains(help, "↑") || strings.Contains(help, "orange") {
		t.Error("help has the old section")
	}
	r.Git("branch", "feature")
	for _, line := range []string{"tags", "commits feature"} {
		h.command(line)
		if strings.Contains(h.a.helpText(), "Colours of the commit table") {
			t.Errorf("the view %q has the section", line)
		}
	}
}

func TestRewriteKeysWithPushedHashes(t *testing.T) {
	t.Parallel()
	for _, upstream := range []bool{false, true} {
		t.Run(fmt.Sprintf("upstream %v", upstream), func(t *testing.T) {
			r := historyRepo(t, 3)
			if upstream {
				addRemote(t, r)
			}
			h := historyHarness(t, r)
			h.keys("R")
			h.has("Reset authors?")
			h.keys("n")
			h.keys("r")
			if h.a.textBox() == nil {
				t.Errorf("r opens no box; message %q", h.message())
			}
			h.keys("<Esc>")
		})
	}
}

func wantPushRule(t *testing.T, h *harness, r *testutil.Repo, upstream string) {
	t.Helper()
	var want []string
	for i, row := range h.table().rows {
		pushed := false
		if upstream != "" {
			_, err := r.GitErr("merge-base", "--is-ancestor", row.hash, upstream)
			pushed = err == nil
		}
		if row.pushed != pushed {
			t.Errorf("row %d %q: pushed %v, want %v", i, row.subject, row.pushed, pushed)
		}
		want = append(want, map[bool]string{true: "pushed", false: "plain"}[pushed])
	}
	wantColours(t, h, want...)
}

func reload(h *harness) {
	h.t.Helper()
	h.keys("<C-l>")
	h.settle()
}

func TestHashColourMergeOfLocalBranch(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Git("checkout", "-q", "-b", "side", "HEAD~2")
	r.Write("s1.txt", "1\n")
	r.Commit("side 1")
	r.Write("s2.txt", "2\n")
	r.Commit("side 2")
	r.Git("checkout", "-q", "main")
	r.Write("m.txt", "m\n")
	r.Commit("main 1")
	r.Git("merge", "-q", "--no-ff", "side", "-m", "merge side")
	wantPushRule(t, historyHarness(t, r), r, "origin/main")
}

func TestHashColourDivergedAndBehind(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Git("commit", "-q", "--amend", "-m", "amended")
	h := historyHarness(t, r)
	wantPushRule(t, h, r, "origin/main")
	other := t.TempDir()
	r.Git("clone", "-q", "-b", "main", r.Git("remote", "get-url", "origin"), other)
	r.Git("-C", other, "commit", "-q", "--allow-empty", "-m", "remote 1")
	r.Git("-C", other, "push", "-q", "origin", "HEAD:main")
	r.Git("fetch", "-q", "origin")
	reload(h)
	wantPushRule(t, h, r, "origin/main")
}

func TestHashColourLocalUpstream(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	r.Git("branch", "base", "HEAD~1")
	r.Git("config", "branch.main.remote", ".")
	r.Git("config", "branch.main.merge", "refs/heads/base")
	wantPushRule(t, historyHarness(t, r), r, "base")
}

func TestHashColourRefArguments(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	for _, ref := range []string{"HEAD", "main", "refs/heads/main"} {
		h := newTableHarness(t, r, 120, 36)
		h.command("commits " + ref)
		h.table()
		wantPushRule(t, h, r, "origin/main")
	}
}

func TestHashColourBranchesTable(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Git("branch", "feature")
	for id, upstream := range map[string]string{"refs/heads/main": "origin/main", "refs/heads/feature": ""} {
		h := newTableHarness(t, r, 120, 36)
		h.command("branches")
		h.table()
		h.moveTo(id)
		h.keys("c")
		h.settle()
		wantPushRule(t, h, r, upstream)
	}
}

func TestHashColourCheckoutAndRenameWhileOpen(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Git("checkout", "-q", "-b", "other")
	r.Write("o.txt", "o\n")
	r.Commit("other 1")
	r.Git("checkout", "-q", "main")
	h := historyHarness(t, r)
	hm := newTableHarness(t, r, 120, 36)
	hm.command("commits main")
	hm.table()
	r.Git("checkout", "-q", "other")
	reload(h)
	wantPushRule(t, h, r, "")
	reload(hm)
	wantPushRule(t, hm, r, "")
	r.Git("checkout", "-q", "main")
	r.Git("branch", "-m", "main", "trunk")
	reload(h)
	wantPushRule(t, h, r, "origin/main")
}

func TestHashColourThemeChangeUnderDiff(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	h := historyHarness(t, r)
	h.keys("j", "<CR>")
	h.settle()
	if _, ok := h.a.top().(*tableScreen); ok {
		t.Fatal("the diff view did not open")
	}
	old := styleFG(h.a.th.TablePushed)
	h.command("theme opencode light")
	if styleFG(h.a.th.TablePushed) == old {
		t.Fatal("the two themes have the same pushed colour")
	}
	h.keys("<Esc>")
	h.settle()
	wantColours(t, h, "plain", "pushed", "pushed")
}

func TestHashColourThemePicker(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	h := historyHarness(t, r)
	h.keys("j")
	start := styleFG(h.a.th.TablePushed)
	h.command("theme")
	if _, ok := h.a.input.(*pickerState); !ok {
		t.Fatal("the theme picker did not open")
	}
	seen := map[string]bool{start: true}
	for _, key := range []string{"k", "k", "j"} {
		h.keys(key)
		seen[styleFG(h.a.th.TablePushed)] = true
		if got := tableColours(h); strings.Join(got, ",") != "plain,pushed,pushed" {
			t.Errorf("after %s: colours are %v", key, got)
		}
	}
	if len(seen) < 2 {
		t.Error("the preview did not change the pushed colour")
	}
	h.keys("<Esc>")
	if got := styleFG(h.a.th.TablePushed); got != start {
		t.Errorf("after the cancel the pushed colour is %q, want %q", got, start)
	}
	wantColours(t, h, "plain", "pushed", "pushed")
}
