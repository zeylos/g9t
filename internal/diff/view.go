package diff

import (
	"slices"
	"strconv"
	"strings"
)

// Fold returns the visible ranges of the hunk form.
func Fold(f File, context int) []Range {
	var rs []Range
	n := len(f.Lines)
	for _, h := range f.Hunks {
		s, e := h.Start, h.End
		for k := 0; k < context && s > 0 && f.Lines[s-1].Kind != Gap; k++ {
			s--
		}
		for k := 0; k < context && e < n && f.Lines[e].Kind != Gap; k++ {
			e++
		}
		rs = append(rs, Range{s, e})
	}
	if len(rs) == 0 {
		return nil
	}
	for i, l := range f.Lines {
		if l.Kind == Gap {
			rs = append(rs, Range{i, i + 1})
		}
	}
	slices.SortFunc(rs, func(a, b Range) int { return a.Start - b.Start })
	out := rs[:1]
	for _, r := range rs[1:] {
		last := &out[len(out)-1]
		if r.Start <= last.End {
			last.End = max(last.End, r.End)
		} else {
			out = append(out, r)
		}
	}
	return out
}

// HunkAt returns the hunk that contains the line index.
func HunkAt(f File, index int) (hunk int, ok bool) {
	for i, h := range f.Hunks {
		if index >= h.Start && index < h.End {
			return i, true
		}
	}
	return 0, false
}

// NextHunk returns the Start of the first hunk that starts after index.
func NextHunk(f File, index int) (start int, ok bool) {
	for _, h := range f.Hunks {
		if h.Start > index {
			return h.Start, true
		}
	}
	return 0, false
}

// PrevHunk returns the Start of the last hunk that starts before the hunk or the line at index.
func PrevHunk(f File, index int) (start int, ok bool) {
	if h, in := HunkAt(f, index); in {
		index = f.Hunks[h].Start
	}
	for i := len(f.Hunks) - 1; i >= 0; i-- {
		if f.Hunks[i].Start < index {
			return f.Hunks[i].Start, true
		}
	}
	return 0, false
}

func clamp(f File, r Range) Range {
	r.Start = min(max(r.Start, 0), len(f.Lines))
	r.End = min(max(r.End, r.Start), len(f.Lines))
	return r
}

// Text returns the plain text of the lines in r, with no signs.
func Text(f File, r Range) string {
	r = clamp(f, r)
	var parts []string
	for _, l := range f.Lines[r.Start:r.End] {
		if l.Kind != Gap {
			parts = append(parts, l.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// CompareRange returns the compare-side line numbers of a reference to r.
func CompareRange(f File, r Range) (start, end int, ok bool) {
	r = clamp(f, r)
	for _, l := range f.Lines[r.Start:r.End] {
		if l.New == 0 {
			continue
		}
		if start == 0 {
			start = l.New
		}
		end = l.New
	}
	if start > 0 {
		return start, end, true
	}
	if r.Start == r.End {
		return 0, 0, false
	}
	for _, l := range f.Lines[r.End:] {
		if l.New > 0 {
			return l.New, l.New, true
		}
	}
	for i := len(f.Lines) - 1; i >= 0; i-- {
		if n := f.Lines[i].New; n > 0 {
			return n, n, true
		}
	}
	return 0, 0, false
}

// Reference fills a reference template. A start of 0 selects the File template.
func Reference(t Templates, path string, start, end int) string {
	tpl := t.Range
	switch {
	case start == 0:
		tpl = t.File
	case start == end:
		tpl = t.Line
	}
	s, e := strconv.Itoa(start), strconv.Itoa(end)
	return strings.NewReplacer("{path}", path, "{line}", s, "{start}", s, "{end}", e).Replace(tpl)
}

// OldText returns the base side of the file as text. In a merged file it has no line that only the index has.
func OldText(f File) string {
	return side(f, func(l Line) bool { return l.Kind == Added || l.Stage == IndexOnly })
}

// NewText returns the compare side of the file as text.
func NewText(f File) string { return side(f, func(l Line) bool { return l.Kind == Removed }) }

func side(f File, skip func(Line) bool) string {
	var parts []string
	for _, l := range f.Lines {
		if !skip(l) && l.Kind != Gap {
			parts = append(parts, l.Text)
		}
	}
	return strings.Join(parts, "\n")
}
