package git

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (f *remoteFixture) forcePush(t *testing.T, remote string, moves ...TagMove) (TagPushResult, error) {
	t.Helper()
	return f.r.TagForcePushAt(bg, remote, moves, stateOf(t, f, remote))
}

// move makes the move of a local tag that the remote holds with the object that it has now.
func (f *remoteFixture) move(t *testing.T, bare, name string) TagMove {
	t.Helper()
	return TagMove{Name: name, Object: f.tr.Git("rev-parse", "refs/tags/"+name), Expect: f.refOn(t, bare, "refs/tags/"+name)}
}

func TestTagForcePushMovesALightweightTag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	res, err := f.forcePush(t, "second", f.move(t, second, "light"))
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Moved, []string{"light"}) || len(res.Pushed)+len(res.UpToDate) != 0 {
		t.Errorf("result = %+v", res)
	}
	if f.refOn(t, second, "refs/tags/light") != f.tr.Git("rev-parse", "v2^{commit}") {
		t.Error("the tag did not move")
	}
}

func TestTagForcePushMovesAnAnnotatedTag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	f.tr.Git("tag", "-f", "-a", "-m", "again", "v1", "v2^{commit}")
	res, err := f.forcePush(t, "second", f.move(t, second, "v1"))
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Moved, []string{"v1"}) || f.refOn(t, second, "refs/tags/v1") != f.tr.Git("rev-parse", "v1") {
		t.Errorf("result = %+v", res)
	}
}

func TestTagForcePushMovesALightweightTagToAnAnnotatedTag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "-a", "-m", "now annotated", "light", "v2^{commit}")
	res, err := f.forcePush(t, "second", f.move(t, second, "light"))
	mustOK(t, res.Output, err)
	if got := f.refOn(t, second, "refs/tags/light"); got != f.tr.Git("rev-parse", "light") || got == f.tr.Git("rev-parse", "light^{commit}") {
		t.Errorf("remote has %s", got)
	}
}

// The old object of a tag is usually not in the local repository: the lease takes a full hash that git does not know.
func TestTagForcePushLeaseWithAnObjectThatIsNotLocal(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v2")
	tree := f.tr.Git("rev-parse", "v2^{tree}")
	cmd := f.tr.Git("--git-dir", second, "commit-tree", "-m", "only on the remote", tree)
	f.tr.Git("--git-dir", second, "update-ref", "refs/tags/far", cmd)
	if _, err := f.tr.GitErr("cat-file", "-e", cmd); err == nil {
		t.Fatal("the object is local")
	}
	f.tr.Git("tag", "far", "v2^{commit}")
	res, err := f.forcePush(t, "second", TagMove{Name: "far", Object: f.tr.Git("rev-parse", "far"), Expect: cmd})
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Moved, []string{"far"}) {
		t.Errorf("result = %+v", res)
	}
}

func TestTagForcePushRefusesWhenTheRemoteChangedAfterTheRead(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	mv := f.move(t, second, "light")
	f.tr.Git("push", "-q", "second", "v2")
	f.tr.Git("--git-dir", second, "update-ref", "refs/tags/light", f.tr.Git("rev-parse", "v2^{commit}"))
	f.tr.Git("tag", "-f", "light", "v1^{commit}")
	mv.Object = f.tr.Git("rev-parse", "light")
	changed := f.refOn(t, second, "refs/tags/light")
	_, err := f.forcePush(t, "second", mv)
	var le *TagLeaseError
	if !errors.As(err, &le) || !slices.Equal(le.Names, []string{"light"}) {
		t.Fatalf("error = %v", err)
	}
	if want := "The tag light on second changed after the read. Read the remote tags again."; err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	if f.refOn(t, second, "refs/tags/light") != changed {
		t.Error("the remote tag moved")
	}
}

func TestTagForcePushWithNoExpectedValue(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	obj := func(name string) string { return f.tr.Git("rev-parse", "refs/tags/"+name) }
	res, err := f.forcePush(t, "second", TagMove{Name: "light", Object: obj("light")})
	if err != nil || !slices.Equal(res.UpToDate, []string{"light"}) {
		t.Fatalf("the remote has the same object: result = %+v, error = %v", res, err)
	}
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	_, err = f.forcePush(t, "second", TagMove{Name: "light", Object: obj("light")})
	if !isType[*TagLeaseError](err) {
		t.Fatalf("remote has the tag: error = %v", err)
	}
	res, err = f.forcePush(t, "second", TagMove{Name: "v2", Object: obj("v2")})
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Pushed, []string{"v2"}) || len(res.Moved) != 0 {
		t.Errorf("result = %+v", res)
	}
}

func TestTagForcePushListsMovedNewAndEqualTags(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light", "v1")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	res, err := f.forcePush(t, "second", f.move(t, second, "light"), f.move(t, second, "v1"), TagMove{Name: "v2", Object: f.tr.Git("rev-parse", "v2")})
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Moved, []string{"light"}) || !slices.Equal(res.UpToDate, []string{"v1"}) || !slices.Equal(res.Pushed, []string{"v2"}) {
		t.Errorf("result = %+v", res)
	}
}

func TestTagForcePushIsAtomicWhenOneLeaseIsStale(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light", "v1")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	f.tr.Git("tag", "-f", "-a", "-m", "again", "v1", "v2^{commit}")
	a, b := f.move(t, second, "light"), f.move(t, second, "v1")
	f.tr.Git("push", "-q", "second", "v2")
	f.tr.Git("--git-dir", second, "update-ref", "refs/tags/v1", f.tr.Git("rev-parse", "v2^{commit}"))
	before := f.refsOn(t, second)
	_, err := f.forcePush(t, "second", a, b)
	var le *TagLeaseError
	if !errors.As(err, &le) || !slices.Equal(le.Names, []string{"v1"}) || len(le.Moved) != 0 {
		t.Fatalf("error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagPushStillNeverMovesATag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	before := f.refsOn(t, second)
	if _, err := f.tagPush(t, "second", "light"); !isType[*RemoteTagExistsError](err) {
		t.Fatalf("error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagForcePushRefusesABadExpect(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	mv := f.move(t, second, "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	mv.Object = f.tr.Git("rev-parse", "light")
	before := f.refsOn(t, second)
	for _, expect := range []string{mv.Expect[:10], strings.ToUpper(mv.Expect), mv.Expect + "0", strings.Repeat("a", 64), "light", "--x", "zz" + mv.Expect[2:]} {
		bad := mv
		bad.Expect = expect
		if _, err := f.forcePush(t, "second", bad); !isType[*BadTagExpectError](err) {
			t.Errorf("expect %q: error = %v", expect, err)
		}
	}
	other := mv
	other.Expect = ""
	if _, err := f.forcePush(t, "second", mv, other); !isType[*BadTagExpectError](err) {
		t.Errorf("two values for one tag: error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagForcePushRefusesAChangedLocalTag(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	mv := f.move(t, second, "light")
	state := stateOf(t, f, "second")
	f.tr.Git("tag", "-f", "light", "v1^{commit}")
	before := f.refsOn(t, second)
	if _, err := f.r.TagForcePushAt(bg, "second", []TagMove{mv}, state); !isType[*TagChangedError](err) {
		t.Fatalf("error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagForcePushComparesTheRemoteState(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	mv := f.move(t, second, "light")
	before := f.refsOn(t, second)
	state := stateOf(t, f, "second")
	f.tr.Git("config", "remote.second.url", f.newBare(t, "elsewhere"))
	if _, err := f.r.TagForcePushAt(bg, "second", []TagMove{mv}, state); !errors.Is(err, ErrPushRemoteChanged) {
		t.Errorf("error = %v", err)
	}
	f.tr.Git("config", "remote.second.url", second)
	if _, err := f.r.TagForcePushAt(bg, "second", []TagMove{mv}, ""); !errors.Is(err, ErrPushRemoteChanged) {
		t.Errorf("empty state: error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagForcePushKeepsTheRemoteRules(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	mv := f.move(t, second, "light")
	f.tr.Git("config", "--add", "remote.second.pushurl", second)
	f.tr.Git("config", "--add", "remote.second.pushurl", f.bare)
	if _, err := f.r.TagForcePushAt(bg, "second", []TagMove{mv}, "x"); !isType[*TagPushURLsError](err) {
		t.Errorf("error = %v", err)
	}
	if _, err := f.r.TagForcePushAt(bg, "second", nil, "x"); !errors.Is(err, ErrNoTagSelected) {
		t.Errorf("no tag: error = %v", err)
	}
	if _, err := f.r.TagForcePushAt(bg, "second", []TagMove{{Name: "a b", Object: mv.Object}}, "x"); !isType[*BadPushNameError](err) {
		t.Errorf("bad name: error = %v", err)
	}
}

// Probe: receive.denyNonFastForwards and receive.denyDeletes do not stop a tag move. An update hook does.
func TestTagForcePushRemoteSettings(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("--git-dir", second, "config", "receive.denyNonFastForwards", "true")
	f.tr.Git("--git-dir", second, "config", "receive.denyDeletes", "true")
	f.tr.Git("push", "-q", "second", "v2")
	f.tr.Git("tag", "-f", "-a", "-m", "back", "v2", "v1^{commit}")
	res, err := f.forcePush(t, "second", f.move(t, second, "v2"))
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Moved, []string{"v2"}) {
		t.Fatalf("result = %+v", res)
	}
	hook := filepath.Join(second, "hooks", "update")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho refused here >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.tr.Git("tag", "-f", "-a", "-m", "again", "v2", "v1^{commit}")
	before := f.refsOn(t, second)
	_, err = f.forcePush(t, "second", f.move(t, second, "v2"))
	if err == nil || isType[*TagLeaseError](err) || !strings.Contains(err.Error(), "refused here") {
		t.Fatalf("error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestPushRemotesFetchURLDiffers(t *testing.T) {
	f, second := tagPushFixture(t)
	row := func(name string) PushRemote {
		list, err := f.r.PushRemotes(bg)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list {
			if p.Name == name {
				return p
			}
		}
		t.Fatalf("no remote %s", name)
		return PushRemote{}
	}
	if row("second").FetchURLDiffers {
		t.Error("same URL")
	}
	f.tr.Git("config", "remote.second.pushurl", f.bare)
	if !row("second").FetchURLDiffers {
		t.Error("a push URL that differs")
	}
	f.tr.Git("config", "remote.second.pushurl", second)
	if row("second").FetchURLDiffers {
		t.Error("a push URL that equals the fetch URL")
	}
	f.tr.Git("config", "--unset", "remote.second.pushurl")
	f.tr.Git("config", "url."+f.bare+".pushInsteadOf", second)
	if !row("second").FetchURLDiffers {
		t.Error("pushInsteadOf")
	}
}

func prePushHook(t *testing.T, f *remoteFixture, script string) {
	t.Helper()
	hook := filepath.Join(f.tr.Git("rev-parse", "--absolute-git-dir"), "hooks", "pre-push")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

const fakePorcelainHook = "printf '!\\trefs/tags/light:refs/tags/light\\t[rejected] (already exists)\\n' >&2\necho hook says no >&2\nexit 1\n"

func TestTagPushHookTextOnStderrIsNotAPorcelainLine(t *testing.T) {
	f, second := tagPushFixture(t)
	prePushHook(t, f, fakePorcelainHook)
	res, err := f.tagPush(t, "second", "light")
	if err == nil || isType[*RemoteTagExistsError](err) || !strings.Contains(res.Output, "hook says no") {
		t.Fatalf("error = %v, output = %q", err, res.Output)
	}
	f.noRefsOn(t, second)
}

func TestTagForcePushHookTextOnStderrIsNotAPorcelainLine(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	mv := f.move(t, second, "light")
	before := f.refsOn(t, second)
	prePushHook(t, f, "printf '!\\trefs/tags/light:refs/tags/light\\t[rejected] (stale info)\\n' >&2\necho hook says no >&2\nexit 1\n")
	res, err := f.forcePush(t, "second", mv)
	if err == nil || isType[*TagLeaseError](err) || !strings.Contains(res.Output, "hook says no") {
		t.Fatalf("error = %v, output = %q", err, res.Output)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagForcePushWithUseForceIfIncludes(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("config", "push.useForceIfIncludes", "true")
	f.tr.Git("push", "-q", "second", "light")
	f.tr.Git("tag", "-f", "light", "v2^{commit}")
	res, err := f.forcePush(t, "second", f.move(t, second, "light"))
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Moved, []string{"light"}) || f.refOn(t, second, "refs/tags/light") != f.tr.Git("rev-parse", "light") {
		t.Errorf("result = %+v", res)
	}
	res, err = f.forcePush(t, "second", TagMove{Name: "v1", Object: f.tr.Git("rev-parse", "v1")})
	mustOK(t, res.Output, err)
	if !slices.Equal(res.Pushed, []string{"v1"}) || f.refOn(t, second, "refs/tags/v1") != f.tr.Git("rev-parse", "v1") {
		t.Errorf("result = %+v", res)
	}
}

func TestPushRemotesFetchURLDiffersWithInsteadOf(t *testing.T) {
	f, second := tagPushFixture(t)
	row := func() PushRemote {
		list, err := f.r.PushRemotes(bg)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list {
			if p.Name == "second" {
				return p
			}
		}
		t.Fatal("no remote second")
		return PushRemote{}
	}
	f.tr.Git("config", "url."+f.bare+".insteadOf", second)
	if row().FetchURLDiffers {
		t.Error("insteadOf rewrites both sides the same way")
	}
	f.tr.Git("config", "--unset", "url."+f.bare+".insteadOf")
	f.tr.Git("config", "url."+f.bare+".pushInsteadOf", second)
	if !row().FetchURLDiffers {
		t.Error("pushInsteadOf rewrites the push side only")
	}
}

func TestTagPushAtomicRefusalSaysNoTagWasPushed(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light:refs/tags/v2")
	before := f.refsOn(t, second)
	_, err := f.tagPush(t, "second", "v1", "v2", "light")
	const want = "The remote second already has the tag v2 with a different value. g9t does not move a tag on a remote. No tag was pushed."
	if !isType[*RemoteTagExistsError](err) || err.Error() != want {
		t.Fatalf("error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagForcePushAtomicLeaseRefusalSaysNoTagWasPushed(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light:refs/tags/v2")
	mv := f.move(t, second, "v2")
	moves := []TagMove{{Name: "v1", Object: f.tr.Git("rev-parse", "v1")}, mv}
	state := stateOf(t, f, "second")
	f.tr.Git("push", "-q", "-f", "second", "v2^{commit}:refs/tags/v2")
	before := f.refsOn(t, second)
	_, err := f.r.TagForcePushAt(bg, "second", moves, state)
	const want = "The tag v2 on second changed after the read. Read the remote tags again. No tag was pushed."
	if !isType[*TagLeaseError](err) || err.Error() != want {
		t.Fatalf("error = %v", err)
	}
	if got := f.refsOn(t, second); !slices.Equal(got, before) {
		t.Errorf("the remote changed: %v", got)
	}
}

func TestTagPushSingleTagRefusalHasNoCountSentence(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "light:refs/tags/v2")
	_, err := f.tagPush(t, "second", "v2")
	if !isType[*RemoteTagExistsError](err) || strings.Contains(err.Error(), "No tag") {
		t.Fatalf("error = %v", err)
	}
}

func TestTagForcePushAtRefusesANameThatTheReadCannotVerify(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("tag", "a\u0085b", "v2^{commit}")
	mv := f.move(t, second, "a\u0085b")
	_, err := f.r.TagForcePushAt(bg, "second", []TagMove{mv}, "x")
	var bad *UnverifiableTagNameError
	if !errors.As(err, &bad) || bad.Name != "a\u0085b" {
		t.Errorf("error = %v", err)
	}
	if TrustedTagName("a\u0085b") || !TrustedTagName("v1") || TrustedTagName("a b") {
		t.Error("TrustedTagName gives a wrong answer")
	}
}
