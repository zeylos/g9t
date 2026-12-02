package forge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

func TestGitLabLastHead(t *testing.T) {
	f, fr := newGL(t, "acme/tools/g9t")
	hr, ok := f.(forge.HeadReporter)
	if !ok {
		t.Fatal("the GitLab forge must implement HeadReporter")
	}
	if hr.LastHead() != "" {
		t.Error("LastHead before Threads must be empty")
	}
	fr.On(line(t, glMR+"/discussions?per_page=100 --paginate --output ndjson"), forgetest.Out(glFixture(t, "discussions.ndjson")))
	fr.On(line(t, glMR), forgetest.Out(glFixture(t, "mr.json")))
	if _, err := f.Threads(context.Background(), 133); err != nil {
		t.Fatal(err)
	}
	if hr.LastHead() == "" {
		t.Error("LastHead is empty after a load with threads")
	}
	fr2 := forgetest.NewFakeRunner(t)
	fr2.On(forgetest.Any(), forgetest.Out("[]"))
	g, err := forge.New(glRepo("acme/g9t"), fr2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Threads(context.Background(), 133); err != nil {
		t.Fatal(err)
	}
	if g.(forge.HeadReporter).LastHead() != "" {
		t.Error("LastHead must be empty when the MR was not read")
	}
}

func TestValidators(t *testing.T) {
	gh, _ := newGH(t)
	gl, _ := newGL(t, "acme/g9t")
	for name, f := range map[string]forge.Forge{"github": gh, "gitlab": gl} {
		v, ok := f.(forge.Validator)
		if !ok {
			t.Fatalf("%s: no Validator", name)
		}
		if err := v.Validate(forge.Review{HeadSHA: headSHA, Verdict: forge.VerdictApprove}); err != nil {
			t.Errorf("%s: a good review gives %v", name, err)
		}
		if err := v.Validate(forge.Review{}); err == nil {
			t.Errorf("%s: a review with no head must fail", name)
		}
	}
	err := gl.(forge.Validator).Validate(forge.Review{HeadSHA: headSHA, Body: "ok\n/merge"})
	if err == nil || !strings.Contains(err.Error(), `starts with "/"`) {
		t.Errorf("GitLab quick action: %v", err)
	}
}

func TestGitHubCheckDiscardsStdout(t *testing.T) {
	f, fr := newGH(t)
	fr.On(forgetest.Cmd("gh", "auth", "token"), forgetest.Out("gho_secret\n"))
	if err := f.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls := fr.Calls(); len(calls) != 1 || !calls[0].DiscardStdout {
		t.Errorf("calls = %+v; Check must set DiscardStdout", calls)
	}
}

func TestWriteGateRunsBeforeTheFirstWrite(t *testing.T) {
	stop := errors.New("held")
	t.Run("github", func(t *testing.T) {
		f, fr := newGH(t)
		fr.On(forgetest.Contains("gh", "pr", "view"), forgetest.Out(`{"headRefOid":"`+headSHA+`"}`))
		fr.On(forgetest.Contains("gh", "POST"), forgetest.Out(`{"html_url":"u"}`))
		ctx := forge.WithWriteGate(context.Background(), func(context.Context) error { return stop })
		_, err := f.Submit(ctx, 1, forge.Review{HeadSHA: headSHA, Verdict: forge.VerdictApprove})
		if !errors.Is(err, stop) {
			t.Fatalf("err = %v", err)
		}
		for _, c := range fr.Calls() {
			if c.Write {
				t.Errorf("a write ran after the gate refused: %v", c.Args)
			}
		}
	})
	t.Run("gitlab plain", func(t *testing.T) {
		f, fr := newGL(t, "acme/g9t")
		fr.On(forgetest.Any(), forgetest.Out("{}"))
		ctx := forge.WithWriteGate(context.Background(), func(context.Context) error { return stop })
		_, err := f.Submit(ctx, 1, forge.Review{HeadSHA: headSHA, Verdict: forge.VerdictApprove})
		if !errors.Is(err, stop) || len(fr.Calls()) != 0 {
			t.Fatalf("err = %v, calls = %d", err, len(fr.Calls()))
		}
	})
}
