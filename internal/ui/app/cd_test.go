package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

func secondRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("only2.txt", "one\n")
	r.Commit("second repository")
	r.Write("only2.txt", "changed\n")
	return r
}

func rootOf(t *testing.T, dir string) string {
	t.Helper()
	r, err := git.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r.Root()
}

func cdHarness(t *testing.T) (*harness, string, string) {
	t.Helper()
	r1, r2 := shortRepo(t), secondRepo(t)
	return newHarness(t, r1, 100, 30), rootOf(t, r1.Dir), rootOf(t, r2.Dir)
}

func TestCdSwitchesRepository(t *testing.T) {
	h, _, second := cdHarness(t)
	if !strings.Contains(h.screen(), "a.txt") {
		t.Fatalf("the first repository does not show a.txt:\n%s", h.screen())
	}
	h.command("cd " + second)
	if got := h.a.repo.Root(); got != second {
		t.Fatalf("root %q, want %q", got, second)
	}
	if got, want := h.a.View().WindowTitle, "g9t "+filepath.Base(second); got != want {
		t.Errorf("title %q, want %q", got, want)
	}
	if got := h.message(); got != "Repository: "+second {
		t.Errorf("message %q", got)
	}
	if s := h.screen(); !strings.Contains(s, "only2.txt") || strings.Contains(s, "a.txt") {
		t.Errorf("the screen does not show the second repository:\n%s", s)
	}
	h.command("branches")
	if !strings.Contains(h.screen(), "main") {
		t.Errorf("the branch table does not load:\n%s", h.screen())
	}
}

func TestCdPathForms(t *testing.T) {
	cases := map[string]func(t *testing.T, h *harness, first, second string) string{
		"relative": func(t *testing.T, _ *harness, first, second string) string {
			rel, err := filepath.Rel(first, second)
			if err != nil {
				t.Fatal(err)
			}
			return rel
		},
		"home": func(_ *testing.T, h *harness, _, second string) string {
			h.a.getenv = func(name string) string {
				if name == "HOME" {
					return filepath.Dir(second)
				}
				return ""
			}
			return "~/" + filepath.Base(second)
		},
		"subdirectory": func(t *testing.T, _ *harness, _, second string) string {
			sub := filepath.Join(second, "deep")
			if err := os.Mkdir(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			return sub
		},
		"unclean": func(_ *testing.T, _ *harness, _, second string) string {
			return second + "/./deep/../"
		},
	}
	for name, arg := range cases {
		t.Run(name, func(t *testing.T) {
			h, first, second := cdHarness(t)
			path := arg(t, h, first, second)
			h.command("cd " + path)
			if got := h.a.repo.Root(); got != second {
				t.Errorf("root %q, want %q (message %q)", got, second, h.message())
			}
		})
	}
}

func TestCdPathWithSpace(t *testing.T) {
	r := secondRepo(t)
	spaced := r.Dir + " with space"
	if err := os.Rename(r.Dir, spaced); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, shortRepo(t), 100, 30)
	h.command("cd " + spaced)
	if got, want := h.a.repo.Root(), rootOf(t, spaced); got != want {
		t.Errorf("root %q, want %q (message %q)", got, want, h.message())
	}
}

func TestCdRefusals(t *testing.T) {
	h, first, _ := cdHarness(t)
	file := filepath.Join(first, "a.txt")
	outside := t.TempDir()
	for _, c := range []struct{ arg, want string }{
		{outside, "Not a git repository: " + outside},
		{filepath.Join(outside, "missing"), "No such directory: " + filepath.Join(outside, "missing")},
		{file, "Not a directory: " + file},
		{"-", "No previous repository"},
	} {
		h.command("cd " + c.arg)
		if got := h.message(); got != c.want {
			t.Errorf(":cd %q: message %q, want %q", c.arg, got, c.want)
		}
		if h.a.repo.Root() != first {
			t.Errorf(":cd %q: the repository changed to %q", c.arg, h.a.repo.Root())
		}
	}
}

func TestCdBackAndForth(t *testing.T) {
	h, first, second := cdHarness(t)
	h.command("cd " + second)
	h.command("cd -")
	if got := h.a.repo.Root(); got != first {
		t.Fatalf("root %q, want %q", got, first)
	}
	h.command("cd -")
	if got := h.a.repo.Root(); got != second {
		t.Fatalf("root %q, want %q", got, second)
	}
}

func TestCdRefusedWhileBusy(t *testing.T) {
	for name, busy := range map[string]func(h *harness){
		"write action": func(h *harness) { h.a.op = &opRun{} },
		"git window":   func(h *harness) { h.a.input = &rawWinState{running: true} },
		"dialog":       func(h *harness) { h.a.input = &confirmState{} },
	} {
		t.Run(name, func(t *testing.T) {
			h, first, second := cdHarness(t)
			busy(h)
			h.run(cmdCd(h.a, []string{second}))
			if h.a.repo.Root() != first {
				t.Error("the repository changed while busy")
			}
			if h.a.msg.text == "" {
				t.Error("no warning")
			}
		})
	}
}

func TestCdRefusedWhenBusyAtArrival(t *testing.T) {
	h, first, second := cdHarness(t)
	cmd := cmdCd(h.a, []string{second})
	h.a.op = &opRun{}
	h.run(cmd)
	if h.a.repo.Root() != first {
		t.Errorf("the repository changed while an action runs")
	}
}

func TestCdArrivalWithDialogOpenSaysRepositoryNotChanged(t *testing.T) {
	h, first, second := cdHarness(t)
	cmd := cmdCd(h.a, []string{second})
	h.a.input = &confirmState{}
	h.run(cmd)
	if h.a.repo.Root() != first || h.a.msg.text != "Repository not changed: a dialog is open" {
		t.Errorf("root %q, message %q", h.a.repo.Root(), h.a.msg.text)
	}
}

func TestCdKeepsSession(t *testing.T) {
	h, _, second := cdHarness(t)
	h.command("theme opencode light")
	h.command("branches")
	h.focus(false)
	h.command("cd " + second)
	a := h.a
	if a.cfg.Theme.Name != "opencode" || a.cfg.Theme.Mode != "light" || a.isDark() {
		t.Errorf("theme %q %q, dark %v", a.cfg.Theme.Name, a.cfg.Theme.Mode, a.isDark())
	}
	if a.width != 100 || a.height != 30 || a.focused {
		t.Errorf("size %dx%d, focused %v", a.width, a.height, a.focused)
	}
	if want := []string{"theme opencode light", "branches", "cd " + second}; !slices.Equal(a.history, want) {
		t.Errorf("history %q, want %q", a.history, want)
	}
	if got := bodyBackground(a); got != lightBody {
		t.Errorf("body background %s, want %s", got, lightBody)
	}
}

func TestCdIgnoresResultOfOldRepository(t *testing.T) {
	h, _, second := cdHarness(t)
	old := h.a
	oldSeq, oldGen := old.seqs[keyRefNames], old.pollGen
	h.command("cd " + second)
	if h.a == old {
		t.Fatal("the model did not change")
	}
	if h.a.seqs[keyRefNames] == oldSeq {
		t.Fatalf("the new model starts at the sequence %d of the old model", oldSeq)
	}
	refs, status := slices.Clone(h.a.refNames), h.a.lastStatus
	h.send(loaded[[]string]{key: keyRefNames, seq: oldSeq, value: []string{"stale-branch"}})
	h.send(statusPolled{gen: oldGen, sig: "stale-signature"})
	h.send(refsPolled{gen: oldGen, snap: "stale-snapshot"})
	h.send(statusTick{gen: oldGen})
	if !slices.Equal(h.a.refNames, refs) || h.a.lastStatus != status || h.a.lastRefs == "stale-snapshot" {
		t.Errorf("a result of the old repository changed the new model: %q %q %q", h.a.refNames, h.a.lastStatus, h.a.lastRefs)
	}
}

func TestCdStopsOldModel(t *testing.T) {
	h, _, second := cdHarness(t)
	old := h.a
	h.command("cd " + second)
	if old.pollCancel != nil || len(old.cancels) != 0 {
		t.Error("the old model keeps its background work")
	}
}

func TestCdIgnoresOlderCommand(t *testing.T) {
	h, first, second := cdHarness(t)
	older := cmdCd(h.a, []string{second})
	h.run(cmdCd(h.a, []string{first}))
	h.run(older)
	if h.a.repo.Root() != first {
		t.Errorf("the result of an older :cd moved the application to %q", h.a.repo.Root())
	}
}

func TestCdCompletion(t *testing.T) {
	r := shortRepo(t)
	for _, d := range []string{"alpha", "alps/inner", ".hidden", "beta"} {
		if err := os.MkdirAll(filepath.Join(r.Dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, r, 100, 30)
	home := filepath.Join(r.Dir, "alps")
	h.a.getenv = func(string) string { return home }
	for line, want := range map[string]string{
		"cd be":              "ta/",
		"cd al":              "pha/",
		"cd alps/":           "inner/",
		"cd alps/in":         "ner/",
		"cd ./alps/i":        "nner/",
		"cd .h":              "idden/",
		"cd ~":               "/",
		"cd ~/in":            "ner/",
		"cd a.txt":           "",
		"cd missing/x":       "",
		"cd " + r.Dir + "/b": "eta/",
	} {
		if got := h.a.complete(line); got != want {
			t.Errorf("complete(%q) = %q, want %q", line, got, want)
		}
	}
	if got := h.a.complete("cd "); strings.HasPrefix(got, ".") || !strings.HasSuffix(got, "/") {
		t.Errorf("complete of an empty path = %q", got)
	}
}

func TestCdForgeRunsInRepositoryRoot(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("t"))
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out("[]"))
	h := e.harness(120, 24)
	h.command("pr")
	calls := e.fr.Calls()
	if len(calls) == 0 {
		t.Fatal("no forge call")
	}
	for _, c := range calls {
		if c.Dir != h.a.repo.Root() {
			t.Errorf("%s %v runs in %q, want %q", c.Tool, c.Args, c.Dir, h.a.repo.Root())
		}
	}
}

func TestCdKeepsForgeRunner(t *testing.T) {
	h, _, second := cdHarness(t)
	fr := forgetest.NewFakeRunner(t)
	var runner forge.Runner = fr
	h.a.forgeRunner = runner
	h.command("cd " + second)
	if h.a.forgeRunner != runner {
		t.Error("the forge runner changed")
	}
}

// guardFields are the counters that guard an asynchronous result. A new model must start above each of them.
var guardFields = []string{
	"pollGen", "stackGen", "screenID", "rawSeq", "copySeq", "cdSeq", "opSeq", "userSeq", "keyCount", "seqFloor",
	"msg.id", "rv.epoch", "rv.gen", "rv.applied", "rv.order", "rv.writes",
}

// otherFields are the integer fields that guard no result.
var otherFields = []string{"width", "height", "maxFileBytes", "hlTimeout", "msg.kind"}

func intField(t *testing.T, m *Model, path string) reflect.Value {
	t.Helper()
	v := reflect.ValueOf(m).Elem()
	for _, name := range strings.Split(path, ".") {
		if v.Kind() == reflect.Pointer {
			v = v.Elem()
		}
		v = v.FieldByName(name)
		if !v.IsValid() {
			t.Fatalf("no field %q", path)
		}
	}
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}

func atomicCounter(f reflect.Value) (reflect.Value, bool) {
	if f.Kind() == reflect.Pointer {
		f = f.Elem()
	}
	if f.Kind() != reflect.Struct || f.Type().PkgPath() != "sync/atomic" || !f.Addr().MethodByName("Load").IsValid() {
		return reflect.Value{}, false
	}
	return f.Addr(), true
}

func setCounter(f reflect.Value, v uint64) {
	if p, ok := atomicCounter(f); ok {
		arg := reflect.New(p.MethodByName("Load").Type().Out(0)).Elem()
		if arg.CanInt() {
			arg.SetInt(int64(v))
		} else {
			arg.SetUint(v)
		}
		p.MethodByName("Store").Call([]reflect.Value{arg})
		return
	}
	if f.CanInt() {
		f.SetInt(int64(v))
		return
	}
	f.SetUint(v)
}

func counter(f reflect.Value) uint64 {
	if p, ok := atomicCounter(f); ok {
		f = p.MethodByName("Load").Call(nil)[0]
	}
	if f.CanInt() {
		return uint64(f.Int())
	}
	return f.Uint()
}

func isCounterType(typ reflect.Type) bool {
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Int, reflect.Int64, reflect.Uint, reflect.Uint64:
		return true
	case reflect.Struct:
		_, ok := reflect.New(typ).Type().MethodByName("Load")
		return typ.PkgPath() == "sync/atomic" && ok
	}
	return false
}

func TestCdCountersAreAllClassified(t *testing.T) {
	var found []string
	var scan func(prefix string, typ reflect.Type)
	scan = func(prefix string, typ reflect.Type) {
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if isCounterType(f.Type) {
				found = append(found, prefix+f.Name)
			}
		}
	}
	scan("", reflect.TypeOf(Model{}))
	scan("msg.", reflect.TypeOf(message{}))
	scan("rv.", reflect.TypeOf(reviewState{}))
	for _, name := range found {
		if !slices.Contains(guardFields, name) && !slices.Contains(otherFields, name) {
			t.Errorf("the counter field %q is in neither guardFields nor otherFields: add it to inheritCounters if a result can name it", name)
		}
	}
	for _, name := range slices.Concat(guardFields, otherFields) {
		if !slices.Contains(found, name) {
			t.Errorf("%q is not a counter field", name)
		}
	}
}

func TestCdNewModelStartsAboveEveryCounter(t *testing.T) {
	h, _, second := cdHarness(t)
	old := h.a
	for i, name := range guardFields {
		setCounter(intField(t, old, name), uint64(1000+i))
	}
	old.seqs["some.key"] = 5000
	repo, err := git.Open(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	next, _ := old.switchRepo(repoOpened{seq: old.cdSeq, repo: repo})
	n := next.(*Model)
	for i, name := range guardFields {
		if value := counter(intField(t, n, name)); value <= uint64(1000+i) {
			t.Errorf("%s = %d in the new model, want above %d", name, value, 1000+i)
		}
	}
	if applied, order := n.rv.applied, n.rv.order.Load(); applied != order {
		t.Errorf("rv.applied = %d and rv.order = %d, want the same value", applied, order)
	}
	if got := n.nextSeq("some.key"); got <= 5000 {
		t.Errorf("the next sequence of a key is %d, want above 5000", got)
	}
}

func TestCdReviewCommentAppearsInNewRepository(t *testing.T) {
	h, _, second := cdHarness(t)
	h.command("cd " + second)
	h.comment(diff.Added, "changed", "Check this line.")
	if s := h.screen(); !strings.Contains(s, "Check this line.") {
		t.Errorf("the comment does not show:\n%s", s)
	}
	if got := len(h.a.rv.rev.Comments); got != 1 {
		t.Errorf("%d comments in the review, want 1", got)
	}
}

func TestCdOldWriteResultDoesNotApply(t *testing.T) {
	h, _, second := cdHarness(t)
	old := h.a
	oldStore := old.rv.store
	h.command("cd " + second)
	n := h.a
	key := keyRvWrite + strconv.Itoa(old.rv.writes)
	h.send(loaded[rvWritten]{key: key, seq: 1, value: rvWritten{rev: review.Review{Comments: []review.Comment{{ID: "x", Body: "old"}}}, ord: old.rv.order.Load() + 1, store: oldStore}})
	if len(n.rv.rev.Comments) != 0 {
		t.Errorf("an old write result changed the review: %+v", n.rv.rev.Comments)
	}
	if n.rv.writes <= old.rv.writes {
		t.Errorf("rv.writes = %d, want above %d", n.rv.writes, old.rv.writes)
	}
}

func TestCdOldResultsDoNotResetBusyFlags(t *testing.T) {
	h, _, second := cdHarness(t)
	oldSeq := h.a.seqs[keyRvStale]
	h.command("cd " + second)
	h.a.rv.checkBusy, h.a.rv.staleBusy = true, true
	h.send(rvChecked{same: true})
	h.send(loaded[rvStaleResult]{key: keyRvStale, seq: oldSeq})
	if !h.a.rv.checkBusy || !h.a.rv.staleBusy {
		t.Errorf("an old result reset a flag: checkBusy %v, staleBusy %v", h.a.rv.checkBusy, h.a.rv.staleBusy)
	}
}

func TestCdIgnoresOldExecResults(t *testing.T) {
	h, _, second := cdHarness(t)
	h.command("cd " + second)
	h.a.execBusy = true
	h.a.msg = message{id: h.a.msg.id}
	loads := h.loadCount(keyRefNames)
	h.send(rawGitDone{text: "status"})
	h.send(interactiveRebaseDone{stopped: true})
	if h.a.msg.text != "" || !h.a.execBusy || h.loadCount(keyRefNames) != loads {
		t.Errorf("an old exec result changed the new model: message %q, execBusy %v", h.a.msg.text, h.a.execBusy)
	}
}

func TestCdRefusedWhileExecRuns(t *testing.T) {
	h, first, second := cdHarness(t)
	h.a.execBusy = true
	cmd := cmdCd(h.a, []string{second})
	h.run(cmd)
	if h.a.repo.Root() != first || h.a.msg.text != opBusyText {
		t.Errorf("root %q, message %q", h.a.repo.Root(), h.a.msg.text)
	}
	h.a.execBusy = false
	cmd = cmdCd(h.a, []string{second})
	h.a.execBusy = true
	h.run(cmd)
	if h.a.repo.Root() != first {
		t.Error("the result of :cd moved the application while a program runs")
	}
}

func TestCdRefusedWhileCancelledActionRuns(t *testing.T) {
	h, first, second := cdHarness(t)
	for _, run := range []*opRun{{stopping: true}, {quit: true}} {
		h.a.op = run
		h.a.msg = message{id: h.a.msg.id}
		h.run(cmdCd(h.a, []string{second}))
		if h.a.repo.Root() != first || h.a.msg.text != "A git command stops" {
			t.Errorf("%+v: root %q, message %q", run, h.a.repo.Root(), h.a.msg.text)
		}
	}
}

func TestCdCompletionReadsEachDirectoryOnce(t *testing.T) {
	r := shortRepo(t)
	if err := os.MkdirAll(filepath.Join(r.Dir, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, r, 100, 30)
	reads := map[string]int{}
	h.a.readDir = func(dir string) ([]overlay.DirEntry, error) {
		reads[dir]++
		return overlay.ListDirs(dir)
	}
	for _, line := range []string{"cd a", "cd al", "cd alp", "cd al"} {
		if got := h.a.complete(line); got != strings.TrimPrefix("alpha/", line[3:]) {
			t.Errorf("complete(%q) = %q", line, got)
		}
	}
	if n := reads[h.a.repo.Root()]; n != 1 {
		t.Errorf("the root is read %d times, want 1", n)
	}
	h.keys(":")
	h.keys("<Esc>")
	h.a.complete("cd a")
	if n := reads[h.a.repo.Root()]; n != 2 {
		t.Errorf("the root is read %d times after a new prompt, want 2", n)
	}
}

func TestCdCompletionTrimsLeadingSpace(t *testing.T) {
	r := shortRepo(t)
	if err := os.MkdirAll(filepath.Join(r.Dir, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, r, 100, 30)
	for _, line := range []string{"cd  al", "cd\tal", "cd \t al"} {
		if got := h.a.complete(line); got != "pha/" {
			t.Errorf("complete(%q) = %q, want %q", line, got, "pha/")
		}
	}
}

func TestCdUserHomeIsRefused(t *testing.T) {
	h, first, _ := cdHarness(t)
	if got := h.a.complete("cd ~root/"); got != "" {
		t.Errorf("complete = %q, want nothing", got)
	}
	if got := h.a.complete("cd ~ro"); got != "" {
		t.Errorf("complete = %q, want nothing", got)
	}
	h.command("cd ~root/x")
	if got := h.message(); got != "Cannot expand ~user" {
		t.Errorf("message %q", got)
	}
	if h.a.repo.Root() != first {
		t.Errorf("the repository changed to %q", h.a.repo.Root())
	}
}
