package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type orcMatrix struct {
	name     string
	c        orcCase
	pick     string
	ctx      int
	checkout bool             // the working tree file comes from a checkout of the index
	post     func(dir string) // runs after the reset
	after    string           // the working tree bytes of a written discard
	want     error            // nil: written; else the refusal
}

func orcShell(t *testing.T, dir, script string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh %q: %v %s", script, err, out)
	}
}

func TestDiscardStagedPredictsTheFileThatGitWrites(t *testing.T) {
	num := [][2]string{{"filter.num.clean", "sed 's/^[0-9]*: //'"}, {"filter.num.smudge", "awk '{print NR\": \"$0}'"}}
	sorter := [][2]string{{"filter.srt.clean", "cat"}, {"filter.srt.smudge", "sort"}}
	failSmudge := [][2]string{{"filter.bad.clean", "cat"}, {"filter.bad.smudge", "false"}, {"filter.bad.required", "true"}}
	softSmudge := [][2]string{{"filter.bad.clean", "cat"}, {"filter.bad.smudge", "false"}}
	autocrlf := [][2]string{{"core.autocrlf", "true"}}
	cases := []orcMatrix{
		{name: "a1 ident, the Id line is outside the range", checkout: true, want: ErrConversion,
			c:    orcCase{head: sp("$Id$\na\nX\nb\n"), index: sp("$Id$\na\nb\n"), work: sp(""), attrs: "f.txt ident\n"},
			pick: "X", ctx: -1},
		{name: "a1b ident, the Id line is outside the patch context", checkout: true, want: ErrConversion,
			c:    orcCase{head: sp("$Id$\n1\n2\n3\n4\n5\n6\na\nX\nb\n"), index: sp("$Id$\n1\n2\n3\n4\n5\n6\na\nb\n"), work: sp(""), attrs: "f.txt ident\n"},
			pick: "X", ctx: 1},
		{name: "a2 a smudge numbers the lines", checkout: true, want: ErrConversion,
			c:    orcCase{head: sp("a\nX\nb\n"), index: sp("a\nb\n"), work: sp(""), attrs: "f.txt filter=num\n", cfg: num},
			pick: "X", ctx: -1},
		{name: "a3 a smudge sorts the lines", checkout: true, want: ErrConversion,
			c:    orcCase{head: sp("m\na\nb\n"), index: sp("a\nb\n"), work: sp(""), attrs: "f.txt filter=srt\n", cfg: sorter},
			pick: "m", ctx: -1},
		{name: "b1 autocrlf true, the restored line has CRLF in the blob", want: ErrConversion,
			c:   orcCase{head: sp("a\nb\nX\r\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\r\nb\r\nc\r\n"), cfg: autocrlf},
			ctx: -1},
		{name: "b1p the same with context 1", want: ErrConversion,
			c:   orcCase{head: sp("1\n2\n3\n4\na\nb\nX\r\nc\n"), index: sp("1\n2\n3\n4\na\nb\nc\n"), work: sp("1\r\n2\r\n3\r\n4\r\na\r\nb\r\nc\r\n"), cfg: autocrlf},
			ctx: 1},
		{name: "b1t text=auto eol=crlf, the restored line has CRLF in the blob", want: ErrConversion,
			c:   orcCase{head: sp("a\nb\nX\r\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\r\nb\r\nc\r\n"), attrs: "f.txt text=auto eol=crlf\n"},
			ctx: -1},
		{name: "b1e text eol=crlf, git converts the CR line too", after: "a\r\nb\r\nX\r\nc\r\n",
			c:   orcCase{head: sp("a\nb\nX\r\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\r\nb\r\nc\r\n"), attrs: "f.txt text eol=crlf\n"},
			ctx: -1},
		{name: "b1c autocrlf true, the restored line has a lone CR", want: ErrConversion,
			c:   orcCase{head: sp("a\nb\nX\rY\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\r\nb\r\nc\r\n"), cfg: autocrlf},
			ctx: -1},
		{name: "b2 autocrlf true, CRLF file, staged removal restored", after: "a\r\nb\r\nX\r\nc\r\n",
			c:    orcCase{head: sp("a\nb\nX\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\r\nb\r\nc\r\n"), cfg: autocrlf},
			pick: "X", ctx: -1},
		{name: "b2a autocrlf true, CRLF file, staged add removed", after: "a\r\nb\r\nc\r\n",
			c:    orcCase{head: sp("a\nb\nc\n"), index: sp("a\nb\nX\nc\n"), work: sp("a\r\nb\r\nX\r\nc\r\n"), cfg: autocrlf},
			pick: "X", ctx: -1},
		{name: "b3 autocrlf true, CRLF committed: the clean content is not the file", want: ErrConversion,
			c:   orcCase{head: sp("a\r\nb\r\nc\r\n"), index: sp("a\r\nb\r\nX\r\nc\r\n"), work: sp("a\r\nb\r\nX\r\nc\r\n"), cfg: autocrlf},
			ctx: -1},
		{name: "b3b autocrlf input, CRLF committed", want: ErrConversion,
			c:   orcCase{head: sp("a\r\nb\r\nc\r\n"), index: sp("a\r\nb\r\nX\r\nc\r\n"), work: sp("a\r\nb\r\nX\r\nc\r\n"), cfg: [][2]string{{"core.autocrlf", "input"}}},
			ctx: -1},
		{name: "d1 text=auto eol=crlf, the taken line has a lone CR", want: ErrConversion,
			c:   orcCase{head: sp("a\nd\n"), index: sp("a\nb\rc\nd\n"), work: sp("a\nb\rc\nd\n"), attrs: "f.txt text=auto eol=crlf\n"},
			ctx: -1},
		{name: "d2 autocrlf true, the taken line has a lone CR", want: ErrConversion,
			c:   orcCase{head: sp("a\nd\n"), index: sp("a\nb\rc\nd\n"), work: sp("a\nb\rc\nd\n"), cfg: autocrlf},
			ctx: -1},
		{name: "e1 UTF-16 from a checkout", checkout: true,
			c:    orcCase{head: sp("a\nb\nc\n"), index: sp("a\nb\nX\nc\n"), work: sp(""), attrs: "f.txt text working-tree-encoding=UTF-16\n"},
			pick: "X", ctx: -1, after: "HEAD-SMUDGED"},
		{name: "e2 UTF-16LE with a BOM", after: "\xff\xfea\x00\n\x00b\x00\n\x00c\x00\n\x00",
			c: orcCase{head: sp("a\nb\nc\n"), index: sp("a\nb\nX\nc\n"), work: sp("\xff\xfea\x00\n\x00b\x00\n\x00X\x00\n\x00c\x00\n\x00"),
				attrs: "f.txt text working-tree-encoding=UTF-16\n"},
			pick: "X", ctx: -1},
		{name: "e3 UTF-16LE-BOM, a line in partial context", after: "\xff\xfe1\x00\n\x002\x00\n\x003\x00\n\x00a\x00\n\x00X\x00\n\x00b\x00\n\x00",
			c: orcCase{head: sp("1\n2\n3\na\nX\nb\n"), index: sp("1\n2\n3\na\nb\n"), work: sp("\xff\xfe1\x00\n\x002\x00\n\x003\x00\n\x00a\x00\n\x00b\x00\n\x00"),
				attrs: "f.txt text working-tree-encoding=UTF-16LE-BOM\n"},
			pick: "X", ctx: 1},
		{name: "e4 UTF-16LE-BOM with eol=crlf", after: "\xff\xfea\x00\r\x00\n\x00b\x00\r\x00\n\x00c\x00\r\x00\n\x00",
			c: orcCase{head: sp("a\nb\nc\n"), index: sp("a\nb\nX\nc\n"), work: sp("\xff\xfea\x00\r\x00\n\x00b\x00\r\x00\n\x00X\x00\r\x00\n\x00c\x00\r\x00\n\x00"),
				attrs: "f.txt text eol=crlf working-tree-encoding=UTF-16LE-BOM\n"},
			pick: "X", ctx: -1},
		{name: "f2 a required filter, smudge fails", want: ErrConversion,
			c:    orcCase{head: sp("a\nb\nX\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\nb\nc\n"), attrs: "f.txt filter=bad\n", cfg: failSmudge},
			pick: "X", ctx: -1},
		{name: "f3 an optional filter, smudge fails: git writes the content as it is", after: "a\nb\nX\nc\n",
			c:    orcCase{head: sp("a\nb\nX\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\nb\nc\n"), attrs: "f.txt filter=bad\n", cfg: softSmudge},
			pick: "X", ctx: -1},
		{name: "g1 eol=crlf leaves the working tree copy of .gitattributes: the unstaged rows replace each line", after: "X\na\r\nb\r\nc\r\n",
			c:    orcCase{head: sp("a\nb\nX\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\r\nb\r\nc\r\n"), attrs: "f.txt text eol=crlf\n"},
			post: func(dir string) { os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("# none\n"), 0o644) },
			pick: "X", ctx: -1},
		{name: "g2 eol=crlf comes only in the working tree copy of .gitattributes", after: "a\r\nb\r\nX\r\nc\r\n",
			c: orcCase{head: sp("a\nb\nX\nc\n"), index: sp("a\nb\nc\n"), work: sp("a\r\nb\r\nc\r\n"), attrs: "# none\n"},
			post: func(dir string) {
				os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("f.txt text eol=crlf\n"), 0o644)
			},
			pick: "X", ctx: -1},
		{name: "h1 rename, the attribute is on the new path only", after: "a\r\nb\r\nX\r\nc\r\nd\r\ne\r\n",
			c: orcCase{head: sp("a\nb\nX\nc\nd\ne\n"), headPath: "old.txt", index: sp("a\nb\nc\nd\ne\n"), work: sp("a\r\nb\r\nc\r\nd\r\ne\r\n"),
				attrs: "f.txt text eol=crlf\n"},
			pick: "X", ctx: -1},
		{name: "h2 rename, the attribute is on the old path only", after: "a\nb\nX\nc\nd\ne\n",
			c: orcCase{head: sp("a\nb\nX\nc\nd\ne\n"), headPath: "old.txt", index: sp("a\nb\nc\nd\ne\n"), work: sp("a\nb\nc\nd\ne\n"),
				attrs: "old.txt text eol=crlf\n"},
			pick: "X", ctx: -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr, r := orcBuild(t, tc.c)
			orcReset(t, tr.Dir, tc.c)
			if tc.checkout {
				orcShell(t, tr.Dir, "rm -f f.txt && git checkout -- f.txt && git update-index -q --really-refresh")
			}
			if tc.post != nil {
				tc.post(tr.Dir)
			}
			ctx := context.Background()
			m, _, err := orcLoad(ctx, r, tc.ctx)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			rg, ok := orcTake(m, tc.pick)
			if !ok {
				t.Fatalf("no staged row %q\n%s", tc.pick, orcRows(m))
			}
			rv, err := m.RevertPatch(rg)
			if err != nil {
				t.Fatalf("RevertPatch: %v\n%s", err, orcRows(m))
			}
			before, _, _ := orcRead(tr.Dir)
			wasIndex, _, _ := orcIndex(t, tr.Dir)
			_, derr := r.DiscardStaged(ctx, rv)
			gotWork, _, _ := orcRead(tr.Dir)
			gotIndex, _, _ := orcIndex(t, tr.Dir)
			t.Logf("decision %v\nbefore %q\nafter  %q\nindex  %q", derr, before, gotWork, gotIndex)
			if tc.want != nil {
				if !errors.Is(derr, tc.want) {
					t.Errorf("error %v, want %v\n%s", derr, tc.want, orcRows(m))
				}
				if gotWork != before || gotIndex != wasIndex {
					t.Errorf("the refusal wrote: working tree %q, index %q", gotWork, gotIndex)
				}
				return
			}
			if derr != nil {
				t.Fatalf("DiscardStaged: %v\n%s", derr, orcRows(m))
			}
			want := tc.after
			if want == "HEAD-SMUDGED" {
				want = orcMust(t, tr.Dir, "", "cat-file", "--filters", "--path=f.txt", "HEAD:f.txt")
			}
			if gotWork != want {
				t.Errorf("working tree %q, want %q", gotWork, want)
			}
			if headBlob := strings.TrimRight(orcMust(t, tr.Dir, "", "show", "HEAD:"+tc.c.hp()), "\n"); strings.TrimRight(gotIndex, "\n") != headBlob {
				t.Errorf("index %q, want the rows of HEAD %q", gotIndex, headBlob)
			}
		})
	}
}
