package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

func TestDiscardStagedSplitsAnObjectStoreFailureFromAConversionRefusal(t *testing.T) {
	tr, r, work, index := discardStagedRepo(t)
	var content string
	for i := 0; ; i++ {
		content = "a\nb\nX\nc\nd\ne\n" + strings.Repeat("W\n", i+1)
		oid := strings.TrimSpace(orcMust(t, tr.Dir, content, "hash-object", "--stdin"))
		dir := filepath.Join(tr.Dir, ".git", "objects", oid[:2])
		if _, err := os.Stat(dir); err != nil {
			if err := os.WriteFile(dir, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	tr.Write("f.txt", content)
	_, err := r.DiscardStaged(context.Background(), stagedAddRevert)
	var ge *Error
	if !errors.As(err, &ge) || errors.Is(err, ErrConversion) || errors.Is(err, ErrFileChanged) {
		t.Fatalf("error %v, want a plain git error", err)
	}
	if got := work(); got != content {
		t.Errorf("working tree %q", got)
	}
	if got := index(); got != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("index %q", got)
	}
}

func TestDiscardStagedRefusesWhenGitWritesAnotherFileThanPredicted(t *testing.T) {
	_, r, work, index := discardStagedRepo(t)
	r.afterWorktreeApply = func(out string, err error) (string, error) {
		return out, os.WriteFile(filepath.Join(r.root, "f.txt"), []byte("other\n"), 0o644)
	}
	_, err := r.DiscardStaged(context.Background(), stagedAddRevert)
	if !errors.Is(err, ErrWorktreeOnly) || err.Error() != "The working tree changed, but the index did not: git wrote the file in another form" {
		t.Fatalf("error %v", err)
	}
	if got := work(); got != "other\n" {
		t.Errorf("working tree %q", got)
	}
	if got := index(); got != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("the index changed: %q", got)
	}
}

func TestDiscardStagedReadsTheFileAgainAfterAStopOfTheWorkingTreeApply(t *testing.T) {
	for _, tc := range []struct {
		name     string
		change   bool
		err      error
		wantOnly string // "" when the plain error stays
	}{
		{"stop after git wrote", true, context.Canceled, "The working tree changed, but the index did not: stopped"},
		{"error after git wrote", true, errors.New("boom"), "The working tree changed, but the index did not: boom"},
		{"stop before git wrote", false, context.Canceled, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, r, _, index := discardStagedRepo(t)
			r.afterWorktreeApply = func(out string, err error) (string, error) {
				if !tc.change {
					return out, errors.Join(os.WriteFile(filepath.Join(r.root, "f.txt"), []byte("a\nb\nX\nc\nd\ne\n"), 0o644), tc.err)
				}
				return out, errors.Join(os.WriteFile(filepath.Join(r.root, "f.txt"), []byte("a\nb\nc\nd\ne\n"), 0o644), tc.err)
			}
			_, err := r.DiscardStaged(context.Background(), stagedAddRevert)
			if tc.wantOnly == "" {
				if err == nil || errors.Is(err, ErrWorktreeOnly) || !errors.Is(err, tc.err) {
					t.Errorf("error %v, want the plain stop", err)
				}
			} else if !errors.Is(err, ErrWorktreeOnly) || !strings.HasPrefix(err.Error(), tc.wantOnly) {
				t.Errorf("error %v, want %q", err, tc.wantOnly)
			}
			if got := index(); got != "a\nb\nX\nc\nd\ne\n" {
				t.Errorf("index %q", got)
			}
		})
	}
}

func orcLinkRepo(t *testing.T, head, index, work string) (*Repo, string) {
	t.Helper()
	tr, r := orcBuild(t, orcCase{})
	orcShell(t, tr.Dir, "ln -s "+head+" l && git add l && git -c user.name=t -c user.email=t@e.invalid commit -qm l && rm l && ln -s "+index+" l && git add l && rm l && ln -s "+work+" l && git update-index -q --really-refresh")
	return r, tr.Dir
}

func pathRevert(t *testing.T, r *Repo, path string, rg func(m *diff.Merged) diff.Range) diff.Revert {
	t.Helper()
	ctx := context.Background()
	chg, err := r.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := chg.Entry(path)
	if !ok {
		t.Fatal("no entry for the path")
	}
	d, err := r.ChangeDiff(ctx, chg, e, -1)
	if err != nil {
		t.Fatal(err)
	}
	var s, u *diff.File
	for raw, dst := range map[string]**diff.File{d.Staged: &s, d.Unstaged: &u} {
		if raw == "" {
			continue
		}
		f, err := diff.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		*dst = &f
	}
	m, err := diff.Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("rows:\n%s", orcRows(m))
	rv, err := m.RevertPatch(rg(m))
	if err != nil {
		t.Fatal(err)
	}
	return rv
}

func TestDiscardStagedOfALinkNeedsTheWholeChange(t *testing.T) {
	ctx := context.Background()
	t.Run("the whole staged change of the link works", func(t *testing.T) {
		r, dir := orcLinkRepo(t, "a", "b", "b")
		rv := pathRevert(t, r, "l", func(m *diff.Merged) diff.Range { return diff.Range{Start: 0, End: len(m.File.Lines)} })
		if !rv.WholeFile {
			t.Fatalf("WholeFile is false")
		}
		if _, err := r.DiscardStaged(ctx, rv); err != nil {
			t.Fatal(err)
		}
		if target, err := os.Readlink(filepath.Join(dir, "l")); err != nil || target != "a" {
			t.Errorf("link %q, %v", target, err)
		}
	})
	t.Run("one of the two staged rows of a link", func(t *testing.T) {
		r, dir := orcLinkRepo(t, "a", "b", "b")
		rv := pathRevert(t, r, "l", func(m *diff.Merged) diff.Range { return diff.Range{Start: 0, End: 1} })
		if _, err := r.DiscardStaged(ctx, rv); !errors.Is(err, ErrSpecialMode) {
			t.Fatalf("error %v, want ErrSpecialMode", err)
		}
		if target, _ := os.Readlink(filepath.Join(dir, "l")); target != "b" {
			t.Errorf("link %q", target)
		}
	})
	t.Run("some rows of a link with an unstaged change", func(t *testing.T) {
		r, dir := orcLinkRepo(t, "a", "b", "c")
		rv := pathRevert(t, r, "l", func(m *diff.Merged) diff.Range { return diff.Range{Start: 0, End: 1} })
		if rv.WholeFile {
			t.Fatalf("WholeFile is true")
		}
		_, err := r.DiscardStaged(ctx, rv)
		if !errors.Is(err, ErrSpecialMode) {
			t.Fatalf("error %v, want ErrSpecialMode", err)
		}
		if target, _ := os.Readlink(filepath.Join(dir, "l")); target != "c" {
			t.Errorf("link %q", target)
		}
	})
}

func TestDiscardStagedUsesTheAttributesOfASubdirectory(t *testing.T) {
	tr, r := orcBuild(t, orcCase{})
	orcShell(t, tr.Dir, `mkdir -p sub && printf 'f.txt text eol=crlf\n' > sub/.gitattributes && printf 'a\nb\nX\nc\n' > sub/f.txt && git add -A && git -c user.name=t -c user.email=t@e.invalid commit -qm s &&
		printf 'a\r\nb\r\nc\r\n' > sub/f.txt && git add sub/f.txt && git update-index -q --really-refresh`)
	rv := pathRevert(t, r, "sub/f.txt", func(m *diff.Merged) diff.Range { return diff.Range{Start: 0, End: len(m.File.Lines)} })
	if _, err := r.DiscardStaged(context.Background(), rv); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "sub", "f.txt")); string(b) != "a\r\nb\r\nX\r\nc\r\n" {
		t.Errorf("working tree %q", b)
	}
}
