package git

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"unicode/utf16"
)

func lcUTF16LE(s string) string {
	b := binary.LittleEndian.AppendUint16(nil, 0xfeff)
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return string(b)
}

func TestDiscardStagedChecksTheLineCountOfAConversion(t *testing.T) {
	header := [][2]string{
		{"filter.hdr.clean", "sed 1d"},
		{"filter.hdr.smudge", `awk '{a[NR]=$0} END{print "# lines: " NR; for(i=1;i<=NR;i++) print a[i]}'`},
	}
	cdot := "\u010a" // UTF-16LE bytes 0a 01: a "\n" byte inside a character
	const utf16Attr = "f.txt text working-tree-encoding=UTF-16LE-BOM\n"
	for _, tc := range []struct {
		name string
		c    orcCase
		pick string
		ctx  int
		// after is the working tree when git writes. A nil wantRefuse accepts a refusal or this write.
		after      string
		wantRefuse bool
	}{
		{
			name: "n7 the filter header counts the lines, the taken row equals the new header",
			c: orcCase{head: sp("b\n"), index: sp("# lines: 1\nb\n"), work: sp("# lines: 2\n# lines: 1\nb\n"),
				attrs: "f.txt filter=hdr\n", cfg: header},
			pick: "# lines: 1", ctx: -1, wantRefuse: true,
		},
		{
			name: "n1 UTF-16LE, a 0x0a byte inside a character before the range",
			c: orcCase{head: sp(cdot + "\na\nX\nb\n"), index: sp(cdot + "\na\nb\n"), work: sp(lcUTF16LE(cdot + "\na\nb\n")),
				attrs: utf16Attr},
			pick: "X", ctx: -1, wantRefuse: true,
		},
		{
			name: "n1b UTF-16LE, 0x0a inside characters on many lines",
			c: orcCase{head: sp(cdot + "1\n" + cdot + "2\na\nb\n"), index: sp(cdot + "1\n" + cdot + "2\na\nX\nb\n"),
				work: sp(lcUTF16LE(cdot + "1\n" + cdot + "2\na\nX\nb\n")), attrs: utf16Attr},
			pick: "X", ctx: -1, wantRefuse: true,
		},
		{
			name: "n3 UTF-16LE, no final newline, the last line taken",
			c: orcCase{head: sp("a\nb"), index: sp("a\nb\nX"), work: sp(lcUTF16LE("a\nb\nX")),
				attrs: utf16Attr},
			pick: "X", ctx: -1, after: lcUTF16LE("a\nb"),
		},
		{
			name: "n21 UTF-16LE file comes back, no working tree file",
			c:    orcCase{head: sp("a\nb\n"), index: nil, work: nil, attrs: utf16Attr},
			pick: "a", ctx: -1, after: lcUTF16LE("a\nb\n"),
		},
	} {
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
			wasW, _, _ := orcRead(tr.Dir)
			wasI, _, _ := orcIndex(t, tr.Dir)
			_, derr := r.DiscardStaged(ctx, rv)
			gotW, _, _ := orcRead(tr.Dir)
			gotI, _, _ := orcIndex(t, tr.Dir)
			if derr != nil {
				if !errors.Is(derr, ErrConversion) {
					t.Fatalf("error %v, want ErrConversion", derr)
				}
				if gotW != wasW || gotI != wasI {
					t.Errorf("the refusal wrote: working tree %q, index %q", gotW, gotI)
				}
				t.Logf("decision: refused")
				return
			}
			if tc.wantRefuse {
				t.Fatalf("written: working tree %q, want a refusal", gotW)
			}
			if gotW != tc.after {
				t.Errorf("working tree %q, want %q", gotW, tc.after)
			}
			t.Logf("decision: written")
		})
	}
}
