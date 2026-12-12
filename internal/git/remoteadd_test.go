package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var newNameCases = []string{
	"origin", "upstream", "a/b", "a.lock", "a.lock/b", "a/b.lock", ".a", "a.", "a..b", "a@{b", "@", "@a", "a@",
	"-a", "a:b", "", "a\tb", "a b", " a", "a ", "a~b", "a^b", "a?b", "a*b", "a[b", "a\\b", "a//b", "/a", "a/",
	"a/.b", "a/b.", "a.b", "a.git", "é", "名前", "a-b_c", "a\x7fb", "a\x01b", "a\nb", "{a}", "a{b", "a@b",
	"@{", "a/@", "a.lock.b", "lock", ".lock", "a..", "..", ".", "a/./b", "a/../b", "foo/bar/baz", "ünï/çode", "a'b", "a\"b", "a$b", "a;b", "a|b",
}

func TestValidNewRemoteNameGit(t *testing.T) {
	for _, name := range newNameCases {
		_, r := newRepo(t)
		wantRef := exec.Command("git", "check-ref-format", "refs/remotes/"+name+"/test").Run() == nil
		want := wantRef && ValidRemoteName(name)
		if got := ValidNewRemoteName(name); got != want {
			t.Errorf("ValidNewRemoteName(%q) = %v, check-ref-format and ValidRemoteName say %v", name, got, want)
		}
		if !ValidNewRemoteName(name) {
			continue
		}
		if _, err := r.RemoteAdd(bg, name, "u"); err != nil {
			t.Errorf("git remote add refused the name %q: %v", name, err)
		}
	}
}

func TestValidNewRemoteNameRefusedByGit(t *testing.T) {
	tr, _ := newRepo(t)
	for _, name := range newNameCases {
		if ValidNewRemoteName(name) || name == "" {
			continue
		}
		if ValidRemoteName(name) && name != "" {
			if _, err := tr.GitErr("remote", "add", "--end-of-options", name, "u"); err == nil {
				t.Errorf("git remote add accepted the name %q", name)
			}
		}
	}
}

func TestProposeRemoteName(t *testing.T) {
	some := []string{"origin"}
	tests := []struct {
		url      string
		existing []string
		want     string
	}{
		{"https://host/owner/repo.git", nil, "origin"},
		{"anything", nil, "origin"},
		{"https://host/owner/repo.git", some, "owner"},
		{"https://host/owner/repo", some, "owner"},
		{"https://host/owner/repo/", some, "owner"},
		{"https://host/owner/repo.git/", some, "owner"},
		{"ssh://git@host:2222/owner/repo", some, "owner"},
		{"git@host:owner/repo.git", some, "owner"},
		{"host:owner/repo", some, "owner"},
		{"https://gitlab.example/group/sub/repo", some, "sub"},
		{"/srv/git/owner/repo.git", some, "owner"},
		{"file:///srv/git/owner/repo.git", some, "owner"},
		{"../owner/repo", some, "owner"},
		{"  https://host/Owner/repo  ", some, "Owner"},
		{"https://user:pass@host/owner/repo", some, "owner"},
		{"https://host/repo.git", some, ""},
		{"https://host", some, ""},
		{"https://user:secret@host", some, ""},
		{"git@host:repo", some, ""},
		{"repo.git", some, ""},
		{"/repo", some, ""},
		{"", some, ""},
		{"https://host/owner/.git", some, ""},
		{"https://host/origin/repo", some, ""},
		{"https://host/Origin/repo", some, ""},
		{"https://host/own er/repo", some, ""},
		{"https://host/a..b/repo", some, ""},
		{"https://host/-x/repo", some, ""},
		{"user:secret@owner/repo", some, ""},
		{"https://host/u@x/repo", some, ""},
		{"https://host/owner/repo", []string{"origin", "owner/fork"}, ""},
		{"https://host/gx/repo", []string{"origin", "gx/y"}, ""},
		{"https://host/origin/repo", []string{"origin/x"}, ""},
		{"https://host/o/r#tok=SECRET/x", some, "o"},
		{"https://host/api;token=SECRET/repo", some, ""},
		{"ext::helper/SECRET/repo", some, ""},
		{"https://user:p/SECRET/x@host", some, ""},
		{"https://host/owner/repo/?token=SECRET", some, "owner"},
		{"https://host/owner/repo?token=SECRET/x", some, "owner"},
		{"//host/repo", some, ""},
		{"//host/owner/repo", some, ""},
		{"https://host/ow\u200bner/repo", some, ""},
		{"https://host/%2e%2e/repo", some, ""},
		{"https://host/own%65r/repo", some, ""},
		{"host:8443/repo", some, ""},
		{"host:8443/x/repo", some, ""},
		{"https://host/123/repo", some, ""},
		{"https://host/own\x01er/repo", some, ""},
		{"https://host/Owner/repo", []string{"owner"}, ""},
		{"ext::sh -c x://h/SECTOKEN/r", some, ""},
		{"ext::ssh -o a://h/SECTOKEN/r", some, ""},
		{"fd::3,4://h/SECTOKEN/r", some, ""},
		{"https://host/ow\u0085ner/repo", some, ""},
		{"https://host/" + strings.Repeat("a", 64) + "/repo", some, strings.Repeat("a", 64)},
		{"https://host/" + strings.Repeat("a", 65) + "/repo", some, ""},
		{"https://host/own er/repo", some, ""},
		{"host:o x/SECTOKEN/r", some, ""},
	}
	for _, tt := range tests {
		if got := ProposeRemoteName(tt.url, tt.existing); got != tt.want {
			t.Errorf("ProposeRemoteName(%q, %v) = %q, want %q", tt.url, tt.existing, got, tt.want)
		}
	}
}

func TestRemoteAdd(t *testing.T) {
	tr, r := newRepo(t)
	if out, err := r.RemoteAdd(bg, "origin", "/some/path.git"); err != nil {
		t.Fatalf("add: %v %s", err, out)
	}
	if got := tr.Git("config", "remote.origin.url"); strings.TrimSpace(got) != "/some/path.git" {
		t.Errorf("url = %q", got)
	}
	if got := tr.Git("config", "remote.origin.fetch"); strings.TrimSpace(got) != "+refs/heads/*:refs/remotes/origin/*" {
		t.Errorf("fetch = %q", got)
	}
	if got := tr.Git("for-each-ref", "refs/remotes/"); got != "" {
		t.Errorf("remote refs after add: %q", got)
	}
}

func TestRemoteAddNoFetch(t *testing.T) {
	tr, r := newRepo(t)
	bare := t.TempDir()
	tr.Git("init", "-q", "--bare", bare)
	tr.Git("push", "-q", bare, "HEAD:refs/heads/main")
	if _, err := r.RemoteAdd(bg, "up", bare); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("for-each-ref", "refs/remotes/up/"); got != "" {
		t.Errorf("the add fetched: %q", got)
	}
}

func TestRemoteAddRefusals(t *testing.T) {
	tr, r := newRepo(t)
	tr.Git("remote", "add", "origin", "u")
	tr.Git("config", "remote.fetchonly.fetch", "+refs/heads/*:refs/remotes/fetchonly/*")

	var empty error = ErrEmptyRemoteURL
	if _, err := r.RemoteAdd(bg, "x", " \t"); !errors.Is(err, empty) {
		t.Errorf("empty url: %v", err)
	}
	if _, err := r.RemoteAdd(bg, "", ""); !errors.Is(err, empty) {
		t.Errorf("empty url comes first: %v", err)
	}
	var bad *NewRemoteNameError
	for _, name := range []string{"", "a b", "a..b", " x", "a:b", "-a"} {
		if _, err := r.RemoteAdd(bg, name, "u"); !errors.As(err, &bad) || bad.Name != name {
			t.Errorf("name %q: %v", name, err)
		}
	}
	for _, u := range []string{"u\nv", "u\tv", "u\x1b[31m", "u\x7f"} {
		if _, err := r.RemoteAdd(bg, "ctl", u); !errors.Is(err, ErrControlInRemoteURL) {
			t.Errorf("url %q: %v", u, err)
		}
	}
	if ErrControlInRemoteURL.Error() != "The URL has a control character." {
		t.Errorf("text: %s", ErrControlInRemoteURL)
	}
	var taken *RemoteNameTakenError
	for _, name := range []string{"origin", "fetchonly"} {
		if _, err := r.RemoteAdd(bg, name, "u"); !errors.As(err, &taken) || taken.Name != name {
			t.Errorf("name %q: %v", name, err)
		}
		if _, err := tr.GitErr("remote", "add", name, "u"); err == nil {
			t.Errorf("git accepts the taken name %q", name)
		}
	}
	if got := bad.Error(); got != `The remote name "-a" is not valid.` {
		t.Errorf("text: %s", got)
	}
	if got := taken.Error(); got != "The remote fetchonly already exists." {
		t.Errorf("text: %s", got)
	}
	if empty.Error() != "The URL is empty." {
		t.Errorf("text: %s", empty)
	}
}

func TestRemoteAddNameWithDotsAndCase(t *testing.T) {
	tr, r := newRepo(t)
	tr.Git("remote", "add", "a.b", "u")
	if _, err := r.RemoteAdd(bg, "a", "u"); err != nil {
		t.Errorf("a: %v", err)
	}
	if _, err := r.RemoteAdd(bg, "a.b", "u"); err == nil {
		t.Errorf("a.b: no error")
	}
	if _, err := r.RemoteAdd(bg, "A.B", "u"); err == nil {
		t.Errorf("A.B: no error")
	}
	if got := strings.Fields(tr.Git("remote")); strings.Join(got, " ") != "a a.b" {
		t.Errorf("remotes = %v", got)
	}
}

func TestRemoteAddDashURL(t *testing.T) {
	tr, r := newRepo(t)
	if _, err := r.RemoteAdd(bg, "w", "-weird-url"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(tr.Git("config", "remote.w.url")); got != "-weird-url" {
		t.Errorf("url = %q", got)
	}
	if _, err := r.RemoteAdd(bg, "pad", " u "); err != nil {
		t.Fatal(err)
	}
	got, _ := exec.Command("git", "-C", tr.Dir, "config", "-z", "remote.pad.url").Output()
	if string(got) != " u \x00" {
		t.Errorf("url = %q", got)
	}
}

func TestRemoteNameOverlapErrorText(t *testing.T) {
	err := &RemoteNameOverlapError{Name: "a/b", Other: "a"}
	if got := err.Error(); got != `The remote name "a/b" overlaps the remote a.` {
		t.Errorf("text: %s", got)
	}
}

func TestCheckNewRemoteName(t *testing.T) {
	var bad *NewRemoteNameError
	var taken *RemoteNameTakenError
	var overlap *RemoteNameOverlapError
	tests := []struct {
		name     string
		existing []string
		kind     string
	}{
		{"x", nil, ""},
		{"x", []string{"origin"}, ""},
		{"a b", nil, "bad"},
		{"origin", []string{"origin"}, "taken"},
		{"Origin", []string{"origin"}, "taken"},
		{"gx", []string{"gx/y"}, "overlap"},
		{"GX", []string{"gx/y"}, "overlap"},
		{"origin/x", []string{"origin"}, "overlap"},
		{"Origin/x", []string{"origin"}, "overlap"},
		{"gx", []string{"gxy"}, ""},
		{"a/b", []string{"a/c"}, ""},
		{"a.b", []string{"a"}, ""},
	}
	for _, tt := range tests {
		err := CheckNewRemoteName(tt.name, tt.existing)
		switch tt.kind {
		case "":
			if err != nil {
				t.Errorf("%q %v: %v", tt.name, tt.existing, err)
			}
		case "bad":
			if !errors.As(err, &bad) || bad.Name != tt.name {
				t.Errorf("%q %v: %v", tt.name, tt.existing, err)
			}
		case "taken":
			if !errors.As(err, &taken) || taken.Name != tt.name {
				t.Errorf("%q %v: %v", tt.name, tt.existing, err)
			}
		case "overlap":
			if !errors.As(err, &overlap) || overlap.Name != tt.name || overlap.Other != tt.existing[0] {
				t.Errorf("%q %v: %v", tt.name, tt.existing, err)
			}
		}
	}
}

func TestRemoteAddOverlap(t *testing.T) {
	tr, r := newRepo(t)
	tr.Git("remote", "add", "origin", "u")
	tr.Git("remote", "add", "gx/y", "u")
	var overlap *RemoteNameOverlapError
	for _, c := range []struct{ name, other string }{{"gx", "gx/y"}, {"origin/x", "origin"}} {
		if _, err := tr.GitErr("remote", "add", c.name, "u"); err == nil {
			t.Errorf("git accepts the name %q", c.name)
		}
		if _, err := r.RemoteAdd(bg, c.name, "u"); !errors.As(err, &overlap) || overlap.Other != c.other {
			t.Errorf("name %q: %v", c.name, err)
		}
	}
}

func TestRemoteAddLegacySources(t *testing.T) {
	tr, r := newRepo(t)
	cfg := filepath.Join(tr.Dir, ".git", "config")
	f, err := os.OpenFile(cfg, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("[remote.Old]\n\turl = x\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.MkdirAll(filepath.Join(tr.Dir, ".git", "remotes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tr.Dir, ".git", "remotes", "leg"), []byte("URL: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var taken *RemoteNameTakenError
	for _, name := range []string{"Old", "old", "leg", "Leg"} {
		if _, err := r.RemoteAdd(bg, name, "u"); !errors.As(err, &taken) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if _, err := tr.GitErr("remote", "add", "leg", "u"); err == nil {
		t.Errorf("git accepts the name leg")
	}
	if got := strings.TrimSpace(tr.Git("config", "--get-all", "remote.old.url")); got != "x" {
		t.Errorf("config changed: %q", got)
	}
}

func TestRemoteAddGlobalOnlyRemote(t *testing.T) {
	_, r := newRepo(t)
	cfg := filepath.Join(t.TempDir(), "global")
	if err := os.WriteFile(cfg, []byte("[remote \"glob\"]\n\turl = g\n[remote \"gp/x\"]\n\turl = g\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	var taken *RemoteNameTakenError
	if _, err := r.RemoteAdd(bg, "glob", "u"); !errors.As(err, &taken) {
		t.Errorf("glob: %v", err)
	}
	var overlap *RemoteNameOverlapError
	if _, err := r.RemoteAdd(bg, "gp", "u"); !errors.As(err, &overlap) {
		t.Errorf("gp: %v", err)
	}
}

var pairNames = []string{
	"a", "A", "a/b", "A/b", "a/b/c", "ab", "a.b", "a.b/c", "a-b", "b",
	"origin", "Origin", "origin/x", "o", "ab/c", "x.y", "x.y/z", "X.Y", "é", "É",
}

func TestRemoteNameCheckMatchesGit(t *testing.T) {
	folded, runs := 0, 0
	for _, first := range pairNames {
		if !ValidNewRemoteName(first) {
			continue
		}
		for _, second := range pairNames {
			if !ValidNewRemoteName(second) {
				continue
			}
			dir := t.TempDir()
			if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
				t.Fatalf("init: %v %s", err, out)
			}
			if out, err := exec.Command("git", "-C", dir, "remote", "add", first, "u").CombinedOutput(); err != nil {
				t.Fatalf("add %q: %v %s", first, err, out)
			}
			gitErr := exec.Command("git", "-C", dir, "remote", "add", second, "u").Run()
			ours := CheckNewRemoteName(second, []string{first})
			runs++
			switch {
			case ours == nil && gitErr != nil:
				t.Errorf("g9t accepts %q after %q, git refuses: %v", second, first, gitErr)
			case ours != nil && gitErr == nil:
				var taken *RemoteNameTakenError
				var overlap *RemoteNameOverlapError
				caseOnly := (errors.As(ours, &taken) && strings.EqualFold(first, second)) ||
					(errors.As(ours, &overlap) && (strings.EqualFold(first, second) || strings.EqualFold(overlap.Other, first)))
				if !caseOnly {
					t.Errorf("g9t refuses %q after %q (%v), git accepts", second, first, ours)
				}
				folded++
			}
		}
	}
	t.Logf("%d pairs, %d refused by g9t only (case rule)", runs, folded)
}

func TestRemoteAddC1Control(t *testing.T) {
	_, r := newRepo(t)
	if _, err := r.RemoteAdd(bg, "c1", "https://h/a\u0085b"); !errors.Is(err, ErrControlInRemoteURL) {
		t.Errorf("err = %v", err)
	}
}

func TestRemoteAddLegacyBranchesFile(t *testing.T) {
	tr, r := newRepo(t)
	dir := filepath.Join(tr.Dir, ".git", "branches")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "legb"), []byte("http://x/y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.GitErr("remote", "add", "legb", "u"); err == nil {
		t.Fatal("git accepts the name legb")
	}
	var taken *RemoteNameTakenError
	for _, name := range []string{"legb", "Legb"} {
		if _, err := r.RemoteAdd(bg, name, "u"); !errors.As(err, &taken) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if got := tr.Git("remote"); strings.TrimSpace(got) != "" {
		t.Errorf("remotes: %q", got)
	}
}

func TestRemoteAddLegacyInLinkedWorktree(t *testing.T) {
	tr, _ := newRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	tr.Git("worktree", "add", "-q", "-b", "wtb", wt)
	if err := os.MkdirAll(filepath.Join(tr.Dir, ".git", "remotes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tr.Dir, ".git", "remotes", "leg"), []byte("URL: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := open(t, wt)
	var taken *RemoteNameTakenError
	if _, err := r.RemoteAdd(bg, "leg", "u"); !errors.As(err, &taken) {
		t.Errorf("err = %v", err)
	}
}

func TestHideURL(t *testing.T) {
	tests := []struct{ text, url, want string }{
		{"x https://u:pw@h/r y", "https://u:pw@h/r", "x https://h/r y"},
		{"cut https://u:pw@h/rr", "https://u:pw@h/rrrr", "cut https://u@h/rr"},
		{"a b", "https://u:pw@h/r", "a b"},
		{"a b", "", "a b"},
		{"no user https://h/r", "https://h/r", "no user https://h/r"},
		{"ssh u:pw@h", "ssh://u:pw@h/r", "ssh u@h"},
	}
	for _, tt := range tests {
		if got := HideURL(tt.text, tt.url); got != tt.want {
			t.Errorf("HideURL(%q, %q) = %q, want %q", tt.text, tt.url, got, tt.want)
		}
	}
}

func checkNoSecret(t *testing.T, out string, err error, secrets ...string) {
	t.Helper()
	texts := []string{out}
	var ge *Error
	if err != nil {
		texts = append(texts, err.Error())
	}
	if errors.As(err, &ge) {
		texts = append(texts, ge.Stderr, strings.Join(ge.Args, " "))
	}
	for _, text := range texts {
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Errorf("secret %q in %q", s, text)
			}
		}
	}
}

func TestRemoteAddHidesPasswordLongURL(t *testing.T) {
	tr, r := newRepo(t)
	if err := os.WriteFile(filepath.Join(tr.Dir, ".git", "config.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	url := "https://user:SECPW@h.invalid/" + strings.Repeat("p", 5000)
	out, err := r.RemoteAdd(bg, "zeta", url)
	if err == nil {
		t.Fatal("no error")
	}
	checkNoSecret(t, out, err, "SECPW")
	var ge *Error
	if !errors.As(err, &ge) {
		t.Errorf("not an *Error: %T", err)
	}
}

func TestRemoteAddHidesPasswordInTrace(t *testing.T) {
	url := "https://u:pa'!tok3n@h.invalid/x.git"
	for _, v := range []string{"1", "2"} {
		for _, key := range []string{"GIT_TRACE", "GIT_TRACE2", "GIT_TRACE2_PERF"} {
			t.Run(key+"="+v, func(t *testing.T) {
				tr, r := newRepo(t)
				t.Setenv(key, v)
				out, err := r.RemoteAdd(bg, "zeta", url)
				checkNoSecret(t, out, err, "tok3n", "pa'")
				if err != nil {
					t.Fatal(err)
				}
				if got := strings.TrimSpace(tr.Git("config", "remote.zeta.url")); got != url {
					t.Errorf("url = %q", got)
				}
			})
		}
	}
}

func TestRemoteAddHidesEscapedPasswordInTrace2Event(t *testing.T) {
	for _, pw := range []string{`pa"ss`, `pa\ss`, `pa"s\s<&>`} {
		t.Run(pw, func(t *testing.T) {
			tr, r := newRepo(t)
			global := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(global, []byte("[trace2]\n\teventTarget = 2\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			if err := os.WriteFile(filepath.Join(tr.Dir, ".git", "config.lock"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := r.RemoteAdd(bg, "zeta", "https://u:"+pw+"TOK@h.invalid/x.git")
			if err == nil {
				t.Fatal("no error")
			}
			checkNoSecret(t, out, err, "TOK")
		})
	}
}

func TestHideURLEscapedForms(t *testing.T) {
	url := `https://u:pa"s\sTOK@h/x.git`
	for _, text := range []string{
		`{"argv":["remote","add","https://u:pa\"s\\sTOK@h/x.git"]}`,
		`{"a":"u:pa\"s\\sTOK@h"}`,
	} {
		if got := HideURL(text, url); strings.Contains(got, "TOK") {
			t.Errorf("HideURL(%q) = %q", text, got)
		}
	}
	html := `https://u:p<&>TOK@h/x.git`
	if got := HideURL(`"u:p\u003c\u0026\u003eTOK@h"`, html); strings.Contains(got, "TOK") {
		t.Errorf("HTML form: %q", got)
	}
	if got := HideURL(`"u:p<&>TOK@h"`, html); strings.Contains(got, "TOK") {
		t.Errorf("raw form: %q", got)
	}
}

func TestHideURLLocalPathWithSchemeSeparator(t *testing.T) {
	for _, url := range []string{"/srv/a://u:pw@h/r", "://u:pw@h/r"} {
		if got := HideURL("see u:pw@h", url); got != "see u:pw@h" {
			t.Errorf("HideURL(%q) = %q", url, got)
		}
	}
}

func TestDropTraceEnv(t *testing.T) {
	in := []string{"GIT_TRACE=1", "GIT_TRACE2=2", "GIT_TRACE2_EVENT=/x", "GIT_TRACE_PACKET=1", "GIT_TRACE_REDACT=0", "GIT_TRACEX=1", "GIT_DIR=/d", "MY_GIT_TRACE=1", "PATH=/bin"}
	want := []string{"GIT_DIR=/d", "MY_GIT_TRACE=1", "PATH=/bin"}
	if got := dropTraceEnv(in); !reflect.DeepEqual(got, want) {
		t.Errorf("dropTraceEnv = %v, want %v", got, want)
	}
}
