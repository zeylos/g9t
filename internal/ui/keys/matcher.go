package keys

// Matcher turns key names into actions. It handles sequences of two keys.
type Matcher struct {
	maxGoal int
	pending string
}

// NewMatcher returns a Matcher that ignores the bindings of a goal above maxGoal.
func NewMatcher(maxGoal int) *Matcher { return &Matcher{maxGoal: maxGoal} }

func (m *Matcher) Reset() { m.pending = "" }

// Pending reports whether the first key of a sequence waits for the second.
func (m *Matcher) Pending() bool { return m.pending != "" }

// Feed takes one key name and the active contexts in priority order.
// It returns the action, or pending when the key starts a sequence.
func (m *Matcher) Feed(name string, contexts ...Context) (action Action, pending bool) {
	if m.pending != "" {
		first := m.pending
		m.pending = ""
		if name == "<Esc>" {
			return "", false
		}
		if a, ok := m.find(contexts, func(k []string) bool {
			return len(k) == 2 && k[0] == first && k[1] == name
		}); ok {
			return a, false
		}
	}
	act, pending := m.first(contexts, name)
	m.pending = ""
	if pending {
		m.pending = name
	}
	return act, pending
}

// first resolves one key as the first key of a sequence. Lookup returns the first binding that matches.
func (m *Matcher) first(contexts []Context, name string) (action Action, prefix bool) {
	for _, c := range contexts {
		for _, bd := range bindingsOf(c) {
			if bd.Goal > m.maxGoal {
				continue
			}
			for _, entry := range bd.Keys {
				k := splitKeys(entry)
				if len(k) == 1 && k[0] == name {
					return bd.Action, false
				}
				if len(k) == 2 && k[0] == name {
					return "", true
				}
			}
		}
	}
	return "", false
}

// Lookup resolves one key or a sequence of two keys like Feed does, but it never changes the state of the matcher.
// For one key, prefix is true when the key starts a sequence of two keys.
func (m *Matcher) Lookup(contexts []Context, names ...string) (action Action, prefix bool) {
	switch len(names) {
	case 1:
		return m.first(contexts, names[0])
	case 2:
		a, _ := m.find(contexts, func(k []string) bool {
			return len(k) == 2 && k[0] == names[0] && k[1] == names[1]
		})
		return a, false
	}
	return "", false
}

func (m *Matcher) find(contexts []Context, match func([]string) bool) (Action, bool) {
	for _, c := range contexts {
		for _, bd := range bindingsOf(c) {
			if bd.Goal > m.maxGoal {
				continue
			}
			for _, entry := range bd.Keys {
				if match(splitKeys(entry)) {
					return bd.Action, true
				}
			}
		}
	}
	return "", false
}

// Bindings returns the bindings of c that the goal of the matcher allows.
func (m *Matcher) Bindings(c Context) []Binding {
	var out []Binding
	for _, bd := range Bindings(c) {
		if bd.Goal <= m.maxGoal {
			out = append(out, bd)
		}
	}
	return out
}
