package text

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func wrapped(line string, width int) []string {
	var out []string
	for _, r := range WrapRows(line, width) {
		out = append(out, strings.Repeat(" ", r.Indent)+line[r.Start:r.End])
	}
	return out
}

func TestWrapRowsCases(t *testing.T) {
	tests := []struct {
		name  string
		line  string
		width int
		want  []string
	}{
		{"shorter", "short", 10, []string{"short"}},
		{"exact width", "0123456789", 10, []string{"0123456789"}},
		{"one cell longer", "0123456789a", 10, []string{"0123456789", "a"}},
		{"break at a space", "hello brave new world", 10, []string{"hello ", "brave new ", "world"}},
		{"space at the edge", "hello worlds ab", 12, []string{"hello worlds", "ab"}},
		{"long word is cut", "see https://example.com/aaaa end", 10, []string{"see ", "https://ex", "ample.com/", "aaaa end"}},
		{"indent on rows", "    - item with long text", 12, []string{"    - item ", "    with ", "    long ", "    text"}},
		{"indent limit", strings.Repeat(" ", 20) + "word word", 10, []string{strings.Repeat(" ", 10), "     word ", "     word"}},
		{"wide characters", "日本語日本語", 5, []string{"日本", "語日", "本語"}},
		{"wide character does not fit", "ab日本", 3, []string{"ab", "日", "本"}},
		{"empty", "", 10, []string{""}},
		{"only spaces", "      ", 3, []string{"   "}},
		{"width 1", "abc", 1, []string{"a", "b", "c"}},
		{"width 1 wide", "日本", 1, []string{"日", "本"}},
		{"width 2", "a bcd", 2, []string{"a ", "bc", "d"}},
		{"width 3 indent", "  abcdef", 3, []string{"  a", " bc", " de", " f"}},
		{"trailing blanks", "abc     ", 5, []string{"abc  "}},
		{"run of blanks at a break", "abcd     efgh", 6, []string{"abcd  ", "efgh"}},
		{"combining mark", "éééé", 3, []string{"ééé", "é"}},
		{"width 0", "abc", 0, []string{"abc"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := wrapped(tt.line, tt.width)
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWrapRowsInvariants(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	alphabet := []string{"a", "b", "c", " ", " ", " ", "日", "本", "é", "é", "👍", "-", "/"}
	for n := 0; n < 3000; n++ {
		var b strings.Builder
		if rng.Intn(3) == 0 {
			b.WriteString(strings.Repeat(" ", rng.Intn(14)))
		}
		for range rng.Intn(60) {
			b.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		line, width := b.String(), 1+rng.Intn(20)
		rows := WrapRows(line, width)
		if len(rows) == 0 || rows[0].Start != 0 || rows[0].Indent != 0 || rows[0].Rune != 0 {
			t.Fatalf("%q w=%d: bad first row %+v", line, width, rows)
		}
		for i, r := range rows {
			if r.End < r.Start || r.Rune != utf8.RuneCountInString(line[:r.Start]) {
				t.Fatalf("%q w=%d: bad row %d %+v", line, width, i, r)
			}
			capacity := width - r.Indent
			if w := Width(line[r.Start:r.End]); w > capacity && utf8.RuneCountInString(line[r.Start:r.End]) > 1 {
				t.Fatalf("%q w=%d: row %d is %d cells, limit %d", line, width, i, w, capacity)
			}
			if i > 0 && r.Indent > width/2 {
				t.Fatalf("%q w=%d: indent %d over half", line, width, r.Indent)
			}
			next := len(line)
			if i+1 < len(rows) {
				next = rows[i+1].Start
			}
			if gap := line[r.End:next]; strings.Trim(gap, " ") != "" {
				t.Fatalf("%q w=%d: row %d drops %q", line, width, i, gap)
			}
		}
		if i := len(rows) - 1; strings.Trim(line[rows[i].End:], " ") != "" {
			t.Fatalf("%q w=%d: the end of the line is lost", line, width)
		}
	}
}
