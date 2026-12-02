package diff

import (
	"reflect"
	"testing"
)

// sample has lines: 0 c1, 1 -c2, 2 +C2, 3 c3, 4 c4, 5 c5, 6 c6, 7 c7, 8 c8, 9 +n, 10 c9.
func sample() File {
	f := File{Path: "p", Status: 'M', Lines: []Line{
		ctx(1, 1, "c1"), rem(2, "c2"), add(2, "C2"), ctx(3, 3, "c3"), ctx(4, 4, "c4"), ctx(5, 5, "c5"),
		ctx(6, 6, "c6"), ctx(7, 7, "c7"), ctx(8, 8, "c8"), add(9, "n"), ctx(9, 10, "c9"),
	}}
	buildHunks(&f)
	return f
}

func TestHunksOfSample(t *testing.T) {
	if got := sample().Hunks; !reflect.DeepEqual(got, []Hunk{{1, 3}, {9, 10}}) {
		t.Fatalf("got %+v", got)
	}
}

func TestFold(t *testing.T) {
	f := sample()
	tests := []struct {
		context int
		want    []Range
	}{
		{0, []Range{{1, 3}, {9, 10}}},
		{1, []Range{{0, 4}, {8, 11}}},
		{2, []Range{{0, 5}, {7, 11}}},
		{3, []Range{{0, 11}}},
		{50, []Range{{0, 11}}},
	}
	for _, tc := range tests {
		if got := Fold(f, tc.context); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("context %d: got %+v, want %+v", tc.context, got, tc.want)
		}
	}
	if got := Fold(File{Lines: []Line{ctx(1, 1, "a")}}, 3); got != nil {
		t.Errorf("no hunk: got %+v", got)
	}
	if got := Fold(File{}, 3); got != nil {
		t.Errorf("empty file: got %+v", got)
	}
}

func TestFoldTouching(t *testing.T) {
	f := File{Lines: []Line{add(1, "a"), ctx(1, 2, "b"), ctx(2, 3, "c"), add(4, "d")}}
	buildHunks(&f)
	if got := Fold(f, 1); !reflect.DeepEqual(got, []Range{{0, 4}}) {
		t.Errorf("touching ranges: got %+v", got)
	}
}

func TestFoldKeepsGaps(t *testing.T) {
	f := mustParse(t, []byte("diff --git a/p b/p\n--- a/p\n+++ b/p\n@@ -5,3 +5,3 @@\n a\n-b\n+c\n d\n@@ -50,3 +50,3 @@ s\n e\n-f\n+g\n h\n"))
	// 0 gap, 1 a, 2 -b, 3 +c, 4 d, 5 gap, 6 e, 7 -f, 8 +g, 9 h
	if got := Fold(f, 0); !reflect.DeepEqual(got, []Range{{0, 1}, {2, 4}, {5, 6}, {7, 9}}) {
		t.Errorf("context 0: got %+v", got)
	}
	if got := Fold(f, 1); !reflect.DeepEqual(got, []Range{{0, 10}}) {
		t.Errorf("context 1: got %+v", got)
	}
}

func TestHunkNavigation(t *testing.T) {
	f := sample() // hunks {1,3} and {9,10}
	for i, want := range map[int]struct {
		hunk int
		ok   bool
	}{0: {0, false}, 1: {0, true}, 2: {0, true}, 3: {0, false}, 8: {0, false}, 9: {1, true}, 10: {0, false}, -1: {0, false}, 99: {0, false}} {
		if h, ok := HunkAt(f, i); h != want.hunk || ok != want.ok {
			t.Errorf("HunkAt(%d) = %d, %v", i, h, ok)
		}
	}
	type res struct {
		start int
		ok    bool
	}
	next := map[int]res{-1: {1, true}, 0: {1, true}, 1: {9, true}, 2: {9, true}, 8: {9, true}, 9: {}, 10: {}}
	for i, want := range next {
		if s, ok := NextHunk(f, i); s != want.start || ok != want.ok {
			t.Errorf("NextHunk(%d) = %d, %v", i, s, ok)
		}
	}
	prev := map[int]res{0: {}, 1: {}, 2: {}, 3: {1, true}, 8: {1, true}, 9: {1, true}, 10: {9, true}, 99: {9, true}}
	for i, want := range prev {
		if s, ok := PrevHunk(f, i); s != want.start || ok != want.ok {
			t.Errorf("PrevHunk(%d) = %d, %v", i, s, ok)
		}
	}
	empty := File{Lines: []Line{ctx(1, 1, "a")}}
	if _, ok := NextHunk(empty, 0); ok {
		t.Error("NextHunk on a file with no hunk")
	}
	if _, ok := PrevHunk(empty, 0); ok {
		t.Error("PrevHunk on a file with no hunk")
	}
	if _, ok := HunkAt(empty, 0); ok {
		t.Error("HunkAt on a file with no hunk")
	}
}

func TestText(t *testing.T) {
	f := sample()
	if got := Text(f, Range{1, 4}); got != "c2\nC2\nc3" {
		t.Errorf("got %q", got)
	}
	if got := Text(f, Range{3, 3}); got != "" {
		t.Errorf("empty range: got %q", got)
	}
	if got := Text(f, Range{-5, 2}); got != "c1\nc2" {
		t.Errorf("clamped: got %q", got)
	}
	if got := Text(f, Range{9, 99}); got != "n\nc9" {
		t.Errorf("clamped: got %q", got)
	}
	g := File{Lines: []Line{ctx(1, 1, "a"), {Kind: Gap, Text: "@@ -9 +9 @@"}, ctx(9, 9, "b")}}
	if got := Text(g, Range{0, 3}); got != "a\nb" {
		t.Errorf("gap: got %q", got)
	}
}

func TestOldAndNewText(t *testing.T) {
	f := sample()
	if got, want := OldText(f), "c1\nc2\nc3\nc4\nc5\nc6\nc7\nc8\nc9"; got != want {
		t.Errorf("OldText = %q", got)
	}
	if got, want := NewText(f), "c1\nC2\nc3\nc4\nc5\nc6\nc7\nc8\nn\nc9"; got != want {
		t.Errorf("NewText = %q", got)
	}
	if OldText(File{}) != "" || NewText(File{}) != "" {
		t.Error("empty file must give an empty text")
	}
}

func TestCompareRange(t *testing.T) {
	f := sample()
	tests := []struct {
		name       string
		r          Range
		start, end int
		ok         bool
	}{
		{"context lines", Range{3, 6}, 3, 5, true},
		{"mixed", Range{1, 4}, 2, 3, true},
		{"one added line", Range{2, 3}, 2, 2, true},
		{"one context line", Range{0, 1}, 1, 1, true},
		{"removed only uses the next line", Range{1, 2}, 2, 2, true},
		{"empty range", Range{4, 4}, 0, 0, false},
		{"all lines", Range{0, 11}, 1, 10, true},
	}
	for _, tc := range tests {
		s, e, ok := CompareRange(f, tc.r)
		if s != tc.start || e != tc.end || ok != tc.ok {
			t.Errorf("%s: got %d, %d, %v", tc.name, s, e, ok)
		}
	}

	end := File{Lines: []Line{ctx(1, 1, "a"), ctx(2, 2, "b"), rem(3, "c"), rem(4, "d")}}
	if s, e, ok := CompareRange(end, Range{2, 4}); s != 2 || e != 2 || !ok {
		t.Errorf("removed lines at the end: got %d, %d, %v", s, e, ok)
	}
	removedThenGap := File{Lines: []Line{ctx(1, 1, "a"), rem(2, "b"), {Kind: Gap, Text: "@@ -9 +8 @@"}, ctx(9, 8, "c")}}
	if s, e, ok := CompareRange(removedThenGap, Range{1, 2}); s != 8 || e != 8 || !ok {
		t.Errorf("removed lines before a gap: got %d, %d, %v", s, e, ok)
	}
	deleted := File{Status: 'D', Lines: []Line{rem(1, "a"), rem(2, "b")}}
	if _, _, ok := CompareRange(deleted, Range{0, 2}); ok {
		t.Error("a deleted file has no compare line")
	}
	onlyRemoved := File{Lines: []Line{rem(1, "a")}}
	if _, _, ok := CompareRange(onlyRemoved, Range{0, 1}); ok {
		t.Error("expected ok false")
	}
}

func TestReference(t *testing.T) {
	d := DefaultTemplates()
	mention := Templates{File: "@{path}", Line: "@{path}#L{line}", Range: "@{path}#L{start}-{end}"}
	tests := []struct {
		name       string
		t          Templates
		start, end int
		want       string
	}{
		{"default file", d, 0, 0, "src/a.go"},
		{"default line", d, 12, 12, "src/a.go:12"},
		{"default range", d, 12, 34, "src/a.go:12-34"},
		{"mention file", mention, 0, 0, "@src/a.go"},
		{"mention line", mention, 12, 12, "@src/a.go#L12"},
		{"mention range", mention, 12, 34, "@src/a.go#L12-34"},
	}
	for _, tc := range tests {
		if got := Reference(tc.t, "src/a.go", tc.start, tc.end); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := Reference(d, "{line}.go", 3, 3); got != "{line}.go:3" {
		t.Errorf("a path with a placeholder: got %q", got)
	}
	custom := Templates{Line: "{path} line {line} ({start}, {end})"}
	if got := Reference(custom, "p", 4, 4); got != "p line 4 (4, 4)" {
		t.Errorf("got %q", got)
	}
}
