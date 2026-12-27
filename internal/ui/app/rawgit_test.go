package app

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

func envValue(c *exec.Cmd, name string) (string, bool) {
	for _, e := range c.Env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			return v, true
		}
	}
	return "", false
}

func (h *harness) rawGit(line string) {
	h.t.Helper()
	h.keys("!")
	h.typeText(line)
	h.keys("<CR>")
}

func (h *harness) rawGitTerm(line string) {
	h.t.Helper()
	h.rawGit("!" + line)
}

func exitError(t *testing.T, code string) error {
	t.Helper()
	return exec.Command("sh", "-c", "exit "+code).Run()
}

func TestRawGitRunsInTheRoot(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 30)
	h.command("commits")
	h.rawGitTerm("show --stat $HASH")
	if len(h.execs) != 1 {
		t.Fatalf("got %d execs", len(h.execs))
	}
	c := h.execs[0]
	if c.Dir != h.a.repo.Root() {
		t.Errorf("dir is %q", c.Dir)
	}
	if got := c.Args[len(c.Args)-3:]; got[0] != "show --stat $HASH" || got[1] != "git" || got[2] != h.a.shell {
		t.Errorf("args are %q", c.Args)
	}
	hash, ok := envValue(c, "HASH")
	if want, _ := h.table().tb.Cursor(); !ok || hash != want.ID {
		t.Errorf("HASH is %q, want %q", hash, want.ID)
	}
	if h.a.input != nil {
		t.Error("the prompt stays open")
	}
}

func TestRawGitDoneMessageAndRefresh(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 30)
	h.command("commits")
	h.rawGitTerm("status")
	before := h.loads["refs.names"]
	h.send(h.editorDoneFor(0, nil))
	if got := h.message(); got != "git status: exit code 0" {
		t.Errorf("message is %q", got)
	}
	if h.loads["refs.names"] <= before {
		t.Error("no refresh after the command")
	}
	h.rawGitTerm("bad\x1b[31m")
	h.send(h.editorDoneFor(1, exitError(t, "3")))
	if got := h.message(); !strings.Contains(got, "exit code 3") || strings.Contains(got, "\x1b") {
		t.Errorf("message is %q", got)
	}
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("kind is %v", h.a.msg.kind)
	}
}

func (h *harness) editorDoneFor(i int, err error) tea.Msg {
	h.t.Helper()
	return h.editorDone[i](err)
}

func TestRawGitWarnsForAMissingVariable(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.command("commits")
	h.rawGitTerm("log $REF ${FILE}")
	if len(h.execs) != 0 {
		t.Fatal("the command ran")
	}
	if got := h.message(); got != "No value for $REF, $FILE in this view" {
		t.Errorf("message is %q", got)
	}
}

func TestRawGitEmptyTextDoesNothing(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.rawGitTerm("   ")
	if len(h.execs) != 0 || h.a.input != nil || len(h.a.gitHistory) != 0 {
		t.Error("an empty text did something")
	}
}

func TestRawGitHistoryIsSeparate(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.command("commits")
	h.rawGit("status")
	h.endRaw(nil)
	h.keys("<Esc>")
	h.keys(":", "<Up>")
	if v := h.a.input.(*promptState).in.Value(); v != "commits" {
		t.Errorf(": history gives %q", v)
	}
	h.keys("<Esc>", "!", "<Up>")
	if v := h.a.input.(*promptState).in.Value(); v != "status" {
		t.Errorf("! history gives %q", v)
	}
	h.keys("<Esc>")
	if got := h.a.completeGit("st"); got != "atus" {
		t.Errorf("ghost is %q", got)
	}
	h.a.gitHistory = append(h.a.gitHistory, "stash list")
	if got := h.a.completeGit("st"); got != "ash list" {
		t.Errorf("ghost is %q", got)
	}
	if got := h.a.completeGit("status"); got != "" {
		t.Errorf("ghost is %q", got)
	}
}

func TestRawGitPromptSignAndHint(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.legendHas("<!> git")
	h.keys("!")
	if !strings.Contains(h.screen(), "!") {
		t.Error("no sign")
	}
	if s := h.a.input.(*promptState); !s.git {
		t.Error("not a git prompt")
	}
}

func TestRawMissing(t *testing.T) {
	t.Parallel()
	vars := map[string]string{"HASH": "x"}
	cases := []struct {
		line string
		want []string
	}{
		{"log $HASH", nil},
		{"log $FILE ${FILE} $REF", []string{"FILE", "REF"}},
		{"log $FILES $HASHES", []string{"FILES", "HASHES"}},
		{"log $FILESX $HASHX $FILE_X ${FILE:-a}", nil},
		{"log $HASH$LAST", []string{"LAST"}},
		{"echo $HOME", nil},
		{"echo $$FILE", nil},
		{"echo $$$FILE", []string{"FILE"}},
		{`echo \$FILE`, nil},
		{`echo \\$FILE`, []string{"FILE"}},
		{"echo '$FILE'", nil},
		{`echo "$FILE"`, []string{"FILE"}},
		{`echo "'$FILE'"`, []string{"FILE"}},
		{`echo "\$FILE"`, nil},
		{`echo '"' $FILE`, []string{"FILE"}},
		{"echo '$FILE' ${REF}", []string{"REF"}},
		{`echo it\'s $FILE`, []string{"FILE"}},
		{`echo "$(echo '$FILE')"`, nil},
		{`echo $(echo '$FILE')`, nil},
		{`echo "$(echo "$FILE")"`, []string{"FILE"}},
		{`echo "$(echo $FILE) '$REF'"`, []string{"FILE", "REF"}},
		{"echo `echo '$FILE'`", nil},
		{"echo `echo $FILE`", []string{"FILE"}},
		{"echo $(echo (a) $FILE)", []string{"FILE"}},
		{"echo # $FILE", []string{"FILE"}},
		{"echo $(echo a)#$FILE", []string{"FILE"}},
		{"echo $((1))#$FILE", []string{"FILE"}},
		{"echo `echo #` $FILE", []string{"FILE"}},
		{`echo a\ #$FILE`, []string{"FILE"}},
		{"echo ${FILE[0]} ${REF@Q} ${#BASE[@]}", []string{"FILE", "REF", "BASE"}},
		{`echo $'$FILE'`, nil},
		{`echo $'it\'s $FILE'`, nil},
		{`echo $'it\'s' $FILE`, []string{"FILE"}},
		{`echo "$'$FILE'"`, []string{"FILE"}},
		{"echo a#b $FILE", []string{"FILE"}},
		{"echo $FILE # $REF", []string{"FILE", "REF"}},
		{`echo "# $FILE"`, []string{"FILE"}},
		{"echo ${FILE%.go} ${REF#*/} ${#BASE}", []string{"FILE", "REF", "BASE"}},
		{"echo ${FILE/a/b} ${REF:2} ${BASE^^} ${LAST,,} ${FIRST?x} ${RANGE:?x}", []string{"FILE", "REF", "BASE", "LAST", "FIRST", "RANGE"}},
		{"echo ${FILE-x} ${FILE:-x} ${REF=x} ${REF:=x} ${BASE+x} ${BASE:+x}", nil},
		{"echo ${FILE:-$REF}", []string{"REF"}},
		{"echo ${FILEX%.go} ${#FILEX} ${FILE_X}", nil},
	}
	for _, c := range cases {
		if got := rawMissing(c.line, vars); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.line, got, c.want)
		}
	}
}

func TestRawVarsInTables(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1")
	r.Write("z.txt", "z\n")
	r.Git("stash", "push", "-u", "-q")
	h := newTableHarness(t, r, 120, 30)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	v := h.a.rawVars()
	feature := r.Git("rev-parse", "feature")
	if v["REF"] != "feature" || v["HASH"] != feature || v["BRANCH"] != "main" {
		t.Errorf("branches: %v", v)
	}
	for _, n := range []string{"FILE", "RANGE", "BASE", "COMPARE", "HASHES", "FIRST", "LAST", "FILES", "UPSTREAM", "REMOTE"} {
		if _, ok := v[n]; ok {
			t.Errorf("branches: %s has a value", n)
		}
	}
	h.moveTo(idChanges)
	if v := h.a.rawVars(); v["REF"] != "" || v["HASH"] != "" {
		t.Errorf("pseudo row: %v", v)
	}
	h.command("tags")
	h.moveTo("refs/tags/v1")
	if v := h.a.rawVars(); v["REF"] != "v1" || v["HASH"] != r.Git("rev-parse", "v1^{commit}") {
		t.Errorf("tags: %v", v)
	}
	h.command("stash")
	v = h.a.rawVars()
	if v["REF"] != "stash@{0}" || v["HASH"] != r.Git("rev-parse", "stash@{0}") {
		t.Errorf("stash: %v", v)
	}
}

func TestRawVarsCommitSelection(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 30)
	h.command("commits")
	h.keys("gg")
	newest := r.Git("rev-parse", "HEAD")
	v := h.a.rawVars()
	if v["HASH"] != newest || v["HASHES"] != newest || v["FIRST"] != newest || v["LAST"] != newest {
		t.Errorf("no selection: %v", v)
	}
	h.keys("V", "j", "j")
	v = h.a.rawVars()
	oldest, mid := r.Git("rev-parse", "HEAD~2"), r.Git("rev-parse", "HEAD~1")
	if want := oldest + " " + mid + " " + newest; v["HASHES"] != want {
		t.Errorf("HASHES is %q, want %q", v["HASHES"], want)
	}
	if v["FIRST"] != oldest || v["LAST"] != newest {
		t.Errorf("FIRST %q LAST %q", v["FIRST"], v["LAST"])
	}
	if v["HASH"] != oldest {
		t.Errorf("HASH is %q", v["HASH"])
	}
}

func TestRawVarsFileTree(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	h.keys("<Tab>")
	s := h.diff()
	if h.a.bodyFocus() {
		t.Fatal("the tree has no focus")
	}
	h.keys("gg")
	for n := 0; n < 20; n++ {
		if p, isDir, ok := s.tr.CursorPath(); ok && !isDir && p == "b.go" {
			break
		}
		h.keys("j")
	}
	v := h.a.rawVars()
	if v["FILE"] != "b.go" || v["FILES"] != "b.go" {
		t.Errorf("tree: %v", v)
	}
	if _, ok := v["RANGE"]; ok {
		t.Error("RANGE has a value in the tree")
	}
	h.keys("V", "j")
	v = h.a.rawVars()
	if got := strings.Split(v["FILES"], "\n"); len(got) != 2 || got[0] != "b.go" {
		t.Errorf("FILES is %q", v["FILES"])
	}
}

func TestRawVarsFromKeysViewKeepTheTreeFocus(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	h.keys("<Tab>", "gg")
	s := h.diff()
	for n := 0; n < 20; n++ {
		if p, isDir, ok := s.tr.CursorPath(); ok && !isDir && p == "b.go" {
			break
		}
		h.keys("j")
	}
	want := h.a.rawVars()
	h.keys("?")
	got := h.a.rawVars()
	if got["FILE"] != "b.go" || got["FILES"] != "b.go" || got["RANGE"] != "" || !maps.Equal(got, want) {
		t.Errorf("keys view: %v, view below: %v", got, want)
	}
	rows := allKeys(keysView(t, h))
	if !hasRow(rows, "$FILE", "b.go", "git prompt") || !hasRow(rows, "$FILES", "b.go", "git prompt") || !hasRow(rows, "$RANGE", "(no value)", "git prompt") {
		t.Errorf("variables:\n%s", linesOf(rows))
	}
}

var rangeRe = regexp.MustCompile(`^\d+(-\d+)?$`)

func TestRawVarsDiffBody(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 30)
	if !h.a.bodyFocus() {
		t.Fatal("the body has no focus")
	}
	v := h.a.rawVars()
	if v["FILE"] == "" || !rangeRe.MatchString(v["RANGE"]) {
		t.Errorf("body: %v", v)
	}
	if _, ok := v["FILES"]; ok {
		t.Error("FILES has a value in the body")
	}
	h.keys("V", "j", "j", "j")
	if got := h.a.rawVars()["RANGE"]; !strings.Contains(got, "-") {
		t.Errorf("range of a selection is %q", got)
	}
}

func TestRawVarsRemovedLinesHaveNoRange(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	h.keys("<Tab>", "gg")
	s := h.diff()
	for n := 0; n < 20; n++ {
		if p, _, _ := s.tr.CursorPath(); p == "d.txt" {
			break
		}
		h.keys("j")
	}
	h.keys("<CR>")
	if s.path != "d.txt" {
		t.Fatalf("file is %q", s.path)
	}
	v := h.a.rawVars()
	if v["FILE"] != "d.txt" {
		t.Errorf("FILE is %q", v["FILE"])
	}
	if got, ok := v["RANGE"]; ok {
		t.Errorf("RANGE is %q for a deleted file", got)
	}
}

func TestRawVarsSides(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.command("diff main feature")
	v := h.a.rawVars()
	if v["BASE"] != "main" || v["COMPARE"] != "feature" {
		t.Errorf("sides: %v", v)
	}
	h.command("diff")
	v = h.a.rawVars()
	if v["BASE"] != "HEAD" {
		t.Errorf("BASE for the changes view: %v", v)
	}
	if _, ok := v["COMPARE"]; ok {
		t.Errorf("COMPARE for the working tree: %v", v)
	}
}

func TestRawVarsUpstream(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	r.Git("remote", "add", "origin", r.Dir)
	r.Git("fetch", "-q", "origin")
	r.Git("branch", "-q", "-u", "origin/main", "main")
	h := newHarness(t, r, 120, 30)
	v := h.a.rawVars()
	if v["BRANCH"] != "main" || v["UPSTREAM"] != "origin/main" || v["REMOTE"] != "origin" {
		t.Errorf("upstream: %v", v)
	}
	r.Git("branch", "-q", "--unset-upstream", "main")
	h.keys("<C-l>")
	v = h.a.rawVars()
	if _, ok := v["UPSTREAM"]; ok {
		t.Errorf("UPSTREAM after unset: %v", v)
	}
}

func TestRawVarsDetachedHead(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	r.Git("checkout", "-q", "--detach", "HEAD")
	h := newHarness(t, r, 120, 30)
	if _, ok := h.a.rawVars()["BRANCH"]; ok {
		t.Error("BRANCH has a value on a detached HEAD")
	}
}

func TestRawGitKeysListVariables(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.command("commits")
	h.keys("?")
	body := keysText(h)
	for _, want := range []string{"$HASH  ", "$REF  (no value)  git prompt", "$FILES", "!  git  global", "!<text>", "!!<text>"} {
		if !strings.Contains(body, want) {
			t.Errorf("the keys view has no %q", want)
		}
	}
	if strings.Contains(body, "$HASH  (no value)") {
		t.Error("HASH has no value in the keys view")
	}
}

func squashSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

func rawEnv(r *testutil.Repo, extra ...string) []string { return append(r.Env(), extra...) }

func runRaw(t *testing.T, c *exec.Cmd, key string) (string, error) {
	t.Helper()
	c.Stdin = strings.NewReader(key)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	err := c.Run()
	return out.String(), err
}

func TestRawGitWrapperRunsGit(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	r.Commit("first")
	c := rawGitCommand("/bin/sh", "git", r.Dir, "commit --allow-empty -m x", rawEnv(r), nil)
	out, err := runRaw(t, c, "k")
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	if got := r.Git("log", "--format=%s", "-1"); got != "x" {
		t.Errorf("last commit is %q", got)
	}
	if !strings.Contains(out, "\n\ng9t: exit code 0. Press a key to return.\n") {
		t.Errorf("output is %q", out)
	}
	c = rawGitCommand("/bin/sh", "git", r.Dir, "rev-parse --verify nothing-here", rawEnv(r), nil)
	out, err = runRaw(t, c, "k")
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() == 0 {
		t.Fatalf("err is %v", err)
	}
	if !strings.Contains(out, "g9t: exit code "+strconv.Itoa(ee.ExitCode())+". Press a key to return.") {
		t.Errorf("output is %q", out)
	}
}

func TestRawGitWrapperEnvironment(t *testing.T) {
	dir := t.TempDir()
	prog := filepath.Join(dir, "fakegit")
	script := "#!/bin/sh\nprintf 'pwd=%s\\n' \"$(pwd -P)\"\nprintf 'file=[%s]\\n' \"$FILE\"\nprintf 'hash=[%s]\\n' \"${HASH-unset}\"\nprintf 'keep=[%s]\\n' \"$KEEP\"\nprintf 'args=[%s]\\n' \"$*\"\nexit 7\n"
	if err := os.WriteFile(prog, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	real, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	base := append(os.Environ(), "HASH=exported", "FILES=exported", "KEEP=yes")
	vars := map[string]string{"FILE": "a b.txt"}
	c := rawGitCommand("/bin/sh", prog, work, `show "$FILE" $KEEP`, base, vars)
	out, err := runRaw(t, c, "x")
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Fatalf("err is %v", err)
	}
	for _, want := range []string{
		"pwd=" + real + "\n", "file=[a b.txt]\n", "hash=[unset]\n", "keep=[yes]\n",
		"args=[show a b.txt yes]\n", "g9t: exit code 7. Press a key to return.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no %q:\n%s", want, out)
		}
	}
	if _, ok := envValue(c, "FILES"); ok {
		t.Error("FILES stays in the environment")
	}
}

func TestRawVarsBranchFollowsTheLoadedHead(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	r.Git("remote", "add", "origin", r.Dir)
	r.Git("fetch", "-q", "origin")
	r.Git("branch", "-q", "-u", "origin/main", "main")
	r.Git("stash", "-q", "-u")
	h := newTableHarness(t, r, 120, 30)
	h.command("diff main feature")
	r.Git("checkout", "-q", "feature")
	r.Git("branch", "-q", "-u", "origin/feature", "feature")
	h.keys("<C-l>")
	v := h.a.rawVars()
	if v["BRANCH"] != "feature" || v["UPSTREAM"] != "origin/feature" || v["REMOTE"] != "origin" {
		t.Errorf("vars: %v", v)
	}
}

func TestRawVarsOnABranchWithoutUpstream(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	v := h.a.rawVars()
	if v["BRANCH"] != "main" {
		t.Errorf("BRANCH: %v", v)
	}
	if _, ok := v["UPSTREAM"]; ok {
		t.Errorf("UPSTREAM: %v", v)
	}
}

func TestRawVarsInTheReviewView(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	v := h.a.rawVars()
	if v["FILE"] != "a.go" || v["RANGE"] != "10" {
		t.Errorf("table focus: %v", v)
	}
	if _, ok := v["FILES"]; ok {
		t.Errorf("FILES in the table: %v", v)
	}
	h.keys("<Tab>")
	if h.a.bodyFocus() {
		t.Fatal("the tree has no focus")
	}
	v = h.a.rawVars()
	if v["FILE"] != "a.go" || v["FILES"] != "a.go" {
		t.Errorf("tree focus: %v", v)
	}
	if _, ok := v["RANGE"]; ok {
		t.Errorf("RANGE in the tree: %v", v)
	}
}

func TestRawVarsReviewRange(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	c := wt("a.go", 4, "span", "x")
	c.EndLine = 7
	h.seed(c)
	h.command("review")
	if got := h.a.rawVars()["RANGE"]; got != "4-7" {
		t.Errorf("RANGE is %q", got)
	}
}

func TestRawVarsUnderTheKeysView(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.command("commits")
	want, _ := h.table().tb.Cursor()
	h.keys("?")
	if _, ok := h.a.top().(*keysScreen); !ok {
		t.Fatal("the keys view is not on top")
	}
	if got := h.a.rawVars()["HASH"]; got != want.ID {
		t.Errorf("HASH is %q, want %q", got, want.ID)
	}
	h.rawGitTerm("show $HASH")
	if len(h.execs) != 1 {
		t.Errorf("got %d execs", len(h.execs))
	}
}

func TestRawGitDoneAfterASignal(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	h.rawGitTerm("status")
	err := exec.Command("sh", "-c", "kill -KILL $$").Run()
	h.send(h.editorDoneFor(0, err))
	if got := h.message(); got != "git status: stopped by a signal" {
		t.Errorf("message is %q", got)
	}
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("kind is %v", h.a.msg.kind)
	}
}

func TestRawGitUsesTheFoundShell(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 30)
	msg, ok := h.a.findShell()().(shellFound)
	if !ok || msg.path == "" {
		t.Fatalf("message is %v", msg)
	}
	h.send(shellFound{path: "/custom/sh"})
	h.rawGitTerm("status")
	if got := h.execs[0].Path; got != "/custom/sh" {
		t.Errorf("path is %q", got)
	}
}

func TestChangeAfterAFullRefreshShowsAfterThePoll(t *testing.T) {
	t.Parallel()
	steps := map[string]func(h *harness){
		"ctrl-l": func(h *harness) { h.keys("<C-l>") },
		"focus": func(h *harness) {
			h.focus(false)
			h.focus(true)
		},
		"raw git": func(h *harness) {
			h.rawGitTerm("status")
			h.send(h.editorDoneFor(0, nil))
		},
	}
	for name, step := range steps {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := dirtyRepo(t)
			h := newHarness(t, r, 120, 36)
			h.poll()
			step(h)
			r.Write("a.go", strings.Replace(goSource(8, "old"), `"old", 0`, `"CHANGED", 0`, 1))
			h.poll()
			if !strings.Contains(h.screen(), `"CHANGED"`) {
				t.Error("the body does not show the change")
			}
		})
	}
}

func TestRawGitWrapperInnerShellIsTheGivenShell(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with space")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "calls")
	shell := filepath.Join(dir, "sh2")
	script := "#!/bin/sh\necho call >> '" + logPath + "'\nexec /bin/sh \"$@\"\n"
	if err := os.WriteFile(shell, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := rawGitCommand(shell, "echo", t.TempDir(), "hi", os.Environ(), nil)
	if out, err := runRaw(t, c, "k"); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	got, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(got), "call") != 2 {
		t.Errorf("the shell ran as: %q, want the outer and the inner run", got)
	}
}

func TestPollSeesAnUpstreamChangedByAnotherProcess(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	r.Git("remote", "add", "origin", r.Dir)
	r.Git("fetch", "-q", "origin")
	r.Git("branch", "-q", "-u", "origin/main", "main")
	h := newHarness(t, r, 120, 30)
	h.poll()
	r.Git("branch", "-q", "-u", "origin/feature", "main")
	h.poll()
	if got := h.a.rawVars()["UPSTREAM"]; got != "origin/feature" {
		t.Errorf("UPSTREAM is %q", got)
	}
}
