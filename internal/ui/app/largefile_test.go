package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"time"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/testutil"
)

func largeHarness(t *testing.T, limit int64) *harness {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("seed.txt", "seed\n")
	r.Commit("seed")
	r.Write("big.log", strings.Repeat("0123456789\n", 20))
	h, start := newHarnessLazy(t, r, 120, 30, testConfig())
	h.a.maxFileBytes = limit
	h.run(start)
	return h
}

func TestLargeUntrackedFileShowsNoDiff(t *testing.T) {
	t.Parallel()
	h := largeHarness(t, 100)
	h.keys("<CR>")
	if !strings.Contains(h.screen(), "Large file (220 B)") {
		t.Fatalf("screen %q", h.screen())
	}
	d := h.diff()
	if n := len(d.dv.File().Lines); n != 0 {
		t.Errorf("the body has %d lines", n)
	}
	if n := h.loadCount(d.key("hl")); n != 0 {
		t.Errorf("%d highlight loads started", n)
	}
	h.keys("yp")
	if len(h.copied()) != 0 || h.message() != "No patch for this file" {
		t.Errorf("copies %q message %q", h.copied(), h.message())
	}
	h.keys("yy", "<Esc>")
	if len(h.copied()) != 0 {
		t.Errorf("copies %q", h.copied())
	}
}

func TestLargeFileStaysCheapWhenItGrows(t *testing.T) {
	t.Parallel()
	h := largeHarness(t, 100)
	h.keys("<CR>")
	path := filepath.Join(h.a.repo.Root(), "big.log")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(strings.Repeat("x", 1000)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	h.poll()
	if !strings.Contains(h.screen(), "Large file (1 KB)") {
		t.Fatalf("screen %q", h.screen())
	}
	if n := len(h.diff().dv.File().Lines); n != 0 {
		t.Errorf("the body has %d lines", n)
	}
}

func TestQuitCancelsPendingLoads(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	held := make(chan context.Context, 1)
	load(h.a, "test.hold", func(c context.Context) (int, error) { held <- c; return 0, nil })()
	ctx := <-held
	poll := h.a.pollCtx
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Fatal("quit was not requested")
	}
	if ctx.Err() == nil {
		t.Error("the context of a pending load is not cancelled")
	}
	if poll.Err() == nil {
		t.Error("the poll context is not cancelled")
	}
}

func TestSlowSideKeepsTheColoursOfTheFastSide(t *testing.T) {
	t.Parallel()
	r := fileRepo(t, "a.txt", "one\nOLDTEXT\nthree\n", "one\nNEWTEXT\nthree\n")
	h, start := newHarnessLazy(t, r, 120, 30, testConfig())
	h.a.hlTimeout = 50 * time.Millisecond
	h.a.hlLines = func(ctx context.Context, _, content string) ([][]highlight.Span, error) {
		if strings.Contains(content, "OLDTEXT") {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return [][]highlight.Span{{}}, nil
	}
	h.run(start)
	d := h.diff()
	msg, ok := d.loadHighlight(h.a, fileResult{change: git.FileChange{Path: "a.txt", Status: 'M'}, file: d.dv.File()})().(loaded[hlResult])
	if !ok || msg.err != nil {
		t.Fatalf("result %+v", msg)
	}
	if msg.value.new == nil || msg.value.old != nil {
		t.Errorf("old %v, new %v", msg.value.old, msg.value.new)
	}
}

// flatten runs the commands and returns the messages they give, without sending them.
func flatten(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch m := cmd().(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range m {
			out = append(out, flatten(c)...)
		}
		return out
	default:
		return []tea.Msg{m}
	}
}

func TestMoreDoesNotStartDuringRefresh(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	many(t, r, 250)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	s := h.table()
	rowsCmd := s.refresh(h.a, refreshFull)
	_, moveCmd := h.a.Update(keyMsg("G"))
	held := flatten(moveCmd)
	r.Write("many.txt", "newer\n")
	r.Commit("newer")
	h.run(rowsCmd)
	for _, m := range held {
		h.send(m)
	}
	for i := 0; i < 5 && s.moreBusy; i++ {
		h.settle()
	}
	hashes := strings.Fields(r.Git("rev-list", "HEAD"))
	for i, c := range s.data.commits {
		if c.Hash != hashes[i] {
			t.Fatalf("commit %d is %s, want %s", i, c.Hash, hashes[i])
		}
	}
	if len(s.data.commits) <= commitPage {
		t.Errorf("%d commits", len(s.data.commits))
	}
}

func TestGlobalKeysWorkWhileTableLoads(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	press := func(names ...string) {
		for _, n := range names {
			for _, r := range keyNames(n) {
				h.a.Update(keyMsg(r))
			}
		}
	}
	press(":", "commits", "<CR>")
	if h.top().name() != "commits" || !strings.Contains(h.screen(), loadingText) {
		t.Fatalf("top %s, screen %q", h.top().name(), h.screen())
	}
	press("?")
	if h.top().name() != "keys" {
		t.Errorf("? during the load: top is %s", h.top().name())
	}
	press("<Esc>", "<Esc>")
	if h.top().name() != "commits" {
		t.Fatalf("<Esc> during the load: top is %s", h.top().name())
	}
	press(":")
	if h.a.input == nil {
		t.Error(": during the load did not open the prompt")
	}
	press("<Esc>", "/")
	if h.a.input == nil {
		t.Error("/ during the load did not open the filter")
	}
	press("<Esc>", "j", "G", ":", "branches", "<CR>")
	if h.top().name() != "branches" {
		t.Errorf(":branches during the load: top is %s", h.top().name())
	}
}

func keyNames(n string) []string {
	if strings.HasPrefix(n, "<") {
		return []string{n}
	}
	out := make([]string, 0, len(n))
	for _, r := range n {
		out = append(out, string(r))
	}
	return out
}
