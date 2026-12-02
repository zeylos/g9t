package diff

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const patchContext = 3

var (
	errTypeChange = errors.New("diff: no patch for a type change")
	errNoChange   = errors.New("diff: no changed line to put in the patch")
	errNoContext  = errors.New("diff: the patch has no context line; ask git for at least one context line")
)

// Direction tells which side of the file a patch applies to.
type Direction int

const (
	// Forward gives a patch for the base side: an unselected Removed line is context and an unselected Added line is left out.
	Forward Direction = iota
	// Reverse gives a patch for `git apply --reverse` on the compare side: an unselected Added line is context and an unselected Removed line is left out.
	Reverse
)

type patchOp struct {
	sign   byte
	text   string
	cr     bool
	noEOL  bool
	anchor int
	delta  int
	// xNoEOL and yNoEOL tell if the line has no newline on the old and on the new side of the patch.
	xNoEOL, yNoEOL bool
}

// Patch returns a patch of the changed lines inside r.
func Patch(f File, r Range, d Direction) (string, error) {
	if r.Start < 0 || r.End > len(f.Lines) || r.Start > r.End {
		return "", errors.New("diff: the range is outside the file")
	}
	for _, l := range f.Lines[r.Start:r.End] {
		if l.Kind == Gap {
			return "", errors.New("diff: the range touches a gap")
		}
	}
	return buildPatch(f, d, func(i int) bool { return i >= r.Start && i < r.End }, false)
}

// HunkPatch returns the patch of one hunk.
func HunkPatch(f File, hunk int, d Direction) (string, error) {
	if hunk < 0 || hunk >= len(f.Hunks) {
		return "", errors.New("diff: no such hunk")
	}
	h := f.Hunks[hunk]
	return buildPatch(f, d, func(i int) bool { return i >= h.Start && i < h.End }, false)
}

// FilePatch returns the patch of all hunks of the file, with the rename headers.
func FilePatch(f File) (string, error) {
	return buildPatch(f, Forward, func(int) bool { return true }, true)
}

type patchScan struct {
	segments           [][]patchOp
	cur                []patchOp
	anchorNext, delta  int
	changes            int
	covers, hasContext bool
}

func (sc *patchScan) flush() {
	if len(sc.cur) > 0 {
		markEOL(sc.cur)
		sc.segments = append(sc.segments, sc.cur)
		sc.cur = nil
	}
}

// signFor returns the sign of a changed line, or false when the line is left out.
func (sc *patchScan) signFor(l Line, picked bool, d Direction) (byte, bool) {
	if l.Kind == Added {
		switch {
		case picked:
			sc.delta++
			sc.changes++
			return '+', true
		case d == Reverse:
			sc.covers = false
			return ' ', true
		}
		sc.covers = false
		return 0, false
	}
	switch {
	case picked:
		sc.delta--
		sc.changes++
		return '-', true
	case d == Forward:
		sc.covers = false
		return ' ', true
	}
	sc.covers = false
	return 0, false
}

func scanPatch(f File, d Direction, selected func(int) bool) *patchScan {
	sc := &patchScan{anchorNext: 1, covers: true}
	for i, l := range f.Lines {
		op := patchOp{text: l.Text, cr: l.CR, noEOL: l.NoEOL, anchor: sc.anchorNext, delta: sc.delta}
		switch l.Kind {
		case Gap:
			sc.flush()
			sc.anchorNext = gapStart(l.Text, d)
			continue
		case Context:
			sc.hasContext = true
			op.sign = ' '
		default:
			sign, ok := sc.signFor(l, selected(i), d)
			if !ok {
				continue
			}
			op.sign = sign
		}
		if (d == Forward && op.sign != '+') || (d == Reverse && op.sign != '-') {
			sc.anchorNext++
		}
		sc.cur = append(sc.cur, op)
	}
	sc.flush()
	return sc
}

func buildPatch(f File, d Direction, selected func(int) bool, whole bool) (string, error) {
	if f.Binary {
		return "", errors.New("diff: a binary file has no patch")
	}
	if f.Status == 'T' {
		return "", errTypeChange
	}
	sc := scanPatch(f, d, selected)
	if sc.changes == 0 {
		return "", errNoChange
	}

	var body strings.Builder
	for _, seg := range sc.segments {
		for _, w := range windows(seg) {
			if err := writeHunk(&body, seg[w.Start:w.End], d, f.Partial && !sc.hasContext); err != nil {
				return "", err
			}
		}
	}
	return patchHeader(f, d, whole, sc.covers) + body.String(), nil
}

func patchHeader(f File, d Direction, whole, covers bool) string {
	var b strings.Builder
	oldName, newName := f.Path, f.Path
	renamed := whole && f.OldPath != "" && (f.Status == 'R' || f.Status == 'C')
	if renamed {
		oldName = f.OldPath
		verb := "rename"
		if f.Status == 'C' {
			verb = "copy"
		}
		b.WriteString("diff --git " + patchName(oldName, "a/", false) + " " + patchName(newName, "b/", false) + "\n")
		b.WriteString(verb + " from " + patchName(oldName, "", false) + "\n" + verb + " to " + patchName(newName, "", false) + "\n")
	}
	b.WriteString("--- " + headerName(oldName, "a/", (f.Status == 'A' && covers) || (f.Status == '?' && d == Forward)) + "\n")
	b.WriteString("+++ " + headerName(newName, "b/", f.Status == 'D' && covers) + "\n")
	return b.String()
}

// markEOL decides, for each line of a segment, if it lacks a newline on each side of the patch. A line that is not the last of its side has a newline.
func markEOL(seg []patchOp) {
	laterX, laterY := false, false
	for i := len(seg) - 1; i >= 0; i-- {
		op := &seg[i]
		op.xNoEOL = op.noEOL && !laterX
		op.yNoEOL = op.noEOL && !laterY
		if op.sign != '+' {
			laterX = true
		}
		if op.sign != '-' {
			laterY = true
		}
	}
}

func windows(seg []patchOp) []Range {
	var ws []Range
	for i, op := range seg {
		if op.sign == ' ' {
			continue
		}
		w := Range{max(i-patchContext, 0), min(i+patchContext+1, len(seg))}
		if n := len(ws); n > 0 && w.Start <= ws[n-1].End {
			ws[n-1].End = w.End
		} else {
			ws = append(ws, w)
		}
	}
	return ws
}

func writeHunk(b *strings.Builder, ops []patchOp, d Direction, zeroContext bool) error {
	oldCount, newCount := 0, 0
	for _, op := range ops {
		if op.sign != '+' {
			oldCount++
		}
		if op.sign != '-' {
			newCount++
		}
	}
	// git apply puts a hunk with no trailing context at the end of the file, unless it gets --unidiff-zero.
	if zeroContext && ops[len(ops)-1].sign != ' ' {
		return errNoContext
	}
	oldStart, newStart := ops[0].anchor, ops[0].anchor
	if d == Forward {
		newStart += ops[0].delta
	} else {
		oldStart -= ops[0].delta
	}
	if oldCount == 0 {
		oldStart--
	}
	if newCount == 0 {
		newStart--
	}
	fmt.Fprintf(b, "@@ -%s +%s @@\n", span(oldStart, oldCount), span(newStart, newCount))
	line := func(sign byte, op patchOp, noEOL bool) {
		b.WriteByte(sign)
		b.WriteString(op.text)
		if op.cr {
			b.WriteByte('\r')
		}
		b.WriteByte('\n')
		if noEOL {
			b.WriteString("\\ No newline at end of file\n")
		}
	}
	for _, op := range ops {
		switch {
		case op.sign == ' ' && op.xNoEOL != op.yNoEOL:
			line('-', op, op.xNoEOL)
			line('+', op, op.yNoEOL)
		case op.sign == '+':
			line('+', op, op.yNoEOL)
		default:
			line(op.sign, op, op.xNoEOL)
		}
	}
	return nil
}

func span(start, count int) string {
	if count == 1 {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}

func gapStart(header string, d Direction) int {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return 1
	}
	start, n := m[1], m[2]
	if d == Reverse {
		start, n = m[3], m[4]
	}
	if count(n) == 0 {
		return atoi(start) + 1
	}
	return atoi(start)
}

func patchName(path, prefix string, none bool) string {
	if none {
		return "/dev/null"
	}
	name := prefix + path
	if !strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == '"' || r == '\\' || r == 0x7f }) {
		return name
	}
	var q strings.Builder
	q.WriteByte('"')
	for _, c := range []byte(name) {
		switch {
		case c == '"' || c == '\\':
			q.WriteByte('\\')
			q.WriteByte(c)
		case c == '\t':
			q.WriteString(`\t`)
		case c == '\n':
			q.WriteString(`\n`)
		case c == '\r':
			q.WriteString(`\r`)
		case c < ' ' || c == 0x7f:
			fmt.Fprintf(&q, `\%03o`, c)
		default:
			q.WriteByte(c)
		}
	}
	q.WriteByte('"')
	return q.String()
}

func headerName(path, prefix string, none bool) string {
	name := patchName(path, prefix, none)
	if !none && !strings.HasPrefix(name, `"`) && strings.Contains(name, " ") {
		return name + "\t"
	}
	return name
}
