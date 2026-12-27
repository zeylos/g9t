package diffview

import "testing"

func TestGoToChangeNearPicksNearestRow(t *testing.T) {
	f := fileOf(" a", "+b", " c", " d", " e", "+f", " g")
	cases := []struct {
		place int
		above bool
		want  int
	}{
		{2, false, 1},
		{2, true, 1},
		{4, false, 5},
		{4, true, 5},
		{3, true, 1},
		{3, false, 5},
		{5, true, 5},
		{0, false, 1},
		{6, true, 5},
	}
	for _, c := range cases {
		m := newModel(t, 40, 10, f)
		if !m.GoToChangeNear(0, c.place, c.above) {
			t.Fatalf("place %d above %v: false", c.place, c.above)
		}
		if got, _ := m.CursorLine(); got != c.want {
			t.Errorf("place %d above %v: cursor %d, want %d", c.place, c.above, got, c.want)
		}
	}
}

func TestGoToChangeNearWithoutChangedLine(t *testing.T) {
	m := newModel(t, 40, 10, fileOf(" a", " b", " c"))
	if m.GoToChangeNear(0, 1, true) {
		t.Error("true for a file without changed line")
	}
}

func TestGoToRowMovesToAnyShownRow(t *testing.T) {
	m := newModel(t, 40, 10, fileOf(" a", "+b", " c"))
	for _, idx := range []int{2, 0, 1} {
		if !m.GoToRow(idx) {
			t.Fatalf("row %d: false", idx)
		}
		if got, _ := m.CursorLine(); got != idx {
			t.Errorf("cursor %d, want %d", got, idx)
		}
	}
}

func TestGoToRowRefusesRowsOutsideTheFile(t *testing.T) {
	m := newModel(t, 40, 10, fileOf(" a", "+b", " c"))
	m.GoToRow(1)
	for _, idx := range []int{-1, 3, 99} {
		if m.GoToRow(idx) {
			t.Errorf("row %d: true", idx)
		}
	}
	if got, _ := m.CursorLine(); got != 1 {
		t.Errorf("cursor %d, want 1", got)
	}
}

func TestGoToRowRefusesAHiddenRow(t *testing.T) {
	m := newModel(t, 40, 10, fileOf(" a", " b", " c", " d", "+e", " f"))
	m.SetFullFile(false, 1)
	if !m.GoToRow(4) {
		t.Fatal("the shown row is refused")
	}
	if m.GoToRow(0) {
		t.Error("a row that the context hides: true")
	}
	if got, _ := m.CursorLine(); got != 4 {
		t.Errorf("cursor %d, want 4", got)
	}
}

func TestGoToRowRefusesAGapRow(t *testing.T) {
	m := newModel(t, 40, 10, fileOf(" a", "+b", " c", "@@", " d", "+e", " f"))
	m.GoToRow(1)
	if m.GoToRow(3) {
		t.Error("a gap row: true")
	}
	if got, _ := m.CursorLine(); got != 1 {
		t.Errorf("cursor %d, want 1", got)
	}
}
