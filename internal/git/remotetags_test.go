package git

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func (f *remoteFixture) remoteTags(t *testing.T, remote string) []RemoteTag {
	t.Helper()
	tags, _, err := f.r.RemoteTags(bg, remote)
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

func TestTagsHaveTheObjectHash(t *testing.T) {
	f, _ := tagPushFixture(t)
	tags, err := f.r.Tags(bg)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Tag{}
	for _, tag := range tags {
		byName[tag.Name] = tag
	}
	if got, want := byName["v1"].Object, f.tr.Git("rev-parse", "v1"); got != want || got == byName["v1"].Hash {
		t.Errorf("annotated: object = %q, hash = %q, want object %q", got, byName["v1"].Hash, want)
	}
	if got := byName["light"]; got.Object != got.Hash || got.Object != f.tr.Git("rev-parse", "light") {
		t.Errorf("lightweight: object = %q, hash = %q", got.Object, got.Hash)
	}
}

func TestRemoteTagsReadsLightweightAndAnnotatedTags(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1", "light")
	got := f.remoteTags(t, "second")
	want := []RemoteTag{
		{Name: "light", Object: f.tr.Git("rev-parse", "light"), Commit: f.tr.Git("rev-parse", "light")},
		{Name: "v1", Object: f.tr.Git("rev-parse", "v1"), Commit: f.tr.Git("rev-parse", "v1^{commit}")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestRemoteTagsOfARemoteWithoutTag(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "main")
	tags, skipped, err := f.r.RemoteTags(bg, "second")
	if err != nil || len(tags) != 0 || skipped != 0 {
		t.Errorf("tags = %v, skipped = %d, err = %v", tags, skipped, err)
	}
}

func TestRemoteTagsRefusesANameThatIsOnlyADirectory(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	dir := filepath.Join(t.TempDir(), "plain.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", dir)
	f.tr.Git("push", "-q", dir, "HEAD:refs/heads/main")
	f.tr.Git("--git-dir", dir, "tag", "x", f.tr.Git("rev-parse", "HEAD"))
	if _, err := f.tr.GitErr("ls-remote", "--tags", "--end-of-options", dir); err != nil {
		t.Fatalf("probe: git does not read the path: %v", err)
	}
	for _, name := range []string{dir, "plain.git", "-x", "a:b", "", "has space"} {
		tags, _, err := f.r.RemoteTags(bg, name)
		if err == nil || len(tags) != 0 {
			t.Errorf("remote %q: tags = %v, err = %v", name, tags, err)
		}
	}
	if _, _, err := f.r.RemoteTags(bg, dir); !isType[*RemoteNotFoundError](err) {
		t.Errorf("error = %v", err)
	}
}

func TestRemoteTagsRefusesARemoteWithoutURLOrWithAHelper(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("config", "remote.helper.vcs", "foo")
	f.tr.Git("config", "remote.helper.url", f.bare)
	f.tr.Git("config", "remote.pushonly.pushurl", f.bare)
	for name, check := range map[string]func(error) bool{
		"helper":   isType[*RemoteHelperError],
		"pushonly": isType[*RemoteNoURLError],
		"missing":  isType[*RemoteNotFoundError],
	} {
		if _, _, err := f.r.RemoteTags(bg, name); !check(err) {
			t.Errorf("remote %s: error = %v", name, err)
		}
	}
}

func TestRemoteTagsBrokenPath(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("config", "remote.second.url", filepath.Join(t.TempDir(), "gone.git"))
	tags, _, err := f.r.RemoteTags(bg, "second")
	var ge *Error
	if !errors.As(err, &ge) || len(tags) != 0 {
		t.Fatalf("tags = %v, err = %v", tags, err)
	}
	if ge.ExitCode != 128 || !strings.Contains(ge.Stderr, "does not appear to be a git repository") {
		t.Errorf("error = %+v", ge)
	}
}

// Probe: ls-remote reads the first fetch URL, not the push URL.
func TestRemoteTagsReadsTheFetchURL(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	f.tr.Git("config", "remote.second.pushurl", f.bare)
	if got := f.remoteTags(t, "second"); len(got) != 1 || got[0].Name != "v1" {
		t.Errorf("tags = %v", got)
	}
	f.tr.Git("config", "--unset", "remote.second.pushurl")
	f.tr.Git("config", "--add", "remote.second.url", f.bare)
	if got := f.remoteTags(t, "second"); len(got) != 1 {
		t.Errorf("two fetch URLs: tags = %v", got)
	}
}

func TestRemoteTagsAppliesInsteadOf(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	f.tr.Git("config", "remote.second.url", "http://example.invalid/x.git")
	f.tr.Git("config", "url."+second+".insteadOf", "http://example.invalid/x.git")
	if got := f.remoteTags(t, "second"); len(got) != 1 {
		t.Errorf("tags = %v", got)
	}
}

func TestRemoteTagsSkipsANameWithAC1Control(t *testing.T) {
	f, second := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	f.tr.Git("--git-dir", second, "update-ref", "refs/tags/a\u009bb", f.tr.Git("rev-parse", "v1^{commit}"))
	tags, skipped, err := f.r.RemoteTags(bg, "second")
	if err != nil || len(tags) != 1 || tags[0].Name != "v1" || skipped != 1 {
		t.Errorf("tags = %v, skipped = %d, err = %v", tags, skipped, err)
	}
}

func TestRemoteTagsSizeLimit(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1", "v2", "light")
	old := RemoteTagsLimit
	RemoteTagsLimit = 100
	t.Cleanup(func() { RemoteTagsLimit = old })
	tags, _, err := f.r.RemoteTags(bg, "second")
	if !errors.Is(err, ErrRemoteTagsTooLarge) || len(tags) != 0 {
		t.Errorf("tags = %v, err = %v", tags, err)
	}
	RemoteTagsLimit = 1 << 20
	if got := f.remoteTags(t, "second"); len(got) != 3 {
		t.Errorf("tags = %v", got)
	}
}

func TestRemoteTagsStoppedContext(t *testing.T) {
	f, _ := tagPushFixture(t)
	f.tr.Git("push", "-q", "second", "v1")
	ctx, cancel := context.WithCancel(bg)
	cancel()
	tags, _, err := f.r.RemoteTags(ctx, "second")
	if !errors.Is(err, context.Canceled) || len(tags) != 0 {
		t.Errorf("tags = %v, err = %v", tags, err)
	}
}

func TestParseRemoteTags(t *testing.T) {
	const a = "0123456789abcdef0123456789abcdef01234567"
	const b = "fedcba9876543210fedcba9876543210fedcba98"
	long := strings.Repeat("ab", 32)
	in := strings.Join([]string{
		a + "\trefs/tags/v1",
		b + "\trefs/tags/v1^{}",
		a + "\trefs/tags/light",
		long + "\trefs/tags/sha256",
		a + "\trefs/tags/esc\x1b[31m",
		a + "\trefs/tags/c1\u009b",
		a + "\trefs/tags/bad\xff",
		a + "\trefs/tags/a..b",
		a + "\trefs/tags/dup",
		b + "\trefs/tags/dup",
		b + "\trefs/tags/lonely^{}",
		a + "\trefs/heads/main",
		"short\trefs/tags/short",
		strings.ToUpper(a) + "\trefs/tags/upper",
		a + " refs/tags/space",
		a + "\trefs/tags/",
		a + "\trefs/tags/x\ty",
		"",
		"garbage",
	}, "\n") + "\n"
	got, skipped := parseRemoteTags([]byte(in))
	want := []RemoteTag{
		{Name: "v1", Object: a, Commit: b},
		{Name: "light", Object: a, Commit: a},
		{Name: "sha256", Object: long, Commit: long},
		{Name: "dup", Object: a, Commit: a},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if skipped != 13 {
		t.Errorf("skipped = %d", skipped)
	}
}
