package git

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

const renameBody = "line one of the file\nline two of the file\nline three of the file\nline four of the file\nline five of the file\n"

type changeCase struct {
	name  string
	setup func(t *testing.T, tr *testutil.Repo)
	want  []ChangeEntry
	// staging and typeChange hold one hand-written value for each entry of want.
	staging    []Staging
	typeChange []bool
}

func fc(status byte, path string) *FileChange { return &FileChange{Path: path, Status: status} }

func rename(old, path string) *FileChange { return &FileChange{Path: path, OldPath: old, Status: 'R'} }

func baseCommit(tr *testutil.Repo) {
	tr.Write("f.txt", "1\n2\n3\n")
	tr.Write("sub/g.txt", "g\n")
	tr.Write("r.txt", renameBody)
	tr.Write("bin.dat", "a\x00b\n")
	tr.Commit("base")
}

func changeCases() []changeCase {
	one := func(letter byte, path string, s, u *FileChange) []ChangeEntry {
		return []ChangeEntry{{Path: path, Status: letter, Staged: s, Unstaged: u}}
	}
	edit := func(tr *testutil.Repo, content string) { tr.Write("f.txt", content) }
	return []changeCase{
		{name: "M staged", staging: []Staging{AllStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { edit(tr, "1\nx\n3\n"); tr.Git("add", "f.txt") },
			want: one('M', "f.txt", fc('M', "f.txt"), nil)},
		{name: "M unstaged", staging: []Staging{NothingStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { edit(tr, "1\nx\n3\n") },
			want: one('M', "f.txt", nil, fc('M', "f.txt"))},
		{name: "MM", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			edit(tr, "1\nx\n3\n")
			tr.Git("add", "f.txt")
			edit(tr, "1\nx\ny\n")
		},
			want: one('M', "f.txt", fc('M', "f.txt"), fc('M', "f.txt"))},
		{name: "A staged", staging: []Staging{AllStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Write("n.txt", "n\n"); tr.Git("add", "n.txt") },
			want: one('A', "n.txt", fc('A', "n.txt"), nil)},
		{name: "AM", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Write("n.txt", "n\n")
			tr.Git("add", "n.txt")
			tr.Write("n.txt", "n\nm\n")
		},
			want: one('A', "n.txt", fc('A', "n.txt"), fc('M', "n.txt"))},
		{name: "untracked", staging: []Staging{NothingStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Write("n.txt", "n\n") },
			want: one('?', "n.txt", nil, fc('?', "n.txt"))},
		{name: "D staged", staging: []Staging{AllStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Git("rm", "-q", "f.txt") },
			want: one('D', "f.txt", fc('D', "f.txt"), nil)},
		{name: "D unstaged", staging: []Staging{NothingStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Remove("f.txt") },
			want: one('D', "f.txt", nil, fc('D', "f.txt"))},
		{name: "MD", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			edit(tr, "1\nx\n3\n")
			tr.Git("add", "f.txt")
			tr.Remove("f.txt")
		},
			want: one('D', "f.txt", fc('M', "f.txt"), fc('D', "f.txt"))},
		{name: "AD", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Write("n.txt", "n\n")
			tr.Git("add", "n.txt")
			tr.Remove("n.txt")
		},
			want: one('D', "n.txt", fc('A', "n.txt"), fc('D', "n.txt"))},
		{name: "R staged", staging: []Staging{AllStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Git("mv", "r.txt", "r2.txt") },
			want: one('R', "r2.txt", rename("r.txt", "r2.txt"), nil)},
		{name: "RM", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Git("mv", "r.txt", "r2.txt")
			tr.Write("r2.txt", renameBody+"six\n")
		},
			want: one('R', "r2.txt", rename("r.txt", "r2.txt"), fc('M', "r2.txt"))},
		{name: "RD", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Git("mv", "r.txt", "r2.txt"); tr.Remove("r2.txt") },
			want: one('D', "r2.txt", rename("r.txt", "r2.txt"), fc('D', "r2.txt"))},
		{name: "D staged and untracked", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Git("rm", "-q", "f.txt"); edit(tr, "new\n") },
			want: one('M', "f.txt", fc('D', "f.txt"), fc('?', "f.txt"))},
		{name: "subdirectory", staging: []Staging{AllStaged, NothingStaged}, typeChange: []bool{false, false}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Write("sub/g.txt", "g2\n")
			tr.Git("add", "sub/g.txt")
			tr.Write("sub/h.txt", "h\n")
		},
			want: []ChangeEntry{
				{Path: "sub/g.txt", Status: 'M', Staged: fc('M', "sub/g.txt")},
				{Path: "sub/h.txt", Status: '?', Unstaged: fc('?', "sub/h.txt")},
			}},
		{name: "type change unstaged", staging: []Staging{NothingStaged}, typeChange: []bool{true}, setup: func(t *testing.T, tr *testutil.Repo) { tr.Remove("f.txt"); symlink(t, tr, "f.txt") },
			want: one('T', "f.txt", nil, fc('T', "f.txt"))},
		{name: "type change staged", staging: []Staging{AllStaged}, typeChange: []bool{true}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
			tr.Git("add", "f.txt")
		},
			want: one('T', "f.txt", fc('T', "f.txt"), nil)},
		{name: "type change staged then edited", staging: []Staging{PartlyStaged}, typeChange: []bool{true}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
			tr.Git("add", "f.txt")
			tr.Remove("f.txt")
			tr.Write("f.txt", "back\n")
		}, want: one('T', "f.txt", fc('T', "f.txt"), fc('T', "f.txt"))},
		{name: "binary staged then changed", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Write("bin.dat", "a\x00c\n")
			tr.Git("add", "bin.dat")
			tr.Write("bin.dat", "a\x00d\n")
		}, want: one('M', "bin.dat", fc('M', "bin.dat"), fc('M', "bin.dat"))},
		{name: "mode staged and unstaged", staging: []Staging{PartlyStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			chmod(t, tr, "f.txt", 0o755)
			tr.Git("add", "f.txt")
			chmod(t, tr, "f.txt", 0o644)
		}, want: one('M', "f.txt", fc('M', "f.txt"), fc('M', "f.txt"))},
		{name: "mode staged only", staging: []Staging{AllStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) { chmod(t, tr, "f.txt", 0o755); tr.Git("add", "f.txt") },
			want: one('M', "f.txt", fc('M', "f.txt"), nil)},
		{name: "submodule new commit", staging: []Staging{NothingStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			sub := testutil.NewRepo(t)
			sub.Write("f.txt", "f\n")
			sub.Commit("sub")
			tr.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", sub.Dir, "sm")
			tr.Commit("add submodule")
			tr.Write("sm/f.txt", "changed\n")
			tr.Git("-C", "sm", "commit", "-q", "-am", "next")
		}, want: one('M', "sm", nil, fc('M', "sm"))},
		{name: "two files sorted", staging: []Staging{NothingStaged, NothingStaged, NothingStaged}, typeChange: []bool{false, false, false}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Write("z.txt", "z\n")
			tr.Write("a.txt", "a\n")
			edit(tr, "1\nx\n3\n")
		},
			want: []ChangeEntry{
				{Path: "a.txt", Status: '?', Unstaged: fc('?', "a.txt")},
				{Path: "f.txt", Status: 'M', Unstaged: fc('M', "f.txt")},
				{Path: "z.txt", Status: '?', Unstaged: fc('?', "z.txt")},
			}},
		{name: "AT", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Write("n.txt", "n\n")
			tr.Git("add", "n.txt")
			tr.Remove("n.txt")
			symlink(t, tr, "n.txt")
		}, want: one('A', "n.txt", fc('A', "n.txt"), fc('T', "n.txt")), staging: []Staging{PartlyStaged}, typeChange: []bool{true}},
		{name: "RT", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Git("mv", "r.txt", "r2.txt")
			tr.Remove("r2.txt")
			symlink(t, tr, "r2.txt")
		}, want: one('R', "r2.txt", rename("r.txt", "r2.txt"), fc('T', "r2.txt")), staging: []Staging{PartlyStaged}, typeChange: []bool{true}},
		{name: "MT", setup: func(t *testing.T, tr *testutil.Repo) {
			edit(tr, "1\nx\n3\n")
			tr.Git("add", "f.txt")
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
		}, want: one('T', "f.txt", fc('M', "f.txt"), fc('T', "f.txt")), staging: []Staging{PartlyStaged}, typeChange: []bool{true}},
		{name: "TM", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
			tr.Git("add", "f.txt")
			symlinkTo(t, tr, "other", "f.txt")
		}, want: one('T', "f.txt", fc('T', "f.txt"), fc('M', "f.txt")), staging: []Staging{PartlyStaged}, typeChange: []bool{true}},
		{name: "symlink retarget staged then symlink to file", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
			tr.Commit("symlink")
			symlinkTo(t, tr, "other", "f.txt")
			tr.Git("add", "f.txt")
			tr.Remove("f.txt")
			tr.Write("f.txt", "file\n")
		}, want: one('T', "f.txt", fc('M', "f.txt"), fc('T', "f.txt")), staging: []Staging{PartlyStaged}, typeChange: []bool{true}},
		{name: "symlink to file unstaged", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
			tr.Commit("symlink")
			tr.Remove("f.txt")
			tr.Write("f.txt", "file\n")
		}, want: one('T', "f.txt", nil, fc('T', "f.txt")), staging: []Staging{NothingStaged}, typeChange: []bool{true}},
		{name: "symlink to file staged", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
			tr.Commit("symlink")
			tr.Remove("f.txt")
			tr.Write("f.txt", "file\n")
			tr.Git("add", "f.txt")
		}, want: one('T', "f.txt", fc('T', "f.txt"), nil), staging: []Staging{AllStaged}, typeChange: []bool{true}},
		{name: "TT", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			symlink(t, tr, "f.txt")
			tr.Commit("symlink")
			tr.Remove("f.txt")
			tr.Write("f.txt", "file\n")
			tr.Git("add", "f.txt")
			symlinkTo(t, tr, "other", "f.txt")
		}, want: one('T', "f.txt", fc('T', "f.txt"), fc('T', "f.txt")), staging: []Staging{PartlyStaged}, typeChange: []bool{true}},
		{name: "file to submodule staged", setup: func(t *testing.T, tr *testutil.Repo) {
			sub := testutil.NewRepo(t)
			sub.Write("s.txt", "s\n")
			sub.Commit("sub")
			tr.Git("rm", "-q", "f.txt")
			tr.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", sub.Dir, "f.txt")
		}, want: []ChangeEntry{
			{Path: ".gitmodules", Status: 'A', Staged: fc('A', ".gitmodules")},
			{Path: "f.txt", Status: 'T', Staged: fc('T', "f.txt")},
		}, staging: []Staging{AllStaged, AllStaged}, typeChange: []bool{false, true}},
		{name: "file to submodule unstaged", setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Remove("f.txt")
			tr.Git("clone", "-q", ".", "f.txt")
		}, want: one('T', "f.txt", nil, fc('T', "f.txt")), staging: []Staging{NothingStaged}, typeChange: []bool{true}},
		{name: "conflict", staging: []Staging{NothingStaged}, typeChange: []bool{false}, setup: func(t *testing.T, tr *testutil.Repo) {
			tr.Git("switch", "-q", "-c", "other")
			edit(tr, "1\nother\n3\n")
			tr.Commit("other")
			tr.Git("switch", "-q", "main")
			edit(tr, "1\nmain\n3\n")
			tr.Commit("main")
			if _, err := tr.GitErr("merge", "other"); err == nil {
				t.Fatal("the merge did not conflict")
			}
		}, want: []ChangeEntry{{Path: "f.txt", Status: 'U', Unstaged: fc('U', "f.txt"), Conflict: true}}},
	}
}

func symlink(t *testing.T, tr *testutil.Repo, path string) { symlinkTo(t, tr, "target", path) }

func symlinkTo(t *testing.T, tr *testutil.Repo, target, path string) {
	t.Helper()
	full := filepath.Join(tr.Dir, path)
	os.Remove(full)
	if err := os.Symlink(target, full); err != nil {
		t.Skipf("no symlink support: %v", err)
	}
}

func chmod(t *testing.T, tr *testutil.Repo, path string, mode os.FileMode) {
	if err := os.Chmod(filepath.Join(tr.Dir, path), mode); err != nil {
		t.Fatal(err)
	}
}

func openChangeRepo(t *testing.T, setup func(t *testing.T, tr *testutil.Repo)) (*testutil.Repo, *Repo) {
	t.Helper()
	isolate(t)
	tr := testutil.NewRepo(t)
	baseCommit(tr)
	setup(t, tr)
	return tr, open(t, tr.Dir)
}

func readChanges(t *testing.T, r *Repo) Changes {
	t.Helper()
	c, err := r.Changes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestChangeEntries builds each repository one time and checks the entries and the diffs on it.
func TestChangeEntries(t *testing.T) {
	ctx := context.Background()
	for _, c := range changeCases() {
		t.Run(c.name, func(t *testing.T) {
			_, r := openChangeRepo(t, c.setup)
			ch := readChanges(t, r)
			if !reflect.DeepEqual(ch.Entries, c.want) {
				t.Fatalf("entries = %s\nwant %s", dump(ch.Entries), dump(c.want))
			}
			for i, e := range ch.Entries {
				if got := e.Staging(); got != c.staging[i] {
					t.Errorf("%s: staging = %v, want %v", e.Path, got, c.staging[i])
				}
				if got := e.TypeChange(); got != c.typeChange[i] {
					t.Errorf("%s: TypeChange = %v, want %v", e.Path, got, c.typeChange[i])
				}
				d, err := r.ChangeDiff(ctx, ch, e, 3)
				if err != nil {
					t.Fatal(err)
				}
				for _, side := range []struct {
					name string
					got  string
					pair Pair
					f    *FileChange
				}{
					{"staged", d.Staged, sides(Ref("HEAD"), Index()), e.Staged},
					{"unstaged", d.Unstaged, sides(Index(), Worktree()), e.Unstaged},
				} {
					if side.f == nil {
						if side.got != "" {
							t.Errorf("%s %s: diff = %q, want empty", e.Path, side.name, side.got)
						}
						continue
					}
					want, err := r.FileDiff(ctx, resolve(t, r, side.pair), *side.f, 3)
					if err != nil {
						t.Fatal(err)
					}
					if side.got == "" || maskIndex(side.got) != maskIndex(string(want)) {
						t.Errorf("%s %s: diff = %q\nwant %q", e.Path, side.name, side.got, want)
					}
				}
				checkMerge(t, e, d)
			}
		})
	}
}

func dump(es []ChangeEntry) string {
	var b strings.Builder
	for _, e := range es {
		fmt.Fprintf(&b, "\n{%s %c staged=%+v unstaged=%+v conflict=%v}", e.Path, e.Status, e.Staged, e.Unstaged, e.Conflict)
	}
	return b.String()
}

func TestChangeEntriesUnborn(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "a.txt")
	tr.Write("a.txt", "a\nmore\n")
	r := open(t, tr.Dir)
	ch := readChanges(t, r)
	got := ch.Entries
	want := []ChangeEntry{
		{Path: "a.txt", Status: 'A', Staged: fc('A', "a.txt"), Unstaged: fc('M', "a.txt")},
		{Path: "b.txt", Status: '?', Unstaged: fc('?', "b.txt")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %s\nwant %s", dump(got), dump(want))
	}
	for _, e := range got {
		d, err := r.ChangeDiff(context.Background(), ch, e, 3)
		if err != nil {
			t.Fatal(err)
		}
		checkMerge(t, e, d)
	}
}

func TestChangeEntriesNoCopyWithRenameOnly(t *testing.T) {
	_, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {
		tr.Write("copy.txt", renameBody)
		tr.Git("add", "copy.txt")
	})
	got := readChanges(t, r).Entries
	if len(got) != 1 || got[0].Status != 'A' || got[0].Staged.OldPath != "" {
		t.Fatalf("entries = %s", dump(got))
	}
}

func filesOf(t *testing.T, r *Repo, p Pair) map[string]FileChange {
	t.Helper()
	rp := resolve(t, r, p)
	files, err := r.Files(context.Background(), rp)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]FileChange{}
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func TestChangeEntriesProperty(t *testing.T) {
	names := []string{"a.txt", "b.txt", "d/c.txt", "d/e.txt"}
	for seed := uint64(1); seed <= 12; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, 7))
			isolate(t)
			tr := testutil.NewRepo(t)
			for _, n := range names {
				tr.Write(n, renameBody+n+"\n")
			}
			tr.Commit("base")
			for i := 0; i < 5; i++ {
				n := names[rng.IntN(len(names))]
				switch rng.IntN(6) {
				case 0:
					tr.Write(n, fmt.Sprintf("%s%d\n", renameBody, rng.IntN(1000)))
				case 1:
					tr.Remove(n)
				case 2:
					tr.GitErr("add", "-A", "--", n)
				case 3:
					tr.GitErr("mv", n, "m"+n[len(n)-5:])
				case 4:
					tr.Write("new"+fmt.Sprint(rng.IntN(3))+".txt", "new\n")
				case 5:
					tr.GitErr("rm", "-q", "--", n)
				}
			}
			r := open(t, tr.Dir)
			got := readChanges(t, r).Entries
			staged, unstaged := filesOf(t, r, sides(Ref("HEAD"), Index())), filesOf(t, r, sides(Index(), Worktree()))
			var wantPaths, gotPaths []string
			for p := range staged {
				wantPaths = append(wantPaths, p)
			}
			for p := range unstaged {
				if _, ok := staged[p]; !ok {
					wantPaths = append(wantPaths, p)
				}
			}
			slices.Sort(wantPaths)
			for _, e := range got {
				gotPaths = append(gotPaths, e.Path)
				if want, ok := staged[e.Path]; ok != (e.Staged != nil) || ok && *e.Staged != want {
					t.Errorf("%s: staged = %+v, want %+v", e.Path, e.Staged, want)
				}
				if want, ok := unstaged[e.Path]; ok != (e.Unstaged != nil) || ok && *e.Unstaged != want {
					t.Errorf("%s: unstaged = %+v, want %+v", e.Path, e.Unstaged, want)
				}
			}
			if !slices.Equal(gotPaths, wantPaths) {
				t.Fatalf("paths = %v, want %v", gotPaths, wantPaths)
			}
		})
	}
}

var indexLine = regexp.MustCompile(`(?m)^index [0-9a-f]+\.\.[0-9a-f]+`)

func maskIndex(s string) string { return indexLine.ReplaceAllString(s, "index X..Y") }

func checkMerge(t *testing.T, e ChangeEntry, d ChangeDiff) {
	t.Helper()
	parse := func(raw string) *diff.File {
		if raw == "" {
			return nil
		}
		f, err := diff.Parse([]byte(raw))
		if err != nil {
			t.Fatalf("%s: parse: %v", e.Path, err)
		}
		return &f
	}
	staged, unstaged := parse(d.Staged), parse(d.Unstaged)
	parsedT := staged != nil && staged.Status == 'T' || unstaged != nil && unstaged.Status == 'T'
	if parsedT != e.TypeChange() {
		t.Errorf("%s: TypeChange = %v, but a parsed side has status T: %v", e.Path, e.TypeChange(), parsedT)
	}
	m, err := diff.Merge(staged, unstaged)
	t.Logf("%s: name-status %s/%s, parsed %s/%s, merge error: %v", e.Path, letter(e.Staged), letter(e.Unstaged), parsedStatus(staged), parsedStatus(unstaged), err)
	if parsedT {
		if !errors.Is(err, diff.ErrTypeChange) {
			t.Errorf("%s: merge error = %v, want ErrTypeChange", e.Path, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("%s: merge: %v", e.Path, err)
	}
	if m.File.Status != e.Status && !e.Conflict && e.Status != '?' {
		t.Errorf("%s: merged status = %c, want %c", e.Path, m.File.Status, e.Status)
	}
}

func letter(f *FileChange) string {
	if f == nil {
		return "-"
	}
	return string(f.Status)
}

func parsedStatus(f *diff.File) string {
	if f == nil {
		return "-"
	}
	return string(f.Status)
}

func TestChangeDiffFullIndex(t *testing.T) {
	ctx := context.Background()
	_, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {
		tr.Write("f.txt", "1\nx\n3\n")
		tr.Git("add", "f.txt")
		tr.Write("f.txt", "1\nx\ny\n")
	})
	ch := readChanges(t, r)
	if len(ch.Entries) != 1 {
		t.Fatalf("entries = %s", dump(ch.Entries))
	}
	d, err := r.ChangeDiff(ctx, ch, ch.Entries[0], 3)
	if err != nil {
		t.Fatal(err)
	}
	full := regexp.MustCompile(`(?m)^index [0-9a-f]{40}\.\.[0-9a-f]{40} `)
	for _, raw := range []string{d.Staged, d.Unstaged} {
		if !full.MatchString(raw) {
			t.Errorf("no full index line in %q", raw)
		}
	}
	short := regexp.MustCompile(`(?m)^index [0-9a-f]{7,12}\.\.[0-9a-f]{7,12} `)
	for _, p := range []Pair{sides(Ref("HEAD"), Index()), sides(Index(), Worktree())} {
		if out := fileDiff(t, r, p, "f.txt", 3); !short.MatchString(out) || full.MatchString(out) {
			t.Errorf("FileDiff has not the abbreviated ids: %q", out)
		}
	}
}

func TestChangeDiffErrors(t *testing.T) {
	ctx := context.Background()
	filler := strings.Repeat("filler line of the file\n", 25)
	big := func(c string) string { return strings.Repeat(c, 2000) + "\n" }
	for _, c := range []struct {
		name                     string
		setup                    func(t *testing.T, tr *testutil.Repo)
		wantStaged, wantUnstaged bool
	}{
		{"unstaged side too large", func(t *testing.T, tr *testutil.Repo) {
			tr.Write("g.txt", big("a")+filler)
			tr.Commit("g")
			tr.Write("g.txt", big("a")+filler+"staged\n")
			tr.Git("add", "g.txt")
			tr.Write("g.txt", big("b")+filler+"staged\n")
		}, true, false},
		{"staged side too large", func(t *testing.T, tr *testutil.Repo) {
			tr.Write("g.txt", filler)
			tr.Commit("g")
			tr.Write("g.txt", big("a")+filler)
			tr.Git("add", "g.txt")
			tr.Write("g.txt", big("a")+filler+"unstaged\n")
		}, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, r := openChangeRepo(t, c.setup)
			r.diffCap = 600
			ch := readChanges(t, r)
			if len(ch.Entries) != 1 {
				t.Fatalf("entries = %s", dump(ch.Entries))
			}
			d, err := r.ChangeDiff(ctx, ch, ch.Entries[0], 3)
			if !errors.Is(err, ErrTooLarge) {
				t.Fatalf("err = %v, want ErrTooLarge", err)
			}
			if (d.Staged != "") != c.wantStaged || (d.Unstaged != "") != c.wantUnstaged {
				t.Errorf("staged %dB, unstaged %dB", len(d.Staged), len(d.Unstaged))
			}
		})
	}
}

func TestChangeDiffNoResolve(t *testing.T) {
	_, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {
		tr.Write("f.txt", "1\nx\n3\n")
		tr.Git("add", "f.txt")
		tr.Write("f.txt", "1\nx\ny\n")
	})
	ch := readChanges(t, r)
	var calls []string
	orig := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		calls = append(calls, strings.Join(args[len(fixedOptions):], " "))
		return orig(ctx, dir, args)
	}
	if _, err := r.ChangeDiff(context.Background(), ch, ch.Entries[0], 3); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls {
		if !strings.HasPrefix(c, "cat-file ") && !strings.Contains(c, " diff ") {
			t.Errorf("ChangeDiff ran a command that is not a diff read: %q", c)
		}
	}
}

func TestResolveChangesPairLikeHeadAgainstWorktree(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a.txt", "one\n")
	head := tr.Commit("root")
	r := open(t, tr.Dir)
	ctx := context.Background()
	pair := Pair{Kind: PairChanges, Base: Ref("HEAD"), Compare: Worktree()}
	got, err := r.Resolve(ctx, pair)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := r.Resolve(ctx, Pair{Kind: PairSides, Base: Ref("HEAD"), Compare: Worktree()})
	if err != nil {
		t.Fatal(err)
	}
	if got.Pair != pair || got.BaseRev != plain.BaseRev || got.BaseRev != head || got.CompareRev != "" || !got.Untracked || !reflect.DeepEqual(got.Args, plain.Args) {
		t.Errorf("got %+v, plain %+v, head %s", got, plain, head)
	}
}

func TestResolveChangesPairOnUnbornHead(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	r := open(t, tr.Dir)
	ctx := context.Background()
	got, err := r.Resolve(ctx, Pair{Kind: PairChanges, Base: Ref("HEAD"), Compare: Worktree()})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := r.EmptyTree(ctx)
	if err != nil || got.BaseRev != empty {
		t.Errorf("BaseRev %q, want the empty tree %q (%v)", got.BaseRev, empty, err)
	}
}

func TestChangesHead(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	r := open(t, tr.Dir)
	ctx := context.Background()
	empty, err := r.EmptyTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := readChanges(t, r).Head(); got != empty {
		t.Errorf("unborn Head %q, want the empty tree %q", got, empty)
	}
	tr.Write("a.txt", "a\n")
	tr.Commit("first")
	first := strings.TrimSpace(tr.Git("rev-parse", "HEAD"))
	if got := readChanges(t, r).Head(); got != first {
		t.Errorf("Head %q, want %q", got, first)
	}
	tr.Write("a.txt", "b\n")
	tr.Commit("second")
	if got := readChanges(t, r).Head(); got == first || got != strings.TrimSpace(tr.Git("rev-parse", "HEAD")) {
		t.Errorf("Head %q after a second commit", got)
	}
}

func TestChangeEntryEqualComparesByValue(t *testing.T) {
	base := ChangeEntry{Path: "f", Status: 'M', Staged: fc('M', "f"), Unstaged: fc('M', "f")}
	same := ChangeEntry{Path: "f", Status: 'M', Staged: fc('M', "f"), Unstaged: fc('M', "f")}
	if !base.Equal(same) {
		t.Error("equal values differ")
	}
	for name, o := range map[string]ChangeEntry{
		"path":           {Path: "g", Status: 'M', Staged: fc('M', "f"), Unstaged: fc('M', "f")},
		"status":         {Path: "f", Status: 'T', Staged: fc('M', "f"), Unstaged: fc('M', "f")},
		"conflict":       {Path: "f", Status: 'M', Staged: fc('M', "f"), Unstaged: fc('M', "f"), Conflict: true},
		"staged nil":     {Path: "f", Status: 'M', Unstaged: fc('M', "f")},
		"unstaged nil":   {Path: "f", Status: 'M', Staged: fc('M', "f")},
		"staged status":  {Path: "f", Status: 'M', Staged: fc('A', "f"), Unstaged: fc('M', "f")},
		"staged old":     {Path: "f", Status: 'M', Staged: rename("e", "f"), Unstaged: fc('M', "f")},
		"unstaged path":  {Path: "f", Status: 'M', Staged: fc('M', "f"), Unstaged: fc('M', "g")},
		"unstaged state": {Path: "f", Status: 'M', Staged: fc('M', "f"), Unstaged: fc('D', "f")},
	} {
		if base.Equal(o) || o.Equal(base) {
			t.Errorf("%s: entries are equal", name)
		}
	}
	if (ChangeEntry{Path: "f"}).Equal(ChangeEntry{Path: "f", Staged: fc('M', "f")}) {
		t.Error("nil and non-nil sides are equal")
	}
}

func TestChangesEntryFindsAPath(t *testing.T) {
	_, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) { tr.Write("f.txt", "x\n") })
	c := readChanges(t, r)
	if e, ok := c.Entry("f.txt"); !ok || e.Path != "f.txt" {
		t.Errorf("entry %+v %v", e, ok)
	}
	if _, ok := c.Entry("nope"); ok {
		t.Error("an unknown path has an entry")
	}
}

func TestPathIdentityTracksTheIndexAndTheWorkingTree(t *testing.T) {
	tr, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {})
	ctx := context.Background()
	id := func(paths ...string) string {
		t.Helper()
		s, err := r.PathIdentity(ctx, paths...)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := id("f.txt", "r.txt")
	if id("f.txt", "r.txt") != first {
		t.Error("the identity changes with no change")
	}
	tr.Write("f.txt", "1\n2\n3\n4\n")
	second := id("f.txt", "r.txt")
	if second == first {
		t.Error("a new file content gives the same identity")
	}
	tr.Git("add", "f.txt")
	third := id("f.txt", "r.txt")
	if third == second {
		t.Error("an index change gives the same identity")
	}
	tr.Remove("f.txt")
	if id("f.txt", "r.txt") == third {
		t.Error("a removed file gives the same identity")
	}
}

func TestChangesIdentityTracksTheEntryThatChanged(t *testing.T) {
	tr, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {
		tr.Write("a.txt", "a\nb\n")
		tr.Write("b.txt", "a\nb\n")
		tr.Commit("two files")
		tr.Write("a.txt", "a\nB\n")
		tr.Write("b.txt", "A\nb\n")
	})
	first := readChanges(t, r)
	if first.Identity("a.txt") == "" || first.Identity("a.txt") == first.Identity("b.txt") {
		t.Fatalf("identities %q and %q", first.Identity("a.txt"), first.Identity("b.txt"))
	}
	if again := readChanges(t, r); again.Identity("a.txt") != first.Identity("a.txt") {
		t.Error("the identity changes with no change")
	}
	tr.Write("a.txt", "a\nBB\n")
	second := readChanges(t, r)
	if second.Identity("a.txt") == first.Identity("a.txt") {
		t.Error("an edit with the same status keeps the identity")
	}
	if second.Identity("b.txt") != first.Identity("b.txt") {
		t.Error("an edit of another file changes the identity")
	}
	tr.Git("add", "a.txt")
	if third := readChanges(t, r); third.Identity("a.txt") == second.Identity("a.txt") {
		t.Error("an index change keeps the identity")
	}
	if first.Identity("missing.txt") != "" {
		t.Error("a path that is not listed has an identity")
	}
}
