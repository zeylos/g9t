package diff

import "testing"

func row(kind Kind, old, new int, st Stage) Line {
	return Line{Kind: kind, Old: old, New: new, Stage: st, Text: "t"}
}

func fileWithHunks(lines ...Line) File {
	f := File{Lines: lines, Merged: true}
	buildHunks(&f)
	return f
}

func takesStage(s Stage) bool   { return s == Unstaged || s == IndexOnly }
func takesUnstage(s Stage) bool { return s == Staged || s == IndexOnly }

// 0 ctx | 1 +U | 2 -S | 3 ctx | 4 +S | 5 ctx | 6 +U | 7 +U | 8 ctx | 9 index only | 10 +U | 11 ctx
func goalFile() File {
	return fileWithHunks(
		row(Context, 1, 1, StageNone),
		row(Added, 0, 2, Unstaged),
		row(Removed, 2, 0, Staged),
		row(Context, 3, 3, StageNone),
		row(Added, 0, 4, Staged),
		row(Context, 4, 5, StageNone),
		row(Added, 0, 6, Unstaged),
		row(Added, 0, 7, Unstaged),
		row(Context, 5, 8, StageNone),
		row(Removed, 0, 0, IndexOnly),
		row(Added, 0, 9, Unstaged),
		row(Context, 6, 10, StageNone),
	)
}

func TestGoalRowForward(t *testing.T) {
	f := goalFile()
	for _, c := range []struct {
		name  string
		r     Range
		takes func(Stage) bool
		want  int
		ok    bool
	}{
		{"stage first hunk goes to the next useful hunk", Range{1, 3}, takesStage, 6, true},
		{"stage skips the hunk with staged rows only", Range{1, 3}, takesStage, 6, true},
		{"stage the second useful hunk goes to the index only row", Range{6, 8}, takesStage, 9, true},
		{"stage the last hunk has no target", Range{9, 11}, takesStage, 0, false},
		{"unstage the first hunk goes to the hunk of a staged row", Range{1, 3}, takesUnstage, 4, true},
		{"unstage after the staged row goes to the index only row", Range{4, 5}, takesUnstage, 9, true},
		{"unstage the last hunk has no target", Range{9, 11}, takesUnstage, 0, false},
		{"selection: the useful row that remains in the hunk", Range{6, 7}, takesStage, 7, true},
		{"selection of the first row of a mixed hunk", Range{1, 2}, takesUnstage, 2, true},
		{"selection of the whole hunk goes on", Range{6, 8}, takesStage, 9, true},
	} {
		got, ok := GoalRow(f, c.r, c.takes, false)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %d, %v; want %d, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestGoalRowBackward(t *testing.T) {
	f := goalFile()
	for _, c := range []struct {
		name  string
		r     Range
		takes func(Stage) bool
		want  int
		ok    bool
	}{
		{"stage back from the last hunk goes to the start of the previous useful hunk", Range{9, 11}, takesStage, 6, true},
		{"stage back from the second hunk goes to the first", Range{6, 8}, takesStage, 1, true},
		{"stage back from the first hunk has no target", Range{1, 3}, takesStage, 0, false},
		{"unstage back from the last hunk goes to the staged row", Range{9, 11}, takesUnstage, 4, true},
		{"selection: the last useful row before it in the hunk", Range{7, 8}, takesStage, 6, true},
		{"selection of the first row has no useful row before it", Range{6, 7}, takesStage, 1, true},
		{"unstage back inside a mixed hunk", Range{2, 3}, takesUnstage, 0, false},
	} {
		got, ok := GoalRow(f, c.r, c.takes, true)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %d, %v; want %d, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestGoalRowWithoutChangedRowInTheRange(t *testing.T) {
	if _, ok := GoalRow(goalFile(), Range{3, 4}, takesStage, false); ok {
		t.Error("a range with no changed row has a goal")
	}
}

func TestOtherSideRow(t *testing.T) {
	f := goalFile()
	for _, c := range []struct {
		name  string
		r     Range
		takes func(Stage) bool
		back  bool
		want  int
		ok    bool
	}{
		{"forward: the last useful row before the selection", Range{7, 8}, takesStage, false, 6, true},
		{"forward: no useful row before the selection in the hunk", Range{6, 7}, takesStage, false, 0, false},
		{"forward: a row of the other stage is not useful", Range{2, 3}, takesUnstage, false, 0, false},
		{"forward: the index only row is useful", Range{10, 11}, takesStage, false, 9, true},
		{"back: the first useful row after the selection", Range{6, 7}, takesStage, true, 7, true},
		{"back: no useful row after the selection in the hunk", Range{7, 8}, takesStage, true, 0, false},
		{"no changed row in the range", Range{3, 4}, takesStage, false, 0, false},
	} {
		got, ok := OtherSideRow(f, c.r, c.takes, c.back)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %d, %v; want %d, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestRepairRow(t *testing.T) {
	f := goalFile()
	for _, c := range []struct {
		name  string
		idx   int
		takes func(Stage) bool
		back  bool
		want  int
		ok    bool
	}{
		{"forward: the row of the hunk that follows", 6, takesStage, false, 7, true},
		{"forward: the start of the next useful hunk", 4, takesStage, false, 6, true},
		{"forward: nothing follows the last hunk", 10, takesStage, false, 0, false},
		{"forward from a context row", 3, takesStage, false, 6, true},
		{"back: the start of the previous useful hunk", 4, takesStage, true, 1, true},
		{"back: the last useful row before it in the hunk", 7, takesStage, true, 6, true},
		{"back: the hunk of a row for the other key is skipped", 9, takesUnstage, true, 4, true},
		{"back from a context row", 5, takesUnstage, true, 4, true},
		{"back: nothing precedes the first hunk", 1, takesStage, true, 0, false},
	} {
		got, ok := RepairRow(f, c.idx, c.takes, c.back)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %d, %v; want %d, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestUsefulHunk(t *testing.T) {
	f := goalFile()
	for _, c := range []struct {
		name  string
		takes func(Stage) bool
		last  bool
		want  int
		ok    bool
	}{
		{"first for stage", takesStage, false, 1, true},
		{"last for stage", takesStage, true, 9, true},
		{"first for unstage", takesUnstage, false, 1, true},
		{"last for unstage", takesUnstage, true, 9, true},
	} {
		got, ok := UsefulHunk(f, c.takes, c.last)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %d, %v; want %d, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	if _, ok := UsefulHunk(fileWithHunks(row(Added, 0, 1, Staged)), takesStage, false); ok {
		t.Error("a file with staged rows only has a useful hunk for stage")
	}
}

func TestRowRefOfNumberedAndUnnumberedRows(t *testing.T) {
	f := goalFile()
	for _, c := range []struct {
		idx  int
		want RowRef
	}{
		{1, RowRef{Num: 2}},
		{2, RowRef{Base: true, Num: 2}},
		{9, RowRef{Num: 9, Off: -1}},
		{0, RowRef{Num: 1}},
	} {
		got, ok := RefOf(f, c.idx, nil)
		if !ok || got != c.want {
			t.Errorf("row %d: %+v, %v; want %+v", c.idx, got, ok, c.want)
		}
	}
}

func TestRowRefSkipsTheRowsThatLeave(t *testing.T) {
	f := fileWithHunks(
		row(Context, 1, 1, StageNone),
		row(Removed, 0, 0, IndexOnly),
		row(Removed, 0, 0, IndexOnly),
		row(Removed, 0, 0, IndexOnly),
		row(Added, 0, 2, Unstaged),
	)
	leaves := func(i int) bool { return i == 1 }
	ref, ok := RefOf(f, 2, leaves)
	if !ok || ref != (RowRef{Num: 2, Off: -2}) {
		t.Fatalf("ref %+v, %v", ref, ok)
	}
	after := fileWithHunks(
		row(Context, 1, 1, StageNone),
		row(Removed, 0, 0, IndexOnly),
		row(Removed, 0, 0, IndexOnly),
		row(Added, 0, 2, Staged),
	)
	if at, ok := FindRow(after, ref); !ok || at != 1 {
		t.Errorf("found %d, %v; want row 1", at, ok)
	}
}

func TestRowRefAfterTheLastNumberedRow(t *testing.T) {
	f := fileWithHunks(
		row(Context, 1, 1, StageNone),
		row(Removed, 0, 0, IndexOnly),
		row(Removed, 0, 0, IndexOnly),
	)
	ref, ok := RefOf(f, 2, nil)
	if !ok || ref != (RowRef{Num: 1, Off: 2}) {
		t.Fatalf("ref %+v, %v", ref, ok)
	}
	if at, ok := FindRow(f, ref); !ok || at != 2 {
		t.Errorf("found %d, %v", at, ok)
	}
}

func TestRowRefDoesNotCrossAGap(t *testing.T) {
	f := fileWithHunks(
		row(Removed, 0, 0, IndexOnly),
		Line{Kind: Gap, Text: "@@"},
		row(Context, 1, 1, StageNone),
	)
	if ref, ok := RefOf(f, 0, nil); ok {
		t.Errorf("a row next to a gap has the ref %+v", ref)
	}
}

func TestFindRowOutOfRange(t *testing.T) {
	f := goalFile()
	if _, ok := FindRow(f, RowRef{Num: 99}); ok {
		t.Error("found a missing number")
	}
	if _, ok := FindRow(f, RowRef{Num: 1, Off: -1}); ok {
		t.Error("found a row before the file")
	}
	if at, ok := FindRow(f, RowRef{Base: true, Num: 2}); !ok || at != 2 {
		t.Errorf("base number 2: %d, %v", at, ok)
	}
}

func numberlessFile() File {
	return fileWithHunks(
		row(Removed, 0, 0, IndexOnly),
		row(Removed, 0, 0, IndexOnly),
		row(Removed, 0, 0, IndexOnly),
	)
}

func TestRowRefCountsTheRowsOfAFileWithNoNumber(t *testing.T) {
	f := numberlessFile()
	leaves := func(i int) bool { return i == 0 }
	for _, c := range []struct {
		idx  int
		skip func(int) bool
		want RowRef
	}{
		{0, nil, RowRef{}},
		{2, nil, RowRef{Off: 2}},
		{1, leaves, RowRef{Off: 0}},
		{2, leaves, RowRef{Off: 1}},
	} {
		got, ok := RefOf(f, c.idx, c.skip)
		if !ok || got != c.want {
			t.Errorf("row %d: %+v, %v; want %+v", c.idx, got, ok, c.want)
		}
	}
}

func TestFindRowByTheCountOfRows(t *testing.T) {
	after := numberlessFile()
	after.Lines = after.Lines[:2]
	ref, _ := RefOf(numberlessFile(), 1, func(i int) bool { return i == 0 })
	if at, ok := FindRow(after, ref); !ok || at != 0 {
		t.Errorf("found %d, %v; want row 0", at, ok)
	}
	if _, ok := FindRow(after, RowRef{Off: 2}); ok {
		t.Error("found a row after the file")
	}
	if _, ok := FindRow(after, RowRef{Off: -1}); ok {
		t.Error("found a row before the file")
	}
}

func TestGoalRowOnARangeWithNoHunkRow(t *testing.T) {
	f := goalFile()
	f.Hunks = nil
	if at, ok := GoalRow(f, Range{1, 3}, takesStage, false); ok {
		t.Errorf("row %d with no hunk", at)
	}
}

func TestLineChanged(t *testing.T) {
	for k, want := range map[Kind]bool{Added: true, Removed: true, Context: false, Gap: false} {
		if got := (Line{Kind: k}).Changed(); got != want {
			t.Errorf("kind %v: %v", k, got)
		}
	}
}
