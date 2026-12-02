package diffview

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/ui/text"
)

func randomText(r *rand.Rand) string {
	alphabet := []string{"a", "b", "func ", "\t", "  ", "é", "日", "本", "\x01", "\x7f", "{", "}", "\"", " ", "Z", "😀", "x", "i"}
	var b strings.Builder
	for n := r.Intn(40); n > 0; n-- {
		b.WriteString(alphabet[r.Intn(len(alphabet))])
	}
	return b.String()
}

func TestPropertyRowTextIsRealText(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for iter := 0; iter < 60; iter++ {
		var ls []string
		for n := 1 + r.Intn(30); n > 0; n-- {
			ls = append(ls, string(" +-"[r.Intn(3)])+randomText(r))
		}
		f := fileOf(ls...)
		w := 8 + r.Intn(70)
		m := newModel(t, w, 40, f)
		tab := 1 + r.Intn(8)
		m.SetTabWidth(tab)
		if iter%2 == 1 {
			var o, n [][]highlight.Span
			for _, l := range f.Lines {
				sp := tokenize(l.Text)
				if l.Kind != diff.Added {
					o = append(o, sp)
				}
				if l.Kind != diff.Removed {
					n = append(n, sp)
				}
			}
			m.SetHighlight(o, n)
		}
		lines := strings.Split(plain(t, m), "\n")
		tw := w - m.gutter
		for i, l := range f.Lines {
			want := text.ExpandTabs(strings.Map(func(r rune) rune {
				if r != '\t' && text.Unsafe(r) {
					return '?'
				}
				return r
			}, l.Text), tab)
			if tw <= 0 {
				continue
			}
			if text.Width(want) > tw {
				want = text.Truncate(want, tw)
			}
			runes := []rune(lines[i])
			var after string
			cells := 0
			for k, ru := range runes {
				if cells >= m.gutter {
					after = string(runes[k:])
					break
				}
				cells += text.Width(string(ru))
			}
			if strings.TrimRight(after, " ") != strings.TrimRight(want, " ") {
				t.Fatalf("iter %d line %d (w=%d tab=%d): got %q, want %q", iter, i, w, tab, after, want)
			}
		}
	}
}
