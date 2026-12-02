package forge_test

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
)

var badAdvice = regexp.MustCompile(`(?i)submit again|try again|press sp again|post the text on the web page`)
var okAdvice = regexp.MustCompile(`(?i)before you submit again`)

// adviceIn returns the text that tells the user to act again, or "".
func adviceIn(err error) string {
	line, full := forge.Describe(err)
	for _, s := range []string{err.Error(), line, full} {
		if badAdvice.MatchString(okAdvice.ReplaceAllString(s, "")) {
			return s
		}
	}
	return ""
}

func httpFail(status, msg string) forgetest.Reply {
	return forgetest.FailWith(1, `{"message":"`+msg+`"}`, "glab: "+msg+" (HTTP "+status+")\n")
}

// pm is a small model of the GitLab server with hooks.
type pm struct {
	mu        sync.Mutex
	drafts    []int
	bodies    map[int]string
	next      int
	lists     int
	onDraft   func(i int) *forgetest.Reply
	onPublish func(m *pm) forgetest.Reply
	onList    func(k int) *forgetest.Reply
	onDelete  func(id int) *forgetest.Reply
	approveR  *forgetest.Reply
	noteR     *forgetest.Reply
}

func (m *pm) get() []int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.drafts)
}

func (m *pm) set(ids []int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.drafts = ids
}

func (m *pm) install(t *testing.T, fr *forgetest.FakeRunner) {
	fr.On(line(t, mrGet), forgetest.Out(glFixture(t, "mr.json")))
	fr.OnFunc(line(t, listReq), func(forge.Request) forgetest.Reply {
		m.mu.Lock()
		m.lists++
		k := m.lists
		m.mu.Unlock()
		if m.onList != nil {
			if r := m.onList(k); r != nil {
				return *r
			}
		}
		var items []string
		for _, id := range m.get() {
			m.mu.Lock()
			items = append(items, draftItem(id, m.bodies[id]))
			m.mu.Unlock()
		}
		return forgetest.Out("[" + strings.Join(items, ",") + "]")
	})
	fr.OnFunc(func(req forge.Request) bool {
		return strings.HasSuffix(strings.Join(req.Args, " "), draftsURL+" --input -")
	}, func(req forge.Request) forgetest.Reply {
		m.mu.Lock()
		m.next++
		i := m.next
		if m.bodies == nil {
			m.bodies = map[int]string{}
		}
		m.bodies[i] = string(req.Stdin)
		m.mu.Unlock()
		if m.onDraft != nil {
			if r := m.onDraft(i); r != nil {
				return *r
			}
		}
		m.set(append(m.get(), i))
		return forgetest.Out(`{"id":` + strconv.Itoa(i) + `}`)
	})
	fr.OnFunc(line(t, publish), func(forge.Request) forgetest.Reply {
		if m.onPublish != nil {
			return m.onPublish(m)
		}
		m.set(nil)
		return forgetest.Out("")
	})
	fr.OnFunc(func(req forge.Request) bool {
		return strings.HasSuffix(strings.Join(req.Args, " "), glMR+"/approve --input -")
	},
		func(forge.Request) forgetest.Reply {
			if m.approveR != nil {
				return *m.approveR
			}
			return forgetest.Out(`{"approved":true}`)
		})
	fr.OnFunc(line(t, postNote), func(forge.Request) forgetest.Reply {
		if m.noteR != nil {
			return *m.noteR
		}
		return forgetest.Out(`{"id":1}`)
	})
	fr.OnFunc(func(req forge.Request) bool { return strings.Contains(strings.Join(req.Args, " "), "-X DELETE") },
		func(req forge.Request) forgetest.Reply {
			last := req.Args[len(req.Args)-1]
			id, _ := strconv.Atoi(last[strings.LastIndex(last, "/")+1:])
			if m.onDelete != nil {
				if r := m.onDelete(id); r != nil {
					return *r
				}
			}
			cur := m.get()
			i := slices.Index(cur, id)
			if i < 0 {
				return httpFail("404", "404 Not found")
			}
			m.set(slices.Delete(cur, i, i+1))
			return forgetest.Out("")
		})
}

func (m *pm) run(t *testing.T, ctx context.Context, r forge.Review) (forge.SubmitResult, error) {
	t.Helper()
	f, fr := newGL(t, "acme/tools/g9t")
	m.install(t, fr)
	return f.Submit(ctx, 133, r)
}

func wantUnknown(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, forge.ErrUnknownResult) {
		t.Fatalf("err = %T %v, want ErrUnknownResult", err, err)
	}
	if s := adviceIn(err); s != "" {
		t.Errorf("text tells the user to act again: %q", s)
	}
}

func wantNotUnknown(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("err = nil")
	}
	if errors.Is(err, forge.ErrUnknownResult) {
		t.Fatalf("err = %T %v, want a definite failure", err, err)
	}
}

var killed = forgetest.Reply{Err: errLost}
var exit1 = forgetest.Fail(1, "error connecting to gitlab.example.com\n")

func two() forge.Review {
	return forge.Review{HeadSHA: headSHA, Comments: []forge.InlineComment{added("a.go", "x", 1), added("b.go", "y", 2)}}
}

func approving() forge.Review {
	r := two()
	r.Verdict = forge.VerdictApprove
	return r
}

// An ambiguous publish with the drafts gone is a public review: success or unknown, never a plain failure.
func TestGitLabAmbiguousPublishDraftsGone(t *testing.T) {
	cancelCtx := func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }
	cases := map[string]func(m *pm, cancel context.CancelFunc) forgetest.Reply{
		"killed": func(m *pm, _ context.CancelFunc) forgetest.Reply { m.set(nil); return killed },
		"exit 1, no status": func(m *pm, _ context.CancelFunc) forgetest.Reply {
			m.set(nil)
			return exit1
		},
		"unknown result of a cancel": func(m *pm, cancel context.CancelFunc) forgetest.Reply {
			m.set(nil)
			cancel()
			return forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}}
		},
	}
	for name, pub := range cases {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := cancelCtx()
			defer cancel()
			m := &pm{}
			m.onPublish = func(m *pm) forgetest.Reply { return pub(m, cancel) }
			_, err := m.run(t, ctx, two())
			if err != nil && !errors.Is(err, forge.ErrUnknownResult) {
				t.Fatalf("err = %T %v: the review is public", err, err)
			}
			if err != nil {
				wantUnknown(t, err)
			}
		})
	}
}

// A gateway answer after the request left does not prove that the forge ignored it.
func TestGitLabPublishGatewayStatusIsUnknown(t *testing.T) {
	for _, st := range []string{"502", "504"} {
		t.Run(st, func(t *testing.T) {
			m := &pm{}
			m.onPublish = func(m *pm) forgetest.Reply {
				m.set(nil) // the server did publish
				return httpFail(st, st+" Gateway")
			}
			_, err := m.run(t, context.Background(), two())
			wantUnknown(t, err)
		})
	}
}

func TestGitLabApproveAndNoteGatewayStatusIsUnknown(t *testing.T) {
	for _, st := range []string{"502", "504"} {
		t.Run("approve only "+st, func(t *testing.T) {
			m := &pm{approveR: new(httpFail(st, st+" Gateway"))}
			_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA})
			wantUnknown(t, err)
		})
		t.Run("note only "+st, func(t *testing.T) {
			m := &pm{noteR: new(httpFail(st, st+" Gateway"))}
			_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictComment, Body: "hi", HeadSHA: headSHA})
			wantUnknown(t, err)
		})
	}
}

// The publish of GitLab is not atomic: all drafts listed and deleted after a publish with no proof of failure is still not known.
func TestGitLabAmbiguousPublishDraftsDeleted(t *testing.T) {
	t.Run("killed, list ok, deletes ok", func(t *testing.T) {
		m := &pm{onPublish: func(*pm) forgetest.Reply { return killed }}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
		if len(m.get()) != 0 {
			t.Error("drafts stay")
		}
	})
	t.Run("cancel result, list ok, deletes ok", func(t *testing.T) {
		m := &pm{onPublish: func(*pm) forgetest.Reply {
			return forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}}
		}}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
	})
	t.Run("killed, list ok, a delete gives 500", func(t *testing.T) {
		m := &pm{onPublish: func(*pm) forgetest.Reply { return killed },
			onDelete: func(id int) *forgetest.Reply {
				if id == 1 {
					return new(httpFail("500", "500 Server Error"))
				}
				return nil
			}}
		_, err := m.run(t, context.Background(), two())
		var left *forge.DraftsLeftError
		if !errors.As(err, &left) || left.Left != 1 {
			t.Fatalf("err = %T %v", err, err)
		}
		wantUnknown(t, err)
	})
}

// Part of the drafts is public: the publish worked in part. A plain failure makes the user send the comment twice.
func TestGitLabPartialPublishIsUnknown(t *testing.T) {
	m := &pm{onPublish: func(m *pm) forgetest.Reply {
		m.set([]int{2}) // draft 1 is public, the tool dies
		return killed
	}}
	_, err := m.run(t, context.Background(), two())
	wantUnknown(t, err)
}

// The list fails after an ambiguous publish.
func TestGitLabAmbiguousPublishListFails(t *testing.T) {
	failList := func(k int) *forgetest.Reply {
		if k >= 3 {
			return &killed
		}
		return nil
	}
	t.Run("deletes 404 gives unknown with a clean text", func(t *testing.T) {
		m := &pm{onList: failList, onPublish: func(m *pm) forgetest.Reply { m.set(nil); return killed }}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
		var left *forge.DraftsLeftError
		if !errors.As(err, &left) || left.Gone != 2 {
			t.Fatalf("err = %T %v", err, err)
		}
		if !strings.Contains(err.Error(), "probably public") {
			t.Errorf("text = %q", err.Error())
		}
	})
	t.Run("cancel text is not doubled", func(t *testing.T) {
		m := &pm{onList: failList, onPublish: func(m *pm) forgetest.Reply {
			m.set(nil)
			return forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}}
		}}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
		text := err.Error()
		if strings.Contains(text, "..") || strings.Count(text, "The result is not known") > 1 {
			t.Errorf("text = %q", text)
		}
	})
	t.Run("a delete fails: the text names the drafts that stay", func(t *testing.T) {
		m := &pm{onList: failList, onPublish: func(*pm) forgetest.Reply { return killed },
			onDelete: func(id int) *forgetest.Reply {
				if id == 1 {
					return &killed
				}
				return nil
			}}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
		if !strings.Contains(err.Error(), "draft") {
			t.Errorf("text = %q: it does not say that a draft stays", err.Error())
		}
	})
	t.Run("deletes work: still not known", func(t *testing.T) {
		m := &pm{onList: failList, onPublish: func(*pm) forgetest.Reply { return killed }}
		_, err := m.run(t, context.Background(), two())
		wantUnknown(t, err)
	})
}

// The approve after the publish is ambiguous: the text must not claim a failure and must not send the user to repeat it blindly.
func TestGitLabApproveAmbiguousAfterPublish(t *testing.T) {
	for name, rep := range map[string]forgetest.Reply{"killed": killed, "gateway 504": httpFail("504", "504 Gateway")} {
		t.Run(name, func(t *testing.T) {
			m := &pm{approveR: new(rep)}
			_, err := m.run(t, context.Background(), approving())
			var p *forge.PartialError
			if !errors.As(err, &p) || !p.Published {
				t.Fatalf("err = %T %v, want PartialError with Published", err, err)
			}
			if !strings.Contains(strings.ToLower(err.Error()), "not known") {
				t.Errorf("text = %q: it says the approval failed, but it can be done", err.Error())
			}
		})
	}
	t.Run("definite 409 keeps the PartialError text", func(t *testing.T) {
		m := &pm{approveR: new(httpFail("409", "409 Conflict"))}
		_, err := m.run(t, context.Background(), approving())
		var p *forge.PartialError
		if !errors.As(err, &p) || !p.Published || !strings.Contains(err.Error(), "The approval failed") {
			t.Fatalf("err = %T %v", err, err)
		}
	})
}

// With no inline comment: approve passes, the text note is ambiguous.
func TestGitLabPlainNoteAmbiguousAfterApprove(t *testing.T) {
	r := forge.Review{Verdict: forge.VerdictApprove, Body: "LGTM", HeadSHA: headSHA}
	for name, rep := range map[string]forgetest.Reply{"killed": killed, "exit 1": exit1, "gateway 504": httpFail("504", "504 Gateway")} {
		t.Run(name, func(t *testing.T) {
			m := &pm{noteR: new(rep)}
			_, err := m.run(t, context.Background(), r)
			var p *forge.PartialError
			if !errors.As(err, &p) || !p.Approved {
				t.Fatalf("err = %T %v, want PartialError with Approved", err, err)
			}
			if !strings.Contains(strings.ToLower(err.Error()), "not known") {
				t.Errorf("text = %q: it says the text was not posted, but it can be public", err.Error())
			}
		})
	}
	t.Run("definite 403 keeps the PartialError text", func(t *testing.T) {
		m := &pm{noteR: new(httpFail("403", "403 Forbidden"))}
		_, err := m.run(t, context.Background(), r)
		var p *forge.PartialError
		if !errors.As(err, &p) || !p.Approved || !strings.Contains(err.Error(), "not posted") {
			t.Fatalf("err = %T %v", err, err)
		}
	})
}

func TestGitLabPlainAmbiguousIsUnknown(t *testing.T) {
	t.Run("approve alone killed", func(t *testing.T) {
		m := &pm{approveR: new(killed)}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA})
		wantUnknown(t, err)
	})
	t.Run("approve with text killed: no text sent", func(t *testing.T) {
		m := &pm{approveR: new(killed)}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictApprove, Body: "x", HeadSHA: headSHA})
		wantUnknown(t, err)
	})
	t.Run("note only exit 1", func(t *testing.T) {
		m := &pm{noteR: new(exit1)}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictComment, Body: "x", HeadSHA: headSHA})
		wantUnknown(t, err)
	})
	t.Run("note only cancel result", func(t *testing.T) {
		m := &pm{noteR: new(forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}})}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictComment, Body: "x", HeadSHA: headSHA})
		wantUnknown(t, err)
	})
	t.Run("note only 422 is definite", func(t *testing.T) {
		m := &pm{noteR: new(httpFail("422", "422 Unprocessable"))}
		_, err := m.run(t, context.Background(), forge.Review{Verdict: forge.VerdictComment, Body: "x", HeadSHA: headSHA})
		wantNotUnknown(t, err)
	})
}

// The cancel came before the process started: nothing left the machine.
func TestGitLabCancelBeforeStartIsNotUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f, fr := newGL(t, "acme/tools/g9t")
	m := &pm{}
	m.install(t, fr)
	cancel()
	_, err := f.Submit(ctx, 133, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: headSHA})
	var notSent *forge.NotSentError
	if !errors.As(err, &notSent) || errors.Is(err, forge.ErrUnknownResult) {
		t.Fatalf("err = %T %v: the write gate must stop the submit", err, err)
	}
	if got := len(fr.CallsMatching(forgetest.Any())); got != 0 {
		t.Errorf("calls = %d", got)
	}
}

// Draft creation is private: an ambiguous draft request with a clean delete leaves nothing public.
func TestGitLabDraftStepAmbiguous(t *testing.T) {
	t.Run("cancel result in a draft request, drafts deleted", func(t *testing.T) {
		m := &pm{onDraft: func(i int) *forgetest.Reply {
			if i == 2 {
				return new(forgetest.Reply{Err: &forge.UnknownResultError{Err: context.Canceled}})
			}
			return nil
		}}
		_, err := m.run(t, context.Background(), two())
		wantNotUnknown(t, err)
		if len(m.get()) != 0 {
			t.Error("drafts stay")
		}
	})
	t.Run("killed in a draft request, drafts deleted", func(t *testing.T) {
		m := &pm{onDraft: func(i int) *forgetest.Reply {
			if i == 2 {
				m := killed
				return &m
			}
			return nil
		}}
		_, err := m.run(t, context.Background(), two())
		wantNotUnknown(t, err)
	})
	t.Run("2xx draft answer is not JSON", func(t *testing.T) {
		m := &pm{onDraft: func(i int) *forgetest.Reply { return new(forgetest.Out("<html>")) }}
		_, err := m.run(t, context.Background(), two())
		wantNotUnknown(t, err)
	})
	t.Run("draft answer has no id", func(t *testing.T) {
		m := &pm{onDraft: func(i int) *forgetest.Reply { return new(forgetest.Out(`{"note":"x"}`)) }}
		_, err := m.run(t, context.Background(), two())
		wantNotUnknown(t, err)
	})
}

// A 2xx publish answer that is not JSON must not matter: the code ignores the body.
func TestGitLabPublishBodyIgnored(t *testing.T) {
	m := &pm{onPublish: func(m *pm) forgetest.Reply { m.set(nil); return forgetest.Out("<html>ok</html>") }}
	if _, err := m.run(t, context.Background(), two()); err != nil {
		t.Fatal(err)
	}
}

// Publish ambiguous, then the list shows nothing, but the review was never public (a user removed the drafts).
// This cannot be told apart; the text of the success must at least stay a success. Documented, no assert on the result.

// The delete 404 path with no publish: a 404 on a delete is no proof of a public review.
func TestGitLabDefinitePublishDelete404(t *testing.T) {
	m := &pm{onPublish: func(*pm) forgetest.Reply { return httpFail("422", "422 Unprocessable") },
		onDelete: func(id int) *forgetest.Reply { return new(httpFail("404", "404 Not found")) }}
	_, err := m.run(t, context.Background(), two())
	wantNotUnknown(t, err)
}

// GitHub.

func ghPost(t *testing.T, reply forgetest.Reply, ctx context.Context) error {
	t.Helper()
	f, fr := newGH(t)
	headIs(fr, ghHead)
	fr.On(forgetest.Cmd("gh", "api"), reply)
	_, err := f.Submit(ctx, 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead})
	return err
}

func TestGitHubAmbiguousSubmitIsUnknown(t *testing.T) {
	cases := map[string]forgetest.Reply{
		"killed":             killed,
		"exit 1 no status":   forgetest.FailWith(1, "", "error connecting to api.github.com\n"),
		"cancel result":      {Err: &forge.UnknownResultError{Err: context.Canceled}},
		"deadline result":    {Err: &forge.UnknownResultError{Err: context.DeadlineExceeded}},
		"message, no status": forgetest.FailWith(1, `{"message":"Something"}`, "gh: Something\n"),
		"502":                forgetest.FailWith(1, `{"message":"Bad Gateway"}`, "gh: Bad Gateway (HTTP 502)\n"),
		"504":                forgetest.FailWith(1, `{"message":"Gateway Timeout"}`, "gh: Gateway Timeout (HTTP 504)\n"),
		"html 504":           forgetest.FailWith(1, `<html>504</html>`, "gh: HTTP 504\n"),
	}
	for name, rep := range cases {
		t.Run(name, func(t *testing.T) {
			wantUnknown(t, ghPost(t, rep, context.Background()))
		})
	}
}

func TestGitHubDefiniteIsNotUnknown(t *testing.T) {
	cases := map[string]forgetest.Reply{
		"422":      forgetest.FailWith(1, `{"message":"Unprocessable Entity"}`, "gh: Unprocessable Entity (HTTP 422)\n"),
		"401":      forgetest.FailWith(1, `{"message":"Bad credentials"}`, "gh: Bad credentials (HTTP 401)\n"),
		"no tool":  forgetest.NoTool("gh"),
		"gh code4": forgetest.Fail(4, "gh auth login\n"),
	}
	for name, rep := range cases {
		t.Run(name, func(t *testing.T) {
			wantNotUnknown(t, ghPost(t, rep, context.Background()))
		})
	}
}

func TestGitHubSuccessAnswerNotReadable(t *testing.T) {
	for name, out := range map[string]string{"html": "<html>", "empty": "", "truncated": `{"html_url":"htt`} {
		t.Run(name, func(t *testing.T) {
			f, fr := newGH(t)
			headIs(fr, ghHead)
			fr.On(forgetest.Cmd("gh", "api"), forgetest.Out(out))
			res, err := f.Submit(context.Background(), 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead})
			if err != nil {
				t.Fatalf("err = %v: a 2xx answer means the review is public", err)
			}
			if res.Note == "" {
				t.Error("no note about the unreadable answer")
			}
		})
	}
}

func TestGitHubCancelBeforeStartIsNotUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f, fr := newGH(t)
	fr.OnFunc(forgetest.Cmd("gh", "pr", "view"), func(forge.Request) forgetest.Reply {
		cancel()
		return forgetest.Out(`{"headRefOid":"` + ghHead + `"}`)
	})
	fr.On(forgetest.Cmd("gh", "api"), forgetest.Out(`{}`))
	_, err := f.Submit(ctx, 123, forge.Review{Verdict: forge.VerdictApprove, HeadSHA: ghHead})
	if errors.Is(err, forge.ErrUnknownResult) {
		t.Fatalf("err = %v: no request was sent", err)
	}
	if err == nil {
		t.Fatal("err = nil")
	}
}
