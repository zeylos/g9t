package git

import "testing"

func TestAuthorIdent(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("config", "user.name", "Ada Lovelace")
	tr.Git("config", "user.email", "ada@example.invalid")
	name, email, err := r.AuthorIdent(bg)
	if err != nil || name != "Ada Lovelace" || email != "ada@example.invalid" {
		t.Errorf("got %q %q %v", name, email, err)
	}
}

func TestAuthorIdentWithoutIdentity(t *testing.T) {
	tr, r := newWriteRepo(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "EMAIL"} {
		t.Setenv(name, "")
	}
	tr.Git("config", "--unset", "user.name")
	tr.Git("config", "--unset", "user.email")
	tr.Git("config", "user.useConfigOnly", "true")
	name, email, err := r.AuthorIdent(bg)
	if err == nil {
		t.Fatalf("want an error, got %q %q", name, email)
	}
	t.Log(err)
}
