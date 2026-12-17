package keys

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestName(t *testing.T) {
	tests := []struct {
		key  tea.Key
		want string
	}{
		{tea.Key{Code: 'j', Text: "j"}, "j"},
		{tea.Key{Code: 'j', ShiftedCode: 'J', Text: "J", Mod: tea.ModShift}, "J"},
		{tea.Key{Code: ']', Text: "]"}, "]"},
		{tea.Key{Code: '/', Text: "/"}, "/"},
		{tea.Key{Code: 'x', Mod: tea.ModCtrl}, "<C-x>"},
		{tea.Key{Code: 'd', Mod: tea.ModCtrl}, "<C-d>"},
		{tea.Key{Code: 'j', Text: "j", Mod: tea.ModAlt}, "<A-j>"},
		{tea.Key{Code: tea.KeyEnter}, "<CR>"},
		{tea.Key{Code: tea.KeyEscape}, "<Esc>"},
		{tea.Key{Code: tea.KeyTab}, "<Tab>"},
		{tea.Key{Code: tea.KeyUp}, "<Up>"},
		{tea.Key{Code: tea.KeyDown}, "<Down>"},
		{tea.Key{Code: tea.KeyLeft}, "<Left>"},
		{tea.Key{Code: tea.KeyRight}, "<Right>"},
		{tea.Key{Code: tea.KeyHome}, "<Home>"},
		{tea.Key{Code: tea.KeyEnd}, "<End>"},
		{tea.Key{Code: tea.KeyPgUp}, "<PageUp>"},
		{tea.Key{Code: tea.KeyPgDown}, "<PageDown>"},
		{tea.Key{Code: tea.KeySpace, Text: " "}, "<Space>"},
		{tea.Key{Code: tea.KeyBackspace}, "<BS>"},
		{tea.Key{Code: tea.KeyUp, Mod: tea.ModCtrl}, "<C-Up>"},
		{tea.Key{Code: 'r', BaseCode: 'o', Mod: tea.ModCtrl}, "<C-r>"},
		{tea.Key{Code: 'R', Mod: tea.ModCtrl | tea.ModShift}, "<C-S-r>"},
		{tea.Key{Code: tea.KeySpace, Mod: tea.ModCtrl}, "<C-Space>"},
		{tea.Key{Code: '+', Mod: tea.ModCtrl}, "<C-+>"},
	}
	for _, tt := range tests {
		if got := Name(tea.KeyPressMsg(tt.key)); got != tt.want {
			t.Errorf("Name(%+v) = %q, want %q", tt.key, got, tt.want)
		}
	}
}

func TestSplitKeys(t *testing.T) {
	tests := map[string][]string{
		"gg":     {"g", "g"},
		"za":     {"z", "a"},
		"<C-x>":  {"<C-x>"},
		"<Home>": {"<Home>"},
		"j":      {"j"},
	}
	for in, want := range tests {
		got := splitKeys(in)
		if len(got) != len(want) {
			t.Fatalf("splitKeys(%q) = %v, want %v", in, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("splitKeys(%q) = %v, want %v", in, got, want)
			}
		}
	}
}

var allContexts = []Context{
	Global, Motion, PushKeys, Table, TableBranches, TableTags, TableCommits, TableStash,
	TableReview, TablePR, TableRemotes, Tree, TreeDiff, DiffBody, Card, TextView,
}

func keySet(c Context) map[string]bool {
	set := map[string]bool{}
	for _, bd := range Bindings(c) {
		for _, k := range bd.Keys {
			set[k] = true
		}
	}
	return set
}

func TestNoDuplicateKeyInContext(t *testing.T) {
	for _, c := range allContexts {
		seen := map[string]Action{}
		for _, bd := range Bindings(c) {
			if bd.Hint == "" || bd.Goal < 1 || bd.Goal > 3 {
				t.Errorf("%s: binding %q has a bad hint or goal", c, bd.Action)
			}
			for _, k := range bd.Keys {
				if other, ok := seen[k]; ok {
					t.Errorf("%s: key %q is bound to %q and %q", c, k, other, bd.Action)
				}
				seen[k] = bd.Action
			}
		}
	}
}

func TestGlobalAndMotionDoNotShareKeys(t *testing.T) {
	motion := keySet(Motion)
	for k := range keySet(Global) {
		if motion[k] {
			t.Errorf("key %q is in Global and in Motion", k)
		}
	}
}

func TestMatcherSingleKey(t *testing.T) {
	m := NewMatcher(1)
	if a, p := m.Feed("j", Motion); a != Down || p {
		t.Errorf("got %q %v", a, p)
	}
	if a, p := m.Feed("<Down>", Motion); a != Down || p {
		t.Errorf("got %q %v", a, p)
	}
	if a, p := m.Feed("<C-c>", Motion, Global); a != Quit || p {
		t.Errorf("got %q %v", a, p)
	}
	if a, p := m.Feed("q", Motion, Global); a != "" || p {
		t.Errorf("got %q %v", a, p)
	}
}

func TestMatcherSequences(t *testing.T) {
	m := NewMatcher(1)
	if a, p := m.Feed("g", Motion); a != "" || !p {
		t.Fatalf("g: got %q %v", a, p)
	}
	if a, p := m.Feed("g", Motion); a != Top || p {
		t.Errorf("gg: got %q %v", a, p)
	}
	if a, p := m.Feed("g", Motion); a != "" || !p {
		t.Fatalf("g again: got %q %v", a, p)
	}
	if a, p := m.Feed("G", Motion); a != Bottom || p {
		t.Errorf("g then G: got %q %v", a, p)
	}
	if a, p := m.Feed("z", Tree, Motion); a != "" || !p {
		t.Fatalf("z: got %q %v", a, p)
	}
	if a, p := m.Feed("a", Tree, Motion); a != ToggleDirectory || p {
		t.Errorf("za: got %q %v", a, p)
	}
}

func TestMatcherInterruptedSequence(t *testing.T) {
	m := NewMatcher(1)
	m.Feed("g", Motion)
	if a, p := m.Feed("j", Motion); a != Down || p {
		t.Errorf("g then j: got %q %v", a, p)
	}
	if a, p := m.Feed("j", Motion); a != Down || p {
		t.Errorf("j alone: got %q %v", a, p)
	}
	m.Feed("g", Motion)
	if a, p := m.Feed("x", Motion); a != "" || p {
		t.Errorf("g then x: got %q %v", a, p)
	}
	m.Feed("g", Motion)
	m.Reset()
	if a, p := m.Feed("g", Motion); a != "" || !p {
		t.Errorf("after reset: got %q %v", a, p)
	}
}

func TestMatcherEscDropsPendingKey(t *testing.T) {
	m := NewMatcher(1)
	m.Feed("g", Motion)
	if a, p := m.Feed("<Esc>", Motion, Global); a != "" || p {
		t.Errorf("g then Esc: got %q %v", a, p)
	}
	if a, _ := m.Feed("<Esc>", Motion, Global); a != Back {
		t.Errorf("Esc alone: got %q", a)
	}
}

func TestMatcherBindingsFiltersByGoal(t *testing.T) {
	has := func(m *Matcher, a Action) bool {
		for _, bd := range m.Bindings(DiffBody) {
			if bd.Action == a {
				return true
			}
		}
		return false
	}
	if has(NewMatcher(0), Stage) || !has(NewMatcher(1), Stage) || !has(NewMatcher(1), NextHunk) {
		t.Error("Bindings does not follow the goal")
	}
}

func TestShadowing(t *testing.T) {
	tableLike := func(c Context) []Context { return []Context{Table, c, Motion, Global} }
	lists := [][]Context{
		{Table, TableBranches, PushKeys, Motion, Global},
		{Table, TableCommits, PushKeys, Motion, Global},
		tableLike(TableTags), tableLike(TableCommits), tableLike(TableStash), tableLike(TableReview), tableLike(TablePR), tableLike(TableRemotes),
		{Tree, TreeDiff, PushKeys, Motion, Global},
		{Tree, Motion, Global},
		{Card, DiffBody, PushKeys, Motion, Global},
		{DiffBody, PushKeys, Motion, Global},
		{TextView, Motion, Global},
	}
	for _, list := range lists {
		single, first := map[string]Context{}, map[string]Context{}
		for _, c := range list {
			for _, bd := range Bindings(c) {
				for _, entry := range bd.Keys {
					k := splitKeys(entry)
					if len(k) == 1 {
						single[k[0]] = c
					}
					if len(k) == 2 {
						first[k[0]] = c
					}
				}
			}
		}
		for k, c := range first {
			if sc, ok := single[k]; ok {
				t.Errorf("%v: key %q is a single key in %s and starts a sequence in %s", list, k, sc, c)
			}
		}
	}
}

func TestMatcherContextPriority(t *testing.T) {
	m := NewMatcher(1)
	if a, _ := m.Feed("<C-x>", Card, DiffBody); a != DeleteComment {
		t.Errorf("card first: got %q", a)
	}
	if a, _ := m.Feed("c", DiffBody, TableBranches); a != Comment {
		t.Errorf("diff body first: got %q", a)
	}
	if a, _ := m.Feed("c", TableBranches, DiffBody); a != ShowCommits {
		t.Errorf("branches first: got %q", a)
	}
}

func TestMatcherGoalFilter(t *testing.T) {
	if a, _ := NewMatcher(0).Feed("s", DiffBody); a != "" {
		t.Errorf("goal 0 matched %q", a)
	}
	if a, _ := NewMatcher(1).Feed("s", DiffBody); a != Stage {
		t.Errorf("goal 1: got %q", a)
	}
	if a, _ := NewMatcher(1).Feed("!", Global); a != GitCommand {
		t.Errorf("goal 1: got %q", a)
	}
}

func TestToggleWrapIsBoundInTheBodies(t *testing.T) {
	for _, c := range []Context{DiffBody, TextView} {
		found := false
		for _, bd := range Bindings(c) {
			if bd.Action != ToggleWrap {
				continue
			}
			found = true
			if len(bd.Keys) != 1 || bd.Keys[0] != "w" || bd.Hint != "wrap or cut long lines" {
				t.Errorf("%s: wrong binding %+v", c, bd)
			}
		}
		if !found {
			t.Errorf("%s does not bind %s", c, ToggleWrap)
		}
	}
	for _, c := range []Context{Table, Tree, TreeDiff, Card, Motion, Global} {
		for _, bd := range Bindings(c) {
			if bd.Action == ToggleWrap {
				t.Errorf("%s binds %s", c, ToggleWrap)
			}
		}
	}
}
