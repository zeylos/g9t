package diff

import (
	"fmt"
	"math/rand"
	"reflect"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/zeylos/g9t/internal/testutil"
)

// mark renders s with each range in square brackets.
func mark(s string, rs []Span) string {
	var sb strings.Builder
	p := 0
	for _, r := range rs {
		sb.WriteString(s[p:r.Start] + "[" + s[r.Start:r.End] + "]")
		p = r.End
	}
	return sb.String() + s[p:]
}

func blockFile(removed, added []string) (*File, Hunk) {
	f := &File{}
	for _, t := range removed {
		f.Lines = append(f.Lines, Line{Kind: Removed, Text: t})
	}
	for _, t := range added {
		f.Lines = append(f.Lines, Line{Kind: Added, Text: t})
	}
	return f, Hunk{0, len(f.Lines)}
}

func markAll(f *File, h Hunk) []string {
	res := Changes(f, h)
	out := make([]string, len(res))
	for i, rs := range res {
		out[i] = mark(f.Lines[h.Start+i].Text, rs)
	}
	return out
}

func pairMarks(old, new string) (string, string) {
	f, h := blockFile([]string{old}, []string{new})
	m := markAll(f, h)
	return m[0], m[1]
}

func TestChangesPairs(t *testing.T) {
	tests := []struct {
		name, old, new, wantOld, wantNew string
	}{
		{"one letter of an argument", "foo(bar)", "foo(baz)", "foo(ba[r])", "foo(ba[z])"},
		{"renamed identifier", "x := userName + 1", "x := userID + 1", "x := user[Name] + 1", "x := user[ID] + 1"},
		{"renamed whole word", "return alpha(x)", "return omega(x)", "return [alpha](x)", "return [omega](x)"},
		{"changed number", "const limit = 100", "const limit = 250", "const limit = [100]", "const limit = [250]"},
		{"number grows", "const limit = 100", "const limit = 1000", "const limit = 100", "const limit = 100[0]"},
		{"added argument", "call(a, b)", "call(a, b, c)", "call(a, b)", "call(a, b[, c])"},
		{"changed string content", `msg := "hello world"`, `msg := "hello there"`, `msg := "hello [world]"`, `msg := "hello [there]"`},
		{"trailing comma", "\tName string", "\tName string,", "\tName string", "\tName string[,]"},
		{"more indentation", "\tfoo()", "\t\tfoo()", "\tfoo()", "\t[\t]foo()"},
		{"tabs to spaces", "\tfoo()", "    foo()", "[\t]foo()", "[    ]foo()"},
		{"less indentation", "        foo()", "    foo()", "    [    ]foo()", "    foo()"},
		{"swapped operator", "if a == b {", "if a != b {", "if a [=]= b {", "if a [!]= b {"},
		{"swapped plus", "total = a + b", "total = a - b", "total = a [+] b", "total = a [-] b"},
		{"pure insertion", "foo bar", "foo big bar", "foo bar", "foo [big ]bar"},
		{"pure deletion", "foo big bar", "foo bar", "foo [big ]bar", "foo bar"},
		{"inserted word", "func f(a int)", "func f(a, b int)", "func f(a int)", "func f(a[, b] int)"},
		{"two separate changes", "a(1, 2, 3, 4, 5)", "a(1, 9, 3, 4, 8)", "a(1, [2], 3, 4, [5])", "a(1, [9], 3, 4, [8])"},
		{"gap of one rune merges", "x.a(1)", "y.b(1)", "[x.a](1)", "[y.b](1)"},
		{"long trailing comment", "foo()", "foo() // a long explanation of the call", "foo()", "foo()[ // a long explanation of the call]"},
		{"long removed comment", "foo() // a long explanation of the call", "foo()", "foo()[ // a long explanation of the call]", "foo()"},
		{"unrelated lines", "x := compute(alpha)", "return nothing, errors.New(msg)", "x := compute(alpha)", "return nothing, errors.New(msg)"},
		{"too different", "alpha beta gamma", "one two three", "alpha beta gamma", "one two three"},
		{"equal", "same line", "same line", "same line", "same line"},
		{"empty to text", "", "hello", "", "hello"},
		{"text to empty", "hello", "", "hello", ""},
		{"both empty", "", "", "", ""},
		{"whitespace only line", "a", "a   ", "a", "a[   ]"},
		{"cjk gap of one rune merges", "名前 = 山.田", "名前 = 川.畑", "名前 = [山.田]", "名前 = [川.畑]"},
		{"cjk shared rune stays unmarked", "名前 = 山田", "名前 = 田中", "名前 = [山]田", "名前 = 田[中]"},
		{"wrapped call", "return v, nil", "return strings.TrimSpace(v), nil", "return v, nil", "return [strings.TrimSpace(]v[)], nil"},
		{"nested call", "x := f(a)", "x := f(g(a))", "x := f(a)", "x := f([g(]a[)])"},
		{"unchanged closing paren", "count(first, second)", "count(first, third, 4) // sum", "count(first, [second])", "count(first, [third, 4])[ // sum]"},
		{"moved arguments", "foo(alpha, beta, gamma)", "foo(gamma, alpha, beta)", "foo(alpha, beta[, gamma])", "foo([gamma, ]alpha, beta)"},
		{"emoji", "say 😀 now", "say 😎 now", "say [😀] now", "say [😎] now"},
		{"multibyte letters", "café au lait", "cafés au lait", "café au lait", "café[s] au lait"},
		{"combining mark", "e\u0301a", "e\u0300a", "e[\u0301]a", "e[\u0300]a"},
		{"invalid utf-8", "a\xffb c", "a\xfeb c", "a[\xff]b c", "a[\xfe]b c"},
		{"invalid vs replacement char", "a\xffb c", "a�b c", "a[\xff]b c", "a[�]b c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, n := pairMarks(tt.old, tt.new)
			if o != tt.wantOld || n != tt.wantNew {
				t.Errorf("got %q -> %q, want %q -> %q", o, n, tt.wantOld, tt.wantNew)
			}
		})
	}
}

func TestChangesGapMerge(t *testing.T) {
	o, n := pairMarks("foo(a, b, c)", "foo(x, b, y)")
	if o != "foo([a], b, [c])" || n != "foo([x], b, [y])" {
		t.Errorf("got %q %q", o, n)
	}
	o, n = pairMarks("f(a,b)", "f(x,y)")
	if o != "f([a,b])" || n != "f([x,y])" {
		t.Errorf("one non-space rune must merge: got %q %q", o, n)
	}
}

func TestChangesCRAndNoEOL(t *testing.T) {
	f := &File{Lines: []Line{
		{Kind: Removed, Text: "same", NoEOL: true},
		{Kind: Added, Text: "same", CR: true},
	}}
	for i, rs := range Changes(f, Hunk{0, 2}) {
		if rs != nil {
			t.Errorf("line %d: got %v, want nil", i, rs)
		}
	}
}

func TestChangesBlocks(t *testing.T) {
	t.Run("only added", func(t *testing.T) {
		f, h := blockFile(nil, []string{"a", "b"})
		assertAllNil(t, Changes(f, h), 2)
	})
	t.Run("only removed", func(t *testing.T) {
		f, h := blockFile([]string{"a", "b"}, nil)
		assertAllNil(t, Changes(f, h), 2)
	})
	t.Run("added before removed", func(t *testing.T) {
		f := &File{Lines: []Line{{Kind: Added, Text: "foo(a)"}, {Kind: Removed, Text: "foo(b)"}}}
		assertAllNil(t, Changes(f, Hunk{0, 2}), 2)
	})
	t.Run("alternating", func(t *testing.T) {
		f := &File{}
		for _, k := range []Kind{Removed, Added, Removed, Added} {
			f.Lines = append(f.Lines, Line{Kind: k, Text: fmt.Sprintf("value(%d)", len(f.Lines))})
		}
		got := markAll(f, Hunk{0, 4})
		want := []string{"value([0])", "value([1])", "value([2])", "value([3])"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("context splits blocks", func(t *testing.T) {
		f := &File{Lines: []Line{
			{Kind: Removed, Text: "foo(a)"}, {Kind: Context, Text: "mid"}, {Kind: Added, Text: "foo(b)"},
		}}
		assertAllNil(t, Changes(f, Hunk{0, 3}), 3)
	})
	t.Run("equal counts pair by position", func(t *testing.T) {
		f, h := blockFile([]string{"f(a)", "g(b)"}, []string{"f(x)", "g(y)"})
		want := []string{"f([a])", "g([b])", "f([x])", "g([y])"}
		if got := markAll(f, h); !reflect.DeepEqual(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("hunk in the middle of the file", func(t *testing.T) {
		f := &File{Lines: []Line{
			{Kind: Context, Text: "ctx"}, {Kind: Removed, Text: "f(a)"}, {Kind: Added, Text: "f(b)"},
		}}
		res := Changes(f, Hunk{1, 3})
		if len(res) != 2 || mark("f(a)", res[0]) != "f([a])" || mark("f(b)", res[1]) != "f([b])" {
			t.Errorf("got %v", res)
		}
	})
}

func TestChangesAlignment(t *testing.T) {
	t.Run("picks the similar partner", func(t *testing.T) {
		f, h := blockFile(
			[]string{"result := compute(alpha, beta)", "return result"},
			[]string{"// compute the result", "result := compute(alpha, gamma)", "return result, nil"},
		)
		want := []string{
			"result := compute(alpha, [beta])",
			"return result",
			"// compute the result",
			"result := compute(alpha, [gamma])",
			"return result[, nil]",
		}
		if got := markAll(f, h); !reflect.DeepEqual(got, want) {
			t.Errorf("got %q\nwant %q", got, want)
		}
	})
	t.Run("more removed than added", func(t *testing.T) {
		f, h := blockFile(
			[]string{"// old comment", "value := load(path)", "use(value)"},
			[]string{"value := load(name)"},
		)
		want := []string{"// old comment", "value := load([path])", "use(value)", "value := load([name])"}
		if got := markAll(f, h); !reflect.DeepEqual(got, want) {
			t.Errorf("got %q\nwant %q", got, want)
		}
	})
	t.Run("above the limit pairs by position", func(t *testing.T) {
		var rem, add []string
		for i := 0; i < 65; i++ {
			rem = append(rem, fmt.Sprintf("line%d(a)", i))
		}
		for i := 0; i < 64; i++ {
			add = append(add, fmt.Sprintf("line%d(b)", i+1))
		}
		if len(rem)*len(add) <= maxAlignment {
			t.Fatal("the test block is too small")
		}
		f, h := blockFile(rem, add)
		res := Changes(f, h)
		for i := 0; i < 64; i++ {
			if res[i] == nil || res[65+i] == nil {
				t.Fatalf("pair %d has no ranges: %v %v", i, res[i], res[65+i])
			}
		}
		if res[64] != nil {
			t.Errorf("the unpaired removed line must have no ranges: %v", res[64])
		}
	})
}

func wordLine(i int, changed bool) string {
	ws := make([]string, 30)
	for k := range ws {
		ws[k] = fmt.Sprintf("word%d_%d", i, k)
		if changed && k%10 == 3 {
			ws[k] = "kkkk"
		}
	}
	return strings.Join(ws, ", ")
}

func countMarked(res [][]Span) int {
	n := 0
	for _, rs := range res {
		if rs != nil {
			n++
		}
	}
	return n
}

func TestChangesUnequalBlock(t *testing.T) {
	var rem, add []string
	for i := 0; i < 50; i++ {
		rem = append(rem, wordLine(i, false))
	}
	for i := 0; i < 51; i++ {
		switch {
		case i == 25:
			add = append(add, "an inserted line that has nothing in common with the others")
		case i < 25:
			add = append(add, wordLine(i, true))
		default:
			add = append(add, wordLine(i-1, true))
		}
	}
	if len(rem[0]) < 190 {
		t.Fatalf("the lines are too short: %d bytes", len(rem[0]))
	}
	f, h := blockFile(rem, add)
	res := Changes(f, h)
	if n := countMarked(res); n < 90 {
		t.Fatalf("%d of %d lines have a highlight, want at least 90", n, len(res))
	}
	if res[50+25] != nil {
		t.Errorf("the inserted line must have no highlight: %v", res[75])
	}
	if len(res[0]) != 3 || len(res[50]) != 3 {
		t.Errorf("each pair changes 3 words: %v %v", res[0], res[50])
	}
	// The removed line 25 and the added line 26 are partners only when the alignment skips the inserted line.
	wantOld := []string{"word25_3", "word25_13", "word25_23"}
	for line, want := range map[int][]string{25: wantOld, 50 + 26: {"kkkk", "kkkk", "kkkk"}} {
		rs := res[line]
		if len(rs) != len(want) {
			t.Fatalf("line %d: got %d spans, want %d: %q", line, len(rs), len(want), mark(f.Lines[line].Text, rs))
		}
		for n, r := range rs {
			if got := f.Lines[line].Text[r.Start:r.End]; got != want[n] {
				t.Errorf("line %d span %d: got %q, want %q", line, n, got, want[n])
			}
		}
	}
}

func TestChangesHostileAlignmentBlock(t *testing.T) {
	var rem, add []string
	for i := 0; i < 64; i++ {
		rem = append(rem, strings.Repeat("ab ", 600)+fmt.Sprint(i))
	}
	for i := 0; i < 63; i++ {
		add = append(add, strings.Repeat("ba ", 600)+fmt.Sprint(i))
	}
	if len(rem)*len(add) > maxAlignment {
		t.Fatal("the block is above the alignment limit")
	}
	f, h := blockFile(rem, add)
	start := time.Now()
	res := Changes(f, h)
	if len(res) != 127 {
		t.Fatalf("got %d entries", len(res))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("too slow: %v", d)
	}
}

func TestMinSimilarity(t *testing.T) {
	const tail = " // some long comment about it"
	tests := []struct {
		name, tail string
		paired     bool
	}{
		{"about 450 per mille pairs", tail, true},
		{"about 200 per mille does not pair", tail + " and then a lot more words in the same comment line", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, h := blockFile([]string{"foo(bar)", "unrelated words here"}, []string{"foo(bar)" + tt.tail})
			res := Changes(f, h)
			if got := res[2] != nil; got != tt.paired {
				t.Errorf("paired = %v, want %v", got, tt.paired)
			}
		})
	}
}

func TestConfettiLimit(t *testing.T) {
	o, n := pairMarks("call(first, second, abcdefghi, third)", "call(first, second, aXcdYfgZi, third)")
	if o != "call(first, second, [abcdefghi], third)" || n != "call(first, second, [aXcdYfgZi], third)" {
		t.Errorf("three separate letters must mark the whole word: %q %q", o, n)
	}
	o, n = pairMarks("call(first, second, abcdefghi, third)", "call(first, second, aXcdYfghi, third)")
	if o != "call(first, second, a[b]cd[e]fghi, third)" || n != "call(first, second, a[X]cd[Y]fghi, third)" {
		t.Errorf("two separate letters must stay separate: %q %q", o, n)
	}
}

func TestCellBudget(t *testing.T) {
	words := func(first, last string) string {
		ws := make([]string, 100)
		for i := range ws {
			ws[i] = fmt.Sprintf("w%d", i)
		}
		ws[0], ws[99] = first, last
		return strings.Join(ws, " ")
	}
	o, n := pairMarks(words("kkk", "mmm"), words("jjj", "nnn"))
	if !strings.HasPrefix(o, "[kkk] w1 ") || !strings.HasSuffix(o, " w98 [mmm]") || !strings.HasPrefix(n, "[jjj] w1 ") || !strings.HasSuffix(n, " w98 [nnn]") {
		t.Errorf("a table of 40000 cells must fit in the budget: %q %q", o, n)
	}
}

func assertAllNil(t *testing.T, res [][]Span, n int) {
	t.Helper()
	if len(res) != n {
		t.Fatalf("got %d entries, want %d", len(res), n)
	}
	for i, rs := range res {
		if rs != nil {
			t.Errorf("entry %d: got %v, want nil", i, rs)
		}
	}
}

func TestChangesInvalidInput(t *testing.T) {
	f, _ := blockFile([]string{"a"}, []string{"b"})
	for _, h := range []Hunk{{-1, 1}, {0, 3}, {2, 1}, {1, 1}, {0, 0}} {
		if res := Changes(f, h); res != nil {
			t.Errorf("hunk %v: got %v, want nil", h, res)
		}
	}
	if Changes(nil, Hunk{0, 1}) != nil {
		t.Error("nil file must give nil")
	}
}

func TestChangesLimits(t *testing.T) {
	t.Run("hunk with too many lines", func(t *testing.T) {
		var rem, add []string
		for i := 0; i < 1001; i++ {
			rem, add = append(rem, "f(a)"), append(add, "f(b)")
		}
		f, h := blockFile(rem, add)
		if res := Changes(f, h); res != nil {
			t.Errorf("got %d entries, want nil", len(res))
		}
	})
	t.Run("hunk at the limit", func(t *testing.T) {
		var rem, add []string
		for i := 0; i < 1000; i++ {
			rem, add = append(rem, "f(a)"), append(add, "f(b)")
		}
		f, h := blockFile(rem, add)
		if res := Changes(f, h); len(res) != 2000 || res[0] == nil {
			t.Error("a hunk of 2000 lines must work")
		}
	})
	t.Run("long line is not paired", func(t *testing.T) {
		long := strings.Repeat("x", 2001)
		o, n := pairMarks(long, long+"y")
		if o != long || n != long+"y" {
			t.Error("a line above 2000 bytes must have no ranges")
		}
		ok := strings.Repeat("x ", 999)
		o, n = pairMarks(ok, ok+"y")
		if n != ok+"[y]" || o != ok {
			t.Errorf("a line of 1998 bytes must be paired: %q", n[len(n)-6:])
		}
	})
	t.Run("many tokens use prefix and suffix", func(t *testing.T) {
		a := strings.Repeat("a b ", 150) + "MID" + strings.Repeat(" c d", 150)
		b := strings.Repeat("a b ", 150) + "MUD" + strings.Repeat(" c d", 150)
		if _, many := scanTokens(a); !many {
			t.Fatal("not enough tokens")
		}
		_, n := pairMarks(a, b)
		if !strings.Contains(n, "M[U]D") {
			t.Errorf("got %q", n[595:620])
		}
		// A change in the middle of two long token lists: only the trimmed middle.
		a2 := strings.Repeat("p ", 250) + "one two" + strings.Repeat(" q", 250)
		b2 := strings.Repeat("p ", 250) + "one 2 two" + strings.Repeat(" q", 250)
		o2, n2 := pairMarks(a2, b2)
		if o2 != a2 || !strings.Contains(n2, "one [2 ]two") {
			t.Errorf("got %q", n2[490:520])
		}
	})
	t.Run("budget keeps a hostile hunk fast", func(t *testing.T) {
		if raceOn() || testing.Short() {
			t.Skip("timing")
		}
		var rem, add []string
		for i := 0; i < 1000; i++ {
			rem = append(rem, strings.Repeat("a b ", 99)+fmt.Sprint(i))
			add = append(add, strings.Repeat("b a ", 99)+fmt.Sprint(i))
		}
		f, h := blockFile(rem, add)
		limit := testutil.SpeedLimit(50 * time.Millisecond)
		d := testutil.Best(3, limit, func() time.Duration {
			start := time.Now()
			Changes(f, h)
			return time.Since(start)
		})
		if d > limit {
			t.Errorf("too slow: %v (limit %v)", d, limit)

		}
	})
}

func TestChangesShortRegionRuneDiff(t *testing.T) {
	cases := [][4]string{
		{"x = foo.bar + 1", "x = foo.baz + 1", "x = foo.ba[r] + 1", "x = foo.ba[z] + 1"},
		{"return maxValue", "return minValue", "return m[ax]Value", "return m[in]Value"},
	}
	for _, c := range cases {
		o, n := pairMarks(c[0], c[1])
		if o != c[2] || n != c[3] {
			t.Errorf("%q -> %q: got %q %q, want %q %q", c[0], c[1], o, n, c[2], c[3])
		}
	}
}

func randomText(r *rand.Rand, max int) string {
	alphabet := []string{"a", "b", "c", "foo", "bar", "_", "1", "2", " ", "  ", "\t", "(", ")", ",", ".", "=", "+", "é", "é", "名", "😀", "\xff", "\xc3", "�", "\"", "x"}
	var sb strings.Builder
	for n := r.Intn(max + 1); n > 0; n-- {
		sb.WriteString(alphabet[r.Intn(len(alphabet))])
	}
	return sb.String()
}

func mutate(r *rand.Rand, s string) string {
	b := []byte(s)
	for n := r.Intn(4); n > 0 && len(b) > 0; n-- {
		i := r.Intn(len(b))
		switch r.Intn(3) {
		case 0:
			b = append(b[:i], b[i+1:]...)
		case 1:
			b = append(b[:i], append([]byte(randomText(r, 2)), b[i:]...)...)
		default:
			b[i] = byte('a' + r.Intn(26))
		}
	}
	return string(b)
}

func checkRanges(t *testing.T, text string, rs []Span) {
	t.Helper()
	prev := 0
	for _, r := range rs {
		if r.Start >= r.End || r.Start < prev || r.End > len(text) {
			t.Fatalf("bad span %v in %q (%v)", r, text, rs)
		}
		if !runeBoundary(text, r.Start) || !runeBoundary(text, r.End) {
			t.Fatalf("range %v is not on rune boundaries in %q", r, text)
		}
		prev = r.End
	}
}

// runeBoundary uses the same view of runes as the code: an invalid byte is one rune.
func runeBoundary(s string, off int) bool {
	for i := 0; i <= len(s); {
		if i == off {
			return true
		}
		if i > off || i == len(s) {
			return false
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	return false
}

func without(s string, rs []Span) string {
	var sb strings.Builder
	p := 0
	for _, r := range rs {
		sb.WriteString(s[p:r.Start])
		p = r.End
	}
	return sb.String() + s[p:]
}

func TestPairProperties(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	withRanges := 0
	for i := 0; i < 20000; i++ {
		a := randomText(r, 30)
		b := mutate(r, a)
		if i%3 == 0 {
			b = randomText(r, 30)
		}
		d := &differ{budget: maxCells}
		ra, rb := d.pair(&lineInfo{text: a}, &lineInfo{text: b})
		checkRanges(t, a, ra)
		checkRanges(t, b, rb)
		d2 := &differ{budget: maxCells}
		ra2, rb2 := d2.pair(&lineInfo{text: a}, &lineInfo{text: b})
		if !reflect.DeepEqual(ra, ra2) || !reflect.DeepEqual(rb, rb2) {
			t.Fatalf("not deterministic for %q %q", a, b)
		}
		if a == b && (ra != nil || rb != nil) {
			t.Fatalf("equal lines %q have ranges", a)
		}
		if ra != nil || rb != nil {
			withRanges++
			if without(a, ra) != without(b, rb) {
				t.Fatalf("reconstruction differs for %q -> %q: %q vs %q", a, b, without(a, ra), without(b, rb))
			}
		}
	}
	if withRanges < 2000 {
		t.Errorf("only %d pairs got ranges: the generator is weak", withRanges)
	}
}

func trimRegionByRunes(a, b string) []region {
	ka, oa := runeKeys(a)
	kb, ob := runeKeys(b)
	pi, pj := 0, 0
	ms := trimMatches(ka, kb)
	for _, m := range append(ms, [2]int{len(ka), len(kb)}) {
		if pi < m[0] || pj < m[1] {
			return []region{{oa[pi], oa[m[0]], ob[pj], ob[m[1]]}}
		}
		pi, pj = m[0]+1, m[1]+1
	}
	return nil
}

func TestTrimRegionProperties(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 50000; i++ {
		a := randomText(r, 20)
		b := mutate(r, a)
		if i%4 == 0 {
			b = randomText(r, 20)
		}
		got := trimRegion(a, b)
		if want := trimRegionByRunes(a, b); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q -> %q: got %v, want %v", a, b, got, want)
		}
		for _, g := range got {
			checkRanges(t, a, []Span{{g.as, g.ae}}[:min(1, g.ae-g.as)])
			checkRanges(t, b, []Span{{g.bs, g.be}}[:min(1, g.be-g.bs)])
		}
	}
}

func TestChangesProperties(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	kinds := []Kind{Context, Added, Removed, Gap, Removed, Added}
	for i := 0; i < 3000; i++ {
		f := &File{}
		for n := r.Intn(40); n > 0; n-- {
			text := randomText(r, 25)
			if len(f.Lines) > 0 && r.Intn(2) == 0 {
				text = mutate(r, f.Lines[len(f.Lines)-1].Text)
			}
			f.Lines = append(f.Lines, Line{Kind: kinds[r.Intn(len(kinds))], Text: text})
		}
		h := Hunk{r.Intn(len(f.Lines) + 2), r.Intn(len(f.Lines) + 2)}
		if r.Intn(2) == 0 {
			h = Hunk{0, len(f.Lines)}
		}
		res := Changes(f, h)
		if h.Start >= h.End || h.End > len(f.Lines) {
			if res != nil {
				t.Fatalf("hunk %v must give nil", h)
			}
			continue
		}
		if len(res) != h.End-h.Start {
			t.Fatalf("got %d entries for hunk %v", len(res), h)
		}
		for k, rs := range res {
			l := f.Lines[h.Start+k]
			if rs != nil && l.Kind != Added && l.Kind != Removed {
				t.Fatalf("a %v line has ranges", l.Kind)
			}
			checkRanges(t, l.Text, rs)
		}
		if again := Changes(f, h); !reflect.DeepEqual(res, again) {
			t.Fatal("not deterministic")
		}
	}
}

func perfBlock(n int) (*File, Hunk) {
	var rem, add []string
	for i := 0; i < n; i++ {
		line := fmt.Sprintf("\tif value%d := compute(\"key %d\", %d); value%d != nil { return fmt.Errorf(\"failed: %%w\", value%d) } // c", i, i, i, i, i)
		rem = append(rem, line)
		add = append(add, strings.Replace(line, "compute(", "compute2(ctx, ", 1))
	}
	return blockFile(rem, add)
}

func raceOn() bool {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range bi.Settings {
		if s.Key == "-race" && s.Value == "true" {
			return true
		}
	}
	return false
}

func TestSpeedChanges(t *testing.T) {
	if raceOn() || testing.Short() {
		t.Skip("timing")
	}
	f, h := perfBlock(200)
	limit := testutil.SpeedLimit(20 * time.Millisecond)
	d := testutil.Best(3, limit, func() time.Duration {
		start := time.Now()
		Changes(f, h)
		return time.Since(start)
	})
	t.Logf("200+200 lines: %v (limit %v)", d, limit)
	if d > limit {
		t.Errorf("too slow: %v", d)
	}

	var longRem, longAdd []string
	for i := 0; i < 1000; i++ {
		longRem = append(longRem, strings.Repeat("a,", 999)+fmt.Sprint(i%10))
		longAdd = append(longAdd, strings.Repeat("b,", 998)+"c"+fmt.Sprint(i%10)+"d")
	}
	var alignRem, alignAdd []string
	for i := 0; i < 64; i++ {
		alignRem = append(alignRem, strings.Repeat("ab ", 300)+fmt.Sprint(i))
	}
	for i := 0; i < 63; i++ {
		alignAdd = append(alignAdd, strings.Repeat("ba ", 300)+fmt.Sprint(i))
	}
	var wordRem, wordAdd []string
	for i := 0; i < 50; i++ {
		wordRem = append(wordRem, wordLine(i, false))
		wordAdd = append(wordAdd, wordLine(i, true))
	}
	wordAdd = append(wordAdd, "one more line")
	for _, c := range []struct {
		name     string
		rem, add []string
		limit    time.Duration
	}{
		{"1000+1000 lines of 1999 bytes with short tokens", longRem, longAdd, 60 * time.Millisecond},
		{"64+63 lines of 1800 bytes to align", alignRem, alignAdd, 20 * time.Millisecond},
		{"50+51 lines of 30 words to align", wordRem, wordAdd, 20 * time.Millisecond},
	} {
		fh, hh := blockFile(c.rem, c.add)
		limit := testutil.SpeedLimit(c.limit)
		d := testutil.Best(3, limit, func() time.Duration {
			start := time.Now()
			Changes(fh, hh)
			return time.Since(start)
		})
		t.Logf("%s: %v (limit %v)", c.name, d, limit)
		if d > limit {
			t.Errorf("%s: too slow: %v", c.name, d)
		}
	}

	for _, c := range []struct {
		name  string
		build func() (*File, Hunk)
		limit time.Duration
	}{
		{"1+1999 lines of distinct words", distinctWordsHunk, time.Millisecond},
		{"1000+999 nearly equal lines of 399 tokens", nearHunk, 80 * time.Millisecond},
		{"15 blocks of 64+63 lines of 85 tokens, each block just under the limits", func() (*File, Hunk) { return tokenBlocksHunk(15) }, 40 * time.Millisecond},
		{"15 blocks of 64+63 nearly equal lines", nearBlocksHunk, 40 * time.Millisecond},
	} {
		fh, hh := c.build()
		limit := testutil.SpeedLimit(c.limit)
		d := testutil.Best(3, limit, func() time.Duration {
			start := time.Now()
			Changes(fh, hh)
			return time.Since(start)
		})
		t.Logf("%s: %v (limit %v)", c.name, d, limit)
		if d > limit {
			t.Errorf("%s: too slow: %v", c.name, d)
		}
	}

	f3, h3 := blockFile([]string{"a(1)", "b(2)", "c(3)"}, []string{"a(4)", "b(5)", "c(6)"})
	limit = testutil.SpeedLimit(50 * time.Millisecond)
	d = testutil.Best(3, limit, func() time.Duration {
		start := time.Now()
		for i := 0; i < 1000; i++ {
			Changes(f3, h3)
		}
		return time.Since(start)
	})
	t.Logf("1000 hunks of 3+3 lines: %v (limit %v)", d, limit)
	if d > limit {
		t.Errorf("too slow: %v", d)
	}
}

func BenchmarkChanges(b *testing.B) {
	f, h := perfBlock(200)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Changes(f, h)
	}
}

func BenchmarkChangesSmall(b *testing.B) {
	f, h := blockFile([]string{"a(1)", "b(2)", "c(3)"}, []string{"a(4)", "b(5)", "c(6)"})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Changes(f, h)
	}
}

// blocksFile joins blocks of removed and added lines with one context line between them.
func blocksFile(blocks ...[2][]string) (*File, Hunk) {
	f := &File{}
	for n, b := range blocks {
		if n > 0 {
			f.Lines = append(f.Lines, Line{Kind: Context, Text: "context"})
		}
		for _, t := range b[0] {
			f.Lines = append(f.Lines, Line{Kind: Removed, Text: t})
		}
		for _, t := range b[1] {
			f.Lines = append(f.Lines, Line{Kind: Added, Text: t})
		}
	}
	return f, Hunk{0, len(f.Lines)}
}

// distinctWordsLine returns 399 words of 4 characters, each one different from the words of all other lines.
func distinctWordsLine(n int) string {
	ws := make([]string, 399)
	for k := range ws {
		ws[k] = strconv.FormatInt(int64(36*36*36+n*399+k), 36)
	}
	return strings.Join(ws, " ")
}

// nearLine returns a line of 1799 bytes with 399 tokens in which only the word at index i%200 differs.
func nearLine(i int, tag string) string {
	ws := make([]string, 200)
	for k := range ws {
		ws[k] = fmt.Sprintf("w%07d", k)
	}
	ws[i%200] = fmt.Sprintf("%s%07d", tag, i)
	return strings.Join(ws, " ")
}

func distinctWordsHunk() (*File, Hunk) {
	var add []string
	for i := 1; i < 2000; i++ {
		add = append(add, distinctWordsLine(i))
	}
	return blockFile([]string{distinctWordsLine(0)}, add)
}

func nearLines(n, shift int, tag string) []string {
	var ls []string
	for i := 0; i < n; i++ {
		ls = append(ls, nearLine(i+shift, tag))
	}
	return ls
}

func nearHunk() (*File, Hunk) {
	return blockFile(nearLines(1000, 0, "r"), nearLines(999, 7, "a"))
}

func nearBlocksHunk() (*File, Hunk) {
	var bs [][2][]string
	for n := 0; n < 15; n++ {
		bs = append(bs, [2][]string{nearLines(64, 0, "r"), nearLines(63, 3, "a")})
	}
	return blocksFile(bs...)
}

// tokenBlock returns 64 removed lines and 63 added lines, each side line of 85 random two-letter tokens, in about 32 KB. The added lines are the removed lines 0..61 with the token "zz" in place of one token, after one new line, so only an alignment pairs them with their partners.
func tokenBlock(r *rand.Rand) (rem, add []string) {
	line := func() []string {
		ts := make([]string, 85)
		for k := range ts {
			ts[k] = string([]byte{'a' + byte(r.Intn(26)), 'a' + byte(r.Intn(26))})
		}
		return ts
	}
	for i := 0; i < 64; i++ {
		rem = append(rem, strings.Join(line(), " "))
	}
	add = append(add, strings.Join(line(), " "))
	for _, l := range rem[:62] {
		ts := strings.Split(l, " ")
		ts[40] = "zz"
		add = append(add, strings.Join(ts, " "))
	}
	return rem, add
}

func tokenBlocksHunk(n int) (*File, Hunk) {
	r := rand.New(rand.NewSource(5))
	var bs [][2][]string
	for i := 0; i < n; i++ {
		rem, add := tokenBlock(r)
		bs = append(bs, [2][]string{rem, add})
	}
	return blocksFile(bs...)
}

// blockAligned reports whether the added line that follows the removed line i in block n of tokenBlocksHunk is paired with it.
func blockAligned(res [][]Span, n, i int) bool {
	return res[n*128+64+1+i] != nil
}

func TestChangesAlignsJustUnderTheLimits(t *testing.T) {
	f, h := tokenBlocksHunk(1)
	rem := 64
	if bytes := func() (n int) {
		for _, l := range f.Lines {
			n += len(l.Text)
		}
		return
	}(); bytes > maxAlignBytes || bytes < maxAlignBytes-2<<10 || rem*63 > maxAlignment {
		t.Fatalf("the block has %d bytes, not just under the limits", bytes)
	}
	res := Changes(f, h)
	for i := 0; i < 62; i++ {
		if !blockAligned(res, 0, i) {
			t.Fatalf("the line %d has no partner: the alignment did not run", i)
		}
		l := f.Lines[64+1+i]
		if got := l.Text[res[64+1+i][0].Start:res[64+1+i][0].End]; len(got) > 3 || !strings.Contains(got, "z") {
			t.Fatalf("line %d: marked %q, want the token zz", i, got)
		}
	}
}

func TestChangesAlignmentBudgetIsPerCall(t *testing.T) {
	f, h := tokenBlocksHunk(15)
	res := Changes(f, h)
	if !blockAligned(res, 0, 10) || !blockAligned(res, 3, 10) {
		t.Error("the first blocks are not aligned")
	}
	if blockAligned(res, 4, 10) || blockAligned(res, 14, 10) {
		t.Error("a block after the budget is aligned")
	}
}

func TestChangesAllocations(t *testing.T) {
	if raceOn() {
		t.Skip("the race detector changes the allocations")
	}
	f, h := distinctWordsHunk()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	Changes(f, h)
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 2<<20 {
		t.Errorf("one call allocated %d KB, want at most 2 MB", n>>10)
	}
}

func TestChangesReorderedLines(t *testing.T) {
	// A pairing that does not cross can pair lines of different names. Change this expectation only on purpose.
	f, h := blockFile(
		[]string{"a := compute(alpha)", "b := compute(beta)"},
		[]string{"b := compute(beta2)", "a := compute(alpha2)", "return a, b"},
	)
	want := []string{
		"[a] := compute([alpha])",
		"[b] := compute([beta])",
		"[b] := compute([beta2])",
		"[a] := compute([alpha2])",
		"return a, b",
	}
	if got := markAll(f, h); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
