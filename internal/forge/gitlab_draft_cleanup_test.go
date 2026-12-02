package forge_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

// The user adds a draft note on the web page while the publish runs. cleanup must not delete a draft note that g9t did not create.
func TestGitLabCleanupKeepsForeignDraft(t *testing.T) {
	m := &pm{onPublish: func(m *pm) forgetest.Reply {
		m.set(append(m.get(), 900))
		return killed
	}}
	deleted := []int{}
	m.onDelete = func(id int) *forgetest.Reply {
		deleted = append(deleted, id)
		return nil
	}
	_, err := m.run(t, context.Background(), two())
	if err == nil {
		t.Fatal("err = nil")
	}
	if slices.Contains(deleted, 900) || !slices.Contains(m.get(), 900) {
		t.Errorf("cleanup deleted the draft note 900 of the user: deleted %v, left %v", deleted, m.get())
	}
}

// One draft is public and the user added one draft on the web page: the count of listed drafts equals the count of created drafts.
func TestGitLabPartialPublishWithForeignDraftIsUnknown(t *testing.T) {
	m := &pm{onPublish: func(m *pm) forgetest.Reply {
		m.set([]int{2, 900})
		return killed
	}}
	_, err := m.run(t, context.Background(), two())
	wantUnknown(t, err)
}

// A 504 from a proxy while GitLab still publishes: the drafts are still listed, so cleanup deletes them, but notes can already be public.
// The result is unknown because notes can already be public although no draft remains.
func TestGitLabGatewayTimeoutWhilePublishRuns(t *testing.T) {
	m := &pm{onPublish: func(m *pm) forgetest.Reply {
		return httpFail("504", "504 Gateway Time-out")
	}}
	_, err := m.run(t, context.Background(), two())
	wantUnknown(t, err)
}

// A cancel before the approval starts gives NotSentError. The text says "Canceled." and not "context canceled".
func TestPartialErrorNotSentText(t *testing.T) {
	for _, p := range []*forge.PartialError{
		{Published: true, Err: &forge.NotSentError{Err: context.Canceled}},
		{Approved: true, Err: &forge.NotSentError{Err: context.Canceled}},
	} {
		if s := p.Error(); strings.Contains(s, "context canceled") {
			t.Errorf("text = %q, want the Canceled. form", s)
		}
	}
}

// The publish works, then the cancel comes before the approval starts. The fake runner cannot cancel, so the reply carries the NotSentError of ExecRunner.
func TestGitLabCancelAfterPublishBeforeApprove(t *testing.T) {
	m := &pm{approveR: &forgetest.Reply{Err: &forge.NotSentError{Err: context.Canceled}}}
	_, err := m.run(t, context.Background(), approving())
	var p *forge.PartialError
	if !errors.As(err, &p) || !p.Published || p.Unsure {
		t.Fatalf("err = %T %v", err, err)
	}
	if errors.Is(err, forge.ErrUnknownResult) {
		t.Errorf("err = %v is unknown", err)
	}
}

// NotSentError must stay a definite failure through Classify and unknownIfUnsure in the GitHub path.
func TestGitHubNotSentIsDefinite(t *testing.T) {
	err := ghPost(t, forgetest.Reply{Err: &forge.NotSentError{Err: context.Canceled}}, context.Background())
	if errors.Is(err, forge.ErrUnknownResult) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %T %v", err, err)
	}
	if line, _ := forge.Describe(err); line != "Canceled." {
		t.Errorf("line = %q", line)
	}
}

// A 4xx answer stays definite and a 5xx answer stays unknown for each status near the limits.
func TestGitLabStatusLimits(t *testing.T) {
	for st, unknown := range map[string]bool{"399": true, "400": false, "429": false, "499": false, "500": true, "503": true} {
		err := ghPost(t, forgetest.FailWith(1, `{"message":"x"}`, "gh: x (HTTP "+st+")\n"), context.Background())
		if errors.Is(err, forge.ErrUnknownResult) != unknown {
			t.Errorf("HTTP %s: unknown = %v, want %v (%v)", st, !unknown, unknown, err)
		}
	}
}

// The unsure DraftsLeftError keeps the unknown class through errors.Is, and the definite one does not.
func TestGitLabDraftsLeftClass(t *testing.T) {
	sure := &forge.DraftsLeftError{Err: errors.New("glab: boom"), Left: 1}
	unsure := &forge.DraftsLeftError{Err: &forge.UnknownResultError{Err: context.Canceled}, Left: 1, Unsure: true}
	if errors.Is(sure, forge.ErrUnknownResult) || !errors.Is(unsure, forge.ErrUnknownResult) {
		t.Fatal("class is wrong")
	}
	if strings.Count(unsure.Error(), "Delete it in the merge request.") != 1 {
		t.Errorf("text = %q", unsure.Error())
	}
	if strings.Count(sure.Error(), "Delete it in the merge request.") != 1 {
		t.Errorf("text = %q", sure.Error())
	}
}

// A stop at the write gate is a definite failure on the two forges, and it keeps the cancel class.
func TestGitLabWriteGateStopIsNotSent(t *testing.T) {
	gate := func(context.Context) error { return context.Canceled }
	check := func(t *testing.T, err error, fr *forgetest.FakeRunner) {
		t.Helper()
		var notSent *forge.NotSentError
		if !errors.As(err, &notSent) || !errors.Is(err, context.Canceled) || errors.Is(err, forge.ErrUnknownResult) {
			t.Fatalf("err = %T %v", err, err)
		}
		for _, c := range fr.Calls() {
			if c.Write {
				t.Errorf("a write ran: %v", c.Args)
			}
		}
	}
	t.Run("github", func(t *testing.T) {
		f, fr := newGH(t)
		headIs(fr, ghHead)
		fr.On(forgetest.Cmd("gh", "api"), forgetest.Out(`{"html_url":"u"}`))
		_, err := f.Submit(forge.WithWriteGate(context.Background(), gate), 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead})
		check(t, err, fr)
	})
	t.Run("gitlab inline", func(t *testing.T) {
		f, fr := newGL(t, "acme/tools/g9t")
		(&pm{}).install(t, fr)
		_, err := f.Submit(forge.WithWriteGate(context.Background(), gate), 133, two())
		check(t, err, fr)
	})
}
