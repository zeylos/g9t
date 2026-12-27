package diff

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
)

// ErrNoWorktreeFile tells that the working tree has no file and a revert of staged rows would make a file of the restored lines alone.
var ErrNoWorktreeFile = errors.New("diff: the file is not in the working tree")

var errRevertRows = errors.New("diff: the staged rows do not match the staged diff")

// Revert holds the two patches that bring the staged rows of a range back to HEAD, with the facts that the writer needs.
type Revert struct {
	// Worktree is a forward patch for git apply on the working tree file. All its line numbers are working tree numbers.
	Worktree string
	// Index is a forward patch for git apply --cached --reverse.
	Index string
	// N is the number of staged rows that the patches take.
	N int
	// Path is the path of the file in the working tree. HeadPath is its path in HEAD.
	Path, HeadPath string
	// WorktreeCreates, WorktreeDeletes and IndexCreates tell that a patch makes a file come back or vanish.
	// A patch that creates a file has the mode 100644: SetFileMode changes it.
	WorktreeCreates, WorktreeDeletes, IndexCreates bool
	// WholeFile tells that the range holds every changed row of the file and that each one is staged.
	WholeFile bool
}

// RevertPatch returns the patches that revert the staged rows of r: a taken staged added row leaves the file, and a taken staged removed row comes back.
// It takes no other row. When r has no staged row, N is 0 and the patches are empty.
func (m *Merged) RevertPatch(r Range) (Revert, error) {
	if m.File.Binary || len(m.File.Lines) == 0 {
		return Revert{}, errors.New("diff: a file with no lines has no patch")
	}
	r = clamp(m.File, r)
	taken := func(i int) bool {
		l := m.File.Lines[i]
		return i >= r.Start && i < r.End && l.Stage == Staged && l.Changed()
	}
	rv := Revert{Path: m.File.Path, WholeFile: true}
	for i, l := range m.File.Lines {
		switch {
		case taken(i):
			rv.N++
		case l.Changed():
			rv.WholeFile = false
		}
	}
	if rv.N == 0 || m.Staged == nil {
		return Revert{Path: rv.Path}, nil
	}
	if m.Unstaged != nil && m.Unstaged.Status == 'D' {
		return Revert{}, ErrNoWorktreeFile
	}
	rv.HeadPath = firstNonEmpty(m.Staged.OldPath, m.Staged.Path)
	var err error
	if rv.Index, rv.IndexCreates, err = m.revertIndex(r, taken, rv.N); err != nil {
		return Revert{}, err
	}
	if rv.Worktree, rv.WorktreeCreates, rv.WorktreeDeletes, err = m.revertWorktree(taken); err != nil {
		return Revert{}, err
	}
	return rv, nil
}

func (m *Merged) revertIndex(r Range, taken func(int) bool, n int) (patch string, creates bool, err error) {
	if m.Staged.Status == 'D' {
		return deletionPatch(m.Staged.Path, "deleted file mode 100644", m.takenRows(taken)), true, nil
	}
	patch, got, err := m.sourcePatch(r, m.Staged, Reverse, func(s Stage) bool { return s == Staged }, func(o Origin) int { return o.Staged })
	if err == nil && got != n {
		err = errRevertRows
	}
	return patch, false, err
}

func (m *Merged) takenRows(taken func(int) bool) []Line {
	var rows []Line
	for i, l := range m.File.Lines {
		if taken(i) {
			rows = append(rows, l)
		}
	}
	return rows
}

// showsEnd tells that a change at the end of the last row is a change at the end of the working tree file.
// A diff with a context line cannot end a zone with a change before the end of the file. In a staged added file, each working tree line is a row.
func (m *Merged) showsEnd() bool {
	if !m.File.Partial || m.File.Status == 'A' {
		return true
	}
	for _, l := range m.File.Lines {
		if l.Kind == Context {
			return true
		}
	}
	return false
}

// worktreeMissing tells that the working tree has no file because of a staged deletion alone.
func (m *Merged) worktreeMissing() bool {
	return m.Unstaged == nil && m.Staged != nil && m.Staged.Status == 'D'
}

// vanishes tells that HEAD has no such file and no line stays in the working tree or in the index after the revert.
// A row with no working tree number is an index only row: the index keeps its line, so the file stays.
func (m *Merged) vanishes(taken func(int) bool) bool {
	if m.File.Status != 'A' {
		return false
	}
	lines := 0
	for i, l := range m.File.Lines {
		switch {
		case l.Kind == Gap, l.New == 0, !taken(i):
			return false
		}
		lines++
	}
	return lines > 0
}

func (m *Merged) revertWorktree(taken func(int) bool) (patch string, creates, deletes bool, err error) {
	switch {
	case m.worktreeMissing():
		return creationPatch(m.File.Path, m.takenRows(taken)), true, false, nil
	case m.vanishes(taken):
		return deletionPatch(m.File.Path, "", m.takenRows(taken)), false, true, nil
	}
	segs, err := m.revertSegments(taken)
	if err != nil {
		return "", false, false, err
	}
	var body strings.Builder
	for si, seg := range segs {
		markEOL(seg)
		for _, w := range windows(seg) {
			ops := seg[w.Start:w.End]
			// git apply puts a hunk with no trailing context at the end of the file. A diff with context ends a zone with a context row, but at the end of the file.
			if ops[len(ops)-1].sign != ' ' && (si != len(segs)-1 || !m.showsEnd()) {
				return "", false, false, errNoContext
			}
			if err := writeHunk(&body, ops, Forward, false); err != nil {
				return "", false, false, err
			}
		}
	}
	name := m.File.Path
	head := "diff --git " + patchName(name, "a/", false) + " " + patchName(name, "b/", false) + "\n"
	return head + "--- " + headerName(name, "a/", false) + "\n+++ " + headerName(name, "b/", false) + "\n" + body.String(), false, false, nil
}

// revertSegments lists, for each run of rows between two gaps, the lines of the working tree with their numbers.
// A taken staged added row is a "-" line. A taken staged removed row is a "+" line before the next working tree line.
// A row that the working tree has is context, whoever added it. A row that the working tree lacks and that is not taken has no line.
func (m *Merged) revertSegments(taken func(int) bool) ([][]patchOp, error) {
	var segs [][]patchOp
	var cur []patchOp
	flush := func() {
		if len(cur) > 0 {
			segs = append(segs, cur)
			cur = nil
		}
	}
	next, delta := 1, 0
	for i, l := range m.File.Lines {
		if l.Kind == Gap {
			flush()
			next = gapStart(l.Text, Reverse)
			continue
		}
		op := patchOp{text: l.Text, cr: l.CR, noEOL: l.NoEOL, anchor: next, delta: delta}
		switch {
		case l.New > 0:
			if l.New != next {
				return nil, fmt.Errorf("diff: row %d has the working tree number %d, not %d", i, l.New, next)
			}
			op.sign = ' '
			if taken(i) {
				op.sign = '-'
				delta--
			}
			next++
		case taken(i):
			op.sign = '+'
			delta++
		default:
			continue
		}
		cur = append(cur, op)
	}
	flush()
	return segs, nil
}

func creationPatch(path string, rows []Line) string {
	return wholeFilePatch(path, "new file mode 100644", true, rows)
}

func deletionPatch(path, modeLine string, rows []Line) string {
	return wholeFilePatch(path, modeLine, false, rows)
}

// wholeFilePatch writes the patch of a file that the patch creates or deletes, with one hunk of all the rows.
func wholeFilePatch(path, modeLine string, creates bool, rows []Line) string {
	sign := byte('-')
	oldName, newName := headerName(path, "a/", false), "/dev/null"
	if creates {
		sign, oldName, newName = '+', "/dev/null", headerName(path, "b/", false)
	}
	ops := make([]patchOp, len(rows))
	for i, l := range rows {
		ops[i] = patchOp{sign: sign, text: l.Text, cr: l.CR, noEOL: l.NoEOL, anchor: 1}
	}
	markEOL(ops)
	var b strings.Builder
	b.WriteString("diff --git " + patchName(path, "a/", false) + " " + patchName(path, "b/", false) + "\n")
	if modeLine != "" {
		b.WriteString(modeLine + "\n")
	}
	b.WriteString("--- " + oldName + "\n+++ " + newName + "\n")
	_ = writeHunk(&b, ops, Forward, false)
	return b.String()
}

// SetFileMode changes the mode in the "new file mode" or "deleted file mode" line of a patch that RevertPatch made.
func SetFileMode(patch, mode string) string {
	head, body, found := strings.Cut(patch, "\n--- ")
	if !found {
		return patch
	}
	for _, key := range []string{"new file mode ", "deleted file mode "} {
		if i := strings.Index(head, key); i >= 0 {
			end := i + len(key)
			if nl := strings.IndexByte(head[end:], '\n'); nl >= 0 {
				return head[:end] + mode + head[end+nl:] + "\n--- " + body
			}
			return head[:end] + mode + "\n--- " + body
		}
	}
	return patch
}

// CheckBase checks that each hunk with no trailing context ends on the last line of the file: git looks for such a hunk at the end only.
// A hunk with no leading context needs no check: git starts at the line number of the hunk and finds the exact place first.
// CheckBase also checks that each context line and each removed line of a patch is, byte for byte, the line of content at its old number.
// exists tells whether the file exists: a patch that creates a file needs a file that does not exist, and the other patches need a file.
// A missing final newline counts: a line has a newline unless the patch says "No newline" for it.
func CheckBase(patch string, content []byte, exists bool) error {
	f, err := Parse([]byte(patch))
	if err != nil {
		return err
	}
	if creates := strings.Contains(patch[:headerEnd(patch)], "\nnew file mode "); creates == exists {
		return errors.New("diff: the file is not as the patch needs")
	}
	var lines [][]byte
	if exists {
		lines = SplitLines(content)
	}
	if err := checkHunkEnds(patch, len(lines)); err != nil {
		return err
	}
	for _, l := range f.Lines {
		if l.Kind != Context && l.Kind != Removed {
			continue
		}
		if l.Old < 1 || l.Old > len(lines) || !bytes.Equal(lines[l.Old-1], lineBytes(l)) {
			return fmt.Errorf("diff: line %d of the file is not as the patch needs", l.Old)
		}
	}
	return nil
}

// ApplyExact returns the content after the patch, as git apply writes it when no whitespace rule, filter or conversion acts.
// The patch must fit the content byte for byte: CheckBase decides that. A nil content is a missing file.
func ApplyExact(patch string, content []byte) ([]byte, error) {
	f, err := Parse([]byte(patch))
	if err != nil {
		return nil, err
	}
	creates := strings.Contains(patch[:headerEnd(patch)], "\nnew file mode ")
	if err := CheckBase(patch, content, !creates); err != nil {
		return nil, err
	}
	old := SplitLines(content)
	out := make([]byte, 0, len(content))
	next, emitted := 0, 0
	copyTo := func(n int) {
		for ; next < n && next < len(old); next++ {
			out = append(out, old[next]...)
			emitted++
		}
	}
	for _, l := range f.Lines {
		switch l.Kind {
		case Context:
			copyTo(l.Old)
		case Removed:
			copyTo(l.Old - 1)
			next = l.Old
		case Added:
			// An added line has the number of the line that it becomes: the lines before it are copied first.
			for emitted < l.New-1 && next < len(old) {
				out = append(out, old[next]...)
				next++
				emitted++
			}
			out = append(out, lineBytes(l)...)
			emitted++
		}
	}
	copyTo(len(old))
	return out, nil
}

// TouchedLines returns the numbers of the lines that a patch takes, in the content before, and of the lines that it adds, in the content after.
func TouchedLines(patch string) (taken, added []int, err error) {
	f, err := Parse([]byte(patch))
	if err != nil {
		return nil, nil, err
	}
	for _, l := range f.Lines {
		switch l.Kind {
		case Removed:
			taken = append(taken, l.Old)
		case Added:
			added = append(added, l.New)
		}
	}
	return taken, added, nil
}

// SplitLines cuts the content after each "\n". The cut keeps it.
func SplitLines(content []byte) [][]byte {
	lines := bytes.SplitAfter(content, []byte("\n"))
	if n := len(lines); n > 0 && len(lines[n-1]) == 0 {
		lines = lines[:n-1]
	}
	return lines
}

func lineBytes(l Line) []byte {
	text := l.Text
	if l.CR {
		text += "\r"
	}
	if !l.NoEOL {
		text += "\n"
	}
	return []byte(text)
}

func checkHunkEnds(patch string, lines int) error {
	var inHunk bool
	var last byte
	var end int
	finish := func() error {
		if inHunk && last != ' ' && end != lines {
			return errors.New("diff: a hunk with no trailing context is not at the end of the file")
		}
		return nil
	}
	for _, l := range strings.Split(strings.TrimSuffix(patch, "\n"), "\n") {
		if m := hunkHeader.FindStringSubmatch(l); m != nil {
			if err := finish(); err != nil {
				return err
			}
			start, n := atoi(m[1]), count(m[2])
			inHunk, last, end = true, 0, start
			if n > 0 {
				end = start + n - 1
			}
			continue
		}
		switch {
		case !inHunk || strings.HasPrefix(l, "\\"):
		case l == "":
			last = ' '
		default:
			last = l[0]
		}
	}
	return finish()
}

func headerEnd(patch string) int {
	if i := strings.Index(patch, "\n--- "); i >= 0 {
		return i
	}
	return len(patch)
}
