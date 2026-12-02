package forge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

func TestGitLabCheckHintForAHostOfTheOtherKind(t *testing.T) {
	const hint = "If the remote is a GitHub, use :pr."
	html := "<!DOCTYPE html><html><body>Not a GitLab</body></html>"
	cases := []struct {
		name  string
		reply forgetest.Reply
		first string
		hint  bool
		login bool
	}{
		{"404", forgetest.FailWith(1, `{"message":"404 Not Found"}`, "glab: 404 Not Found (HTTP 404)\n"), "glab: 404 Not Found (HTTP 404)", true, false},
		{"html answer with exit 0", forgetest.Out(html), "glab output is not valid JSON (not JSON): " + html, true, false},
		{"html answer with a failure", forgetest.FailWith(1, html, "glab: request failed\n"), "glab: request failed", true, false},
		{"401", forgetest.FailWith(1, `{"message":"401 Unauthorized"}`, "glab: 401 Unauthorized (HTTP 401)\n"), "glab has no login for git.example.com. Run: glab auth login --hostname git.example.com", true, true},
		{"403 with a JSON body", forgetest.FailWith(1, `{"error":"insufficient_scope","error_description":"The request requires higher privileges."}`, "glab: insufficient_scope (HTTP 403)\n"), "glab: insufficient_scope (HTTP 403): The request requires higher privileges.", false, false},
		{"429 with a body that is not JSON", forgetest.FailWith(1, "Retry later", "glab: Retry later (HTTP 429)\n"), "glab: Retry later (HTTP 429)", false, false},
		{"400", forgetest.FailWith(1, `{"message":"400 Bad request"}`, "glab: 400 Bad request (HTTP 400)\n"), "glab: 400 Bad request (HTTP 400)", false, false},
		{"502", forgetest.FailWith(1, `{"message":"Bad Gateway"}`, "glab: Bad Gateway (HTTP 502)\n"), "glab: Bad Gateway (HTTP 502)", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, fr := newGL(t, "g/p")
			fr.On(forgetest.Contains("glab", " user"), c.reply)
			err := f.Check(context.Background())
			if err == nil {
				t.Fatal("no error")
			}
			if errors.Is(err, forge.ErrNoLogin) != c.login {
				t.Errorf("no-login match = %v", !c.login)
			}
			var wrong *forge.WrongKindError
			if want := c.hint && !c.login; errors.As(err, &wrong) != want {
				t.Errorf("wrong-kind match = %v, want %v", !want, want)
			}
			line, full := forge.Describe(err)
			if line != c.first {
				t.Errorf("line %q, want %q", line, c.first)
			}
			if got := strings.HasSuffix(full, "\n\n"+hint); got != c.hint {
				t.Errorf("hint at the end = %v, want %v:\n%s", got, c.hint, full)
			}
			if n := len(fr.Calls()); n != 1 {
				t.Errorf("%d tool calls, want 1", n)
			}
		})
	}
}

func TestGitLabCheckAcceptsAJSONAnswer(t *testing.T) {
	f, fr := newGL(t, "g/p")
	fr.On(forgetest.Contains("glab", " user"), forgetest.Out(`{"username":"me"}`))
	if err := f.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
}
