package diff

import (
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

type rowSide struct {
	text    string
	cr, eol bool
}

func rowKindFor(inHead, inIndex, inWork bool) (Kind, Stage, bool) {
	switch {
	case inHead && inIndex && inWork:
		return Context, StageNone, true
	case inHead && !inIndex && !inWork:
		return Removed, Staged, true
	case !inHead && inIndex && inWork:
		return Added, Staged, true
	case !inHead && !inIndex && inWork:
		return Added, Unstaged, true
	case inHead && inIndex && !inWork:
		return Removed, Unstaged, true
	case !inHead && inIndex && !inWork:
		return Removed, IndexOnly, true
	}
	return 0, 0, false
}

func sideOf(lines []contentLine) []rowSide {
	out := make([]rowSide, len(lines))
	for i, l := range lines {
		out[i] = rowSide{l.text, l.cr, l.noEOLEnd}
	}
	return out
}

func equalSides(a, b []rowSide) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func checkOrigins(t *testing.T, m *Merged) {
	t.Helper()
	if len(m.Origins) != len(m.File.Lines) {
		t.Fatalf("%d origins for %d lines", len(m.Origins), len(m.File.Lines))
	}
	for name, src := range map[string]*File{"staged": m.Staged, "unstaged": m.Unstaged} {
		if src == nil {
			continue
		}
		last, seen, want := -1, 0, 0
		for _, l := range src.Lines {
			if l.Kind != Gap {
				want++
			}
		}
		for i, o := range m.Origins {
			pos := o.Staged
			if name == "unstaged" {
				pos = o.Unstaged
			}
			if pos < 0 {
				continue
			}
			seen++
			if pos <= last {
				t.Fatalf("%s positions do not grow at line %d", name, i)
			}
			last = pos
			if sl := src.Lines[pos]; sl.Kind == Gap || sl.Text != m.File.Lines[i].Text {
				t.Fatalf("%s line %d is not line %d of the merged file", name, pos, i)
			}
		}
		if seen != want {
			t.Fatalf("%s diff: %d lines used, %d lines present", name, seen, want)
		}
	}
}

// checkFullMerge checks a merged file that shows the whole file against the three contents.
func checkFullMerge(t *testing.T, m *Merged, head, index, work string) {
	t.Helper()
	var gotH, gotI, gotW []rowSide
	var numH, numI, numW []int
	for i, l := range m.File.Lines {
		if l.Kind == Gap {
			t.Fatalf("gap in a full merge: %+v", m.File.Lines)
		}
		o := m.Origins[i]
		rs := rowSide{l.Text, l.CR, l.NoEOL}
		if l.Old > 0 {
			gotH, numH = append(gotH, rs), append(numH, l.Old)
		}
		if o.Index > 0 {
			gotI, numI = append(gotI, rs), append(numI, o.Index)
		}
		if l.New > 0 {
			gotW, numW = append(gotW, rs), append(numW, l.New)
		}
		kind, stage, ok := rowKindFor(l.Old > 0, o.Index > 0, l.New > 0)
		if !ok || l.Kind != kind || l.Stage != stage {
			t.Errorf("line %d %+v with index %d: want kind %v and stage %v (valid %v)", i, l, o.Index, kind, stage, ok)
		}
	}
	for _, c := range []struct {
		name string
		got  []rowSide
		nums []int
		text string
	}{{"HEAD", gotH, numH, head}, {"index", gotI, numI, index}, {"working tree", gotW, numW, work}} {
		if want := sideOf(splitContent(c.text)); !equalSides(c.got, want) {
			t.Errorf("%s: got %v, want %v", c.name, c.got, want)
		}
		for i, n := range c.nums {
			if n != i+1 {
				t.Errorf("%s numbers: %v", c.name, c.nums)
				break
			}
		}
	}
	checkOrigins(t, m)
	checkRangesContained(t, m)
	plain, pos := m.Plain()
	var plainH, plainW []rowSide
	for _, l := range plain.Lines {
		rs := rowSide{l.Text, l.CR, l.NoEOL}
		if l.Old > 0 {
			plainH = append(plainH, rs)
		}
		if l.New > 0 {
			plainW = append(plainW, rs)
		}
	}
	if !equalSides(plainH, gotH) || !equalSides(plainW, gotW) {
		t.Errorf("plain file differs from HEAD and the working tree")
	}
	for i, p := range pos {
		if (m.File.Lines[i].Stage == IndexOnly) != (p < 0) {
			t.Errorf("plain position %d for line %d", p, i)
		}
	}
}

// checkRangesContained checks that each patch builder counts exactly the lines of the range that its action takes, and that it builds a patch for each other count.
func checkRangesContained(t *testing.T, m *Merged) {
	t.Helper()
	n := len(m.File.Lines)
	maxLen := n
	if n > 45 {
		maxLen = 14
	}
	for _, b := range []struct {
		name  string
		build func(Range) (string, int, error)
		takes func(Stage) bool
	}{
		{"stage", m.StagePatch, func(s Stage) bool { return s == Unstaged || s == IndexOnly }},
		{"unstage", m.UnstagePatch, func(s Stage) bool { return s == Staged || s == IndexOnly }},
		{"discard", m.DiscardPatch, func(s Stage) bool { return s == Unstaged || s == IndexOnly }},
	} {
		for s := 0; s <= n; s++ {
			for e := s; e <= min(n, s+maxLen); e++ {
				want := 0
				for i := s; i < e; i++ {
					if b.takes(m.File.Lines[i].Stage) {
						want++
					}
				}
				patch, count, err := b.build(Range{s, e})
				if want == 0 && (patch != "" || count != 0 || err != nil) {
					t.Fatalf("%s [%d,%d): nothing to take, got %q, %d, %v", b.name, s, e, patch, count, err)
				}
				if want > 0 && (count != want || (err == nil) != (patch != "")) {
					t.Fatalf("%s [%d,%d): count %d, want %d; patch %q, error %v", b.name, s, e, count, want, patch, err)
				}
				if err != nil && !errors.Is(err, errNoContext) {
					t.Fatalf("%s [%d,%d): %v", b.name, s, e, err)
				}
			}
		}
	}
}

var headerRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@$`)

// checkPartialMerge checks each shown line of a merged file against the three contents, and the line numbers around each Gap.
func checkPartialMerge(t *testing.T, m *Merged, head, index, work string) {
	t.Helper()
	H, I, W := splitContent(head), splitContent(index), splitContent(work)
	at := func(name string, c []contentLine, n int, l Line) {
		if n > len(c) || c[n-1].text != l.Text || c[n-1].cr != l.CR {
			t.Errorf("%s line %d does not match %+v", name, n, l)
		}
	}
	last := [3]int{}
	gap := [3]bool{true, true, true} // a side restarts its numbers after a Gap line
	type zone struct{ gap, oldN, newN, firstOld, firstNew int }
	var zones []zone
	for i, l := range m.File.Lines {
		if l.Kind == Gap {
			gap = [3]bool{true, true, true}
			zones = append(zones, zone{gap: i})
			continue
		}
		o := m.Origins[i]
		nums := [3]int{l.Old, o.Index, l.New}
		for side, n := range nums {
			if n == 0 {
				continue
			}
			switch {
			case !gap[side] && n != last[side]+1, gap[side] && n <= last[side], n < 1:
				t.Errorf("line %d: number %d after %d on side %d (gap %v)", i, n, last[side], side, gap[side])
			}
			last[side], gap[side] = n, false
		}
		if l.Old > 0 {
			at("HEAD", H, l.Old, l)
		}
		if o.Index > 0 {
			at("index", I, o.Index, l)
		}
		if l.New > 0 {
			at("working tree", W, l.New, l)
		}
		kind, stage, ok := rowKindFor(l.Old > 0, o.Index > 0, l.New > 0)
		if !ok || l.Kind != kind || l.Stage != stage {
			t.Errorf("line %d %+v with index %d: want kind %v and stage %v (valid %v)", i, l, o.Index, kind, stage, ok)
		}
		if n := len(zones); n > 0 {
			z := &zones[n-1]
			if l.Old > 0 {
				if z.oldN == 0 {
					z.firstOld = l.Old
				}
				z.oldN++
			}
			if l.New > 0 {
				if z.newN == 0 {
					z.firstNew = l.New
				}
				z.newN++
			}
		}
	}
	for _, z := range zones {
		g := headerRe.FindStringSubmatch(m.File.Lines[z.gap].Text)
		if g == nil {
			t.Errorf("bad gap header %q", m.File.Lines[z.gap].Text)
			continue
		}
		if count(g[2]) != z.oldN || count(g[4]) != z.newN {
			t.Errorf("gap header %q: counts %d and %d", g[0], z.oldN, z.newN)
		}
		if z.oldN > 0 && atoi(g[1]) != z.firstOld || z.newN > 0 && atoi(g[3]) != z.firstNew {
			t.Errorf("gap header %q: starts %d and %d", g[0], z.firstOld, z.firstNew)
		}
	}
	checkOrigins(t, m)
	checkRangesContained(t, m)
	for _, h := range m.File.Hunks {
		for i := h.Start; i < h.End; i++ {
			if k := m.File.Lines[i].Kind; k != Added && k != Removed {
				t.Errorf("hunk %v holds a line of kind %v", h, k)
			}
		}
	}
}

func randomWords(rng *rand.Rand, n int) []string {
	alphabet := []string{"", "a", "b", "c", "d", "e"}
	out := make([]string, n)
	for i := range out {
		out[i] = alphabet[rng.Intn(len(alphabet))]
	}
	return out
}

func editWords(rng *rand.Rand, lines []string, oneIn int) []string {
	var out []string
	for _, l := range lines {
		switch {
		case rng.Intn(oneIn) == 0:
		case rng.Intn(oneIn) == 0:
			out = append(out, l+"x")
		case rng.Intn(oneIn) == 0:
			out = append(out, l, randomWords(rng, 1)[0])
		default:
			out = append(out, l)
		}
	}
	return out
}

func joinWords(lines []string, finalNewline bool) string {
	if len(lines) == 0 {
		return ""
	}
	s := strings.Join(lines, "\n")
	if finalNewline {
		s += "\n"
	}
	return s
}

func TestMergeRandomFullContext(t *testing.T) {
	iterations := 120
	if testing.Short() {
		iterations = 30
	}
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed line endings %v", mixed), func(t *testing.T) {
			t.Parallel()
			tr := newTrio(t)
			rng := rand.New(rand.NewSource(11))
			checked := 0
			for it := 0; it < iterations && !t.Failed(); it++ {
				head, hasHead := randomContent(rng, mixed)
				index, hasIndex := randomContent(rng, mixed)
				work, hasWork := randomContent(rng, mixed)
				if rng.Intn(6) == 0 {
					head, hasHead = "", false
				}
				if rng.Intn(6) == 0 {
					index, hasIndex = "", false
				}
				if rng.Intn(6) == 0 {
					work, hasWork = "", false
				}
				if rng.Intn(3) == 0 {
					index, hasIndex = head, hasHead
				}
				if rng.Intn(3) == 0 {
					work, hasWork = index, hasIndex
				}
				tr.set(head, index, work, hasHead, hasIndex, hasWork)
				s, u := tr.diffs(fullContext, hasIndex, hasWork)
				if s == nil && u == nil {
					continue
				}
				m, err := Merge(s, u)
				if err != nil {
					t.Fatalf("head %q index %q work %q: %v", head, index, work, err)
				}
				checked++
				label := fmt.Sprintf("head %q index %q work %q", head, index, work)
				checkFullMerge(t, m, head, index, work)
				if t.Failed() {
					t.Logf("%s\nstaged %+v\nunstaged %+v\nmerged %+v", label, s, u, m.File.Lines)
				}
			}
			if checked < iterations/3 {
				t.Errorf("only %d checks", checked)
			}
		})
	}
}

func TestMergeRandomPartialContext(t *testing.T) {
	iterations := 60
	if testing.Short() {
		iterations = 8
	}
	tr := newTrio(t)
	rng := rand.New(rand.NewSource(5))
	checked, gaps := 0, 0
	for it := 0; it < iterations && !t.Failed(); it++ {
		n := 15 + rng.Intn(35)
		headWords := randomWords(rng, n)
		indexWords := editWords(rng, headWords, 14)
		workWords := editWords(rng, indexWords, 14)
		eol := func() bool { return rng.Intn(4) != 0 }
		head, index, work := joinWords(headWords, eol()), joinWords(indexWords, eol()), joinWords(workWords, eol())
		tr.set(head, index, work, true, true, true)
		for _, unified := range []string{"-U0", "-U1", "-U3"} {
			s, u := tr.diffs(unified, true, true)
			if s == nil && u == nil {
				continue
			}
			m, err := Merge(s, u)
			if err != nil {
				t.Fatalf("%s: head %q index %q work %q: %v", unified, head, index, work, err)
			}
			checked++
			for _, l := range m.File.Lines {
				if l.Kind == Gap {
					gaps++
					break
				}
			}
			checkGapHeaders(t, s, u)
			t.Logf("%s: head %q\nindex %q\nwork %q\nstaged %+v\nunstaged %+v\nmerged %+v", unified, head, index, work, s, u, m.File.Lines)
			checkPartialMerge(t, m, head, index, work)
			if t.Failed() {
				t.Fatalf("%s: head %q\nindex %q\nwork %q\nstaged %+v\nunstaged %+v\nmerged %+v", unified, head, index, work, s, u, m.File.Lines)
			}
		}
	}
	t.Logf("%d merges, %d with a gap", checked, gaps)
	if checked < iterations || gaps < iterations/2 {
		t.Errorf("only %d merges, %d with a gap", checked, gaps)
	}
}

// checkGapHeaders checks that a merge of one diff keeps the hunk headers of git.
func checkGapHeaders(t *testing.T, s, u *File) {
	t.Helper()
	for _, src := range []*File{s, u} {
		if src == nil {
			continue
		}
		var staged, unstaged *File
		if src == s {
			staged = src
		} else {
			unstaged = src
		}
		m, err := Merge(staged, unstaged)
		if err != nil {
			t.Fatal(err)
		}
		var want, got []string
		for _, l := range src.Lines {
			if l.Kind == Gap {
				want = append(want, l.Text[:strings.Index(l.Text[3:], "@@")+5])
			}
		}
		for _, l := range m.File.Lines {
			if l.Kind == Gap {
				got = append(got, l.Text)
			}
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("gap headers %q, want %q", got, want)
		}
		if src != s && len(m.File.Lines) != len(src.Lines) {
			t.Errorf("%d lines for %d", len(m.File.Lines), len(src.Lines))
		}
	}
}
