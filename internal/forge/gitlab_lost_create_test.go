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

func (m *pm) setBody(id int, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bodies == nil {
		m.bodies = map[int]string{}
	}
	m.bodies[id] = body
}

func (m *pm) body(id int) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bodies[id]
}

// The user adds a draft on the web page after the pending check and before bulk_publish. bulk_publish publishes it.
func TestGitLabForeignDraftBeforePublishIsNotPublished(t *testing.T) {
	published := false
	var m *pm
	m = &pm{
		onDraft: func(i int) *forgetest.Reply {
			if i == 1 {
				m.setBody(900, `{"note":"mine, not ready"}`)
				m.set(append(m.get(), 900))
			}
			return nil
		},
		onPublish: func(m *pm) forgetest.Reply {
			published = slices.Contains(m.get(), 900)
			m.set(nil)
			return forgetest.Out("")
		},
	}
	_, err := m.run(t, context.Background(), two())
	if published {
		t.Errorf("bulk_publish ran while the foreign draft 900 existed (err = %v): GitLab publishes it with the review", err)
	}
}

// A lost create: one listed draft with the same text on another line is foreign and stays.
func TestGitLabLostCreateSameTextOtherLineIsKept(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i != 2 {
			return nil
		}
		other := strings.Replace(m.body(i), `"new_line":2`, `"new_line":9`, 1)
		m.setBody(900, other)
		m.set(append(m.get(), 900))
		return &killed
	}}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if got := m.get(); !slices.Equal(got, []int{900}) {
		t.Errorf("drafts = %v, want only the foreign draft 900", got)
	}
}

// A lost create that GitLab stored, plus a foreign draft with the same text and place: g9t deletes neither and says one draft stays.
func TestGitLabLostCreateTwoMatchesDeletesNone(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i != 2 {
			return nil
		}
		m.setBody(77, m.body(i))
		m.setBody(900, m.body(i))
		m.set(append(m.get(), 77, 900))
		return &killed
	}}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	var left *forge.DraftsLeftError
	if !errors.As(err, &left) || left.Left != 1 || left.Unsure {
		t.Fatalf("err = %T %v, want DraftsLeftError with Left 1", err, err)
	}
	if got := m.get(); !slices.Equal(got, []int{77, 900}) {
		t.Errorf("drafts = %v, want 77 and 900", got)
	}
	if !strings.Contains(err.Error(), "1 draft note stays on GitLab") {
		t.Errorf("text = %q", err.Error())
	}
}

// A lost create with a 502: GitLab stored the draft. It is private, so g9t deletes it and the failure is definite.
func TestGitLabLostCreate502IsDeleted(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i != 2 {
			return nil
		}
		m.setBody(77, m.body(i))
		m.set(append(m.get(), 77))
		r := httpFail("502", "502 Bad Gateway")
		return &r
	}}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if got := m.get(); len(got) != 0 {
		t.Errorf("drafts = %v", got)
	}
}

// GitLab stores the lost draft only after the cleanup list. The user must learn that a draft note can stay.
func TestGitLabLostCreateLateDraftIsReported(t *testing.T) {
	var m *pm
	var late string
	m = &pm{
		onDraft: func(i int) *forgetest.Reply {
			if i == 2 {
				late = m.body(i)
				return &killed
			}
			return nil
		},
		onDelete: func(id int) *forgetest.Reply {
			if late != "" {
				m.setBody(77, late)
				m.set(append(m.get(), 77))
				late = ""
			}
			return nil
		},
	}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if got := m.get(); slices.Contains(got, 77) && !strings.Contains(err.Error(), "draft note") {
		t.Errorf("draft 77 stays on GitLab, but the text does not say so: %q", err.Error())
	}
}

// GitLab gives the note back with LF where g9t sent CRLF: the stored draft of the lost create must not stay unreported.
func TestGitLabLostCreateCRLFNote(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i != 2 {
			return nil
		}
		m.setBody(77, strings.ReplaceAll(m.body(i), `\r\n`, `\n`))
		m.set(append(m.get(), 77))
		return &killed
	}}
	r := two()
	r.Comments[1].Body = "line one\r\nline two"
	_, err := m.run(t, context.Background(), r)
	wantNotUnknown(t, err)
	var left *forge.DraftsLeftError
	if slices.Contains(m.get(), 77) && !errors.As(err, &left) {
		t.Errorf("draft 77 stays and the error does not say so: %v", err)
	}
}

// An ambiguous publish and a failed list: g9t deletes only the known ids, keeps the foreign draft, and the result is not known.
func TestGitLabAmbiguousPublishListFailsDeletesKnownOnly(t *testing.T) {
	var deleted []int
	m := &pm{
		onPublish: func(m *pm) forgetest.Reply {
			m.set(append(m.get(), 900))
			return killed
		},
		onList: func(k int) *forgetest.Reply {
			if k == 3 {
				return &killed
			}
			return nil
		},
		onDelete: func(id int) *forgetest.Reply {
			deleted = append(deleted, id)
			return nil
		},
	}
	_, err := m.run(t, context.Background(), two())
	wantUnknown(t, err)
	if !slices.Equal(deleted, []int{1, 2}) || !slices.Contains(m.get(), 900) {
		t.Errorf("deleted %v, left %v", deleted, m.get())
	}
}

// No forge answer, the own drafts are gone and only a foreign draft is left: the publish worked, and the foreign draft stays.
func TestGitLabAmbiguousPublishOnlyForeignLeftIsSuccess(t *testing.T) {
	var deleted []int
	m := &pm{
		onPublish: func(m *pm) forgetest.Reply {
			m.set([]int{900})
			return killed
		},
		onDelete: func(id int) *forgetest.Reply {
			deleted = append(deleted, id)
			return nil
		},
	}
	_, err := m.run(t, context.Background(), approving())
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(deleted) != 0 || !slices.Equal(m.get(), []int{900}) {
		t.Errorf("deleted %v, left %v", deleted, m.get())
	}
}

// No forge answer and one own draft is left: the result is not known, also when the delete works.
func TestGitLabAmbiguousPublishOneOwnLeftIsUnknown(t *testing.T) {
	m := &pm{onPublish: func(m *pm) forgetest.Reply {
		m.set([]int{2})
		return killed
	}}
	_, err := m.run(t, context.Background(), approving())
	wantUnknown(t, err)
	if len(m.get()) != 0 {
		t.Errorf("left %v", m.get())
	}
}

// The listed id is a JSON string: the list cannot decode, so an ambiguous publish must stay not known.
func TestGitLabAmbiguousPublishStringIdsIsUnknown(t *testing.T) {
	m := &pm{
		onPublish: func(m *pm) forgetest.Reply { return killed },
		onList: func(k int) *forgetest.Reply {
			if k == 3 {
				r := forgetest.Out(`[{"id":"1"},{"id":"2"}]`)
				return &r
			}
			return nil
		},
	}
	_, err := m.run(t, context.Background(), two())
	wantUnknown(t, err)
}

// PartialError text with a 5xx approval after the publish: the reason is the Describe line.
func TestGitLabPartialUnsureText(t *testing.T) {
	r := httpFail("502", "502 Bad Gateway")
	m := &pm{approveR: &r}
	_, err := m.run(t, context.Background(), approving())
	var p *forge.PartialError
	if !errors.As(err, &p) || !p.Published || !p.Unsure {
		t.Fatalf("err = %T %v", err, err)
	}
	if !strings.Contains(err.Error(), "The result of the approval is not known: glab: 502 Bad Gateway (HTTP 502). Check") {
		t.Errorf("text = %q", err.Error())
	}
}
