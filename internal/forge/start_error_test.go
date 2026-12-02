package forge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

func wantStartFailure(t *testing.T, err error) {
	t.Helper()
	var start *forge.StartError
	if !errors.As(err, &start) {
		t.Fatalf("err = %T %v, want a start error", err, err)
	}
	if errors.Is(err, forge.ErrUnknownResult) {
		t.Fatalf("err = %v: a tool that did not start sent nothing", err)
	}
}

func TestStartErrorText(t *testing.T) {
	err := &forge.StartError{Tool: "gh", Err: errors.New("permission denied")}
	if got := err.Error(); got != "gh did not start: permission denied" {
		t.Errorf("Error() = %q", got)
	}
	line, full := forge.Describe(err)
	if line != "gh did not start: permission denied" || full != line {
		t.Errorf("Describe = %q, %q", line, full)
	}
	line, _ = forge.Describe(&forge.UnknownResultError{Err: errors.New("x")})
	if strings.Contains(line, "did not start") {
		t.Errorf("unknown result line = %q", line)
	}
}

func TestGitHubSubmitStartFailure(t *testing.T) {
	f, fr := newGH(t)
	headIs(fr, ghHead)
	fr.On(forgetest.Cmd("gh", "api"), forgetest.Reply{Err: &forge.StartError{Tool: "gh", Err: errors.New("permission denied")}})
	_, err := f.Submit(context.Background(), 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead})
	wantStartFailure(t, err)
	if line, _ := forge.Describe(err); line != "gh did not start: permission denied" {
		t.Errorf("line = %q", line)
	}
}

func TestGitLabSubmitStartFailure(t *testing.T) {
	two := []forge.InlineComment{added("a.go", "first", 12), added("b.go", "second", 7)}
	t.Run("second draft note: the first draft is deleted", func(t *testing.T) {
		o := &submitOpts{noStart: "draft"}
		_, err, _ := submit(t, o, forge.Review{HeadSHA: headSHA, Comments: two})
		wantStartFailure(t, err)
		if len(o.serverDrafts()) != 0 {
			t.Errorf("drafts stay: %v", o.serverDrafts())
		}
	})
	t.Run("publish: the drafts are deleted", func(t *testing.T) {
		o := &submitOpts{noStart: "publish"}
		_, err, _ := submit(t, o, forge.Review{HeadSHA: headSHA, Comments: two})
		wantStartFailure(t, err)
		var left *forge.DraftsLeftError
		if errors.As(err, &left) {
			t.Errorf("err = %v: all drafts were deleted", err)
		}
		if len(o.serverDrafts()) != 0 {
			t.Errorf("drafts stay: %v", o.serverDrafts())
		}
	})
	t.Run("approval after the publish: partial result", func(t *testing.T) {
		o := &submitOpts{noStart: "approve"}
		_, err, _ := submit(t, o, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA, Comments: two})
		var partial *forge.PartialError
		if !errors.As(err, &partial) || !partial.Published {
			t.Fatalf("err = %T %v, want a partial result with a publish", err, err)
		}
		wantStartFailure(t, partial.Err)
		if errors.Is(err, forge.ErrUnknownResult) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("plain approval", func(t *testing.T) {
		_, err, _ := submit(t, &submitOpts{noStart: "approve"}, forge.Review{Verdict: forge.VerdictApprove, Body: "ok", HeadSHA: headSHA})
		wantStartFailure(t, err)
		var partial *forge.PartialError
		if errors.As(err, &partial) {
			t.Errorf("err = %v: nothing was approved", err)
		}
	})
	t.Run("plain text after the approval: partial result", func(t *testing.T) {
		_, err, _ := submit(t, &submitOpts{noStart: "note"}, forge.Review{Verdict: forge.VerdictApprove, Body: "ok", HeadSHA: headSHA})
		var partial *forge.PartialError
		if !errors.As(err, &partial) || !partial.Approved {
			t.Fatalf("err = %T %v, want a partial result with an approval", err, err)
		}
		wantStartFailure(t, partial.Err)
	})
	t.Run("plain text only", func(t *testing.T) {
		_, err, _ := submit(t, &submitOpts{noStart: "note"}, forge.Review{Body: "ok", HeadSHA: headSHA})
		wantStartFailure(t, err)
	})
}
