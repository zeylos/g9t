package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/testutil"
)

func tagRefs(tr *testutil.Repo) string {
	return tr.Git("for-each-ref", "--format=%(refname) %(objecttype) %(objectname)", "refs/tags")
}

func headOf(tr *testutil.Repo) string { return tr.Git("rev-parse", "HEAD") }

func TestTagCreateLightweight(t *testing.T) {
	tr, r := newWriteRepo(t)
	head := headOf(tr)
	if _, err := r.TagCreate(bg, "v1", head, ""); err != nil {
		t.Fatal(err)
	}
	if got, want := tagRefs(tr), "refs/tags/v1 commit "+head; got != want {
		t.Errorf("tags %q, want %q", got, want)
	}
}

func TestTagCreateBlankMessageIsLightweight(t *testing.T) {
	tr, r := newWriteRepo(t)
	head := headOf(tr)
	for i, msg := range []string{" ", "\n", " \n\t\n  "} {
		name := "v" + string(rune('a'+i))
		if _, err := r.TagCreate(bg, name, head, msg); err != nil {
			t.Fatal(err)
		}
		if got := tr.Git("cat-file", "-t", "refs/tags/"+name); got != "commit" {
			t.Errorf("message %q: type %s, want commit", msg, got)
		}
	}
}

func TestTagCreateAnnotatedKeepsTheMessage(t *testing.T) {
	tr, r := newWriteRepo(t)
	head := headOf(tr)
	msg := "Release one\n\n# not a comment\nsecond line\n  indented"
	if _, err := r.TagCreate(bg, "v1", head, msg); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("cat-file", "-t", "refs/tags/v1"); got != "tag" {
		t.Fatalf("type %s, want tag", got)
	}
	if got := tr.Git("tag", "-l", "--format=%(contents)", "v1"); got != msg {
		t.Errorf("message %q, want %q", got, msg)
	}
	if got := tr.Git("rev-parse", "v1^{commit}"); got != head {
		t.Errorf("tag points at %s, want %s", got, head)
	}
}

func TestTagCreateRefusals(t *testing.T) {
	tr, r := newWriteRepo(t)
	head := headOf(tr)
	tr.Git("tag", "taken")
	before := tagRefs(tr)
	for _, c := range []struct {
		name string
		want func(error) bool
	}{
		{"", func(err error) bool { return errors.Is(err, ErrEmptyTagName) }},
		{"  ", func(err error) bool { return errors.Is(err, ErrEmptyTagName) }},
		{"-x", isNameError},
		{"--end-of-options", isNameError},
		{"a b", isNameError},
		{"a..b", isNameError},
		{"a:b", isNameError},
		{"x.lock", isNameError},
		{"x/", isNameError},
		{"HEAD", isNameError},
		{"a\nb", isNameError},
		{"taken", func(err error) bool {
			var e *TagExistsError
			return errors.As(err, &e) && e.Name == "taken"
		}},
	} {
		if _, err := r.TagCreate(bg, c.name, head, ""); err == nil || !c.want(err) {
			t.Errorf("name %q: error %v", c.name, err)
		}
		if _, err := r.TagCreate(bg, c.name, head, "msg"); err == nil || !c.want(err) {
			t.Errorf("name %q with a message: error %v", c.name, err)
		}
	}
	if got := tagRefs(tr); got != before {
		t.Errorf("tags changed:\n%s\nwant\n%s", got, before)
	}
}

func isNameError(err error) bool {
	var e *TagNameError
	return errors.As(err, &e)
}

func TestTagCreateDoesNotMoveATag(t *testing.T) {
	tr, r := newWriteRepo(t)
	old := headOf(tr)
	tr.Git("tag", "-a", "-m", "old", "v1")
	tr.Write("b.txt", "b\n")
	head := tr.Commit("b")
	before := tagRefs(tr)
	for _, msg := range []string{"", "new"} {
		_, err := r.TagCreate(bg, "v1", head, msg)
		var e *TagExistsError
		if !errors.As(err, &e) {
			t.Errorf("message %q: error %v", msg, err)
		}
	}
	if got := tagRefs(tr); got != before || tr.Git("rev-parse", "v1^{commit}") != old {
		t.Errorf("the tag moved:\n%s", got)
	}
}

func TestTagCreateRefusesWhenHeadMoved(t *testing.T) {
	tr, r := newWriteRepo(t)
	old := headOf(tr)
	tr.Write("b.txt", "b\n")
	tr.Commit("b")
	before := tagRefs(tr)
	for _, msg := range []string{"", "text"} {
		if _, err := r.TagCreate(bg, "v1", old, msg); !errors.Is(err, ErrHeadChanged) {
			t.Errorf("message %q: error %v", msg, err)
		}
	}
	tr.Git("checkout", "-q", "--detach", "HEAD~1")
	if _, err := r.TagCreate(bg, "v1", headOf(tr)+"0", ""); !errors.Is(err, ErrHeadChanged) {
		t.Errorf("a hash that is not HEAD: error %v", err)
	}
	if got := tagRefs(tr); got != before {
		t.Errorf("tags changed: %s", got)
	}
}

func TestTagCreateOnDetachedHead(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("checkout", "-q", "--detach")
	head := headOf(tr)
	if _, err := r.TagCreate(bg, "v1", head, ""); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("rev-parse", "v1"); got != head {
		t.Errorf("tag at %s, want %s", got, head)
	}
}

func TestTagCreateWithNoCommit(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	r := open(t, tr.Dir)
	if _, err := r.TagCreate(bg, "v1", "", ""); !errors.Is(err, ErrNoHeadCommit) {
		t.Errorf("error %v", err)
	}
	if _, err := r.TagCreate(bg, "v1", strings.Repeat("a", 40), ""); !errors.Is(err, ErrNoHeadCommit) {
		t.Errorf("error %v", err)
	}
}

func TestTagCreateAllowsABranchName(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("branch", "feature")
	head := headOf(tr)
	if _, err := r.TagCreate(bg, "feature", head, ""); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("rev-parse", "refs/tags/feature"); got != head {
		t.Errorf("tag at %s", got)
	}
}

func TestTagCreateNameWithASlash(t *testing.T) {
	tr, r := newWriteRepo(t)
	head := headOf(tr)
	if _, err := r.TagCreate(bg, "rel/1.0", head, ""); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("rev-parse", "refs/tags/rel/1.0"); got != head {
		t.Errorf("tag at %s", got)
	}
}

func TestTagCreateNameThatClashesWithATagDirectoryFails(t *testing.T) {
	tr, r := newWriteRepo(t)
	head := headOf(tr)
	tr.Git("tag", "a")
	tr.Git("tag", "c/d")
	before := tagRefs(tr)
	for _, name := range []string{"a/b", "c"} {
		for _, msg := range []string{"", "text"} {
			out, err := r.TagCreate(bg, name, head, msg)
			var ge *Error
			if !errors.As(err, &ge) {
				t.Errorf("name %q message %q: error %v, output %q", name, msg, err, out)
			}
		}
	}
	if got := tagRefs(tr); got != before {
		t.Errorf("tags changed: %s", got)
	}
}

func TestTagCreateNeverStartsAnEditor(t *testing.T) {
	tr, r := newWriteRepo(t)
	head := headOf(tr)
	marker := filepath.Join(t.TempDir(), "editor-ran")
	editor := filepath.Join(t.TempDir(), "editor")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\n: > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tr.Git("config", "core.editor", editor)
	t.Setenv("GIT_EDITOR", editor)
	if _, err := r.TagCreate(bg, "light", head, ""); err != nil {
		t.Fatalf("lightweight: %v", err)
	}
	if got := tr.Git("cat-file", "-t", "refs/tags/light"); got != "commit" {
		t.Errorf("lightweight tag has type %s", got)
	}
	if _, err := r.TagCreate(bg, "note", head, "text"); err != nil {
		t.Fatalf("annotated: %v", err)
	}
	if got := tr.Git("tag", "-l", "--format=%(contents)", "note"); got != "text" {
		t.Errorf("message %q", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("git started the editor")
	}
}

// tagGpgHome makes a temporary GNUPGHOME, so that no real keyring or agent is used.
func tagGpgHome(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	home := t.TempDir()
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GNUPGHOME", home)
	t.Cleanup(func() { _ = exec.Command("gpgconf", "--kill", "gpg-agent").Run() })
}

func tagGpgKey(t *testing.T, passphrase string) string {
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

func tagSigningRepo(t *testing.T, passphrase string) (*testutil.Repo, *Repo) {
	t.Helper()
	tagGpgHome(t)
	key := tagGpgKey(t, passphrase)
	tr, r := newWriteRepo(t)
	tr.Git("config", "user.signingkey", key)
	tr.Git("config", "tag.gpgSign", "true")
	return tr, r
}

func TestTagCreateSignsWithAKeyWithoutPassphrase(t *testing.T) {
	tr, r := tagSigningRepo(t, "")
	if _, err := r.TagCreate(bg, "v1", headOf(tr), "signed text"); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("cat-file", "tag", "refs/tags/v1"); !strings.Contains(got, "BEGIN PGP SIGNATURE") || !strings.Contains(got, "signed text") {
		t.Errorf("the tag is not signed:\n%s", got)
	}
	if _, err := tr.GitErr("tag", "-v", "v1"); err != nil {
		t.Errorf("git tag -v: %v", err)
	}
}

func TestTagCreateSigningWithAnEmptyMessageRefuses(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("config", "tag.gpgSign", "true")
	before := tagRefs(tr)
	for _, msg := range []string{"", " \n\t"} {
		_, err := r.TagCreate(bg, "v1", headOf(tr), msg)
		if !errors.Is(err, ErrTagSignNeedsMessage) {
			t.Errorf("message %q: error %v", msg, err)
		}
	}
	if err := ErrTagSignNeedsMessage.Error(); err != "tag.gpgSign is set: a signed tag needs a message." {
		t.Errorf("text %q", err)
	}
	if got := tagRefs(tr); got != before {
		t.Errorf("tags changed: %s", got)
	}
}

func TestTagCreateSigningOffMakesNoSignature(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("config", "tag.gpgSign", "false")
	tr.Git("config", "gpg.program", "false")
	head := headOf(tr)
	for name, msg := range map[string]string{"light": "", "note": "text"} {
		if _, err := r.TagCreate(bg, name, head, msg); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if got := tr.Git("cat-file", "-p", "refs/tags/note"); strings.Contains(got, "BEGIN") {
		t.Errorf("signed:\n%s", got)
	}
}

// A key with a passphrase that gpg-agent does not hold fails at once. The child has no GPG_TTY, so pinentry cannot draw on the terminal.
func TestTagCreateKeyWithAPassphraseFailsFast(t *testing.T) {
	tr, r := tagSigningRepo(t, "secret")
	seen := filepath.Join(t.TempDir(), "gpg-tty")
	wrapper := filepath.Join(t.TempDir(), "gpg-wrapper")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nprintf %s \"$GPG_TTY\" > "+seen+"\nexec gpg \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tr.Git("config", "gpg.program", wrapper)
	t.Setenv("GPG_TTY", "/dev/null")
	before := tagRefs(tr)
	start := time.Now()
	_, err := r.TagCreate(bg, "v1", headOf(tr), "text")
	var se *TagSignError
	if !errors.As(err, &se) {
		t.Fatalf("error = %v", err)
	}
	if want := "The tag signature failed. Unlock the key in gpg-agent or ssh-agent, then try again."; err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	if time.Since(start) > 20*time.Second {
		t.Errorf("the failure took %v", time.Since(start))
	}
	if b, rerr := os.ReadFile(seen); rerr != nil || len(b) != 0 {
		t.Errorf("GPG_TTY seen by gpg = %q, %v", b, rerr)
	}
	if got := tagRefs(tr); got != before {
		t.Errorf("tags changed: %s", got)
	}
}

func tagSSHRepo(t *testing.T, passphrase string) (*testutil.Repo, *Repo) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is not installed")
	}
	for _, name := range []string{"SSH_AUTH_SOCK", "DISPLAY", "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", passphrase, "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v: %s", err, out)
	}
	tr, r := newWriteRepo(t)
	tr.Git("config", "gpg.format", "ssh")
	tr.Git("config", "user.signingkey", key+".pub")
	tr.Git("config", "tag.gpgSign", "true")
	return tr, r
}

func TestTagCreateSignsWithAnSSHKey(t *testing.T) {
	tr, r := tagSSHRepo(t, "")
	if _, err := r.TagCreate(bg, "v1", headOf(tr), "ssh text"); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("cat-file", "tag", "refs/tags/v1"); !strings.Contains(got, "BEGIN SSH SIGNATURE") {
		t.Errorf("the tag is not signed:\n%s", got)
	}
}

func TestTagCreateSSHKeyWithAPassphraseFailsFast(t *testing.T) {
	tr, r := tagSSHRepo(t, "secret")
	before := tagRefs(tr)
	_, err := r.TagCreate(bg, "v1", headOf(tr), "text")
	var se *TagSignError
	if !errors.As(err, &se) {
		t.Fatalf("error = %v", err)
	}
	if got := tagRefs(tr); got != before {
		t.Errorf("tags changed: %s", got)
	}
}

func TestTagCreateForceSignAnnotatedSignsATagWithAMessage(t *testing.T) {
	tagGpgHome(t)
	key := tagGpgKey(t, "")
	tr, r := newWriteRepo(t)
	tr.Git("config", "user.signingkey", key)
	tr.Git("config", "tag.forceSignAnnotated", "true")
	head := headOf(tr)
	if _, err := r.TagCreate(bg, "note", head, "text"); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("cat-file", "tag", "refs/tags/note"); !strings.Contains(got, "BEGIN PGP SIGNATURE") {
		t.Errorf("the tag is not signed:\n%s", got)
	}
	if _, err := r.TagCreate(bg, "light", head, ""); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("cat-file", "-t", "refs/tags/light"); got != "commit" {
		t.Errorf("an empty message gave type %s, want commit", got)
	}
}

func TestTagCreateForceSignAnnotatedWithAFailingSignatureMakesNoTag(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("config", "tag.forceSignAnnotated", "true")
	tr.Git("config", "gpg.program", "false")
	head := headOf(tr)
	before := tagRefs(tr)
	_, err := r.TagCreate(bg, "note", head, "text")
	var se *TagSignError
	if !errors.As(err, &se) {
		t.Fatalf("error = %v", err)
	}
	if got := tagRefs(tr); got != before {
		t.Errorf("tags changed: %s", got)
	}
	if _, err := r.TagCreate(bg, "light", head, ""); err != nil {
		t.Errorf("lightweight: %v", err)
	}
}
