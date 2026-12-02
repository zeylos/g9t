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

// The second list fails with a forge answer or a tool exit, not with a plain error: the text must still say that nothing was sent.
func TestGitLabSecondListFailureKeepsSentNothing(t *testing.T) {
	for name, reply := range map[string]forgetest.Reply{
		"502":   httpFail("502", "502 Bad Gateway"),
		"exit":  exit1,
		"plain": killed,
	} {
		t.Run(name, func(t *testing.T) {
			published := false
			m := &pm{
				onList: func(k int) *forgetest.Reply {
					if k == 2 {
						return &reply
					}
					return nil
				},
				onPublish: func(m *pm) forgetest.Reply { published = true; return forgetest.Out("") },
			}
			_, err := m.run(t, context.Background(), two())
			wantNotUnknown(t, err)
			if published {
				t.Fatal("bulk_publish ran")
			}
			if got := m.get(); len(got) != 0 {
				t.Errorf("drafts = %v, want none", got)
			}
			if !strings.Contains(err.Error(), "g9t could not check the draft notes and sent nothing") {
				t.Errorf("text = %q: the text \"g9t could not check the draft notes and sent nothing: <cause>\" is missing", err.Error())
			}
		})
	}
}

// A stop during the second list: the list ends (detached context), and the publish is not sent.
func TestGitLabStopDuringSecondListSendsNoPublish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	published := false
	m := &pm{
		onList: func(k int) *forgetest.Reply {
			if k == 2 {
				cancel()
			}
			return nil
		},
		onPublish: func(m *pm) forgetest.Reply { published = true; return forgetest.Out("") },
	}
	_, err := m.run(t, ctx, two())
	if err == nil || published {
		t.Fatalf("published = %v, err = %v", published, err)
	}
	if got := m.get(); len(got) != 0 {
		t.Errorf("drafts = %v, want none", got)
	}
}

// The second list shows a foreign draft and the delete of an own draft fails.
// The text must not tell the user to publish the pending drafts: GitLab then publishes the left draft of g9t too.
func TestGitLabForeignDraftAndFailedDeleteNoPublishAdvice(t *testing.T) {
	published := false
	var m *pm
	m = &pm{
		onDraft: func(i int) *forgetest.Reply {
			if i == 2 {
				m.setBody(900, `{"note":"mine"}`)
				m.set(append(m.get(), 900))
			}
			return nil
		},
		onDelete: func(id int) *forgetest.Reply {
			if id == 1 {
				r := httpFail("500", "500 Internal Server Error")
				return &r
			}
			return nil
		},
		onPublish: func(m *pm) forgetest.Reply { published = true; return forgetest.Out("") },
	}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if published {
		t.Fatal("bulk_publish ran")
	}
	if got := m.get(); !slices.Equal(got, []int{1, 900}) {
		t.Errorf("drafts = %v, want 1 (failed delete) and 900", got)
	}
	if !strings.Contains(err.Error(), "1 draft note stays on GitLab") {
		t.Errorf("text = %q", err.Error())
	}
	if strings.Contains(err.Error(), "Publish or delete them on the web page") {
		t.Errorf("text = %q: it tells the user to publish the pending drafts, which include the left draft of g9t", err.Error())
	}
}

// A lost create that GitLab never lists, and a failed delete of an own draft: the text must still say that the lost draft can come later.
func TestGitLabLateAndFailedDeleteBothReported(t *testing.T) {
	m := &pm{
		onDraft: func(i int) *forgetest.Reply {
			if i == 2 {
				return &killed
			}
			return nil
		},
		onDelete: func(id int) *forgetest.Reply {
			r := httpFail("500", "500 Internal Server Error")
			return &r
		},
	}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	var left *forge.DraftsLeftError
	if !errors.As(err, &left) || left.Left != 1 {
		t.Fatalf("err = %T %v", err, err)
	}
	if !strings.Contains(err.Error(), "can stay") && !strings.Contains(err.Error(), "later") {
		t.Errorf("text = %q: no word about the lost create that GitLab can store later", err.Error())
	}
}

// A lost create that GitLab stored and that the cleanup deleted: no Late sentence.
func TestGitLabLostCreateFoundHasNoLateText(t *testing.T) {
	var m *pm
	m = &pm{onDraft: func(i int) *forgetest.Reply {
		if i != 2 {
			return nil
		}
		m.setBody(77, m.body(i))
		m.set(append(m.get(), 77))
		return &killed
	}}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
	if got := m.get(); len(got) != 0 {
		t.Errorf("drafts = %v", got)
	}
	var left *forge.DraftsLeftError
	if errors.As(err, &left) || strings.Contains(err.Error(), "can stay") {
		t.Errorf("err = %T %q, want the plain cause", err, err.Error())
	}
}

// A stop after the start of a lost create: no Late sentence, and the app sees a cancel.
func TestGitLabLostCreateCancelHasNoLate(t *testing.T) {
	m := &pm{onDraft: func(i int) *forgetest.Reply {
		if i == 2 {
			return &forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}}
		}
		return nil
	}}
	_, err := m.run(t, context.Background(), two())
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "can stay") {
		t.Errorf("err = %T %q", err, err.Error())
	}
}

// The listed form of a lost create, for several places and texts.
func TestGitLabLostCreateMatches(t *testing.T) {
	removed := forge.InlineComment{Path: "a.go", Side: forge.SideOld, Line: 4, OldLine: 4, Body: "gone"}
	ctxLine := forge.InlineComment{Path: "a.go", Side: forge.SideNew, Line: 11, OldLine: 8, NewLine: 11, Body: "ctx"}
	rng := forge.InlineComment{Path: "a.go", Side: forge.SideNew, StartLine: 3, Line: 5, NewLine: 5, Body: "range"}
	crlf := added("a.go", "one\r\ntwo", 2)
	for _, c := range []struct {
		name    string
		comment forge.InlineComment
		listed  string
		deleted bool
	}{
		{"removed line, null new_line", removed, `{"note":"gone","position":{"position_type":"text","old_path":"a.go","new_path":"a.go","old_line":4,"new_line":null}}`, true},
		{"context line", ctxLine, `{"note":"ctx","position":{"old_path":"a.go","new_path":"a.go","old_line":8,"new_line":11}}`, true},
		{"context line, only new line listed", ctxLine, `{"note":"ctx","position":{"old_path":"a.go","new_path":"a.go","new_line":11}}`, false},
		{"range", rng, `{"note":"Lines 3-5:\n\nrange","position":{"old_path":"a.go","new_path":"a.go","new_line":5,"line_range":{"start":{"new_line":3},"end":{"new_line":5}}}}`, true},
		{"crlf sent, lf listed", crlf, `{"note":"one\ntwo","position":{"old_path":"a.go","new_path":"a.go","new_line":2}}`, true},
		{"empty position object", added("a.go", "x", 2), `{"note":"x","position":{}}`, false},
		{"null position", added("a.go", "x", 2), `{"note":"x","position":null}`, false},
		{"no position key", added("a.go", "x", 2), `{"note":"x"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("b.go", "first", 1), c.comment}}
			var m *pm
			m = &pm{onDraft: func(i int) *forgetest.Reply {
				if i != 2 {
					return nil
				}
				m.setBody(77, c.listed)
				m.set(append(m.get(), 77))
				return &killed
			}}
			_, err := m.run(t, context.Background(), r)
			wantNotUnknown(t, err)
			gone := !slices.Contains(m.get(), 77)
			if gone != c.deleted {
				t.Errorf("deleted = %v, want %v (err = %v)", gone, c.deleted, err)
			}
			if !c.deleted && !strings.Contains(err.Error(), "A draft note can stay on GitLab") {
				t.Errorf("text = %q, want the Late sentence", err.Error())
			}
		})
	}
}
