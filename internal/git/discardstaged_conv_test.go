package git

import (
	"context"
	"errors"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

type orcConv struct {
	name  string
	c     orcCase
	pick  string // text of the staged row to take (first match); "" = first staged-only hunk
	ctx   int
	after string // the expected working tree bytes
	index string
	// refuse tells that the staged discard must stop with ErrConversion and write nothing.
	refuse bool
}

func orcTake(m *diff.Merged, pick string) (diff.Range, bool) {
	if pick == "" {
		for _, h := range m.File.Hunks {
			if orcStagedOnly(m.File, diff.Range(h)) {
				return diff.Range(h), true
			}
		}
		return diff.Range{}, false
	}
	for i, l := range m.File.Lines {
		if l.Stage == diff.Staged && l.Text == pick {
			return diff.Range{Start: i, End: i + 1}, true
		}
	}
	return diff.Range{}, false
}

func TestDiscardStagedConversions(t *testing.T) {
	strip := [][2]string{{"filter.strip.clean", "sed 's/^SECRET=.*/SECRET=x/'"}, {"filter.strip.smudge", "cat"}}
	twinHead := "a\nb\nc\nd\nf1\na\nb\nc\nd\n"
	cases := []orcConv{
		{
			name: "autocrlf true, mixed endings, staged removal restored next to LF lines",
			c: orcCase{head: sp("a\r\nb\nX\nc\nd\r\n"), index: sp("a\r\nb\nc\nd\r\n"), work: sp("a\r\nb\nc\nd\r\n"),
				cfg: [][2]string{{"core.autocrlf", "true"}}},
			pick: "X", ctx: -1, after: "a\r\nb\nX\nc\nd\r\n", index: "a\r\nb\nX\nc\nd\r\n",
			refuse: true,
		},
		{
			name: "autocrlf input, CRLF working tree of an LF file, staged add removed",
			c: orcCase{head: sp("a\nb\nc\n"), index: sp("a\nb\nX\nc\n"), work: sp("a\r\nb\r\nX\r\nc\r\n"),
				cfg: [][2]string{{"core.autocrlf", "input"}}},
			pick: "X", ctx: -1, after: "a\r\nb\r\nc\r\n", index: "a\nb\nc\n",
			refuse: true,
		},
		{
			name: "eol=crlf attribute, one LF line in the working tree",
			c: orcCase{head: sp("a\nb\nc\nd\n"), index: sp("a\nb\nX\nc\nd\n"), work: sp("a\r\nb\r\nX\r\nc\r\nd\n"),
				attrs: "f.txt text eol=crlf\n"},
			pick: "X", ctx: -1, after: "a\r\nb\r\nc\r\nd\n", index: "a\nb\nc\nd\n",
			refuse: true,
		},
		{
			name: "autocrlf true, LF-only working tree (hash-object equal, the guard runs)",
			c: orcCase{head: sp("a\nb\nc\n"), index: sp("a\nb\nX\nc\n"), work: sp("a\nb\nX\nc\n"),
				cfg: [][2]string{{"core.autocrlf", "true"}}},
			pick: "X", ctx: -1, after: "a\nb\nc\n", index: "a\nb\nc\n",
			refuse: true,
		},
		{
			name: "working-tree-encoding UTF-16LE with BOM",
			c: orcCase{head: sp("a\nb\nc\n"), index: sp("a\nb\nX\nc\n"), work: sp("\xff\xfea\x00\n\x00b\x00\n\x00X\x00\n\x00c\x00\n\x00"),
				attrs: "f.txt text working-tree-encoding=UTF-16LE-BOM\n"},
			pick: "X", ctx: -1, after: "\xff\xfea\x00\n\x00b\x00\n\x00c\x00\n\x00", index: "a\nb\nc\n",
		},
		{
			name: "clean filter that is not a round trip: an untouched line",
			c: orcCase{head: sp("a\nSECRET=x\nb\nc\n"), index: sp("a\nSECRET=x\nb\nX\nc\n"), work: sp("a\nSECRET=hunter2\nb\nX\nc\n"),
				attrs: "f.txt filter=strip\n", cfg: strip},
			pick: "X", ctx: -1, after: "a\nSECRET=hunter2\nb\nc\n", index: "a\nSECRET=x\nb\nc\n",
			refuse: true,
		},
		{
			name: "eol=crlf twins, unstaged insert above shifts the block",
			c: orcCase{head: sp(twinHead), index: sp("a\nb\nc\nd\nf1\na\nb\nX\nc\nd\n"),
				work: sp("W\r\nW\r\na\r\nb\r\nc\r\nd\r\nf1\r\na\r\nb\r\nX\r\nc\r\nd\r\n"), attrs: "f.txt text eol=crlf\n"},
			pick: "X", ctx: -1, after: "W\r\nW\r\na\r\nb\r\nc\r\nd\r\nf1\r\na\r\nb\r\nc\r\nd\r\n", index: twinHead,
		},
		{
			name: "eol=crlf twins, unstaged change breaks the second block context",
			c: orcCase{head: sp(twinHead), index: sp("a\nb\nc\nd\nf1\na\nb\nX\nc\nd\n"),
				work: sp("a\r\nb\r\nX\r\nc\r\nd\r\nf1\r\na\r\nB\r\nX\r\nc\r\nd\r\n"), attrs: "f.txt text eol=crlf\n"},
			pick: "X", ctx: 1, after: "a\r\nb\r\nX\r\nc\r\nd\r\nf1\r\na\r\nB\r\nc\r\nd\r\n", index: twinHead,
		},
		{
			name: "eol=crlf attribute, every line CRLF",
			c: orcCase{head: sp("a\nb\nc\nd\n"), index: sp("a\nb\nX\nc\nd\n"), work: sp("a\r\nb\r\nX\r\nc\r\nd\r\n"),
				attrs: "f.txt text eol=crlf\n"},
			pick: "X", ctx: -1, after: "a\r\nb\r\nc\r\nd\r\n", index: "a\nb\nc\nd\n",
		},
		{
			name: "ident attribute",
			c: orcCase{head: sp("$Id$\na\nb\n"), index: sp("$Id$\na\nX\nb\n"), work: sp("$Id: 0123 $\na\nX\nb\n"),
				attrs: "f.txt ident\n"},
			pick: "X", ctx: -1, after: "$Id: 0123 $\na\nb\n", index: "$Id$\na\nb\n",
			refuse: true,
		},
		{
			name: "apply.ignoreWhitespace=change, trailing space differs on a twin",
			c: orcCase{head: sp("a\nb\nc\nf\na \nb\nc\n"), index: sp("a\nb\nc\nf\na \nb\nX\nc\n"), work: sp("a\nb\nX\nc\nf\na \nb\nX\nc\n"),
				cfg: [][2]string{{"apply.ignoreWhitespace", "change"}, {"apply.whitespace", "fix"}, {"core.whitespace", "trailing-space"}}},
			pick: "X", ctx: -1, after: "a\nb\nX\nc\nf\na \nb\nc\n", index: "a\nb\nc\nf\na \nb\nc\n",
		},
		{
			name: "apply.whitespace=fix with trailing spaces in context and in the restored line",
			c: orcCase{head: sp("a \nb \nX \nc \n"), index: sp("a \nb \nc \n"), work: sp("a \nb \nc \n"),
				cfg: [][2]string{{"apply.whitespace", "fix"}, {"core.whitespace", "trailing-space,space-before-tab"}}},
			pick: "X ", ctx: -1, after: "a \nb \nX \nc \n", index: "a \nb \nX \nc \n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr, r := orcBuild(t, tc.c)
			orcReset(t, tr.Dir, tc.c)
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
			wasI, _, _ := orcIndex(t, tr.Dir)
			_, derr := r.DiscardStaged(ctx, rv)
			gotW, _, _ := orcRead(tr.Dir)
			gotI, _, _ := orcIndex(t, tr.Dir)
			if tc.refuse {
				if !errors.Is(derr, ErrConversion) {
					t.Errorf("error %v, want ErrConversion\nrows:\n%s", derr, orcRows(m))
				}
				if gotW != deref(tc.c.work) || gotI != wasI {
					t.Errorf("the refusal wrote: working tree %q, index %q", gotW, gotI)
				}
				return
			}
			if derr != nil {
				t.Fatalf("DiscardStaged: %v\nrows:\n%s", derr, orcRows(m))
			}
			if tc.after != "" && gotW != tc.after {
				t.Errorf("WORKING TREE\n got  %q\n want %q (untouched lines must keep their bytes)", gotW, tc.after)
			}
			if tc.index != "" && gotI != tc.index {
				t.Errorf("INDEX\n got  %q\n want %q", gotI, tc.index)
			}
		})
	}
}
