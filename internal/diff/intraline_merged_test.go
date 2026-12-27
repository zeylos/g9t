package diff

import "testing"

func mergedBlock(rows ...Line) (*File, Hunk) {
	f := &File{Path: "f", Status: 'M', Merged: true, Lines: rows}
	buildHunks(f)
	return f, f.Hunks[0]
}

func markedRows(t *testing.T, f *File, h Hunk) []bool {
	t.Helper()
	res := Changes(f, h)
	if len(res) != h.End-h.Start {
		t.Fatalf("%d results for %d lines", len(res), h.End-h.Start)
	}
	marked := make([]bool, len(res))
	for i, rs := range res {
		marked[i] = len(rs) > 0
	}
	return marked
}

func TestChangesMergedPairsInsideOneSourceDiff(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []Line
		want []bool
	}{
		{
			"staged removal does not take the partner of an unstaged change",
			[]Line{
				mrow(Removed, 1, 0, "alpha = unrelated(1)", Staged),
				mrow(Removed, 2, 0, "value = compute(1)", Unstaged),
				mrow(Added, 0, 1, "value = compute(2)", Unstaged),
			},
			[]bool{false, true, true},
		},
		{
			"a line that only the index has pairs with the line of the working tree",
			[]Line{
				mrow(Removed, 1, 0, "alpha = unrelated(1)", Staged),
				mrow(Removed, 0, 0, "value = compute(1)", IndexOnly),
				mrow(Added, 0, 1, "value = compute(2)", Unstaged),
			},
			[]bool{false, true, true},
		},
		{
			"a staged removal does not pair with an unstaged addition",
			[]Line{
				mrow(Removed, 1, 0, "value = compute(1)", Staged),
				mrow(Added, 0, 1, "value = compute(2)", Unstaged),
			},
			[]bool{false, false},
		},
		{
			"a line that only the index has does not pair with a staged addition",
			[]Line{
				mrow(Removed, 1, 0, "x", Staged),
				mrow(Removed, 0, 0, "foo(2)", IndexOnly),
				mrow(Added, 0, 1, "foo(1)", Staged),
			},
			[]bool{false, false, false},
		},
		{
			"a staged removal pairs with a staged addition across a row of the other diff",
			[]Line{
				mrow(Removed, 1, 0, "value = compute(1)", Staged),
				mrow(Removed, 2, 0, "other line", Unstaged),
				mrow(Added, 0, 1, "value = compute(2)", Staged),
			},
			[]bool{true, false, true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, h := mergedBlock(tc.rows...)
			got := markedRows(t, f, h)
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("rows marked %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestChangesMergedFromGit(t *testing.T) {
	tr := newTrio(t)
	tr.set("alpha = unrelated(1)\nvalue = compute(1)\n", "value = compute(1)\n", "value = compute(2)\n", true, true, true)
	s, u := tr.diffs(fullContext, true, true)
	m, err := Merge(s, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.File.Hunks) != 1 {
		t.Fatalf("hunks %v", m.File.Hunks)
	}
	got := markedRows(t, &m.File, m.File.Hunks[0])
	if len(got) != 3 || got[0] || !got[1] || !got[2] {
		t.Errorf("rows marked %v", got)
	}
}
