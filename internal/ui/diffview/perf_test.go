package diffview

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func bigFile() diff.File {
	var ls []string
	for i := 0; i < 20000; i++ {
		line := fmt.Sprintf("\tif value%d := compute(\"key %d\", %d); value%d != nil { return fmt.Errorf(\"failed: %%w\", value%d) } // comment", i, i, i, i, i)
		switch {
		case i%200 == 50:
			ls = append(ls, "-"+line, "+"+line+" // changed")
		case i%200 == 51:
			ls = append(ls, "+"+line)
		default:
			ls = append(ls, " "+line)
		}
	}
	return fileOf(ls...)
}

func bigModel(tb testing.TB) *Model {
	f := bigFile()
	m := newModel(tb, 160, 50, f)
	o, n := goSpans(f)
	m.SetHighlight(o, n)
	var cards []Card
	for i := 0; i < 50; i++ {
		cards = append(cards, Card{ID: fmt.Sprint("c", i), Start: i * 400, End: i*400 + 2, Label: "L1", Age: "5m", State: review.Draft, Body: "A comment with some text that is long enough to wrap in a box of the screen width, maybe twice or more, who knows."})
	}
	m.SetCards(cards)
	return m
}

func TestSpeedKeysAndSet(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector slows the code")
	}
	if testing.Short() {
		t.Skip("timing")
	}
	m := bigModel(t)
	m.View()
	acts := []keys.Action{keys.Down, keys.Down, keys.PageDown, keys.Up, keys.HalfPageDown, keys.NextComment, keys.NextHunk, keys.Down}
	const n = 400
	var times []time.Duration
	for i := 0; i < n; i++ {
		s := time.Now()
		m.Handle(acts[i%len(acts)])
		m.View()
		times = append(times, time.Since(s))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(5*time.Millisecond)
	t.Logf("key press + View: median %v, worst %v (limit %v)", med, slices.Max(times), limit)
	if med > limit {
		t.Errorf("key press too slow: %v", med)
	}

	f := bigFile()
	limit = testutil.SpeedLimit(50 * time.Millisecond)
	d := testutil.Best(3, limit, func() time.Duration {
		start := time.Now()
		m.SetFile(f, true)
		return time.Since(start)
	})
	t.Logf("SetFile(keep): %v (limit %v)", d, limit)
	if d > limit {
		t.Errorf("SetFile too slow: %v", d)
	}
	start := time.Now()
	m.SetFile(f, false)
	t.Logf("SetFile(new): %v", time.Since(start))

	cnt := 0
	d = testutil.Best(3, limit, func() time.Duration {
		start := time.Now()
		cnt = m.SetSearch("value1")
		return time.Since(start)
	})
	t.Logf("SetSearch: %v (%d lines, limit %v)", d, cnt, limit)
	if d > limit {
		t.Errorf("search too slow: %v", d)
	}
	start = time.Now()
	m.SetFullFile(false, 3)
	t.Logf("SetFullFile(false): %v", time.Since(start))
}

func BenchmarkKeyAndView(b *testing.B) {
	m := bigModel(b)
	m.View()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Handle(keys.Down)
		if i%500 == 499 {
			m.Handle(keys.Top)
		}
		m.View()
	}
}

func BenchmarkColdView(b *testing.B) {
	m := bigModel(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		clear(m.cache)
		m.View()
	}
}

func BenchmarkSetFile(b *testing.B) {
	m := bigModel(b)
	f := m.File()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.SetFile(f, true)
	}
}

func BenchmarkSetSearch(b *testing.B) {
	m := bigModel(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.SetSearch("value1")
	}
}
