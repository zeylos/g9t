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
