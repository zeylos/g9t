package diffview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func medianOf(t *testing.T, name string, n int, step func(i int)) {
	t.Helper()
	var times []time.Duration
	for i := 0; i < n; i++ {
		s := time.Now()
		step(i)
		times = append(times, time.Since(s))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(5*time.Millisecond)
	t.Logf("%s: median %v, worst %v (limit %v)", name, med, slices.Max(times), limit)
	if med > limit {
		t.Errorf("%s takes %v", name, med)
	}
}

func TestWrapSpeedKeysAndSet(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("timing")
	}
	m := bigModel(t)
	m.setContentSize(80, 50)
	m.SetWrap(true)
	m.View()
	acts := []keys.Action{keys.Down, keys.Down, keys.PageDown, keys.Up, keys.HalfPageDown, keys.NextComment, keys.NextHunk, keys.Down, keys.Bottom, keys.Top}
	medianOf(t, "wrap on: key press + View", 400, func(i int) {
		m.Handle(acts[i%len(acts)])
		m.View()
	})
	medianOf(t, "wrap on: wheel + View", 100, func(i int) {
		m.Scroll(3)
		m.View()
	})
	f := bigFile()
	limit := testutil.SpeedLimit(50 * time.Millisecond)
	d := testutil.Best(3, limit, func() time.Duration {
		start := time.Now()
		m.SetFile(f, true)
		return time.Since(start)
	})
	t.Logf("wrap on: SetFile(keep): %v (limit %v)", d, limit)
	if d > limit {
		t.Errorf("SetFile too slow: %v", d)
	}
	medianOf(t, "wrap on: toggle", 20, func(i int) { m.Handle(keys.ToggleWrap); m.View() })
}

func TestWrapSpeedLongLine(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("timing")
	}
	long := strings.Repeat("x := y + z; é ", 70000)
	f := fileOf(" a", "+"+long, " b")
	m := newModel(t, 160, 50, f)
	m.SetWrap(true)
	m.SetHighlight(nil, [][]highlight.Span{nil, tokenize(long), nil})
	start := time.Now()
	m.SetSearch("z;")
	m.View()
	t.Logf("first View with the search on (one scan of the line): %v", time.Since(start))
	t.Logf("rows of the long line: %d", m.layout(1).height())
	medianOf(t, "long line: key press", 21, func(i int) {
		m.Handle([]keys.Action{keys.Down, keys.Up}[i%2])
		m.View()
	})
	m.Handle(keys.Down)
	medianOf(t, "long line: wheel step", 41, func(i int) {
		m.Scroll(3)
		m.View()
	})
	medianOf(t, "long line: G", 21, func(i int) {
		m.Handle(keys.Top)
		m.Handle(keys.Bottom)
		m.View()
	})
	medianOf(t, "long line: half page", 21, func(i int) {
		m.Handle(keys.Down)
		m.Handle(keys.HalfPageDown)
		m.View()
	})
	var worst, sum time.Duration
	for i := 0; i < 11; i++ {
		start := time.Now()
		m.setContentSize(100+i, 50)
		m.View()
		d := time.Since(start)
		sum, worst = sum+d, max(worst, d)
	}
	t.Logf("long line: resize: mean %v, worst %v (the line gets a new layout in one scan; no limit)", sum/11, worst)
}

func TestWrapSpeedResizeWithManyCards(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("timing")
	}
	m := newModel(t, 160, 50, numbered(20000))
	m.SetWrap(true)
	var cards []Card
	for i := 0; i < 5000; i++ {
		cards = append(cards, Card{ID: fmt.Sprint(i), Start: i * 4, End: i*4 + 1, Label: "L", Body: strings.Repeat("some words here ", 20)})
	}
	m.SetCards(cards)
	m.Handle(keys.NextComment)
	m.View()
	medianOf(t, "wrap on: resize with 5000 cards", 50, func(i int) {
		m.setContentSize(100+i%40, 50)
		m.View()
	})
	if n := laidLines(m); n > 200 {
		t.Errorf("%d lines laid out after the resizes", n)
	}
}

func TestWrapSpeedResizeNonASCII(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("timing")
	}
	ls := make([]string, 20000)
	for i := range ls {
		ls[i] = fmt.Sprintf(" \t// 日本語のコメント %d\tcafé naïve résumé façade jalapeño — “quoted” … 漢字かなカナ %d", i, i*7)
	}
	m := newModel(t, 160, 50, fileOf(ls...))
	m.SetWrap(true)
	s := time.Now()
	m.View()
	first, firstLimit := time.Since(s), testutil.SpeedLimit(30*time.Millisecond)
	t.Logf("non-ASCII file: first wrap frame %v (limit %v)", first, firstLimit)
	if first > firstLimit {
		t.Errorf("the first wrap frame takes %v", first)
	}
	var times []time.Duration
	for i := 0; i < 30; i++ {
		s := time.Now()
		m.setContentSize(100+i%40, 50)
		m.View()
		times = append(times, time.Since(s))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(15*time.Millisecond)
	t.Logf("non-ASCII file: resize median %v, worst %v (limit %v)", med, slices.Max(times), limit)
	if med > limit {
		t.Errorf("a resize takes %v", med)
	}
}

func TestWrapSpeedScrollbar(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("timing")
	}
	m := bigModel(t)
	m.setContentSize(80, 50)
	m.SetWrap(true)
	m.View()
	m.scrollbar()
	var times []time.Duration
	for i := 0; i < 400; i++ {
		m.Scroll(3)
		m.View()
		s := time.Now()
		m.scrollbar()
		times = append(times, time.Since(s))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(20*time.Microsecond)
	t.Logf("scrollbar: median %v, worst %v (limit %v)", med, slices.Max(times), limit)
	if med > limit {
		t.Errorf("scrollbar takes %v", med)
	}
}
