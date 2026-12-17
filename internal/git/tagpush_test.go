package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tagPushFixture has the remote origin (empty), a second remote, and the local tags v1 (annotated), light, and v2 (annotated).
func tagPushFixture(t *testing.T) (f *remoteFixture, second string) {
	t.Helper()
	f = newRemoteFixture(t)
	f.tr.Git("tag", "-a", "-m", "one", "v1")
	f.tr.Git("tag", "light")
	f.tr.Write("next.txt", "next\n")
	f.tr.Commit("next")
	f.tr.Git("tag", "-a", "-m", "two", "v2")
	return f, f.newBare(t, "second")
}

func (f *remoteFixture) tagRef(t *testing.T, name string) TagRef {
	t.Helper()
	return TagRef{Name: name, Object: f.tr.Git("rev-parse", "refs/tags/"+name)}
}

func (f *remoteFixture) tagRefs(t *testing.T, names ...string) []TagRef {
	t.Helper()
	refs := make([]TagRef, len(names))
	for i, n := range names {
		refs[i] = f.tagRef(t, n)
	}
	return refs
}

func (f *remoteFixture) refsOn(t *testing.T, bare string) []string {
	t.Helper()
	out := f.tr.Git("--git-dir", bare, "for-each-ref", "--format=%(refname) %(objectname)")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func (f *remoteFixture) tagPush(t *testing.T, remote string, names ...string) (TagPushResult, error) {
	t.Helper()
	return f.r.TagPushAt(bg, remote, f.tagRefs(t, names...), stateOf(t, f, remote))
}

func (f *remoteFixture) noRefsOn(t *testing.T, bare string) {
	t.Helper()
	if refs := f.refsOn(t, bare); len(refs) != 0 {
		t.Errorf("the remote has refs: %v", refs)
	}
}

func TestTagPushSendsOnlyTheAskedTags(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "origin", "main")
	f.tr.Git("push", "-q", "origin", "v2")
	before := f.refsOn(t, second)
	res, err := f.tagPush(t, "second", "v1", "light")
	mustOK(t, res.Output, err)
	want := []string{
		"refs/tags/light " + f.tr.Git("rev-parse", "light"),
		"refs/tags/v1 " + f.tr.Git("rev-parse", "v1"),
	}
	if got := f.refsOn(t, second); !slices.Equal(got, want) || len(before) != 0 {
		t.Errorf("second has %v, want %v", got, want)
	}
	if !slices.Equal(res.Pushed, []string{"v1", "light"}) || len(res.UpToDate) != 0 {
		t.Errorf("pushed = %v, up to date = %v", res.Pushed, res.UpToDate)
	}
	if got := f.refsOn(t, f.bare); len(got) != 2 {
		t.Errorf("origin changed: %v", got)
	}
}

func TestTagPushOneTagHasTheTagObject(t *testing.T) {
	f, second := tagPushFixture(t)
	res, err := f.tagPush(t, "second", "v1")
	mustOK(t, res.Output, err)
	if f.refOn(t, second, "refs/tags/v1") != f.tr.Git("rev-parse", "v1") || f.refOn(t, second, "refs/tags/v1") == f.tr.Git("rev-parse", "v1^{commit}") {
		t.Error("the remote lacks the tag object")
	}
}

func TestTagPushSameObjectIsASuccess(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	res, err := f.tagPush(t, "second", "v1")
	mustOK(t, res.Output, err)
	if len(res.Pushed) != 0 || !slices.Equal(res.UpToDate, []string{"v1"}) {
		t.Errorf("pushed = %v, up to date = %v", res.Pushed, res.UpToDate)
	}
	res, err = f.tagPush(t, "second", "v1", "v2")
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Pushed, []string{"v2"}) || !slices.Equal(res.UpToDate, []string{"v1"}) {
		t.Errorf("pushed = %v, up to date = %v", res.Pushed, res.UpToDate)
	}
	if f.refOn(t, second, "refs/tags/v2") == "" {
		t.Error("v2 not pushed")
	}
}

func TestTagPushRefusesToMoveATagOnTheRemote(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	f.tr.Git("tag", "-f", "-a", "-m", "moved", "v1", "v2^{commit}")
	remoteV1 := f.refOn(t, second, "refs/tags/v1")
	_, err := f.tagPush(t, "second", "v1")
	var ex *RemoteTagExistsError
	if !errors.As(err, &ex) {
		t.Fatalf("error = %v", err)
	}
	if ex.Remote != "second" || !slices.Equal(ex.Names, []string{"v1"}) {
		t.Errorf("error = %+v", ex)
	}
	want := "The remote second already has the tag v1 with a different value. g9t does not move a tag on a remote."
	if err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	if f.refOn(t, second, "refs/tags/v1") != remoteV1 {
		t.Error("the remote tag moved")
	}
}

func TestTagPushAtomicSendsNothingWhenOneTagExists(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	f.tr.Git("tag", "-f", "-a", "-m", "moved", "v1", "v2^{commit}")
	before := f.refsOn(t, second)
	_, err := f.tagPush(t, "second", "light", "v1", "v2")
	var ex *RemoteTagExistsError
	if !errors.As(err, &ex) || !slices.Equal(ex.Names, []string{"v1"}) || len(ex.Pushed) != 0 {
		t.Fatalf("error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagPushNamesEachExistingTag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1", "v2")
	f.tr.Git("tag", "-f", "-a", "-m", "moved", "v1", "v2^{commit}")
	f.tr.Git("tag", "-f", "-a", "-m", "moved", "v2", "v1^{commit}")
	_, err := f.tagPush(t, "second", "v1", "v2")
	var ex *RemoteTagExistsError
	if !errors.As(err, &ex) || len(ex.Names) != 2 {
		t.Fatalf("error = %v", err)
	}
	if want := "The remote second already has the tags v1, v2 with a different value. g9t does not move a tag on a remote. No tag was pushed."; err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	_ = second
}

func TestTagPushPlainErrorForOtherFailures(t *testing.T) {
	f, second := tagPushFixture(t)
	hook := filepath.Join(second, "hooks", "update")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho refused here >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := f.tagPush(t, "second", "v1")
	if err == nil || isType[*RemoteTagExistsError](err) || !strings.Contains(err.Error(), "refused here") || !strings.Contains(res.Output, "refused here") {
		t.Fatalf("error = %v, output = %q", err, res.Output)
	}
	f.noRefsOn(t, second)
}

func TestTagPushRefusesAnInvalidName(t *testing.T) {
	f, second := tagPushFixture(t)
	state := stateOf(t, f, "second")
	obj := f.tr.Git("rev-parse", "v1")
	for _, name := range []string{"", "a b", "a..b", "a:b", "a*", "a?", "a[", "a\\b", "a^", "a~", "a@{b", "/a", "a/", "a//b", ".a", "a.lock", "a.", "a\x7f", "a\nb", "a/.b"} {
		_, err := f.r.TagPushAt(bg, "second", []TagRef{{Name: name, Object: obj}}, state)
		if !isType[*BadPushNameError](err) {
			t.Errorf("name %q: error = %v", name, err)
		}
	}
	f.noRefsOn(t, second)
}

func TestTagPushRefusesABadObject(t *testing.T) {
	f, second := tagPushFixture(t)
	state := stateOf(t, f, "second")
	for _, obj := range []string{"", "v1", "--x", strings.Repeat("g", 40), "abc"} {
		_, err := f.r.TagPushAt(bg, "second", []TagRef{{Name: "v1", Object: obj}}, state)
		if !isType[*TagChangedError](err) {
			t.Errorf("object %q: error = %v", obj, err)
		}
	}
	f.noRefsOn(t, second)
}

func TestTagPushNeedsATag(t *testing.T) {
	f, second := tagPushFixture(t)
	if _, err := f.r.TagPushAt(bg, "second", nil, stateOf(t, f, "second")); !errors.Is(err, ErrNoTagSelected) {
		t.Errorf("error = %v", err)
	}
	if err := f.r.TagPushCheck(bg, "second", nil); !errors.Is(err, ErrNoTagSelected) {
		t.Errorf("check error = %v", err)
	}
	f.noRefsOn(t, second)
}

func TestTagPushSendsADoubledNameOnce(t *testing.T) {
	f, second := tagPushFixture(t)
	refs := f.tagRefs(t, "v1", "v1")
	res, err := f.r.TagPushAt(bg, "second", refs, stateOf(t, f, "second"))
	mustOK(t, res.Output, err)
	if len(f.refsOn(t, second)) != 1 {
		t.Errorf("refs = %v", f.refsOn(t, second))
	}
}

func TestTagPushRefusesAChangedTag(t *testing.T) {
	f, second := tagPushFixture(t)
	refs := f.tagRefs(t, "v1", "v2")
	state := stateOf(t, f, "second")
	f.tr.Git("tag", "-f", "-a", "-m", "moved", "v2", "v1^{commit}")
	_, err := f.r.TagPushAt(bg, "second", refs, state)
	var ch *TagChangedError
	if !errors.As(err, &ch) || ch.Name != "v2" {
		t.Fatalf("error = %v", err)
	}
	if want := "The tag v2 changed. Try again."; err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	if !isType[*TagChangedError](f.r.TagPushCheck(bg, "second", refs)) {
		t.Error("TagPushCheck accepts a changed tag")
	}
	f.noRefsOn(t, second)
}

func TestTagPushRefusesAMissingTag(t *testing.T) {
	f, second := tagPushFixture(t)
	refs := f.tagRefs(t, "v1")
	state := stateOf(t, f, "second")
	f.tr.Git("tag", "-d", "v1")
	_, err := f.r.TagPushAt(bg, "second", refs, state)
	if !isType[*TagChangedError](err) {
		t.Fatalf("error = %v", err)
	}
	f.noRefsOn(t, second)
}

func TestTagPushCheckPushesNothing(t *testing.T) {
	f, second := tagPushFixture(t)
	if err := f.r.TagPushCheck(bg, "second", f.tagRefs(t, "v1", "light")); err != nil {
		t.Fatal(err)
	}
	f.noRefsOn(t, second)
}

func TestTagPushComparesTheRemoteState(t *testing.T) {
	f, second := tagPushFixture(t)
	state := stateOf(t, f, "second")
	other := f.newBare(t, "elsewhere")
	f.tr.Git("config", "remote.second.url", other)
	_, err := f.r.TagPushAt(bg, "second", f.tagRefs(t, "v1"), state)
	if !errors.Is(err, ErrPushRemoteChanged) {
		t.Fatalf("error = %v", err)
	}
	f.noRefsOn(t, second)
	f.noRefsOn(t, other)
	if _, err := f.r.TagPushAt(bg, "second", f.tagRefs(t, "v1"), ""); !errors.Is(err, ErrPushRemoteChanged) {
		t.Errorf("empty state: error = %v", err)
	}
	if _, err := f.r.TagPushAt(bg, "second", f.tagRefs(t, "v1"), stateOf(t, f, "second")); err != nil {
		t.Errorf("new state: %v", err)
	}
}

func TestTagPushRemoteRules(t *testing.T) {
	setup := func(t *testing.T) (*remoteFixture, string) {
		f, second := tagPushFixture(t)
		return f, second
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, f *remoteFixture, second string)
		check func(err error) bool
	}{
		{"mirror", func(t *testing.T, f *remoteFixture, _ string) { f.tr.Git("config", "remote.second.mirror", "true") }, isType[*PushMirrorError]},
		{"push refspec", func(t *testing.T, f *remoteFixture, _ string) {
			f.tr.Git("config", "remote.second.push", "refs/heads/main:refs/heads/other")
		}, isType[*PushRefspecError]},
		{"invalid mirror", func(t *testing.T, f *remoteFixture, _ string) { f.tr.Git("config", "remote.second.mirror", "maybe") }, isType[*PushMirrorValueError]},
		{"vcs", func(t *testing.T, f *remoteFixture, _ string) { f.tr.Git("config", "remote.second.vcs", "foo") }, isType[*PushHelperError]},
		{"no URL", func(t *testing.T, f *remoteFixture, _ string) {
			f.tr.Git("config", "--unset-all", "remote.second.url")
			f.tr.Git("config", "remote.second.fetch", "+refs/heads/*:refs/remotes/second/*")
		}, isType[*PushNoURLError]},
		{"two push URLs", func(t *testing.T, f *remoteFixture, second string) {
			f.tr.Git("config", "--add", "remote.second.pushurl", second)
			f.tr.Git("config", "--add", "remote.second.pushurl", f.bare)
		}, isType[*TagPushURLsError]},
		{"two URLs", func(t *testing.T, f *remoteFixture, second string) {
			f.tr.Git("config", "--add", "remote.second.url", f.bare)
		}, isType[*TagPushURLsError]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, second := setup(t)
			refs := f.tagRefs(t, "v1")
			tt.setup(t, f, second)
			err := f.r.TagPushCheck(bg, "second", refs)
			if !tt.check(err) {
				t.Fatalf("check error = %v", err)
			}
			if _, err := f.r.TagPushAt(bg, "second", refs, "x"); !tt.check(err) {
				t.Fatalf("at error = %v", err)
			}
			f.noRefsOn(t, second)
			f.noRefsOn(t, f.bare)
		})
	}
}

func TestTagPushRefusesANameThatIsOnlyAPath(t *testing.T) {
	f, _ := tagPushFixture(t)
	path := filepath.Join(t.TempDir(), "path.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", path)
	refs := f.tagRefs(t, "v1")
	for _, name := range []string{path, "-x", "a:b", "a b", ""} {
		if err := f.r.TagPushCheck(bg, name, refs); err == nil {
			t.Errorf("remote %q: no error", name)
		}
	}
	if err := f.r.TagPushCheck(bg, path, refs); !isType[*RemoteNotFoundError](err) && !isType[*BadPushNameError](err) {
		t.Errorf("error = %v", err)
	}
	f.noRefsOn(t, path)
}

// Probe: with two push URLs, git pushes to each URL as its own transaction, also with --atomic.
// URL 1 gets both tags, URL 2 refuses one tag, and the command fails. g9t refuses a remote with more than one push URL.
func TestTagPushProbeAtomicIsPerURL(t *testing.T) {
	f, second := tagPushFixture(t)
	third := f.newBare(t, "third")
	if err := os.WriteFile(filepath.Join(third, "hooks", "update"), []byte("#!/bin/sh\n[ \"$1\" = refs/tags/v2 ] && exit 1\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.tr.Git("config", "--add", "remote.second.pushurl", second)
	f.tr.Git("config", "--add", "remote.second.pushurl", third)
	_, err := f.tr.GitErr("push", "--atomic", "--end-of-options", "second", "refs/tags/v1:refs/tags/v1", "refs/tags/v2:refs/tags/v2")
	if err == nil {
		t.Fatal("want an error")
	}
	if len(f.refsOn(t, second)) != 2 {
		t.Errorf("first URL: %v", f.refsOn(t, second))
	}
	f.noRefsOn(t, third)
}

// Probe: a client that finds a tag on the remote with another object rejects it before it sends anything.
// With --atomic no tag reaches the remote. Without --atomic the other tag arrives and the exit code is 1.
func TestTagPushProbeAtomicWithAnExistingTag(t *testing.T) {
	for _, atomic := range []bool{true, false} {
		f, second := tagPushFixture(t)
		f.tr.Git("push", "-q", "second", "v1")
		f.tr.Git("tag", "-f", "-a", "-m", "moved", "v1", "v2^{commit}")
		args := []string{"push", "--porcelain"}
		if atomic {
			args = append(args, "--atomic")
		}
		args = append(args, "--end-of-options", "second", "refs/tags/v1:refs/tags/v1", "refs/tags/v2:refs/tags/v2")
		out, err := f.tr.GitErr(args...)
		if err == nil {
			t.Fatalf("atomic=%v: want an error", atomic)
		}
		got := len(f.refsOn(t, second))
		if atomic && got != 1 || !atomic && got != 2 {
			t.Errorf("atomic=%v: remote has %d refs, output %q", atomic, got, out)
		}
	}
}

// Probe: a remote that does not advertise atomic refuses the whole push with --atomic. Nothing is sent.
func TestTagPushProbeRemoteWithoutAtomic(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("--git-dir", second, "config", "receive.advertiseAtomic", "false")
	if _, err := f.tr.GitErr("push", "--atomic", "--end-of-options", "second", "refs/tags/v1:refs/tags/v1", "refs/tags/v2:refs/tags/v2"); err == nil {
		t.Fatal("want an error")
	}
	f.noRefsOn(t, second)
	_, err := f.tagPush(t, "second", "v1", "v2")
	if err == nil || isType[*RemoteTagExistsError](err) {
		t.Errorf("error = %v", err)
	}
	f.noRefsOn(t, second)
	res, err := f.tagPush(t, "second", "v1")
	mustOK(t, res.Output, err)
}

func TestTagPushIgnoresPushSettings(t *testing.T) {
	setups := map[string]func(f *remoteFixture){
		"followTags": func(f *remoteFixture) { f.tr.Git("config", "push.followTags", "true") },
		"tagOpt":     func(f *remoteFixture) { f.tr.Git("config", "remote.second.tagOpt", "--no-tags") },
		"default":    func(f *remoteFixture) { f.tr.Git("config", "push.default", "matching") },
		"pushRemote": func(f *remoteFixture) { f.tr.Git("config", "remote.pushDefault", "origin") },
	}
	for name, setup := range setups {
		t.Run(name, func(t *testing.T) {
			f, second := tagPushFixture(t)
			setup(f)
			f.tr.Git("push", "-q", "origin", "main")
			res, err := f.tagPush(t, "second", "light")
			mustOK(t, res.Output, err)
			want := []string{"refs/tags/light " + f.tr.Git("rev-parse", "light")}
			if got := f.refsOn(t, second); !slices.Equal(got, want) {
				t.Errorf("second has %v, want %v", got, want)
			}
		})
	}
}

// Probe: with push.followTags=true git adds the annotated tags that point to a pushed commit, also for a tag refspec.
// --no-follow-tags stops that.
func TestTagPushProbeFollowTagsAddsATag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("config", "push.followTags", "true")
	f.tr.Git("push", "-q", "--no-follow-tags", "--end-of-options", "second", "refs/tags/light:refs/tags/light")
	if got := f.refsOn(t, second); len(got) != 1 {
		t.Errorf("with --no-follow-tags second has %v", got)
	}
	f.tr.Git("push", "-q", "--end-of-options", "second", "refs/tags/light:refs/tags/light")
	if got := f.refsOn(t, second); len(got) != 2 {
		t.Errorf("without --no-follow-tags second has %v", got)
	}
}

func TestTagPushBranchWithTheNameOfTheTag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("branch", "dup")
	f.tr.Git("tag", "dup", "HEAD~1")
	f.tr.Git("push", "-q", "second", "refs/heads/dup:refs/heads/dup")
	if _, err := f.tr.GitErr("push", "--end-of-options", "second", "dup:dup"); err == nil {
		t.Fatal("a short refspec is ambiguous")
	}
	res, err := f.tagPush(t, "second", "dup")
	mustOK(t, res.Output, err)
	want := []string{"refs/heads/dup " + f.tr.Git("rev-parse", "refs/heads/dup"), "refs/tags/dup " + f.tr.Git("rev-parse", "refs/tags/dup")}
	if got := f.refsOn(t, second); !slices.Equal(got, want) {
		t.Errorf("second has %v, want %v", got, want)
	}
}

func TestTagPushTagOfATreeAndOfABlob(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("update-ref", "refs/tags/tree", f.tr.Git("rev-parse", "HEAD^{tree}"))
	f.tr.Git("update-ref", "refs/tags/blob", f.tr.Git("rev-parse", "HEAD:next.txt"))
	res, err := f.tagPush(t, "second", "tree", "blob")
	mustOK(t, res.Output, err)
	if len(f.refsOn(t, second)) != 2 {
		t.Errorf("second has %v", f.refsOn(t, second))
	}
}

// With a remote that takes signed pushes and a gpg program that cannot run, no tag reaches the remote.
func TestTagPushDoesNotSign(t *testing.T) {
	for _, mode := range []string{"true", "if-asked"} {
		t.Run(mode, func(t *testing.T) {
			f, second := tagPushFixture(t)
			f.tr.Git("config", "push.gpgSign", mode)
			f.tr.Git("config", "gpg.program", "/nonexistent/gpg-must-not-run")
			f.tr.Git("--git-dir", second, "config", "receive.certNonceSeed", "seed")
			_, err := f.tagPush(t, "second", "v1")
			if !isType[*PushSignError](err) {
				t.Fatalf("error = %v", err)
			}
			f.noRefsOn(t, second)
		})
	}
}

// gpgHome makes a temporary GNUPGHOME for the test, so that no real keyring or agent is used.
func gpgHome(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	home, err := os.MkdirTemp("", "gh")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GNUPGHOME", home)
	t.Setenv("GPG_TTY", "")
	os.Unsetenv("GPG_TTY")
	t.Cleanup(func() {
		_ = exec.Command("gpgconf", "--kill", "gpg-agent").Run()
		os.RemoveAll(home)
	})
}

// gpgKey makes a key with the passphrase. gpg-agent has no cached passphrase for it.
func gpgKey(t *testing.T, passphrase string) string {
	t.Helper()
	cmd := exec.Command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", passphrase, "--quick-gen-key", "--with-colons", "t <t@example.invalid>", "default", "default", "never")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gpg: %v: %s", err, out)
	}
	out, err := exec.Command("gpg", "--list-secret-keys", "--with-colons").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "fpr:") {
			return strings.Split(line, ":")[9]
		}
	}
	t.Fatal("no key")
	return ""
}

// certHook makes the remote write the status of the push certificate to a file. The file stays absent without a certificate.
func certHook(t *testing.T, bare string) (file string) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "cert")
	script := "#!/bin/sh\n[ -n \"$GIT_PUSH_CERT\" ] && echo \"$GIT_PUSH_CERT_STATUS\" > " + file + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bare, "hooks", "pre-receive"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return file
}

func signedFixture(t *testing.T, mode, passphrase string) (f *remoteFixture, second, cert string) {
	t.Helper()
	gpgHome(t)
	key := gpgKey(t, passphrase)
	f, second = tagPushFixture(t)
	f.tr.Git("config", "user.signingkey", key)
	f.tr.Git("config", "push.gpgSign", mode)
	f.tr.Git("--git-dir", second, "config", "receive.certNonceSeed", "seed")
	return f, second, certHook(t, second)
}

func certStatus(cert string) string {
	b, _ := os.ReadFile(cert)
	return strings.TrimSpace(string(b))
}

func TestTagPushSignedPushNeedsNoQuestion(t *testing.T) {
	for _, mode := range []string{"true", "if-asked"} {
		t.Run(mode, func(t *testing.T) {
			f, second, cert := signedFixture(t, mode, "")
			res, err := f.tagPush(t, "second", "v1", "v2")
			mustOK(t, res.Output, err)
			if len(f.refsOn(t, second)) != 2 {
				t.Errorf("second has %v", f.refsOn(t, second))
			}
			if got := certStatus(cert); got != "G" {
				t.Errorf("certificate status = %q", got)
			}
		})
	}
}

func TestTagPushUnsignedWhenGpgSignIsFalse(t *testing.T) {
	f, second, cert := signedFixture(t, "false", "")
	res, err := f.tagPush(t, "second", "v1")
	mustOK(t, res.Output, err)
	if len(f.refsOn(t, second)) != 1 || certStatus(cert) != "" {
		t.Errorf("second has %v, certificate %q", f.refsOn(t, second), certStatus(cert))
	}
}

func TestTagPushIfAskedWithoutNonceSendsUnsigned(t *testing.T) {
	f, second, cert := signedFixture(t, "if-asked", "")
	f.tr.Git("--git-dir", second, "config", "--unset", "receive.certNonceSeed")
	res, err := f.tagPush(t, "second", "v1")
	mustOK(t, res.Output, err)
	if len(f.refsOn(t, second)) != 1 || certStatus(cert) != "" {
		t.Errorf("second has %v, certificate %q", f.refsOn(t, second), certStatus(cert))
	}
}

func TestTagPushSignedPushToARemoteWithoutNonce(t *testing.T) {
	f, second, _ := signedFixture(t, "true", "")
	f.tr.Git("--git-dir", second, "config", "--unset", "receive.certNonceSeed")
	_, err := f.tagPush(t, "second", "v1")
	var un *TagSignUnsupportedError
	if !errors.As(err, &un) || un.Remote != "second" {
		t.Fatalf("error = %v", err)
	}
	if want := "The remote second does not accept a signed push. Set push.gpgSign to false or to if-asked, then try again."; err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	f.noRefsOn(t, second)
}

// A key with a passphrase that gpg-agent does not hold fails at once. The child has no GPG_TTY, so pinentry cannot draw on the terminal.
func TestTagPushKeyWithAPassphraseFailsFast(t *testing.T) {
	f, second, cert := signedFixture(t, "true", "secret")
	seen := filepath.Join(t.TempDir(), "gpg-tty")
	wrapper := filepath.Join(t.TempDir(), "gpg-wrapper")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nprintf %s \"$GPG_TTY\" > "+seen+"\nexec gpg \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.tr.Git("config", "gpg.program", wrapper)
	t.Setenv("GPG_TTY", "/dev/null")
	_, err := f.tagPush(t, "second", "v1")
	var se *PushSignError
	if !errors.As(err, &se) {
		t.Fatalf("error = %v", err)
	}
	if want := "The push signature failed. Unlock the key in gpg-agent or ssh-agent, then try again."; err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	if b, rerr := os.ReadFile(seen); rerr != nil || len(b) != 0 {
		t.Errorf("GPG_TTY seen by gpg = %q, %v", b, rerr)
	}
	f.noRefsOn(t, second)
	if certStatus(cert) != "" {
		t.Error("the remote got a certificate")
	}
}

func sshKey(t *testing.T, passphrase string) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is not installed")
	}
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", passphrase, "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v: %s", err, out)
	}
	return key + ".pub"
}

func sshFixture(t *testing.T, passphrase string) (f *remoteFixture, second string) {
	t.Helper()
	for _, name := range []string{"SSH_AUTH_SOCK", "DISPLAY", "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	pub := sshKey(t, passphrase)
	f, second = tagPushFixture(t)
	f.tr.Git("config", "gpg.format", "ssh")
	f.tr.Git("config", "user.signingkey", pub)
	f.tr.Git("config", "push.gpgSign", "true")
	f.tr.Git("--git-dir", second, "config", "receive.certNonceSeed", "seed")
	return f, second
}

func TestTagPushSignedWithAnSSHKey(t *testing.T) {
	f, second := sshFixture(t, "")
	cert := certHook(t, second)
	res, err := f.tagPush(t, "second", "v1")
	mustOK(t, res.Output, err)
	if len(f.refsOn(t, second)) != 1 || certStatus(cert) == "" {
		t.Errorf("second has %v, certificate %q", f.refsOn(t, second), certStatus(cert))
	}
}

func TestTagPushSSHKeyWithAPassphraseFailsFast(t *testing.T) {
	f, second := sshFixture(t, "secret")
	_, err := f.tagPush(t, "second", "v1")
	if !isType[*PushSignError](err) {
		t.Fatalf("error = %v", err)
	}
	f.noRefsOn(t, second)
}

func TestTagPushRemoteUpdateHookRefusal(t *testing.T) {
	f, second := tagPushFixture(t)
	hook := filepath.Join(second, "hooks", "update")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n[ \"$1\" = refs/tags/v1 ] && exit 1\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := f.tagPush(t, "second", "v1", "v2")
	if err == nil || isType[*RemoteTagExistsError](err) {
		t.Fatalf("error = %v", err)
	}
	f.noRefsOn(t, second)
}
