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

func TestGitLabSubmitForeignDraftBeforePublish(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i == 2 {
			m.setBody(900, `{"note":"mine"}`)
			m.set(append(m.get(), 900))
		}
		return nil
	}}
	_, err := m.run(t, context.Background(), two())
	var p *forge.PendingDraftsError
	if !errors.As(err, &p) || p.Count != 1 || errors.Is(err, forge.ErrUnknownResult) {
		t.Fatalf("err = %T %v", err, err)
	}
	if !strings.Contains(err.Error(), "pending draft comment on this merge request") {
		t.Errorf("text = %q", err.Error())
	}
	if got := m.get(); !slices.Equal(got, []int{900}) {
		t.Errorf("drafts = %v, want only the foreign draft 900", got)
	}
}

func TestGitLabSubmitListFailsBeforePublish(t *testing.T) {
	published := false
	m := &pm{
		onList: func(k int) *forgetest.Reply {
			if k == 2 {
				return &killed
			}
			return nil
		},
		onPublish: func(m *pm) forgetest.Reply {
			published = true
			return forgetest.Out("")
		},
	}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if published {
		t.Error("bulk_publish ran after the failed list")
	}
	if !strings.Contains(err.Error(), "g9t could not check the draft notes and sent nothing") || !strings.Contains(err.Error(), "Some draft notes can stay on GitLab") {
		t.Errorf("text = %q", err.Error())
	}
	if got := m.get(); len(got) != 0 {
		t.Errorf("drafts = %v, want none", got)
	}
}

func TestGitLabSubmitLostCreateLateDraftText(t *testing.T) {
	m := &pm{onDraft: func(i int) *forgetest.Reply {
		if i == 2 {
			return &killed
		}
		return nil
	}}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if !strings.Contains(err.Error(), "A draft note can stay on GitLab. Delete it in the merge request.") {
		t.Errorf("text = %q", err.Error())
	}
}

func TestGitLabSubmitLostCreateDraftWithoutPositionIsKept(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i != 2 {
			return nil
		}
		m.setBody(900, `{"note":"y"}`)
		m.set(append(m.get(), 900))
		return &killed
	}}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if got := m.get(); !slices.Equal(got, []int{900}) {
		t.Errorf("drafts = %v, want only the foreign draft 900", got)
	}
}
