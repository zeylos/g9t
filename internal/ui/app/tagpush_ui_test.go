package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	tagHardText   = "A tag on a remote is hard to remove."
	tagMovesText  = "The remote tag moves. Clones that have the old tag keep it."
	tagFetchDiff  = "The fetch URL and the push URL differ: g9t cannot verify the tag on the remote."
	tagURLsText   = "The remote %s has more than one push URL. A tag push can reach only some of them. g9t does not push tags to it. Push with !push."
	urlsChanged   = "The URLs of the remote changed. Try again."
	signFailedMsg = "The push signature failed. Unlock the key in gpg-agent or ssh-agent, then try again."
)

// tagPushRepo has the lightweight tag v1 on the first commit, the annotated tag v2 on the second commit and the lightweight tag v3 on the fourth commit.
// The tag dates differ, so the table lists v3, v2, v1.
// Each name has a bare remote that holds main only.
func tagPushRepo(t *testing.T, remotes ...string) (*testutil.Repo, map[string]string) {
	t.Helper()
	r := testutil.NewRepo(t)
	configRepo(t, r)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	r.Git("tag", "v1")
	r.Write("b.txt", "two\n")
	r.Commit("second")
	r.Git("tag", "-a", "v2", "-m", "release two")
	r.Write("c.txt", "three\n")
	r.Commit("third")
	r.Write("d.txt", "four\n")
	r.Commit("fourth")
	r.Git("tag", "v3")
	bares := map[string]string{}
	for _, n := range remotes {
		bares[n] = addBareRemote(t, r, n)
	}
	return r, bares
}

func bareTag(r *testutil.Repo, bare, name string) string {
	out, _ := r.GitErr("--git-dir", bare, "rev-parse", "-q", "--verify", "refs/tags/"+name)
	return strings.TrimSpace(out)
}

func bareTagNames(r *testutil.Repo, bare string) []string {
	return strings.Fields(r.Git("--git-dir", bare, "for-each-ref", "--format=%(refname:short)", "refs/tags"))
}

func sendTag(r *testutil.Repo, bare, name string) {
	r.Git("push", "-q", bare, "refs/tags/"+name)
}

func tagPushAt(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	h := newTableHarness(t, r, 160, 40)
	h.command("tags")
	h.table()
	return h
}

func (h *harness) wantTagNote(kind chrome.MessageKind, text string) {
	h.t.Helper()
	if h.a.msg.text != text || h.a.msg.kind != kind {
		h.t.Errorf("message %q (kind %d), want %q (kind %d)", h.a.msg.text, h.a.msg.kind, text, kind)
	}
}

func (h *harness) wantTagNoteStart(kind chrome.MessageKind, prefix string) {
	h.t.Helper()
	if !strings.HasPrefix(h.a.msg.text, prefix) || h.a.msg.kind != kind {
		h.t.Errorf("message %q (kind %d), want prefix %q (kind %d)", h.a.msg.text, h.a.msg.kind, prefix, kind)
	}
}

// tagDialogOf returns the rows of the open confirmation without the empty rows and the row of the buttons.
// The box wraps a long line, so a row can hold part of a line.
func (h *harness) tagDialogOf() []string {
	h.t.Helper()
	var out []string
	for _, r := range dialogRows(h.t, h) {
		if r != "" {
			out = append(out, r)
		}
	}
	if len(out) < 2 {
		h.t.Fatalf("dialog %q", out)
	}
	out[0] = strings.TrimSpace(strings.TrimSuffix(out[0], "esc"))
	return out[:len(out)-1]
}

// wantTagDialog compares the title and the lines of the confirmation. It ignores the spaces, which the wrap of a long line moves.
// A short line must also show whole, with its spaces.
func (h *harness) wantTagDialog(want ...string) {
	h.t.Helper()
	got := h.tagDialogOf()
	flat := func(ls []string) string { return strings.ReplaceAll(strings.Join(ls, ""), " ", "") }
	if flat(got) != flat(want) {
		h.t.Errorf("dialog\n got %q\nwant %q", got, want)
	}
	for _, w := range want {
		if len(w) < 40 && !slices.Contains(got, w) {
			h.t.Errorf("no row %q in %q", w, got)
		}
	}
}

func (h *harness) wantNoTagDialog() {
	h.t.Helper()
	if _, ok := h.a.input.(*confirmState); ok {
		h.t.Fatalf("a confirmation is open:\n%s", h.screen())
	}
}

// tableOrder returns the names in the order of the table rows.
func (h *harness) tagTableOrder(names ...string) []string {
	var out []string
	for _, ri := range h.table().rows {
		if slices.Contains(names, ri.name) {
			out = append(out, ri.name)
		}
	}
	return out
}

// selectTags selects the rows from the first to the last of the names in the table. The names must be next to each other.
func (h *harness) selectTagRows(names ...string) {
	h.t.Helper()
	order := h.tagTableOrder(names...)
	h.moveTo("refs/tags/" + order[0])
	if len(order) == 1 {
		return
	}
	h.keys("V")
	for i := 0; h.cursorID() != "refs/tags/"+order[len(order)-1]; i++ {
		if i > 10 {
			h.t.Fatalf("no row %q", order[len(order)-1])
		}
		h.keys("j")
	}
	if got := len(h.table().selectedInfos()); got != len(names) {
		h.t.Fatalf("%d rows selected, want %d", got, len(names))
	}
}

func tagCommitLine(r *testutil.Repo, name string) string {
	return name + "  " + shortOf(r, "refs/tags/"+name+"^{commit}")
}

// commitLines returns the lines of a push confirmation for the tags, in the order of the table.
func (h *harness) tagCommitLines(r *testutil.Repo, names ...string) []string {
	var out []string
	for _, n := range h.tagTableOrder(names...) {
		out = append(out, tagCommitLine(r, n))
	}
	return out
}

func tagDialog(title, url string, lines []string, tail string) []string {
	return append(append([]string{title, "URL: " + url}, lines...), tail)
}

func TestTagPushOneRemoteConfirmsThenPushesEachKind(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"v1", "v2"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, "origin")
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/" + name)
			h.keys("P")
			h.wantNoTagPicker(t)
			cs, ok := h.a.input.(*confirmState)
			if !ok || !cs.slow {
				t.Fatalf("input %T, slow %v:\n%s", h.a.input, ok && cs.slow, h.screen())
			}
			h.wantTagDialog("Push tag "+name+" to origin?", "URL: "+bares["origin"],
				name+"  "+shortOf(r, "refs/tags/"+name+"^{commit}"), tagHardText)
			if bareTag(r, bares["origin"], name) != "" {
				t.Fatal("the remote has the tag before the answer")
			}
			h.keys("y")
			h.finishOps()
			h.wantTagNote(chrome.Info, "Pushed tag "+name+" to origin")
			if got, want := bareTag(r, bares["origin"], name), rev(r, "refs/tags/"+name); got != want {
				t.Errorf("remote tag %q, want %q", got, want)
			}
			if names := bareTagNames(r, bares["origin"]); len(names) != 1 {
				t.Errorf("remote tags %v", names)
			}
		})
	}
}

func (h *harness) mustConfirm() {
	h.t.Helper()
	if _, ok := h.a.input.(*confirmState); !ok {
		h.t.Fatalf("input %T, want a confirmation:\n%s", h.a.input, h.screen())
	}
}

func (h *harness) wantNoTagPicker(t *testing.T) {
	t.Helper()
	if _, ok := h.a.input.(*remotePickState); ok {
		t.Fatalf("a picker opened:\n%s", h.screen())
	}
}

func TestTagPushConfirmationFocusIsOnCancel(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.mustConfirm()
	h.keys("<CR>")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Error("the remote has a tag")
	}
}

func TestTagPushNoAndEscapePushNothing(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"n", "<Esc>"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, "origin")
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/v1")
			h.keys("P")
			h.mustConfirm()
			h.keys(key)
			if h.a.input != nil || len(h.ops) != 0 || h.opBusy() {
				t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
			}
			if len(bareTagNames(r, bares["origin"])) != 0 {
				t.Error("the remote has a tag")
			}
		})
	}
}

func TestTagPushBurstPushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keysAtOnce("P", "<CR>", "y", "y")
	h.finishOps()
	if _, ok := h.a.input.(*confirmState); !ok || len(h.ops) != 0 || h.opBusy() {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Fatal("the burst pushed a tag")
	}
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Pushed tag v1 to origin")
}

func TestTagPushBurstWithThePickerPushesNothing(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin", "backup")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keysAtOnce("P", "<CR>", "<CR>", "y")
	h.finishOps()
	h.remotePicker()
	if len(h.ops) != 0 || len(bareTagNames(r, bares["origin"]))+len(bareTagNames(r, bares["backup"])) != 0 {
		t.Fatal("the burst pushed a tag")
	}
	h.keys("<CR>")
	h.keysAtOnce("<CR>", "y")
	h.finishOps()
	h.wantTagDialog("Push tag v1 to origin?", "URL: "+bares["origin"], "v1  "+shortOf(r, "v1"), tagHardText)
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Fatal("the keys after the choice pushed a tag")
	}
}

func TestTagPushKeyBeforeTheConfirmationCancelsIt(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	cmd := h.heldKeys("P")
	h.keys("j")
	h.run(cmd)
	h.wantNoTagDialog()
	if len(h.ops) != 0 || len(bareTagNames(r, bares["origin"])) != 0 {
		t.Fatalf("ops %d", len(h.ops))
	}
	h.wantTagNote(chrome.Warning, "Push was cancelled: a key came before the confirmation.")
}

func TestTagPushKeyBeforeThePickerCancelsTheOpen(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin", "backup")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	cmd := h.heldKeys("P")
	h.keys("k")
	h.run(cmd)
	if h.a.input != nil {
		t.Fatalf("the picker opened late: %T", h.a.input)
	}
	h.wantTagNote(chrome.Warning, "Push was cancelled: a key came before the menu.")
}

func TestTagPushConfirmationGrace(t *testing.T) {
	t.Parallel()
	for _, seq := range append(graceSequences, []string{"y"}) {
		for _, wait := range []time.Duration{0, dialogGrace - time.Millisecond} {
			t.Run(strings.Join(seq, " ")+" at "+wait.String(), func(t *testing.T) {
				t.Parallel()
				r, bares := tagPushRepo(t, "origin")
				h, clock := graceHarness(t, r)
				h.command("tags")
				h.moveTo("refs/tags/v1")
				h.keysAtOnce("P")
				cs, ok := h.a.input.(*confirmState)
				if !ok {
					t.Fatalf("input %T", h.a.input)
				}
				*clock = clock.Add(wait)
				h.keysAtOnce(seq...)
				h.finishOps()
				if h.a.input != inputState(cs) || len(bareTagNames(r, bares["origin"])) != 0 {
					t.Fatalf("the keys answered: input %T", h.a.input)
				}
				*clock = clock.Add(time.Second)
				h.keysAtOnce("y")
				h.finishOps()
				if len(bareTagNames(r, bares["origin"])) != 1 {
					t.Error("y after the grace did not push")
				}
			})
		}
	}
}

func TestTagPushNCancelsAtOnce(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keysAtOnce("P")
	h.mustConfirm()
	h.keysAtOnce("n")
	if h.a.input != nil || len(h.ops) != 0 || len(bareTagNames(r, bares["origin"])) != 0 {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
}

func TestTagPushPickerTitleRowsAndStartItem(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		remotes []string
		config  [][]string
		want    string
	}{
		{"origin", []string{"backup", "origin"}, nil, "origin"},
		{"push default", []string{"origin", "backup"}, [][]string{{"remote.pushDefault", "backup"}}, "backup"},
		{"upstream remote", []string{"origin", "backup"}, [][]string{{"branch.main.remote", "backup"}, {"branch.main.merge", "refs/heads/main"}}, "backup"},
		{"no origin", []string{"beta", "alpha"}, nil, "alpha"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, c.remotes...)
			for _, kv := range c.config {
				r.Git("config", kv[0], kv[1])
			}
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/v1")
			h.keys("P")
			if got := h.remotePicker().p.Selected(); got != c.want {
				t.Errorf("start item %q, want %q", got, c.want)
			}
			s := h.screen()
			if !strings.Contains(s, "Push tag v1: select the remote") {
				t.Errorf("no title:\n%s", s)
			}
			for _, n := range c.remotes {
				if !strings.Contains(squash(s), n+" "+bares[n]) {
					t.Errorf("no row for %s:\n%s", n, s)
				}
			}
			if strings.Contains(s, "→") {
				t.Errorf("a row has an arrow:\n%s", s)
			}
		})
	}
}

func TestTagPushPickerTitles(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin", "backup")
	for _, c := range []struct {
		key, title string
		names      []string
	}{
		{"P", "Push tag v1: select the remote", []string{"v1"}},
		{"<C-p>", "Force push tag v1: select the remote", []string{"v1"}},
		{"P", "Push 2 tags: select the remote", []string{"v1", "v2"}},
		{"<C-p>", "Force push 3 tags: select the remote", []string{"v1", "v2", "v3"}},
	} {
		h := tagPushAt(t, r)
		h.selectTagRows(c.names...)
		h.keys(c.key)
		h.remotePicker()
		if !strings.Contains(h.screen(), c.title) {
			t.Errorf("no title %q:\n%s", c.title, h.screen())
		}
	}
}

func TestTagPushPickerChoosesTheRemote(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin", "backup")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("P")
	h.moveToRemote("backup")
	h.keys("<CR>")
	h.wantTagDialog("Push tag v2 to backup?", "URL: "+bares["backup"], "v2  "+shortOf(r, "v2^{commit}"), tagHardText)
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Pushed tag v2 to backup")
	if bareTag(r, bares["backup"], "v2") != rev(r, "refs/tags/v2") || len(bareTagNames(r, bares["origin"])) != 0 {
		t.Errorf("backup %v, origin %v", bareTagNames(r, bares["backup"]), bareTagNames(r, bares["origin"]))
	}
}

func TestTagPushPickerKeepsTheGuards(t *testing.T) {
	t.Parallel()
	t.Run("cursor move grace", func(t *testing.T) {
		t.Parallel()
		r, bares := tagPushRepo(t, "origin", "backup")
		h := tagPushAt(t, r)
		h.moveTo("refs/tags/v1")
		h.keys("P", "j")
		h.keysAtOnce("<CR>")
		h.remotePicker()
		if len(h.ops) != 0 || len(bareTagNames(r, bares["backup"])) != 0 {
			t.Fatal("<CR> right after a move chose")
		}
	})
	t.Run("y n and the mouse", func(t *testing.T) {
		t.Parallel()
		r, _ := tagPushRepo(t, "origin", "backup")
		h := tagPushAt(t, r)
		h.moveTo("refs/tags/v1")
		h.keys("P")
		ps := h.remotePicker()
		h.keys("y", "n", "P")
		h.send(tea.MouseClickMsg{X: 60, Y: 18, Button: tea.MouseLeft})
		h.send(tea.MouseWheelMsg{X: 60, Y: 18, Button: tea.MouseWheelDown})
		if h.a.input != inputState(ps) || ps.p.Selected() != "origin" || len(h.ops) != 0 {
			t.Fatalf("input %T, selected %q", h.a.input, ps.p.Selected())
		}
	})
	t.Run("escape cancels", func(t *testing.T) {
		t.Parallel()
		r, _ := tagPushRepo(t, "origin", "backup")
		h := tagPushAt(t, r)
		h.moveTo("refs/tags/v1")
		h.keys("P", "<Esc>")
		if h.a.input != nil || len(h.ops) != 0 {
			t.Fatalf("input %T", h.a.input)
		}
	})
	t.Run("small terminal", func(t *testing.T) {
		t.Parallel()
		r, _ := tagPushRepo(t, "origin", "backup")
		h := tagPushAt(t, r)
		h.moveTo("refs/tags/v1")
		h.keys("P")
		h.send(tea.WindowSizeMsg{Width: 20, Height: 8})
		h.keys("<CR>")
		h.wantTagNote(chrome.Warning, tooSmallDialog)
		h.remotePicker()
	})
}

func TestTagPushPickerProblemRows(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin", "backup", "mirror")
	twoPushURLs(t, r, "backup", bares["backup"])
	r.Git("config", "remote.mirror.mirror", "true")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	s := squash(h.screen())
	for _, want := range []string{"backup The remote backup has more than one push URL.", "mirror The remote mirror is a mirror."} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, h.screen())
		}
	}
	h.moveToRemote("backup")
	h.keys("<CR>")
	h.wantTagNote(chrome.Warning, strings.Replace(tagURLsText, "%s", "backup", 1))
	h.remotePicker()
	h.moveToRemote("mirror")
	h.keys("<CR>")
	h.wantTagNoteStart(chrome.Warning, "The remote mirror is a mirror.")
	h.remotePicker()
	if len(h.ops) != 0 {
		t.Fatal("a problem row started an action")
	}
}

func TestTagPushPickerRelabelsOnResize(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t)
	long := "https://example.com/some/long/path/to/repo.git"
	fakeRemote(r, "origin", long, "main")
	fakeRemote(r, "backup", "https://host/b", "main")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.moveToRemote("backup")
	for _, width := range []int{160, 70, 160} {
		h.width = width
		h.send(tea.WindowSizeMsg{Width: width, Height: 40})
		ps := h.remotePicker()
		if got := ps.p.Selected(); got != "backup" {
			t.Fatalf("width %d: cursor on %q", width, got)
		}
		room := ps.p.LabelRoom(h.a.dialogW())
		labels := pickerLabels(t, ps)
		for _, l := range labels {
			if text.Width(l) > room || strings.Contains(l, "→") {
				t.Errorf("width %d: label %q, room %d", width, l, room)
			}
		}
		if width == 160 && !slices.Equal(labels, []string{"backup  https://host/b", "origin  " + long}) {
			t.Errorf("labels %q", labels)
		}
	}
}

func TestTagPushSelectionOfThreeTags(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.selectTagRows("v1", "v2", "v3")
	h.keys("P")
	h.wantTagDialog(tagDialog("Push 3 tags to origin?", bares["origin"], h.tagCommitLines(r, "v1", "v2", "v3"), tagHardText)...)
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Pushed 3 tags to origin")
	if got := bareTagNames(r, bares["origin"]); !slices.Equal(got, []string{"v1", "v2", "v3"}) {
		t.Errorf("remote tags %v", got)
	}
}

func TestTagPushListsEachTag(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	for _, n := range []string{"w1", "w2", "w3", "w4"} {
		r.Git("tag", n)
	}
	h := tagPushAt(t, r)
	h.keys("V", "G")
	h.keys("P")
	rows := h.tagDialogOf()
	if got := countTagLines(rows); rows[0] != "Push 7 tags to origin?" || got != 7 {
		t.Errorf("%d tags listed in %q", got, rows)
	}
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Pushed 7 tags to origin")
	if got := len(bareTagNames(r, bares["origin"])); got != 7 {
		t.Errorf("remote has %d tags", got)
	}
}

func TestTagPushRemoteAlreadyHasTheTag(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		have  []string
		pick  []string
		want  string
		after int
	}{
		{"one", []string{"v1"}, []string{"v1"}, "origin already has the tag v1", 1},
		{"two", []string{"v1", "v3"}, []string{"v1", "v2", "v3"}, "Pushed 1 tag to origin, 2 were already there", 3},
		{"all", []string{"v1", "v2"}, []string{"v1", "v2"}, "origin already has the 2 tags", 2},
		{"one of two", []string{"v2"}, []string{"v1", "v2"}, "Pushed 1 tag to origin, 1 was already there", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, "origin")
			for _, n := range c.have {
				sendTag(r, bares["origin"], n)
			}
			h := tagPushAt(t, r)
			h.selectTagRows(c.pick...)
			h.keys("P", "y")
			h.finishOps()
			h.wantTagNote(chrome.Info, c.want)
			if got := len(bareTagNames(r, bares["origin"])); got != c.after {
				t.Errorf("remote has %d tags, want %d", got, c.after)
			}
		})
	}
}

func TestTagPushRemoteHasAnotherObject(t *testing.T) {
	t.Parallel()
	const base = "The remote origin already has the tag v3 with a different value. g9t does not move a tag on a remote."
	const warning = base + " Use <C-p> to move it."
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v3")
	old := bareTag(r, bares["origin"], "v3")
	r.Git("tag", "-f", "v3", "HEAD~1")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v3")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, warning)
	if bareTag(r, bares["origin"], "v3") != old {
		t.Error("the remote tag moved")
	}
	h.selectTagRows("v2", "v3")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, base+" No tag was pushed. Use <C-p> to move it.")
	if bareTag(r, bares["origin"], "v3") != old || bareTag(r, bares["origin"], "v2") != "" {
		t.Error("the remote changed")
	}
}

func TestTagPushPluralWarningNamesBothKeys(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["origin"], "v3")
	r.Git("tag", "-f", "v1", "HEAD")
	r.Git("tag", "-f", "v3", "HEAD~1")
	h := tagPushAt(t, r)
	h.selectTagRows("v1", "v2", "v3")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The remote origin already has the tags "+strings.Join(h.tagTableOrder("v1", "v3"), ", ")+" with a different value. g9t does not move a tag on a remote. No tag was pushed. Use <C-p> to move them.")
}

func TestTagPushTwoPushURLs(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	twoPushURLs(t, r, "origin", bares["origin"])
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.wantNoTagDialog()
	h.wantTagNote(chrome.Warning, strings.Replace(tagURLsText, "%s", "origin", 1))
	h.keys("<C-p>")
	h.finishOps()
	h.wantNoTagDialog()
	h.wantTagNote(chrome.Warning, strings.Replace(tagURLsText, "%s", "origin", 1))
	if h.a.input != nil || len(h.ops) != 0 {
		t.Fatalf("input %T", h.a.input)
	}
}

func TestTagPushOneRemoteWithAProblemWarns(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	r.Git("config", "remote.origin.mirror", "true")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P")
	h.wantTagNoteStart(chrome.Warning, "The remote origin is a mirror.")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Fatalf("input %T", h.a.input)
	}
}

func TestTagPushZeroRemotes(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t)
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	for _, key := range []string{"P", "<C-p>"} {
		h.keys(key)
		h.finishOps()
		h.wantTagNote(chrome.Warning, "No remote")
		if h.a.input != nil || len(h.ops) != 0 || h.opBusy() {
			t.Fatalf("%s: input %T", key, h.a.input)
		}
	}
}

func TestTagPushWithNoRowWarns(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	addBareRemote(t, r, "origin")
	h := tagPushAt(t, r)
	for _, key := range []string{"P", "<C-p>"} {
		h.keys(key)
		h.wantTagNote(chrome.Warning, "No tag under the cursor")
		if h.a.input != nil || len(h.ops) != 0 {
			t.Fatalf("%s: input %T", key, h.a.input)
		}
	}
}

func TestTagPushStateChangeAfterTheDialogPushesNothing(t *testing.T) {
	t.Parallel()
	for _, picker := range []bool{false, true} {
		name := map[bool]string{false: "one remote", true: "picker"}[picker]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			remotes := []string{"origin"}
			if picker {
				remotes = append(remotes, "backup")
			}
			r, bares := tagPushRepo(t, remotes...)
			other := filepath.Join(t.TempDir(), "other.git")
			r.Git("init", "-q", "--bare", "-b", "main", other)
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/v1")
			h.keys("P")
			if picker {
				h.keys("<CR>")
			}
			h.wantTagDialog("Push tag v1 to origin?", "URL: "+bares["origin"], "v1  "+shortOf(r, "v1"), tagHardText)
			r.Git("remote", "set-url", "origin", other)
			h.keys("y")
			h.finishOps()
			h.wantTagNote(chrome.Warning, urlsChanged)
			if len(bareTagNames(r, bares["origin"]))+len(bareTagNames(r, other)) != 0 {
				t.Error("a tag was pushed")
			}
		})
	}
}

func TestTagPushTagChangedBeforeTheRunPushesNothing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		change func(r *testutil.Repo)
	}{
		{"deleted", func(r *testutil.Repo) { r.Git("tag", "-d", "v1") }},
		{"moved", func(r *testutil.Repo) { r.Git("tag", "-f", "v1", "HEAD") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, "origin")
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/v1")
			h.keys("P")
			c.change(r)
			h.keys("y")
			h.finishOps()
			h.wantTagNote(chrome.Warning, "The tag v1 changed. Try again.")
			if len(bareTagNames(r, bares["origin"])) != 0 {
				t.Error("a tag was pushed")
			}
		})
	}
}

func TestTagPushStoppedOpSaysTheResultIsNotKnown(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P", "y")
	if !h.opBusy() {
		t.Fatal("no push runs")
	}
	h.keys("<C-c>", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "Push: stopped. The result of the push is not known. Fetch to see the state of the remote.")
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Error("a tag was pushed")
	}
}

func TestTagPushPlainFailureOpensTheOutput(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	hook := filepath.Join(bares["origin"], "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho no tags today >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNoteStart(chrome.Failure, "Push: ")
	if h.a.top().name() != "output" {
		t.Errorf("no output view:\n%s", h.screen())
	}
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Error("a tag was pushed")
	}
}

func TestTagPushSignatureFailureIsAWarning(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	r.Git("config", "push.gpgSign", "true")
	r.Git("config", "gpg.program", "/nonexistent/gpg-must-not-run")
	r.Git("--git-dir", bares["origin"], "config", "receive.certNonceSeed", "seed")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, signFailedMsg)
	if h.a.input != nil || h.a.top().name() == "output" || len(bareTagNames(r, bares["origin"])) != 0 {
		t.Errorf("input %T, top %s", h.a.input, h.a.top().name())
	}
}

func TestTagPushTagChangedBeforeTheForceReadWarns(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	r.Git("tag", "-f", "v1", "HEAD")
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The tag v1 changed. Try again.")
	h.wantNoTagDialog()
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Error("a tag was pushed")
	}
}

func TestTagForceMovesAnOlderTag(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	oldCommit := shortOf(r, "v1")
	r.Git("tag", "-f", "v1", "HEAD")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	if !h.opBusy() || h.message() != "Reading the tags of origin..." {
		t.Fatalf("busy %v, message %q", h.opBusy(), h.message())
	}
	h.wantNoTagDialog()
	h.finishOps()
	h.wantTagDialog("Force push tag v1 to origin?", "URL: "+bares["origin"], "v1  "+oldCommit+" -> "+shortOf(r, "HEAD"), tagMovesText)
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed tag v1 to origin")
	if got, want := bareTag(r, bares["origin"], "v1"), rev(r, "refs/tags/v1"); got != want {
		t.Errorf("remote tag %q, want %q", got, want)
	}
}

func TestTagForceMovesAnAnnotatedTag(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v2")
	old := bareTag(r, bares["origin"], "v2")
	oldCommit := shortOf(r, "v2^{commit}")
	r.Git("tag", "-f", "-a", "v2", "-m", "again", "HEAD")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagDialog("Force push tag v2 to origin?", "URL: "+bares["origin"], "v2  "+oldCommit+" -> "+shortOf(r, "HEAD"), tagMovesText)
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed tag v2 to origin")
	if got := bareTag(r, bares["origin"], "v2"); got == old || got != rev(r, "refs/tags/v2") {
		t.Errorf("remote tag %q", got)
	}
}

func TestTagForceNewTag(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagDialog("Force push tag v2 to origin?", "URL: "+bares["origin"], "v2  new", tagMovesText)
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed tag v2 to origin")
	if bareTag(r, bares["origin"], "v2") != rev(r, "refs/tags/v2") {
		t.Error("the remote has no tag")
	}
}

func TestTagForceAllEqualOpensNoDialog(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["origin"], "v2")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	h.wantNoTagDialog()
	h.wantTagNote(chrome.Info, "origin already has the tag v1")
	h.selectTagRows("v1", "v2")
	h.keys("<C-p>")
	h.finishOps()
	h.wantNoTagDialog()
	h.wantTagNote(chrome.Info, "origin already has the 2 tags")
	if len(h.ops) != 0 || h.opBusy() {
		t.Fatal("an action runs")
	}
}

func TestTagForceMixInASelection(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["origin"], "v3")
	oldV3 := shortOf(r, "v3")
	r.Git("tag", "-f", "v3", "HEAD~1")
	h := tagPushAt(t, r)
	h.selectTagRows("v1", "v2", "v3")
	h.keys("<C-p>")
	h.finishOps()
	lines := map[string]string{"v1": "v1  no change", "v2": "v2  new", "v3": "v3  " + oldV3 + " -> " + shortOf(r, "v3")}
	want := []string{lines["v3"], lines["v2"], lines["v1"]}
	h.wantTagDialog(tagDialog("Force push 2 tags to origin?", bares["origin"], want, tagMovesText)...)
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed 2 tags to origin")
	for _, n := range []string{"v1", "v2", "v3"} {
		if bareTag(r, bares["origin"], n) != rev(r, "refs/tags/"+n) {
			t.Errorf("remote tag %s differs", n)
		}
	}
}

func TestTagForceRemoteChangedAfterTheReadGivesTheLeaseWarning(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	oldCommit := shortOf(r, "v1")
	r.Git("tag", "-f", "v1", "HEAD")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagDialog("Force push tag v1 to origin?", "URL: "+bares["origin"], "v1  "+oldCommit+" -> "+shortOf(r, "HEAD"), tagMovesText)
	r.Git("--git-dir", bares["origin"], "update-ref", "refs/tags/v1", rev(r, "HEAD~1"))
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The tag v1 on origin changed after the read. Read the remote tags again.")
	if got := bareTag(r, bares["origin"], "v1"); got != rev(r, "HEAD~1") {
		t.Errorf("the remote tag is %q", got)
	}
}

func TestTagForceFailedReadShowsTheFailureAndNoDialog(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	missing := filepath.Join(t.TempDir(), "missing.git")
	r.Git("remote", "set-url", "origin", missing)
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	h.wantNoTagDialog()
	h.wantTagNoteStart(chrome.Failure, "Reading the tags of origin: ")
	if h.a.input != nil || len(h.ops) != 0 || h.opBusy() {
		t.Fatalf("input %T", h.a.input)
	}
}

func TestTagForceKeysDuringTheReadDoNotAnswerTheDialog(t *testing.T) {
	t.Parallel()
	for _, typed := range [][]string{{"y"}, {"<CR>"}, {"y", "y"}, {"j"}} {
		t.Run(strings.Join(typed, ""), func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, "origin")
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/v2")
			h.keys("<C-p>")
			h.keys(typed...)
			h.finishOps()
			h.finishOps()
			if cs, ok := h.a.input.(*confirmState); ok {
				t.Fatalf("a dialog opened after typed keys: %v", cs)
			}
			if len(h.ops) != 0 || h.opBusy() || len(bareTagNames(r, bares["origin"])) != 0 {
				t.Fatalf("ops %d, remote tags %v", len(h.ops), bareTagNames(r, bares["origin"]))
			}
			h.wantTagNoteStart(chrome.Warning, "Force push was cancelled: ")
		})
	}
}

func TestTagForceDialogAnswerKeysWaitForTheGrace(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"y", "<CR>", "h", "l", "<Tab>", "<Left>", "<Right>"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, "origin")
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/v2")
			h.keys("<C-p>")
			h.finishOps()
			cs, ok := h.a.input.(*confirmState)
			if !ok || !cs.slow {
				t.Fatalf("input %T", h.a.input)
			}
			h.keysAtOnce(key, "y")
			h.finishOps()
			if _, ok := h.a.input.(*confirmState); !ok || len(h.ops) != 0 || len(bareTagNames(r, bares["origin"])) != 0 {
				t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
			}
			h.keys("n")
			if h.a.input != nil || len(bareTagNames(r, bares["origin"])) != 0 {
				t.Fatal("n did not cancel")
			}
		})
	}
}

func TestTagForceDialogFocusIsOnCancel(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>")
	h.finishOps()
	h.mustConfirm()
	h.keys("<CR>")
	h.finishOps()
	if h.a.input != nil || len(bareTagNames(r, bares["origin"])) != 0 {
		t.Fatalf("input %T", h.a.input)
	}
}

func TestTagForceThroughThePickerAndItsProblemRows(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin", "backup", "split", "multi")
	r.Git("remote", "set-url", "--push", "split", bares["split"])
	r.Git("remote", "set-url", "split", filepath.Join(t.TempDir(), "elsewhere.git"))
	twoPushURLs(t, r, "multi", bares["multi"])
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>")
	s := squash(h.screen())
	for _, want := range []string{"split " + tagFetchDiff, "multi The remote multi has more than one push URL."} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, h.screen())
		}
	}
	h.moveToRemote("split")
	h.keys("<CR>")
	h.wantTagNote(chrome.Warning, tagFetchDiff)
	h.remotePicker()
	h.moveToRemote("backup")
	h.keys("<CR>")
	h.wantNoTagDialog()
	h.finishOps()
	h.wantTagDialog("Force push tag v2 to backup?", "URL: "+bares["backup"], "v2  new", tagMovesText)
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed tag v2 to backup")
	if bareTag(r, bares["backup"], "v2") == "" || len(bareTagNames(r, bares["origin"])) != 0 {
		t.Error("the tag is not on backup only")
	}
}

func TestTagPushPickerAllowsAFetchURLThatDiffers(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin", "split")
	r.Git("remote", "set-url", "--push", "split", bares["split"])
	r.Git("remote", "set-url", "split", filepath.Join(t.TempDir(), "elsewhere.git"))
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("P")
	h.moveToRemote("split")
	h.keys("<CR>")
	h.wantTagDialog("Push tag v2 to split?", "URL: "+bares["split"], "v2  "+shortOf(r, "v2^{commit}"), tagHardText)
}

func TestTagForceOneRemoteWithAFetchURLThatDiffersWarns(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	r.Git("remote", "set-url", "--push", "origin", bares["origin"])
	r.Git("remote", "set-url", "origin", filepath.Join(t.TempDir(), "elsewhere.git"))
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagNote(chrome.Warning, tagFetchDiff)
	if h.a.input != nil || len(h.ops) != 0 || h.opBusy() {
		t.Fatalf("input %T", h.a.input)
	}
	h.keys("P")
	h.wantTagDialog("Push tag v1 to origin?", "URL: "+bares["origin"], "v1  "+shortOf(r, "v1"), tagHardText)
}

func TestTagForceStateChangeAfterTheDialogPushesNothing(t *testing.T) {
	t.Parallel()
	for _, picker := range []bool{false, true} {
		name := map[bool]string{false: "one remote", true: "picker"}[picker]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			remotes := []string{"origin"}
			if picker {
				remotes = append(remotes, "backup")
			}
			r, bares := tagPushRepo(t, remotes...)
			other := filepath.Join(t.TempDir(), "other.git")
			r.Git("init", "-q", "--bare", "-b", "main", other)
			h := tagPushAt(t, r)
			h.moveTo("refs/tags/v1")
			h.keys("<C-p>")
			if picker {
				h.keys("<CR>")
			}
			h.finishOps()
			h.wantTagDialog("Force push tag v1 to origin?", "URL: "+bares["origin"], "v1  new", tagMovesText)
			r.Git("remote", "set-url", "origin", other)
			h.keys("y")
			h.finishOps()
			h.wantTagNote(chrome.Warning, urlsChanged)
			if len(bareTagNames(r, bares["origin"]))+len(bareTagNames(r, other)) != 0 {
				t.Error("a tag was pushed")
			}
		})
	}
}

func TestTagForceStopDuringTheReadOpensNoDialog(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	if !h.opBusy() {
		t.Fatal("no read runs")
	}
	h.keys("<C-c>", "y")
	h.finishOps()
	h.wantNoTagDialog()
	h.wantTagNote(chrome.Warning, "Reading the tags of origin: stopped")
	if h.a.input != nil || len(bareTagNames(r, bares["origin"])) != 0 {
		t.Fatalf("input %T", h.a.input)
	}
}

func TestTagForceStoppedPushSaysTheResultIsNotKnown(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	h.keys("y")
	h.keys("<C-c>", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "Force push: stopped. The result of the push is not known. Fetch to see the state of the remote.")
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Error("a tag was pushed")
	}
}

func TestTagPushKeysStaySilentInTheTreeOfTheTagsTable(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<Tab>")
	if h.table().bodyFocused {
		t.Fatal("the tree has no focus")
	}
	h.keys("P", "<C-p>")
	if h.a.input != nil || len(h.ops) != 0 || h.opBusy() {
		t.Fatalf("input %T", h.a.input)
	}
}

func TestTagPushLegendShowsPushInTheSecondRow(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	cols := h.a.legendColumns()
	if len(cols) < 4 {
		t.Fatalf("%d columns", len(cols))
	}
	write := cols[3]
	if len(write) != 4 || write[0].Key != "a" || write[0].Desc != "add" || write[1].Key != "P" || write[1].Desc != "push" ||
		write[2].Key != "" || write[3].Key != "<C-x>" {
		t.Errorf("write column %+v", write)
	}
	if strings.Contains(h.legend(), "<C-p>") {
		t.Errorf("the legend shows <C-p>:\n%s", h.legend())
	}
}

func TestTagPushKeysViewShowsBothRowsForTheTagsTable(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.keys("?")
	rows := allKeys(keysView(t, h))
	if !hasRow(rows, "P", "push", ":tags") || !hasRow(rows, "<C-p>", "force push", ":tags") {
		t.Errorf("no push rows for :tags:\n%s", linesOf(rows))
	}
}

// No command opens a tags table inside a pull request group today. The test marks the frame, so that a future path is covered.
func TestTagPushKeysDoNothingWhenAFrameBelongsToAPullRequest(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.a.stack[len(h.a.stack)-1].pr = &prContext{}
	if h.a.pushKeysAllowed() {
		t.Fatal("the push keys are allowed")
	}
	h.wantPushKeys("tags table of a pull request", false)
}

// sevenTags adds the tags w1 to w4 on HEAD, sends the seven tags to the remote and returns the table order.
func sevenTagsOnRemote(r *testutil.Repo, bare string) {
	for _, n := range []string{"w1", "w2", "w3", "w4"} {
		r.Git("tag", n)
	}
	r.Git("push", "-q", bare, "--tags")
}

// remoteMoves makes the remote hold the tag on HEAD~1, which no local tag uses.
func remoteMoves(r *testutil.Repo, bare, name string) {
	r.Git("--git-dir", bare, "update-ref", "refs/tags/"+name, rev(r, "HEAD~1"))
}

var sevenNames = []string{"v1", "v2", "v3", "w1", "w2", "w3", "w4"}

func TestTagForceListsTheMovedTagFirstWhenItIsLastInTheTable(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sevenTagsOnRemote(r, bares["origin"])
	h := tagPushAt(t, r)
	order := h.tagTableOrder(sevenNames...)
	last := order[len(order)-1]
	remoteMoves(r, bares["origin"], last)
	h.keys("V", "G")
	h.keys("<C-p>")
	h.finishOps()
	rows := h.tagDialogOf()
	moved := last + "  " + shortOf(r, "HEAD~1") + " -> " + shortOf(r, last+"^{commit}")
	if first := firstTagLine(rows); rows[0] != "Force push tag "+last+" to origin?" || first < 0 || rows[first] != moved {
		t.Errorf("dialog %q, want the moved line %q first", rows, moved)
	}
	if !slices.Contains(rows, "and 2 more with no change") {
		t.Errorf("no more line in %q", rows)
	}
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed tag "+last+" to origin")
}

func TestTagForceListsEveryMovedAndNewLineBeforeNoChange(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sevenTagsOnRemote(r, bares["origin"])
	h := tagPushAt(t, r)
	order := h.tagTableOrder(sevenNames...)
	r.Git("push", "-q", "--delete", bares["origin"], order[1])
	var want []string
	for _, n := range order[len(order)-3:] {
		remoteMoves(r, bares["origin"], n)
		want = append(want, n+"  "+shortOf(r, "HEAD~1")+" -> "+shortOf(r, n+"^{commit}"))
	}
	want = append(want, order[1]+"  new")
	h.keys("V", "G")
	h.keys("<C-p>")
	h.finishOps()
	rows := h.tagDialogOf()
	if rows[0] != "Force push 4 tags to origin?" {
		t.Errorf("title %q", rows[0])
	}
	first := firstTagLine(rows)
	if first < 0 || !slices.Equal(rows[first:first+len(want)], want) {
		t.Errorf("lines %q, want %q", rows, want)
	}
	if !slices.Contains(rows, "and 2 more with no change") {
		t.Errorf("no more line in %q", rows)
	}
}

var tagLine = regexp.MustCompile(`^\S+  (new|no change|[0-9a-f]{7,}( -> [0-9a-f]{7,})?)$`)

// countTagLines counts the tag lines of a dialog. It fails when a line "and <n> more" hides a tag that the push sends.
func countTagLines(rows []string) int {
	n := 0
	for _, r := range rows {
		if tagLine.MatchString(r) {
			n++
		}
	}
	return n
}

func firstTagLine(rows []string) int {
	return slices.IndexFunc(rows, tagLine.MatchString)
}

func TestTagPushListsEverySentTag(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	for _, n := range []string{"w1", "w2", "w3", "w4"} {
		r.Git("tag", n)
	}
	h := tagPushAt(t, r)
	h.keys("V", "G")
	h.keys("P")
	rows := h.tagDialogOf()
	if got := countTagLines(rows); got != 7 {
		t.Errorf("%d tag lines in %q", got, rows)
	}
}

func TestTagPushAndForceRefuseMoreThanTheMaximum(t *testing.T) {
	t.Parallel()
	for _, force := range []bool{false, true} {
		key, verb := "P", "Push"
		if force {
			key, verb = "<C-p>", "Force push"
		}
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			r, bares := tagPushRepo(t, "origin")
			for i := 0; i < 18; i++ {
				r.Git("tag", "x"+strconv.Itoa(i))
			}
			h := tagPushAt(t, r)
			h.keys("V", "G")
			if got := len(h.table().selectedInfos()); got != 21 {
				t.Fatalf("%d rows selected", got)
			}
			h.keys(key)
			h.wantNoTagDialog()
			h.wantTagNote(chrome.Warning, verb+" works on at most 20 tags at one time.")
			if len(h.ops) != 0 || h.opBusy() || len(bareTagNames(r, bares["origin"])) != 0 {
				t.Errorf("an action ran: ops %d", len(h.ops))
			}
		})
	}
}

func TestTagForceTwentyTagsFitAndAreAllListed(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	for i := 0; i < 17; i++ {
		r.Git("tag", "x"+strconv.Itoa(i))
	}
	h := tagPushAt(t, r)
	h.keys("V", "G")
	h.keys("<C-p>")
	h.finishOps()
	rows := h.tagDialogOf()
	if got := countTagLines(rows); got != 20 {
		t.Errorf("%d tag lines in %q", got, rows)
	}
}

func TestTagForceTooSmallATerminalForTheSentLinesWarns(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	h := newTableHarness(t, r, 160, 12)
	h.command("tags")
	h.table()
	h.keys("V", "G")
	h.keys("<C-p>")
	h.finishOps()
	h.wantNoTagDialog()
	h.wantTagNote(chrome.Warning, tooSmallDialog)
}

func TestTagForceRemoteGotTheSameTagAfterTheReadSaysAlreadyThere(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	r.Git("tag", "-f", "v1", "HEAD")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	h.finishOps()
	r.Git("--git-dir", bares["origin"], "update-ref", "refs/tags/v1", rev(r, "v1"))
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "origin already has the tag v1")
}

func TestTagForceRaceInAMixReportsBothCounts(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	sendTag(r, bares["origin"], "v3")
	r.Git("tag", "-f", "v1", "HEAD")
	r.Git("tag", "-f", "v3", "HEAD~1")
	h := tagPushAt(t, r)
	h.selectTagRows("v1", "v2", "v3")
	h.keys("<C-p>")
	h.finishOps()
	r.Git("--git-dir", bares["origin"], "update-ref", "refs/tags/v1", rev(r, "v1"))
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed 2 tags to origin, 1 was already there")
	r2, bares2 := tagPushRepo(t, "origin")
	h2 := tagPushAt(t, r2)
	h2.selectTagRows("v1", "v2")
	h2.keys("<C-p>")
	h2.finishOps()
	r2.Git("--git-dir", bares2["origin"], "update-ref", "refs/tags/v1", rev(r2, "v1"))
	h2.keys("y")
	h2.finishOps()
	h2.wantTagNote(chrome.Info, "Force pushed 1 tag to origin, 1 was already there")
}

func TestTagForceViewChangeDuringTheReadOpensNoDialog(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	if !h.opBusy() {
		t.Fatal("no read runs")
	}
	h.a.push(newTextScreen(h.a, "output", "output", "text"))
	h.finishOps()
	h.wantNoTagDialog()
	h.wantTagNote(chrome.Warning, "Force push was cancelled: the view changed.")
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Error("a tag was pushed")
	}
}

// fakeGit puts a git on PATH that runs the real git and drops the lines of stdout that match drop, for a push only.
func fakeGit(t *testing.T, drop string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" != push ]; then exec " + real + " \"$@\"; fi\nout=$(" + real + " \"$@\")\nrc=$?\nprintf '%s\\n' \"$out\" | grep -v '" + drop + "'\nexit $rc\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestTagPushSaysWhatGitDidNotReport(t *testing.T) {
	const notSeen = " Fetch to see the state of the remote."
	cases := []struct {
		name, drop, want string
		force            bool
		tags             []string
	}{
		{"none reported", "refs/tags", "Git did not report 2 tags for origin." + notSeen, false, []string{"v1", "v2"}},
		{"one missing", "refs/tags/v2", "Pushed tag v1 to origin. Git did not report 1 tag." + notSeen, false, []string{"v1", "v2"}},
		{"force none reported", "refs/tags", "Git did not report 1 tag for origin." + notSeen, true, []string{"v1"}},
		{"force one missing", "refs/tags/v2", "Force pushed tag v1 to origin. Git did not report 1 tag." + notSeen, true, []string{"v1", "v2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _ := tagPushRepo(t, "origin")
			h := tagPushAt(t, r)
			fakeGit(t, c.drop)
			h.selectTagRows(c.tags...)
			key := "P"
			if c.force {
				key = "<C-p>"
			}
			h.keys(key)
			h.finishOps()
			h.keys("y")
			h.finishOps()
			h.wantTagNote(chrome.Info, c.want)
		})
	}
}

func TestTagPushRefusalOfASelectionSaysNoTagWasPushed(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	r.Git("push", "-q", bares["origin"], "v1^{commit}:refs/tags/v2")
	h := tagPushAt(t, r)
	h.selectTagRows("v1", "v2", "v3")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The remote origin already has the tag v2 with a different value. g9t does not move a tag on a remote. No tag was pushed. Use <C-p> to move it.")
	if got := bareTagNames(r, bares["origin"]); !slices.Equal(got, []string{"v2"}) {
		t.Errorf("remote tags %v", got)
	}
}

func TestTagPushAndForceShowATagObjectThatDiffersOnTheSameCommit(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	r.Git("push", "-q", bares["origin"], "v2^{commit}:refs/tags/v2")
	oldObject, newObject := rev(r, "v2^{commit}"), rev(r, "v2")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The remote origin already has the tag v2 with a different value. g9t does not move a tag on a remote. Use <C-p> to move it.")
	h.keys("<C-p>")
	h.finishOps()
	n := len(shortOf(r, "v2^{commit}"))
	h.wantTagDialog("Force push tag v2 to origin?", "URL: "+bares["origin"], "v2  "+oldObject[:n]+" -> "+newObject[:n]+" (tag object)", tagMovesText)
}

func TestTagPushSelectionMadeDuringThePushStays(t *testing.T) {
	t.Parallel()
	r, _ := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.selectTagRows("v1", "v2")
	h.keys("P", "y")
	h.moveTo("refs/tags/v3")
	if got := len(h.table().selectedInfos()); got != 2 {
		t.Fatalf("%d rows selected during the push", got)
	}
	h.finishOps()
	h.wantTagNote(chrome.Info, "Pushed 2 tags to origin")
	got := h.table().selectedInfos()
	if len(got) != 2 {
		t.Errorf("the selection of the push was not kept: %d rows", len(got))
	}
}

func TestTagPushSelectionStaysAfterAFailureAndClearsAfterASuccess(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v3")
	r.Git("tag", "-f", "v3", "HEAD~1")
	h := tagPushAt(t, r)
	h.selectTagRows("v2", "v3")
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The remote origin already has the tag v3 with a different value. g9t does not move a tag on a remote. No tag was pushed. Use <C-p> to move it.")
	if got := len(h.table().selectedInfos()); got != 2 {
		t.Fatalf("%d rows selected after a failure", got)
	}
	h.keys("<C-p>")
	h.finishOps()
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed 2 tags to origin")
	if got := len(h.table().selectedInfos()); got != 1 {
		t.Errorf("%d rows selected after a success, want the cursor row only", got)
	}
}

func TestTagPushLongNamesAreShortInEachText(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("n", 200)
	short := titleName(long)
	r, bares := tagPushRepo(t, "origin")
	r.Git("tag", long)
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/" + long)
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Pushed tag "+short+" to origin")
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagNote(chrome.Info, "origin already has the tag "+short)
	r.Git("--git-dir", bares["origin"], "update-ref", "refs/tags/"+long, rev(r, "HEAD~1"))
	h.keys("P", "y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The remote origin already has the tag "+short+" with a different value. g9t does not move a tag on a remote. Use <C-p> to move it.")
	h.keys("<C-p>")
	h.finishOps()
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Force pushed tag "+short+" to origin")
}

func TestTagPushDialogRefusedAfterAResizeToASmallTerminal(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h, clock := graceHarness(t, r)
	h.command("tags")
	h.selectTagRows("v1", "v2", "v3")
	h.keysAtOnce("P")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input %T", h.a.input)
	}
	*clock = clock.Add(time.Second)
	h.resize(120, 12)
	h.keysAtOnce("y")
	h.finishOps()
	h.wantTagNote(chrome.Warning, tooSmallDialog)
	if len(bareTagNames(r, bares["origin"])) != 0 {
		t.Fatal("a tag was pushed in a small terminal")
	}
	h.resize(120, 36)
	h.keysAtOnce("y")
	h.finishOps()
	if got := len(bareTagNames(r, bares["origin"])); got != 3 {
		t.Errorf("remote has %d tags", got)
	}
}

func TestTagForceQuitDuringTheReadOpensNoDialog(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v1")
	h.keys("<C-p>")
	res := h.detachOp()
	h.command("q")
	h.keys("y")
	if !h.quitRequested() {
		t.Fatal("quit did not run")
	}
	h.send(<-res)
	h.wantNoTagDialog()
	if len(bareTagNames(r, bares["origin"])) != 0 || h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

const c1Tag = "a\u0085b"

func TestTagForceRefusesATagNameThatTheReadCannotVerify(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin", "second")
	r.Git("tag", c1Tag, "v1")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/" + c1Tag)
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagNote(chrome.Warning, "The tag "+titleName(text.Clean(c1Tag))+" has a character that g9t cannot verify on a remote.")
	h.wantNoTagDialog()
	if len(bareTagNames(r, bares["origin"])) != 0 || len(bareTagNames(r, bares["second"])) != 0 {
		t.Error("a tag was pushed")
	}
}

func TestTagPushStillPushesATagNameWithAC1Control(t *testing.T) {
	t.Parallel()
	r, bares := tagPushRepo(t, "origin")
	r.Git("tag", c1Tag, "v1")
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/" + c1Tag)
	h.keys("P")
	h.finishOps()
	h.mustConfirm()
	h.keys("y")
	h.finishOps()
	h.wantTagNote(chrome.Info, "Pushed tag "+titleName(text.Clean(c1Tag))+" to origin")
	if bareTag(r, bares["origin"], c1Tag) != rev(r, "refs/tags/"+c1Tag) {
		t.Error("the remote has no tag")
	}
}

func TestTagForceDialogCountsTheRemoteTagNamesThatTheReadIgnored(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 2} {
		r, bares := tagPushRepo(t, "origin")
		for i := range n {
			r.Git("--git-dir", bares["origin"], "update-ref", "refs/tags/x\u009b"+strconv.Itoa(i), rev(r, "v1^{commit}"))
		}
		h := tagPushAt(t, r)
		h.moveTo("refs/tags/v2")
		h.keys("<C-p>")
		h.finishOps()
		line := "The read ignored 1 tag name of the remote."
		if n > 1 {
			line = "The read ignored 2 tag names of the remote."
		}
		h.wantTagDialog("Force push tag v2 to origin?", "URL: "+bares["origin"], "v2  new", line, tagMovesText)
	}
}

func TestTagForceRemoteTagsTooLargeIsAWarning(t *testing.T) {
	r, bares := tagPushRepo(t, "origin")
	sendTag(r, bares["origin"], "v1")
	old := git.RemoteTagsLimit
	git.RemoteTagsLimit = 10
	t.Cleanup(func() { git.RemoteTagsLimit = old })
	h := tagPushAt(t, r)
	h.moveTo("refs/tags/v2")
	h.keys("<C-p>")
	h.finishOps()
	h.wantTagNote(chrome.Warning, git.ErrRemoteTagsTooLarge.Error())
	h.wantNoTagDialog()
}

func TestTagPushRefusalMapsTheReadErrors(t *testing.T) {
	t.Parallel()
	for _, err := range []error{
		git.ErrRemoteTagsTooLarge,
		&git.RemoteNoURLError{Remote: "origin"},
		&git.RemoteHelperError{Remote: "origin"},
		&git.BadPushNameError{Name: "a:b"},
		&git.UnverifiableTagNameError{Name: c1Tag},
	} {
		if tagPushRefusal(fmt.Errorf("wrapped: %w", err)) == "" {
			t.Errorf("no refusal for %T", err)
		}
	}
	got := tagPushRefusal(&git.UnverifiableTagNameError{Name: c1Tag})
	if want := "The tag " + text.Clean(c1Tag) + " has a character that g9t cannot verify on a remote."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
