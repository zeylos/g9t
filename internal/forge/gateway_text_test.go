package forge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

func TestGatewayStatusTextNamesTheAnswer(t *testing.T) {
	t.Run("gitlab publish", func(t *testing.T) {
		m := &pm{onPublish: func(m *pm) forgetest.Reply { m.set(nil); return httpFail("502", "502 Bad Gateway") }}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
		want := "glab: 502 Bad Gateway (HTTP 502). The result is not known. Check the merge request on GitLab before you submit again."
		if err.Error() != want {
			t.Errorf("text = %q, want %q", err.Error(), want)
		}
	})
	t.Run("gitlab publish, all drafts stay and are deleted", func(t *testing.T) {
		m := &pm{onPublish: func(m *pm) forgetest.Reply { return httpFail("502", "502 Bad Gateway") }}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
		if len(m.get()) != 0 {
			t.Error("drafts stay")
		}
	})
	t.Run("gitlab approve", func(t *testing.T) {
		m := &pm{approveR: new(httpFail("503", "503 Service Unavailable"))}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA})
		wantUnknown(t, err)
		line, _ := forge.Describe(err)
		want := "glab: 503 Service Unavailable (HTTP 503). The result is not known. Check the review on the forge before you submit again."
		if line != want {
			t.Errorf("line = %q, want %q", line, want)
		}
	})
	t.Run("github", func(t *testing.T) {
		err := ghPost(t, forgetest.FailWith(1, `{"message":"Bad Gateway"}`, "gh: Bad Gateway (HTTP 502)\n"), context.Background())
		wantUnknown(t, err)
		if !strings.Contains(err.Error(), "Bad Gateway (HTTP 502)") {
			t.Errorf("text = %q", err.Error())
		}
	})
	t.Run("a 4xx stays definite", func(t *testing.T) {
		m := &pm{onPublish: func(*pm) forgetest.Reply { return httpFail("400", "400 Bad Request") }}
		_, err := m.run(t, context.Background(), two())
		wantNotUnknown(t, err)
	})
}

func TestGitLabPartialPublishWithCleanDeletes(t *testing.T) {
	m := &pm{onPublish: func(m *pm) forgetest.Reply {
		m.set([]int{2})
		return killed
	}}
	_, err := m.run(t, context.Background(), two())
	wantUnknown(t, err)
	var left *forge.DraftsLeftError
	if !errors.As(err, &left) || !left.Unsure || left.Left != 0 {
		t.Fatalf("err = %T %v", err, err)
	}
	if len(m.get()) != 0 {
		t.Error("drafts stay")
	}
}

func TestDraftsLeftUnsureNamesTheDrafts(t *testing.T) {
	m := &pm{
		onPublish: func(m *pm) forgetest.Reply { return killed },
		onList: func(k int) *forgetest.Reply {
			if k >= 3 {
				return &killed
			}
			return nil
		},
		onDelete: func(id int) *forgetest.Reply {
			if id == 1 {
				return &killed
			}
			return nil
		},
	}
	_, err := m.run(t, context.Background(), two())
	var left *forge.DraftsLeftError
	if !errors.As(err, &left) || !left.Unsure || left.Left != 1 {
		t.Fatalf("err = %T %v", err, err)
	}
	for _, want := range []string{"The result is not known.", "1 draft note stays on GitLab."} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("text = %q, want %q", err.Error(), want)
		}
	}
}

func TestPartialTextsWhenUnsure(t *testing.T) {
	t.Run("approval after a publish", func(t *testing.T) {
		m := &pm{approveR: new(httpFail("504", "504 Gateway Timeout"))}
		_, err := m.run(t, context.Background(), approving())
		want := "The comments are published. The result of the approval is not known: glab: 504 Gateway Timeout (HTTP 504). Check the merge request on GitLab. Then approve on the web page or press <C-s>p again."
		var p *forge.PartialError
		if !errors.As(err, &p) || !p.Unsure || err.Error() != want {
			t.Errorf("err = %T %v", err, err)
		}
	})
	t.Run("text after an approval", func(t *testing.T) {
		m := &pm{noteR: new(httpFail("500", "500 Server Error"))}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictApprove, Body: "LGTM", HeadSHA: headSHA})
		want := "The merge request is approved. The result of the text is not known: glab: 500 Server Error (HTTP 500). Check the merge request on GitLab before you post the text again."
		var p *forge.PartialError
		if !errors.As(err, &p) || !p.Unsure || !p.Approved || err.Error() != want {
			t.Errorf("err = %T %v", err, err)
		}
	})
	t.Run("a 4xx is not unsure", func(t *testing.T) {
		m := &pm{noteR: new(httpFail("403", "403 Forbidden"))}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictApprove, Body: "LGTM", HeadSHA: headSHA})
		var p *forge.PartialError
		if !errors.As(err, &p) || p.Unsure {
			t.Errorf("err = %T %v", err, err)
		}
	})
}

func TestCancelBeforeStartIsNotSent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := forge.ExecRunner{}.Run(ctx, forge.Request{Tool: "gh", Write: true})
	var notSent *forge.NotSentError
	if !errors.As(err, &notSent) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %T %v", err, err)
	}
	if line, _ := forge.Describe(err); line != "Canceled." {
		t.Errorf("line = %q", line)
	}
	m := &pm{}
	_, err = m.run(t, ctx, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA})
	if !errors.As(err, &notSent) {
		t.Fatalf("err = %T %v, want the write gate to stop the submit", err, err)
	}
	if line, _ := forge.Describe(err); line != "Canceled." || errors.Is(err, forge.ErrUnknownResult) {
		t.Errorf("err = %v", err)
	}
}
