package keys

import "testing"

func TestMoveKeys(t *testing.T) {
	want := map[string]Action{"<Left>": ScrollLeft, "H": ScrollLeft, "<Right>": ScrollRight, "L": ScrollRight, "0": ScrollStart}
	for _, ctxs := range [][]Context{{DiffBody, Motion, Global}, {Table, TableBranches, Motion, Global}, {TextView, Motion, Global}} {
		m := NewMatcher(3)
		for key, act := range want {
			if got, pending := m.Feed(key, ctxs...); got != act || pending {
				t.Errorf("%v: %s gives %q, want %q", ctxs[0], key, got, act)
			}
		}
		m.Feed("g", ctxs...)
		if got, _ := m.Feed("0", ctxs...); got != ScrollStart || m.Pending() {
			t.Errorf("%v: 0 after g gives %q", ctxs[0], got)
		}
	}
	m := NewMatcher(3)
	for key := range want {
		if got, _ := m.Feed(key, Tree, TreeDiff, Motion, Global); got != "" {
			t.Errorf("the file tree gives %q for %s", got, key)
		}
	}
}
