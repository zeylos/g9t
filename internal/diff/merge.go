package diff

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ErrMismatch tells that the two diffs do not describe the same index. The caller can read both diffs again.
var ErrMismatch = errors.New("diff: the staged and the unstaged diff do not describe the same index")

// ErrTypeChange tells that a source diff changes the type of the file (file, symlink, submodule). Merge cannot join such diffs.
var ErrTypeChange = errors.New("diff: a type change cannot be merged")

// Origin links a line of a merged file to the lines of the two source diffs.
type Origin struct {
	Index    int // line number in the index; 0 when the index has no such line
	Staged   int // position in Staged.Lines; -1 when the staged diff has no such line
	Unstaged int // position in Unstaged.Lines; -1 when the unstaged diff has no such line
}

// Merged joins the staged diff (HEAD against the index) and the unstaged diff (the index against the working tree) of one file.
// File shows each line of HEAD, of the index and of the working tree once, in the order of the index lines. It has no line when a source diff is binary.
type Merged struct {
	File     File
	Origins  []Origin // one for each line of File.Lines
	Staged   *File    // nil when the file has no staged change
	Unstaged *File    // nil when the file has no unstaged change
}

// sideItem is a line of a source diff with its place in the order of the index lines.
type sideItem struct {
	pos  int
	key  int // 3*g+phase: g index lines come before; phase 0 is a HEAD-only line, 1 a working tree-only line, 2 an index line
	line Line
}

// sideWalk walks the lines of one source diff.
type sideWalk struct {
	items []sideItem
	next  int
	// delta is Old-New of the lines walked so far: HEAD minus index for the staged side, index minus working tree for the unstaged side.
	delta int
	// full is true when the diff shows each index line, so that no index line can be hidden from it.
	full    bool
	partial bool
}

func newSideWalk(f *File, staged bool) *sideWalk {
	s := &sideWalk{}
	if f == nil || f.Binary || len(f.Lines) == 0 {
		return s
	}
	s.full, s.partial = !f.Partial, f.Partial
	before := 0
	for pos, l := range f.Lines {
		if l.Kind == Gap {
			before = indexBefore(l.Text, staged, before)
			continue
		}
		it := sideItem{pos: pos, line: l}
		switch {
		case staged && l.Kind != Removed:
			before = l.New
			it.key = 3*(before-1) + 2
		case !staged && l.Kind != Added:
			before = l.Old
			it.key = 3*(before-1) + 2
		case staged:
			it.key = 3 * before
		default:
			it.key = 3*before + 1
		}
		s.items = append(s.items, it)
	}
	return s
}

// indexBefore reads the number of index lines before the hunk that a Gap line announces.
func indexBefore(header string, staged bool, fallback int) int {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return fallback
	}
	start, n := m[1], m[2]
	if staged {
		start, n = m[3], m[4]
	}
	if count(n) == 0 {
		return atoi(start)
	}
	return atoi(start) - 1
}

func (s *sideWalk) key() int {
	if s.next >= len(s.items) {
		return math.MaxInt
	}
	return s.items[s.next].key
}

func (s *sideWalk) take() sideItem {
	it := s.items[s.next]
	s.next++
	switch it.line.Kind {
	case Removed:
		s.delta++
	case Added:
		s.delta--
	}
	return it
}

// Merge joins the staged and the unstaged diff of one file.
// The caller should read both diffs with --full-index. A side that has no change must be nil, not an empty File.
// The caller must not replace the Status of a source diff. When the index lacks the file and the working tree has it, the unstaged diff must be the untracked diff (--no-index /dev/null path, status '?').
// For a staged rename, the caller must read the staged diff with both the old and the new path.
//
// When a side has status 'T', Merge returns an error that wraps ErrTypeChange: the caller shows the file with no merged lines and acts on the complete file.
// Merge returns an error that wraps ErrMismatch when it sees that the diffs come from two index states.
// Merge cannot see a nil side that is wrong, or a change in a zone that a partial diff does not show.
// Before a write action, the caller must compare the raw bytes of both diffs with a new read.
func Merge(staged, unstaged *File) (*Merged, error) {
	if staged == nil && unstaged == nil {
		return nil, errors.New("diff: nothing to merge")
	}
	if (staged != nil && staged.Status == 'T') || (unstaged != nil && unstaged.Status == 'T') {
		return nil, ErrTypeChange
	}
	if staged != nil && unstaged != nil && !blobsAgree(staged.NewBlob, unstaged.OldBlob) {
		return nil, fmt.Errorf("the index blob is %s in the staged diff and %s in the unstaged diff: %w", staged.NewBlob, unstaged.OldBlob, ErrMismatch)
	}
	m := &Merged{Staged: staged, Unstaged: unstaged}
	m.File = mergedHeader(staged, unstaged)
	if (staged != nil && staged.Binary) || (unstaged != nil && unstaged.Binary) {
		m.File.Binary = true
		return m, nil
	}
	s, u := newSideWalk(staged, true), newSideWalk(unstaged, false)
	m.File.Partial = !s.full && !u.full && (s.partial || u.partial)
	if err := m.join(s, u); err != nil {
		return nil, err
	}
	buildHunks(&m.File)
	return m, nil
}

// blobsAgree compares two blob ids. An absent id agrees with any id, and an abbreviated id agrees with the id that it starts.
func blobsAgree(a, b string) bool {
	return a == "" || b == "" || strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func (m *Merged) join(s, u *sideWalk) error {
	m.File.Merged = true
	type zone struct {
		gap                int // position of the Gap line
		oldNext, newNext   int
		oldCount, newCount int
	}
	var zones []zone
	covered := 0 // index lines before the end of the last line
	for {
		k := min(s.key(), u.key())
		if k == math.MaxInt {
			break
		}
		if before := k / 3; before > covered {
			zones = append(zones, zone{gap: len(m.File.Lines), oldNext: before + 1 + s.delta, newNext: before + 1 - u.delta})
			m.File.Lines = append(m.File.Lines, Line{Kind: Gap})
			m.Origins = append(m.Origins, Origin{Staged: -1, Unstaged: -1})
		}
		var row Line
		var org Origin
		switch k % 3 {
		case 0:
			it := s.take()
			row = Line{Kind: Removed, Old: it.line.Old, Text: it.line.Text, NoEOL: it.line.NoEOL, CR: it.line.CR, Stage: Staged}
			org = Origin{Staged: it.pos, Unstaged: -1}
			covered = k / 3
		case 1:
			it := u.take()
			row = Line{Kind: Added, New: it.line.New, Text: it.line.Text, NoEOL: it.line.NoEOL, CR: it.line.CR, Stage: Unstaged}
			org = Origin{Staged: -1, Unstaged: it.pos}
			covered = k / 3
		default:
			var err error
			if row, org, err = joinIndexLine(s, u, k/3+1); err != nil {
				return err
			}
			covered = k/3 + 1
		}
		m.File.Lines = append(m.File.Lines, row)
		m.Origins = append(m.Origins, org)
		if n := len(zones); n > 0 {
			z := &zones[n-1]
			if row.Old > 0 {
				z.oldCount++
			}
			if row.New > 0 {
				z.newCount++
			}
		}
	}
	for _, z := range zones {
		oldStart, newStart := z.oldNext, z.newNext
		if z.oldCount == 0 {
			oldStart--
		}
		if z.newCount == 0 {
			newStart--
		}
		m.File.Lines[z.gap].Text = "@@ -" + span(oldStart, z.oldCount) + " +" + span(newStart, z.newCount) + " @@"
	}
	return nil
}

// joinIndexLine builds the line for index line i from the lines that the two sides show for it. A side that hides the line has no change there.
func joinIndexLine(s, u *sideWalk, i int) (Line, Origin, error) {
	org := Origin{Index: i, Staged: -1, Unstaged: -1}
	head, work := i+s.delta, i-u.delta // the numbers when the side hides the line
	var sl, ul *Line
	if s.key() == 3*(i-1)+2 {
		it := s.take()
		sl, org.Staged = &it.line, it.pos
	} else if s.full {
		return Line{}, org, fmt.Errorf("index line %d is missing in the staged diff: %w", i, ErrMismatch)
	}
	if u.key() == 3*(i-1)+2 {
		it := u.take()
		ul, org.Unstaged = &it.line, it.pos
	} else if u.full {
		return Line{}, org, fmt.Errorf("index line %d is missing in the unstaged diff: %w", i, ErrMismatch)
	}
	if sl != nil && ul != nil && (sl.Text != ul.Text || sl.CR != ul.CR || sl.NoEOL != ul.NoEOL) {
		return Line{}, org, fmt.Errorf("index line %d differs in the two diffs: %w", i, ErrMismatch)
	}
	if sl != nil {
		head = sl.Old
	}
	if ul != nil {
		work = ul.New
	}
	inHead, inWork := sl == nil || sl.Kind != Added, ul == nil || ul.Kind != Removed
	var row Line
	switch {
	case inHead && inWork:
		row = Line{Kind: Context, Old: head, New: work}
	case inHead:
		row = Line{Kind: Removed, Old: head, Stage: Unstaged}
	case inWork:
		row = Line{Kind: Added, New: work, Stage: Staged}
	default:
		row = Line{Kind: Removed, Stage: IndexOnly}
	}
	for _, l := range []*Line{sl, ul} {
		if l == nil {
			continue
		}
		row.Text = l.Text
		row.NoEOL = row.NoEOL || l.NoEOL
		row.CR = row.CR || l.CR
	}
	return row, org, nil
}

// mergedHeader sets the file level fields: the name of the working tree, the name of HEAD, and the status between HEAD and the working tree.
func mergedHeader(s, u *File) File {
	switch {
	case u == nil:
		return File{Path: s.Path, OldPath: s.OldPath, Status: s.Status, OldMode: s.OldMode, NewMode: s.NewMode}
	case s == nil:
		return File{Path: u.Path, OldPath: u.OldPath, Status: u.Status, OldMode: u.OldMode, NewMode: u.NewMode}
	}
	f := File{
		Path:    u.Path,
		OldPath: firstNonEmpty(s.OldPath, u.OldPath),
		OldMode: firstNonEmpty(s.OldMode, u.OldMode),
		NewMode: firstNonEmpty(u.NewMode, s.NewMode),
		Status:  s.Status,
	}
	if f.OldMode == f.NewMode {
		f.OldMode, f.NewMode = "", ""
	}
	switch {
	case u.Status == 'D':
		f.Status = 'D'
	case s.Status == 'D':
		f.Status = 'M'
	case u.Status == 'T':
		f.Status = 'T'
	}
	return f
}

// StagePatch returns the patch that stages the lines of r: apply it with git apply --cached. n is the number of changed lines in the patch.
// When r has no line to stage, it returns an empty patch, n == 0 and a nil error.
func (m *Merged) StagePatch(r Range) (patch string, n int, err error) {
	return m.sourcePatch(r, m.Unstaged, Forward, func(s Stage) bool { return s == Unstaged || s == IndexOnly }, func(o Origin) int { return o.Unstaged })
}

// UnstagePatch returns the patch that unstages the lines of r: apply it with git apply --cached --reverse.
// The result follows the rules of StagePatch.
func (m *Merged) UnstagePatch(r Range) (patch string, n int, err error) {
	return m.sourcePatch(r, m.Staged, Reverse, func(s Stage) bool { return s == Staged || s == IndexOnly }, func(o Origin) int { return o.Staged })
}

// DiscardPatch returns the patch that discards the lines of r from the working tree: apply it with git apply --reverse.
// The result follows the rules of StagePatch.
func (m *Merged) DiscardPatch(r Range) (patch string, n int, err error) {
	return m.sourcePatch(r, m.Unstaged, Reverse, func(s Stage) bool { return s == Unstaged || s == IndexOnly }, func(o Origin) int { return o.Unstaged })
}

func (m *Merged) sourcePatch(r Range, src *File, d Direction, takes func(Stage) bool, pos func(Origin) int) (string, int, error) {
	if src == nil {
		return "", 0, nil
	}
	r = clamp(m.File, r)
	picked := map[int]bool{}
	for i := r.Start; i < r.End; i++ {
		if p := pos(m.Origins[i]); p >= 0 && takes(m.File.Lines[i].Stage) {
			picked[p] = true
		}
	}
	patch, err := buildPatch(*src, d, func(i int) bool { return picked[i] }, false)
	if errors.Is(err, errNoChange) {
		return "", 0, nil
	}
	return patch, len(picked), err
}

// Plain returns the diff of HEAD against the working tree, with no line that only the index has. An added file has the status '?'. The slice maps each line of m.File to its position in the plain file, or to -1.
// The result can show a line as removed and added again. Do not use it to decide whether HEAD differs from the working tree.
func (m *Merged) Plain() (File, []int) {
	f := m.File
	f.Merged = false
	f.Lines, f.Hunks = nil, nil
	if f.Status == 'A' {
		// HEAD has no file: a patch of some rows must still start at /dev/null to apply to HEAD.
		f.Status = '?'
	}
	pos := make([]int, len(m.File.Lines))
	for i, l := range m.File.Lines {
		if l.Stage == IndexOnly {
			pos[i] = -1
			continue
		}
		pos[i] = len(f.Lines)
		l.Stage = StageNone
		f.Lines = append(f.Lines, l)
	}
	buildHunks(&f)
	return f, pos
}
