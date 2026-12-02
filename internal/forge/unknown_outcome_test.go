package forge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

func TestGitLabPublishUnknownOutcome(t *testing.T) {
	one := forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1)}}
	t.Run("applied, list fails, deletes answer 404", func(t *testing.T) {
		_, err, _ := submit(t, &submitOpts{lostPublish: "applied", failListAt: 3}, one)
		if !errors.Is(err, forge.ErrUnknownResult) {
			t.Fatalf("err = %T %v, want an unknown result", err, err)
		}
		if !strings.Contains(err.Error(), "probably public") || !strings.Contains(err.Error(), "before you submit again") {
			t.Errorf("text = %q", err.Error())
		}
	})
	t.Run("not applied, list fails, deletes work", func(t *testing.T) {
		o := &submitOpts{lostPublish: "not applied", failListAt: 3}
		_, err, _ := submit(t, o, one)
		if !errors.Is(err, forge.ErrUnknownResult) {
			t.Fatalf("err = %v: the publish is not atomic, so the result is not known", err)
		}
		if len(o.serverDrafts()) != 0 {
			t.Error("drafts stay")
		}
	})
	t.Run("not applied, list fails, a delete fails", func(t *testing.T) {
		o := &submitOpts{lostPublish: "not applied", failListAt: 3, failDelete: map[string]bool{draftsURL + "/1": true}}
		_, err, _ := submit(t, o, one)
		if !errors.Is(err, forge.ErrUnknownResult) {
			t.Fatalf("err = %T %v", err, err)
		}
	})
	t.Run("not applied, list works, drafts deleted", func(t *testing.T) {
		o := &submitOpts{lostPublish: "not applied"}
		_, err, _ := submit(t, o, one)
		if !errors.Is(err, forge.ErrUnknownResult) {
			t.Fatalf("err = %v: the publish is not atomic, so the result is not known", err)
		}
	})
	t.Run("publish answers with a status", func(t *testing.T) {
		_, err, _ := submit(t, &submitOpts{failPublish: true, failListAt: 3}, one)
		if errors.Is(err, forge.ErrUnknownResult) {
			t.Fatalf("err = %v: an HTTP answer is definite", err)
		}
	})
}

func TestGitLabFailBeforePublishKeepsForeignDraft(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i == 2 {
			m.set(append(m.get(), 900))
			return new(httpFail("400", "400 Bad Request"))
		}
		return nil
	}}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if got := m.get(); len(got) != 1 || got[0] != 900 {
		t.Errorf("drafts on the server = %v, want only the draft 900 of the user", got)
	}
	var left *forge.DraftsLeftError
	if errors.As(err, &left) {
		t.Errorf("err = %v: no draft of g9t stays", err)
	}
}

func TestGitLabLostDraftRequestWithUnknownId(t *testing.T) {
	lost := func(note string) *pm {
		var m *pm
		m = &pm{onDraft: func(i int) *forgetest.Reply {
			if i != 2 {
				return nil
			}
			body := m.bodies[i]
			if note != "" {
				body = `{"note":"` + note + `"}`
			}
			m.bodies[77] = body
			m.set(append(m.get(), 77))
			return &killed
		}}
		return m
	}
	t.Run("same text: deleted", func(t *testing.T) {
		m := lost("")
		_, err := m.run(t, context.Background(), two())
		wantNotUnknown(t, err)
		if len(m.get()) != 0 {
			t.Errorf("drafts stay: %v", m.get())
		}
	})
	t.Run("other text: kept", func(t *testing.T) {
		m := lost("other")
		_, err := m.run(t, context.Background(), two())
		wantNotUnknown(t, err)
		if got := m.get(); len(got) != 1 || got[0] != 77 {
			t.Errorf("drafts on the server = %v, want only the draft 77", got)
		}
	})
}
