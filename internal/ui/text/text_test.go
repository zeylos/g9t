package text

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
)

func TestWidth(t *testing.T) {
	tests := map[string]int{
		"abc":               3,
		"日本語":               6,
		"é":                1,
		"😀":                 2,
		"\x1b[31mab\x1b[0m": 2,
	}
	for in, want := range tests {
		if got := Width(in); got != want {
			t.Errorf("Width(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestExpandTabs(t *testing.T) {
	tests := []struct{ in, want string }{
		{"\tx", "    x"},
		{"a\tx", "a   x"},
		{"abc\tx", "abc x"},
		{"abcd\tx", "abcd    x"},
		{"日\tx", "日  x"},
	}
	for _, tt := range tests {
		if got := ExpandTabs(tt.in, 4); got != tt.want {
			t.Errorf("ExpandTabs(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		in    string
		width int
		want  string
	}{
		{"hello", 5, "hello"},
		{"hello world", 6, "hello…"},
		{"日本語", 5, "日本…"},
		{"日本語", 4, "日…"},
		{"hello", 1, "…"},
		{"hello", 0, ""},
		{"hello", -2, ""},
	}
	for _, tt := range tests {
		if got := Truncate(tt.in, tt.width); got != tt.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q", tt.in, tt.width, got, tt.want)
		}
	}
}

func TestTruncateKeepsStyleClosed(t *testing.T) {
	styled := lipgloss.NewStyle().Foreground(lipgloss.Red).Render("hello world")
	got := Truncate(styled, 6)
	if w := Width(got); w != 6 {
		t.Errorf("width = %d, want 6", w)
	}
	if ansi.Strip(got) != "hello…" {
		t.Errorf("text = %q", ansi.Strip(got))
	}
	if !strings.Contains(got, "\x1b[") || !strings.HasSuffix(got, "\x1b[m") && !strings.HasSuffix(got, "\x1b[0m") {
		t.Errorf("style is not closed: %q", got)
	}
}

func TestFit(t *testing.T) {
	tests := []struct {
		in    string
		width int
		want  string
	}{
		{"ab", 5, "ab   "},
		{"ab\ncd", 8, "ab cd   "},
		{"a\tb", 5, "a b  "},
		{"日本語", 5, "日本…"},
		{"abc", 1, "…"},
		{"abc", 0, ""},
	}
	for _, tt := range tests {
		got := Fit(tt.in, tt.width)
		if got != tt.want {
			t.Errorf("Fit(%q, %d) = %q, want %q", tt.in, tt.width, got, tt.want)
		}
		if Width(got) != max(tt.width, 0) {
			t.Errorf("Fit(%q, %d) has width %d", tt.in, tt.width, Width(got))
		}
	}
}

func TestFitLongTextDoesNotWrap(t *testing.T) {
	got := Fit(strings.Repeat("word ", 20), 10)
	if strings.Contains(got, "\n") || Width(got) != 10 {
		t.Errorf("got %q", got)
	}
}

func TestFitStyle(t *testing.T) {
	pad := lipgloss.NewStyle().Background(lipgloss.Color("22"))
	got := FitStyle("ab", 6, pad)
	if Width(got) != 6 || ansi.Strip(got) != "ab    " {
		t.Errorf("got %q", got)
	}
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("pad has no style: %q", got)
	}
}

func TestBlockStyle(t *testing.T) {
	pad := lipgloss.NewStyle().Background(lipgloss.Color("22"))
	got := BlockStyle([]string{"a"}, 3, 2, pad)
	if len(got) != 2 {
		t.Fatalf("got %d lines, want 2", len(got))
	}
	for i, line := range got {
		if Width(line) != 3 || !strings.Contains(line, "\x1b[") {
			t.Errorf("line %d: %q must have width 3 and a styled pad", i, line)
		}
	}
	if len(BlockStyle(nil, 3, 0, pad)) != 0 {
		t.Error("height 0 must give no line")
	}
}

func TestGraphemeWidths(t *testing.T) {
	for in, want := range map[string]int{"👨‍👩‍👧": 2, "🇫🇷": 2, "é": 1, "☺️": 2} {
		if got := Width(in); got != want {
			t.Errorf("Width(%q) = %d, want %d", in, got, want)
		}
		if got := Width(ExpandTabs("\t"+in, 4)); got != 4+want {
			t.Errorf("Width(ExpandTabs(%q)) = %d, want %d", in, got, 4+want)
		}
		if got := Width(ExpandTabs(in+"\tx", 4)); got%4 != 1 {
			t.Errorf("tab after %q does not end on a stop: width %d", in, got)
		}
		for w := 1; w < 6; w++ {
			if got := Width(Truncate(in+in, w)); got > w {
				t.Errorf("Truncate(%q, %d) has width %d", in+in, w, got)
			}
		}
	}
}

func TestExpandTabsAgreesWithWidth(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	parts := []string{"a", "b", " ", "\t", "\x01", "\x7f", "日", "é", "é", "👨‍👩‍👧", "🇫🇷", "😀", "x"}
	for i := 0; i < 20000; i++ {
		var b strings.Builder
		for n := r.Intn(12); n > 0; n-- {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		s, tab := b.String(), 1+r.Intn(8)
		out := ExpandTabs(s, tab)
		if strings.Contains(out, "\t") {
			t.Fatalf("tab left in %q", out)
		}
		col := 0
		for _, c := range strings.SplitAfter(s, "\t") {
			body := strings.TrimSuffix(c, "\t")
			col += Width(body)
			if body != c {
				col += tab - col%tab
			}
		}
		if got := Width(out); got != col {
			t.Fatalf("ExpandTabs(%q, %d) has width %d, want %d", s, tab, got, col)
		}
	}
}

func TestExpandTabsControl(t *testing.T) {
	if got := ExpandTabs("\x01\tx", 4); got != "\x01    x" {
		t.Errorf("got %q", got)
	}
	if got := ExpandTabs("a\tb", 0); got != "ab" {
		t.Errorf("got %q", got)
	}
}

func goSource(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("\tif value%d := compute(\"key\"); value%d != nil {\n\t\treturn fmt.Errorf(\"failed: %%w\", value%d) // c\t}", i, i, i)
	}
	return lines
}

func TestSpeedExpandTabs(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector slows the code")
	}
	if testing.Short() {
		t.Skip("timing")
	}
	lines := goSource(20000)
	limit := testutil.SpeedLimit(10 * time.Millisecond)
	best := testutil.Best(5, limit, func() time.Duration {
		start := time.Now()
		for _, l := range lines {
			ExpandTabs(l, 4)
		}
		return time.Since(start)
	})
	t.Logf("20,000 lines: %v (limit %v)", best, limit)
	if best > limit {
		t.Errorf("ExpandTabs takes %v for 20,000 lines, want less than %v", best, limit)
	}
}

func BenchmarkExpandTabs(b *testing.B) {
	lines := goSource(20000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, l := range lines {
			ExpandTabs(l, 4)
		}
	}
}
