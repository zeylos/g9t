package forge

import (
	"errors"
	"strings"
	"testing"
)

func TestParseRemoteURL(t *testing.T) {
	good := []struct{ in, host, path string }{
		{"https://github.com/acme/widget", "github.com", "acme/widget"},
		{"https://github.com/acme/widget.git", "github.com", "acme/widget"},
		{"https://github.com/acme/widget/", "github.com", "acme/widget"},
		{"https://github.com/acme/widget.git/", "github.com", "acme/widget"},
		{"http://git.example.com/acme/widget.git", "git.example.com", "acme/widget"},
		{"https://user:pass@github.com/acme/widget.git", "github.com", "acme/widget"},
		{"https://oauth2:tok@gitlab.example.com:8443/group/sub/name.git", "gitlab.example.com:8443", "group/sub/name"},
		{"HTTPS://GitHub.COM/Acme/Widget", "github.com", "Acme/Widget"},
		{"git@github.com:acme/widget.git", "github.com", "acme/widget"},
		{"git@github.com:acme/widget", "github.com", "acme/widget"},
		{"git@GitLab.com:group/sub/deep/name.git", "gitlab.com", "group/sub/deep/name"},
		{"github.com:acme/widget.git", "github.com", "acme/widget"},
		{"ssh://git@github.com/acme/widget.git", "github.com", "acme/widget"},
		{"ssh://git@git.corp.example:2222/group/sub/name.git", "git.corp.example", "group/sub/name"},
		{"ssh://git@git.corp.example:2222/group/name/", "git.corp.example", "group/name"},
		{"git://github.com/acme/widget.git", "github.com", "acme/widget"},
		{"  https://github.com/acme/widget.git\n", "github.com", "acme/widget"},
		{"https://github.com/acme/my.repo.git", "github.com", "acme/my.repo"},
		{"https://GitLab.Example.com:8443/g/p", "gitlab.example.com:8443", "g/p"},
		{"http://git.example.com:8080/g/p", "git.example.com:8080", "g/p"},
		{"https://github.com:443/o/n", "github.com", "o/n"},
		{"http://git.example.com:80/o/n", "git.example.com", "o/n"},
		{"https://git.example.com:80/o/n", "git.example.com:80", "o/n"},
		{"git://git.example.com:9418/o/n", "git.example.com", "o/n"},
	}
	for _, c := range good {
		host, path, ok := ParseRemoteURL(c.in)
		if !ok || host != c.host || path != c.path {
			t.Errorf("ParseRemoteURL(%q) = %q, %q, %v; want %q, %q", c.in, host, path, ok, c.host, c.path)
		}
	}
	bad := []string{
		"", "   ", "/srv/git/repo.git", "./repo", "../repo", "repo", "C:\\work\\repo", "C:/work/repo",
		"file:///srv/git/acme/widget.git", "file://host/acme/widget",
		"https://github.com/acme widget", "https://github.com/acme/../widget",
		"https://github.com/../widget", "git@github.com:acme/../widget.git",
		"https://github.com/acme/widget?x=1", "https://github.com/acme/widget#frag",
		"https://[::1]/acme/widget", "ssh://git@[::1]:22/acme/widget", "git@[::1]:acme/widget",
		"https://github.com/widget", "https://github.com/", "https://github.com", "git@github.com:widget",
		"https://github.com//widget", "https://github.com/acme//widget", "https://github.com/acme/.git",
		"https:///acme/widget", "ftp://github.com/acme/widget", "https://github.com:badport/acme/widget",
		"https://exa mple.com/a/b", "https://a$b.com/a/b",
		"https://github.com/o/n%20x", "https://github.com/o/n%3Fx", "https://github.com/o%2Fn/x", "https://github.com/o/n%2e%2e",
		"https://github.com/{owner}/{repo}", "git@github.com:{owner}/{repo}", "https://github.com/o/n;x", "https://github.com/o/n&x=1",
		"git@github.com:-oProxyCommand=x/y", "https://github.com/o/n=x", "https://github.com/o/n@x",
		"https://github.com:0/o/n", "https://github.com:70000/o/n",
	}
	for _, in := range bad {
		if host, path, ok := ParseRemoteURL(in); ok {
			t.Errorf("ParseRemoteURL(%q) = %q, %q, true; want false", in, host, path)
		}
	}
}

func TestDetectUsesTheGivenKindAndTheHostOfTheURL(t *testing.T) {
	hosts := []string{"git.example.org", "git.corp.example", "github.corp.example", "github.com.evil.example", "mygitlab.com", "github.com", "gitlab.com", "acme.ghe.com"}
	for _, kind := range []Kind{GitHub, GitLab} {
		for _, host := range hosts {
			got, err := Detect("origin", "https://"+host+"/acme/widget.git", kind)
			want := Repo{Kind: kind, Host: host, Path: "acme/widget", Remote: "origin"}
			if err != nil || got != want {
				t.Errorf("%s on %s: got %+v, %v; want %+v", kind, host, got, err, want)
			}
		}
	}
}

func TestDetectSSHURLWithAPort(t *testing.T) {
	got, err := Detect("origin", "ssh://git@git.corp.example:2222/group/name.git", GitLab)
	want := Repo{Kind: GitLab, Host: "git.corp.example", Path: "group/name", Remote: "origin"}
	if err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestDetectGitLabPathWithSubgroups(t *testing.T) {
	got, err := Detect("origin", "git@git.example.org:group/sub/deep/name.git", GitLab)
	if err != nil || got.Path != "group/sub/deep/name" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestDetectGitHubPathRule(t *testing.T) {
	_, err := Detect("origin", "https://git.example.org/group/sub/name", GitHub)
	want := "The repository path group/sub/name is not a GitHub path (owner/name). If the remote is a GitLab, use :mr."
	var np *NotGitHubPathError
	if err == nil || err.Error() != want || !errors.As(err, &np) || !errors.Is(err, ErrNoForge) {
		t.Errorf("err = %v; want %q", err, want)
	}
}

func TestDetectUnreadableURLs(t *testing.T) {
	want := "g9t cannot read a host and a repository from the URL of the remote up."
	for _, kind := range []Kind{GitHub, GitLab} {
		for _, url := range []string{"", "/srv/git/repo.git", "file:///srv/git/a/b.git", "https://[::1]/a/b", "https://git.example.org/one"} {
			_, err := Detect("up", url, kind)
			var nf *NoForgeError
			if err == nil || err.Error() != want || !errors.As(err, &nf) || !errors.Is(err, ErrNoForge) {
				t.Errorf("%s %q: err = %v; want %q", kind, url, err, want)
			}
		}
	}
}

func TestNewUnknownKind(t *testing.T) {
	if _, err := New(Repo{Kind: "x"}, nil); err == nil {
		t.Error("New with an unknown kind must fail")
	}
}

func TestRepoHelpers(t *testing.T) {
	r := Repo{Kind: GitLab, Host: "gitlab.com", Path: "g/s/n"}
	if r.Slug() != "gitlab.com/g/s/n" || r.EscapedPath() != "g%2Fs%2Fn" || r.Ref(12) != "!12" {
		t.Errorf("helpers: %q %q %q", r.Slug(), r.EscapedPath(), r.Ref(12))
	}
	if (Repo{Kind: GitHub}).Ref(3) != "#3" || GitHub.Tool() != "gh" || GitLab.Tool() != "glab" {
		t.Error("kind helpers")
	}
}

func TestDetectPortGivesClearError(t *testing.T) {
	for _, kind := range []Kind{GitLab, GitHub} {
		_, err := Detect("origin", "https://gitlab.example.com:8443/g/p", kind)
		if err == nil || errors.Is(err, ErrNoForge) || !strings.Contains(err.Error(), "gitlab.example.com:8443") || !strings.Contains(err.Error(), "port") {
			t.Errorf("%s: err = %v", kind, err)
		}
	}
	if _, err := Detect("origin", "ssh://git@gitlab.example.com:2222/g/p", GitLab); err != nil {
		t.Errorf("ssh port: %v", err)
	}
}
