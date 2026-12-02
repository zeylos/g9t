package review

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 22, 14, 5, 0, 0, time.UTC)

func sample() Comment {
	return Comment{
		ID:        "c7f3a9",
		Path:      "internal/git/log.go",
		Source:    Source{Kind: SourceWorktree},
		StartLine: 12,
		EndLine:   14,
		LineText:  []string{"\tif err != nil {", "\t\tlog.Print(err)", "\t}"},
		Body:      "Return the error. Do not log it here.",
	}
}

func newStore(t *testing.T) *Store {
	return Open(filepath.Join(t.TempDir(), "g9t", "review.json"))
}

func TestLoadMissing(t *testing.T) {
	r, err := newStore(t).Load()
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != 1 || r.Target.Kind != TargetWorktree || len(r.Comments) != 0 {
		t.Fatalf("unexpected review %+v", r)
	}
}

func TestRoundTrip(t *testing.T) {
	s := newStore(t)
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0); return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Comments) != 1 || r.Comments[0].Body != sample().Body || !r.Comments[0].CreatedAt.Equal(t0) {
		t.Fatalf("unexpected review %+v", r)
	}
}

const golden = `{
  "version": 1,
  "target": {
    "kind": "worktree"
  },
  "comments": [
    {
      "id": "c7f3a9",
      "state": "draft",
      "path": "internal/git/log.go",
      "source": {
        "kind": "worktree"
      },
      "start_line": 12,
      "end_line": 14,
      "line_text": [
        "\tif err != nil {",
        "\t\tlog.Print(err)",
        "\t}"
      ],
      "body": "Return the error. Do not log it here.",
      "created_at": "2026-11-22T14:05:00Z",
      "updated_at": "2026-11-22T14:05:00Z"
    }
  ]
}
`

func TestGoldenJSON(t *testing.T) {
	s := newStore(t)
	loc := time.FixedZone("x", 3600)
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0.In(loc).Add(300*time.Millisecond)); return nil }); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(s.Path())
	if string(data) != golden {
		t.Fatalf("got:\n%s", data)
	}
}

func TestVersionError(t *testing.T) {
	s := newStore(t)
	os.MkdirAll(filepath.Dir(s.Path()), 0o755)
	content := `{"version": 2, "comments": []}`
	os.WriteFile(s.Path(), []byte(content), 0o644)
	if _, err := s.Load(); err == nil {
		t.Fatal("expected error from Load")
	}
	if _, err := s.Update(func(r *Review) error { return nil }); err == nil {
		t.Fatal("expected error from Update")
	}
	data, _ := os.ReadFile(s.Path())
	if string(data) != content {
		t.Fatal("file changed")
	}
}

func TestBadJSON(t *testing.T) {
	s := newStore(t)
	os.MkdirAll(filepath.Dir(s.Path()), 0o755)
	os.WriteFile(s.Path(), []byte("{nope"), 0o644)
	if _, err := s.Load(); err == nil {
		t.Fatal("expected error")
	}
}

func TestUpdateFnError(t *testing.T) {
	s := newStore(t)
	boom := errors.New("boom")
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0); return boom }); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(s.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("file exists")
	}
	assertClean(t, s)
}

func assertClean(t *testing.T, s *Store) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(s.Path()))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(s.Path()) && e.Name() != filepath.Base(s.Path())+".lock" {
			t.Fatalf("extra file %s", e.Name())
		}
	}
}

func TestUpdateCreatesDirAndCleans(t *testing.T) {
	s := newStore(t)
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0); return nil }); err != nil {
		t.Fatal(err)
	}
	assertClean(t, s)
	if _, ok := s.ModTime(); !ok {
		t.Fatal("no mod time")
	}
}

func TestModTimeMissing(t *testing.T) {
	if _, ok := newStore(t).ModTime(); ok {
		t.Fatal("expected false")
	}
}

func TestConcurrentUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g9t", "review.json")
	stores := []*Store{Open(path), Open(path)}
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := stores[i%2].Update(func(r *Review) error {
				c := sample()
				c.ID = ""
				r.Add(c, t0)
				return nil
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := stores[0].Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Comments) != 50 {
		t.Fatalf("got %d comments", len(r.Comments))
	}
	assertClean(t, stores[0])
}

func TestLeftoverLockFileDoesNotBlock(t *testing.T) {
	s := newStore(t)
	os.MkdirAll(filepath.Dir(s.Path()), 0o755)
	lock := s.Path() + ".lock"
	os.WriteFile(lock, nil, 0o644)
	if _, err := s.Update(func(r *Review) error { r.Add(sample(), t0); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatal("lock file removed")
	}
}

func TestLockHeldTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	s := newStore(t)
	os.MkdirAll(filepath.Dir(s.Path()), 0o755)
	unlock, err := s.lock()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = Open(s.Path()).Update(func(r *Review) error { return nil })
	if err == nil {
		t.Fatal("expected error")
	}
	if d := time.Since(start); d < time.Second || d > 5*time.Second {
		t.Fatalf("wait time %v", d)
	}
	unlock()
	if _, err := s.Update(func(r *Review) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyFileError(t *testing.T) {
	s := newStore(t)
	os.MkdirAll(filepath.Dir(s.Path()), 0o755)
	os.WriteFile(s.Path(), nil, 0o644)
	_, err := s.Load()
	if err == nil || !strings.Contains(err.Error(), s.Path()) {
		t.Fatalf("got %v", err)
	}
}

func TestOldTempFilesRemoved(t *testing.T) {
	s := newStore(t)
	dir := filepath.Dir(s.Path())
	os.MkdirAll(dir, 0o755)
	oldTmp := filepath.Join(dir, ".review-1.tmp")
	newTmp := filepath.Join(dir, ".review-2.tmp")
	os.WriteFile(oldTmp, nil, 0o644)
	os.WriteFile(newTmp, nil, 0o644)
	old := time.Now().Add(-2 * time.Minute)
	os.Chtimes(oldTmp, old, old)
	if _, err := s.Update(func(r *Review) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldTmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old temporary file kept")
	}
	if _, err := os.Stat(newTmp); err != nil {
		t.Fatal("new temporary file removed")
	}
}

func TestRaceManyStoresAndProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g9t", "review.json")
	const procs, perProc = 3, 20
	var cmds []*exec.Cmd
	var outs []*strings.Builder
	for i := 0; i < procs; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRaceHelper$")
		cmd.Env = append(os.Environ(), "G9T_RACE_PATH="+path, "G9T_RACE_N="+strconv.Itoa(perProc))
		out := &strings.Builder{}
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
		outs = append(outs, out)
	}
	const goroutines = 30
	var wg sync.WaitGroup
	errs := make(chan error, goroutines)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := Open(path).Update(addOne)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("helper: %v\n%s", err, outs[i])
		}
	}
	r, err := Open(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := goroutines + procs*perProc; len(r.Comments) != want {
		t.Fatalf("got %d comments, want %d", len(r.Comments), want)
	}
}

func addOne(r *Review) error {
	c := sample()
	c.ID = ""
	time.Sleep(time.Millisecond)
	r.Add(c, t0)
	return nil
}

func TestRaceHelper(t *testing.T) {
	path := os.Getenv("G9T_RACE_PATH")
	if path == "" {
		t.Skip("helper process only")
	}
	n, _ := strconv.Atoi(os.Getenv("G9T_RACE_N"))
	for i := 0; i < n; i++ {
		if _, err := Open(path).Update(addOne); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPaths(t *testing.T) {
	if got := LocalPath("/r/.git"); got != "/r/.git/g9t/review.json" {
		t.Fatal(got)
	}
	if got := PullRequestPath("/r/.git", "origin", 7); got != "/r/.git/g9t/pr-origin-7.json" {
		t.Fatal(got)
	}
	for remote, want := range map[string]string{
		"a/b c:d": "pr-a%2Fb%20c%3Ad-7.json",
		"%":       "pr-%25-7.json",
		"é":       "pr-%C3%A9-7.json",
		"..":      "pr-..-7.json",
		"":        "pr--7.json",
	} {
		got := PullRequestPath("/r/.git", remote, 7)
		if filepath.Dir(got) != "/r/.git/g9t" || filepath.Base(got) != want {
			t.Errorf("%q: got %s, want %s", remote, got, want)
		}
	}
}

func TestPullRequestPathInjectiveAndShort(t *testing.T) {
	seen := map[string]string{}
	for _, remote := range []string{"a/b", "a_b", "a b", "a%2Fb", "a%252Fb", "A/b", strings.Repeat("x", 300), strings.Repeat("x", 301), strings.Repeat("/", 100)} {
		base := filepath.Base(PullRequestPath("/r", remote, 1))
		if other, ok := seen[base]; ok {
			t.Errorf("%q and %q give %s", remote, other, base)
		}
		seen[base] = remote
		if len(base) > 100 || strings.ContainsAny(base, "/ ") {
			t.Errorf("%q gives a bad name %q", remote, base)
		}
	}
}

func prTarget() Target {
	return Target{Kind: TargetPullRequest, Remote: "up/stream", Number: 7, Forge: ForgeGitHub, Host: "github.com",
		Repo: "o/r", HeadBranch: "feat/x", BaseBranch: "main", Title: "Add x"}
}

func TestStoreFor(t *testing.T) {
	dir := t.TempDir()
	if got := StoreFor(dir+"/wt", dir+"/common", Target{Kind: TargetWorktree}); got.Path() != LocalPath(dir+"/wt") {
		t.Fatal(got.Path())
	}
	s := StoreFor(dir+"/wt", dir+"/common", prTarget())
	if s.Path() != PullRequestPath(dir+"/common", "up/stream", 7) {
		t.Fatal(s.Path())
	}
	r, err := s.Load()
	if err != nil || r.Version != 1 || r.Target != prTarget() || len(r.Comments) != 0 {
		t.Fatalf("%+v, %v", r, err)
	}
}

func TestPullRequestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := StoreFor(dir, dir, prTarget())
	c := sample()
	c.Source = Source{Kind: SourceCommit, Hash: "abc", Ref: RefPRHead}
	if _, err := s.Update(func(r *Review) error { r.Add(c, t0); return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := StoreFor(dir, dir, prTarget()).Load()
	if err != nil || r.Target != prTarget() || len(r.Comments) != 1 || r.Comments[0].Source.Ref != "pr-head" {
		t.Fatalf("%+v, %v", r, err)
	}
	data, _ := os.ReadFile(s.Path())
	for _, want := range []string{`"kind": "pull_request"`, `"remote": "up/stream"`, `"number": 7`, `"forge": "github"`, `"head_branch": "feat/x"`, `"base_branch": "main"`, `"title": "Add x"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s in\n%s", want, data)
		}
	}
}

func TestUpdateRefreshesPullRequestTarget(t *testing.T) {
	dir := t.TempDir()
	if _, err := StoreFor(dir, dir, prTarget()).Update(func(r *Review) error { return nil }); err != nil {
		t.Fatal(err)
	}
	moved := prTarget()
	moved.HeadBranch, moved.Title = "feat/y", "New title"
	r, err := StoreFor(dir, dir, moved).Update(func(r *Review) error { return nil })
	if err != nil || r.Target != moved {
		t.Fatalf("%+v, %v", r.Target, err)
	}
}

func TestLoadOldPullRequestFile(t *testing.T) {
	dir := t.TempDir()
	path := PullRequestPath(dir, "origin", 7)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"version": 1, "target": {"kind": "pull_request", "remote": "origin", "number": 7}, "comments": []}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(path).Load()
	if err != nil || r.Target != (Target{Kind: TargetPullRequest, Remote: "origin", Number: 7}) {
		t.Fatalf("%+v, %v", r, err)
	}
	full := Target{Kind: TargetPullRequest, Remote: "origin", Number: 7, HeadBranch: "h"}
	r, err = StoreFor(dir, dir, full).Update(func(r *Review) error { return nil })
	if err != nil || r.Target != full || r.Version != 1 {
		t.Fatalf("%+v, %v", r, err)
	}
}

func TestPullRequestRaceProcesses(t *testing.T) {
	dir := t.TempDir()
	const procs, perProc = 3, 15
	var cmds []*exec.Cmd
	var outs []*strings.Builder
	for i := 0; i < procs; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPullRequestRaceHelper$")
		cmd.Env = append(os.Environ(), "G9T_RACE_PR_DIR="+dir, "G9T_RACE_N="+strconv.Itoa(perProc))
		out := &strings.Builder{}
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
		outs = append(outs, out)
	}
	for i := 0; i < perProc; i++ {
		if _, err := StoreFor(dir, dir, prTarget()).Update(addOne); err != nil {
			t.Fatal(err)
		}
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("helper: %v\n%s", err, outs[i])
		}
	}
	r, err := StoreFor(dir, dir, prTarget()).Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := (procs + 1) * perProc; len(r.Comments) != want {
		t.Fatalf("got %d comments, want %d", len(r.Comments), want)
	}
}

func TestPullRequestRaceHelper(t *testing.T) {
	dir := os.Getenv("G9T_RACE_PR_DIR")
	if dir == "" {
		t.Skip("helper process only")
	}
	n, _ := strconv.Atoi(os.Getenv("G9T_RACE_N"))
	for i := 0; i < n; i++ {
		if _, err := StoreFor(dir, dir, prTarget()).Update(addOne); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNewID(t *testing.T) {
	a, b := NewID(), NewID()
	if len(a) != 8 || a == b {
		t.Fatal(a, b)
	}
	if strings.Trim(a, "0123456789abcdef") != "" {
		t.Fatal(a)
	}
}

func TestUpdateIgnoresDirectorySyncError(t *testing.T) {
	old := syncDir
	syncDir = func(*os.File) error { return errors.New("sync failed") }
	t.Cleanup(func() { syncDir = old })
	s := newStore(t)
	if _, err := s.Update(func(r *Review) error {
		r.Comments = append(r.Comments, sample())
		return nil
	}); err != nil {
		t.Fatalf("Update failed after the rename: %v", err)
	}
	r, err := s.Load()
	if err != nil || len(r.Comments) != 1 {
		t.Fatalf("Load: %v, %d comments", err, len(r.Comments))
	}
}

func TestTargetMismatch(t *testing.T) {
	dir := t.TempDir()
	old := prTarget()
	if _, err := StoreFor(dir, dir, old).Update(func(r *Review) error {
		r.Comments = append(r.Comments, mk("a", "f.txt", 1, 1, Draft))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := PullRequestPath(dir, old.Remote, old.Number)
	before, _ := os.ReadFile(path)

	other := old
	other.Host, other.Repo = "GitHub.com", "x/y"
	s := StoreFor(dir, dir, other)
	_, lerr := s.Load()
	_, uerr := s.Update(func(r *Review) error { return nil })
	for _, err := range []error{lerr, uerr} {
		var me *TargetMismatchError
		if !errors.As(err, &me) || me.Stored != old || me.Want != other {
			t.Fatalf("%v", err)
		}
		want := "The draft file " + path + " belongs to github.com/o/r. Move or delete it to start a review of GitHub.com/x/y."
		if err.Error() != want {
			t.Errorf("text %q", err.Error())
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("file changed")
	}

	same := old
	same.Host = "GITHUB.com"
	if _, err := StoreFor(dir, dir, same).Load(); err != nil {
		t.Errorf("same host in other case: %v", err)
	}
}

func TestTargetMismatchOfTheOtherForge(t *testing.T) {
	dir := t.TempDir()
	old := prTarget()
	if _, err := StoreFor(dir, dir, old).Update(func(r *Review) error {
		r.Comments = append(r.Comments, mk("a", "f.txt", 1, 1, Draft))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := PullRequestPath(dir, old.Remote, old.Number)
	before, _ := os.ReadFile(path)

	other := old
	other.Forge = ForgeGitLab
	s := StoreFor(dir, dir, other)
	_, lerr := s.Load()
	_, uerr := s.Update(func(r *Review) error { return nil })
	want := "The draft file " + path + " is a GitHub pull request review. Move or delete it to start a GitLab merge request review of github.com/o/r."
	for _, err := range []error{lerr, uerr} {
		var me *TargetMismatchError
		if !errors.As(err, &me) || err.Error() != want {
			t.Errorf("err %v", err)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("file changed")
	}

	noForge := old
	noForge.Forge = ""
	if _, err := StoreFor(dir, dir, noForge).Load(); err != nil {
		t.Errorf("a target with no forge: %v", err)
	}
}
