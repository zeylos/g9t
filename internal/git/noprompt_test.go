package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// askpassRemote has a URL that a fake remote helper serves. The helper asks git for a login, as git-remote-http does, and writes the answer to the out file.
// The askpass program of the user writes the marker file.
func askpassRemote(t *testing.T) (f *remoteFixture, marker, out string) {
	t.Helper()
	dir := t.TempDir()
	marker, out = filepath.Join(dir, "marker"), filepath.Join(dir, "out")
	ask := filepath.Join(dir, "ask.sh")
	if err := os.WriteFile(ask, []byte("#!/bin/sh\necho asked >> "+marker+"\necho u\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	helper := "#!/bin/sh\nprintf 'protocol=fake\\nhost=h\\n\\n' | git credential fill > " + out + " 2>&1\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "git-remote-fake"), []byte(helper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_ASKPASS", ask)
	t.Setenv("SSH_ASKPASS", ask)
	f = newRemoteFixture(t)
	f.tr.Git("remote", "add", "web", "fake://h/x")
	f.tr.Git("config", "core.askPass", ask)
	return f, marker, out
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestRemoteTagsAsksThroughTheAskpassProgramByDefault(t *testing.T) {
	f, marker, _ := askpassRemote(t)
	if _, _, err := f.r.RemoteTags(bg, "web"); err == nil {
		t.Fatal("no error")
	}
	if !fileExists(marker) {
		t.Error("the askpass program did not run")
	}
}

func TestRemoteTagsWithoutPromptsNeverRunsAnAskpassProgram(t *testing.T) {
	f, marker, _ := askpassRemote(t)
	if _, _, err := f.r.RemoteTags(WithoutPrompts(bg), "web"); err == nil {
		t.Fatal("no error")
	}
	if fileExists(marker) {
		t.Error("the askpass program ran")
	}
}

func TestRemoteTagsWithoutPromptsStillUsesACredentialHelper(t *testing.T) {
	f, marker, out := askpassRemote(t)
	f.tr.Git("config", "credential.helper", `!f() { test "$1" = get && printf 'username=u\npassword=p\n'; }; f`)
	_, _, _ = f.r.RemoteTags(WithoutPrompts(bg), "web")
	if b, _ := os.ReadFile(out); !strings.Contains(string(b), "username=u") || !strings.Contains(string(b), "password=p") {
		t.Errorf("the helper login did not reach the remote helper: %q", b)
	}
	if fileExists(marker) {
		t.Error("the askpass program ran")
	}
}
