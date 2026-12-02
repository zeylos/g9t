package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

const (
	keyLimit     = 50 * time.Millisecond
	viewLimit    = 5 * time.Millisecond
	nextFileTime = 150 * time.Millisecond
	samples      = 9
)

func skipShort(t *testing.T) {
	t.Helper()
	if testing.Short() || raceEnabled {
		t.Skip("speed test")
	}
}

func ms(d time.Duration) string { return fmt.Sprintf("%.2f ms", float64(d)/float64(time.Millisecond)) }

// within logs the measure and fails the test when it is over the limit, scaled by testutil.SpeedLimit.
func within(t *testing.T, name string, got, limit time.Duration) {
	t.Helper()
	limit = testutil.SpeedLimit(limit)
	t.Logf("SPEED %-58s %10s  (limit %s)", name, ms(got), ms(limit))
	if got > limit {
		t.Errorf("%s takes %s, the limit is %s", name, ms(got), ms(limit))
	}
}

func report(t *testing.T, name string, got time.Duration) {
	t.Helper()
	t.Logf("SPEED %-58s %10s  (no limit)", name, ms(got))
}

// timeKeys presses the keys. It returns the time until the next screen is drawn, and the time with the loads that the keys start.
func (h *harness) timeKeys(names ...string) (screen, total time.Duration) {
	h.t.Helper()
	for _, n := range names {
		var msgs []tea.Msg
		if strings.HasPrefix(n, "<") && len(n) > 1 {
			msgs = append(msgs, keyMsg(n))
		} else {
			for _, r := range n {
				msgs = append(msgs, keyMsg(string(r)))
			}
		}
		for _, m := range msgs {
			start := time.Now()
			_, cmd := h.a.Update(m)
			h.a.View()
			d := time.Since(start)
			h.run(cmd)
			screen += d
			total += time.Since(start)
		}
	}
	return screen, total
}

// timeView returns the time of the draw of the unchanged screen.
func (h *harness) timeView() time.Duration {
	start := time.Now()
	h.a.View()
	return time.Since(start)
}

// keyTimes presses the keys n times and returns the times of each press.
func (h *harness) keyTimes(n int, names ...string) (screen, total []time.Duration) {
	h.t.Helper()
	for i := 0; i < n; i++ {
		s, t := h.timeKeys(names...)
		screen, total = append(screen, s), append(total, t)
	}
	return screen, total
}

// checkKey presses the keys n times. The screen must come in time, and the loads must end in the limit.
func (h *harness) checkKey(label string, limit time.Duration, n int, names ...string) {
	h.t.Helper()
	screen, total := h.keyTimes(n, names...)
	within(h.t, label+" (next screen)", testutil.Median(screen), keyLimit)
	if limit != keyLimit {
		within(h.t, label+" (with the loads)", testutil.Median(total), limit)
	}
	if worst := slices.Max(screen); worst > testutil.SpeedLimit(4*keyLimit) {
		h.t.Errorf("%s: the slowest of %d presses takes %s", label, n, ms(worst))
	}
}

// pressTimes presses each key and returns the time of each press, with its loads.
func (h *harness) pressTimes(names ...string) []time.Duration {
	h.t.Helper()
	var out []time.Duration
	for _, n := range names {
		_, total := h.timeKeys(n)
		out = append(out, total)
	}
	return out
}

// timedRun runs the commands at the same time, like the program does, and returns the time of the first message of each type.
func (h *harness) timedRun(cmd tea.Cmd) map[string]time.Duration {
	h.t.Helper()
	start := time.Now()
	seen := map[string]time.Duration{}
	msgs := make(chan tea.Msg)
	pending := 0
	var launch func(c tea.Cmd)
	launch = func(c tea.Cmd) {
		if c == nil {
			return
		}
		pending++
		go func() { msgs <- c() }()
	}
	launch(cmd)
	for pending > 0 {
		m := <-msgs
		pending--
		switch m := m.(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range m {
				launch(c)
			}
		default:
			_, next := h.a.Update(m)
			name := fmt.Sprintf("%T", m)
			if _, ok := seen[name]; !ok {
				seen[name] = time.Since(start)
			}
			launch(next)
		}
	}
	return seen
}

func fastImport(t *testing.T, r *testutil.Repo, stream string) {
	t.Helper()
	cmd := exec.Command("git", "fast-import", "--quiet", "--force")
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	cmd.Stdin = strings.NewReader(stream)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}
	r.Git("reset", "-q", "--hard")
}

// filesRepo commits the files in one commit, with the content of each file from content.
func filesRepo(t *testing.T, paths []string, content func(path string) string) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var b strings.Builder
	b.WriteString("commit refs/heads/main\ncommitter Test User <test@example.invalid> 1767268800 +0000\ndata 5\nfiles\n")
	for _, p := range paths {
		c := content(p)
		fmt.Fprintf(&b, "M 100644 inline %s\ndata %d\n%s\n", p, len(c), c)
	}
	fastImport(t, r, b.String())
	return r
}

func rewrite(t *testing.T, r *testutil.Repo, paths []string, content func(path string) string) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(r.Dir, p)
		if err := os.WriteFile(full, []byte(content(p)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func bigSource(lines int, changed func(i int) bool) string {
	var b strings.Builder
	b.WriteString("package main\n")
	for i := 1; i < lines; i++ {
		word := "text"
		if changed != nil && changed(i) {
			word = "edited"
		}
		fmt.Fprintf(&b, "\tv%d := fmt.Sprint(%d, %q) // line %d\n", i, i, word, i)
	}
	return b.String()
}

var bigCodeLine = regexp.MustCompile(`v\d+ := fmt\.Sprint\(.*// line \d+`)

// codeForegrounds returns the distinct foreground colours of the first match of code on the screen, so that the tree, the separator and the padding do not count.
func codeForegrounds(view string, code *regexp.Regexp) map[string]bool {
	set := map[string]bool{}
	for _, l := range strings.Split(view, "\n") {
		loc := code.FindStringIndex(ansi.Strip(l))
		if loc == nil {
			continue
		}
		pos := 0
		for _, r := range themetest.Runs(l) {
			if pos < loc[1] && pos+len(r.Text) > loc[0] && strings.TrimSpace(r.Text) != "" {
				set[r.FG] = true
			}
			pos += len(r.Text)
		}
		break
	}
	return set
}

// sgrOnLine counts the style sequences on the first screen line that has the text.
func sgrOnLine(view, text string) int {
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(ansi.Strip(l), text) {
			return strings.Count(l, "\x1b[")
		}
	}
	return 0
}

func TestSpeedBigFile(t *testing.T) {
	skipShort(t)
	for _, c := range []struct {
		name  string
		lines int
	}{
		{"19900 lines, whole file", 19900},
		{"20000 lines, hunks, no colours", 20000},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := testutil.NewRepo(t)
			r.Write("big.go", bigSource(c.lines, nil))
			r.Commit("big")
			r.Write("big.go", bigSource(c.lines, func(i int) bool { return i%(c.lines/40) == 7 }))

			var h *harness
			var text, colours time.Duration
			noColours := c.lines > highlight.MaxLines-100
			ok := func(text, colours time.Duration) bool {
				return text != 0 && text <= testutil.SpeedLimit(3*time.Second) && (noColours || (colours != 0 && colours <= testutil.SpeedLimit(6*time.Second)))
			}
			for try := 0; try < 3; try++ {
				hh, start := newHarnessLazy(t, r, 120, 40, testConfig())
				// The time limit of the colours is the check below, not the 2 s limit of the program, which a loaded machine passes.
				hh.a.hlTimeout = 30 * time.Second
				seen := hh.timedRun(start)
				tx := seen["app.loaded[github.com/zeylos/g9t/internal/ui/app.fileResult]"]
				co := seen["app.loaded[github.com/zeylos/g9t/internal/ui/app.hlResult]"]
				if tx == 0 {
					t.Fatalf("no file result: %v", seen)
				}
				h = hh
				text, colours = tx, co
				if ok(text, colours) {
					break
				}
			}
			within(t, c.name+": open, until the text shows", text, 3*time.Second)
			view := h.a.View().Content
			styles := sgrOnLine(view, "Sprint(")
			syntax := codeForegrounds(view, bigCodeLine)
			t.Logf("%d style sequences on a code line, %d foreground colours in the code", styles, len(syntax))
			if noColours {
				if colours != 0 || len(syntax) != 1 {
					t.Errorf("a file of %d lines is over the limit of the highlight, but it got colours", c.lines)
				}
			} else {
				if styles < 30 || len(syntax) < 3 {
					t.Errorf("the code line has %d style sequences and %d foreground colours, so the colours do not show", styles, len(syntax))
				}
				within(t, c.name+": open, until the colours show", colours, 6*time.Second)
			}
			h.checkKey(c.name+": j", keyLimit, samples, "j")
			h.checkKey(c.name+": J", keyLimit, samples, "J")
			h.checkKey(c.name+": <C-d>", keyLimit, samples, "<C-d>")
			h.checkKey(c.name+": G", keyLimit, samples, "G")
			h.checkKey(c.name+": gg", keyLimit, samples, "gg")
			h.checkKey(c.name+": z", nextFileTime, samples, "z")
			h.checkKey(c.name+": z again", nextFileTime, samples, "z")
			var search []time.Duration
			for i := 0; i < 3; i++ {
				search = append(search, h.pressTimes("/", "v", "1", "2", "<CR>", "n", "n", "n", "N", "<Esc>")...)
			}
			within(t, c.name+": search keys, median", testutil.Median(search), keyLimit)
			within(t, c.name+": search keys, slowest", slices.Max(search), 4*keyLimit)
			h.keys("gg")
			h.timeView()
			var views []time.Duration
			for i := 0; i < samples; i++ {
				views = append(views, h.timeView())
			}
			within(t, c.name+": View", testutil.Median(views), viewLimit)
		})
	}
}

func TestSpeedManyFiles(t *testing.T) {
	skipShort(t)
	var paths []string
	for d := 0; d < 200; d++ {
		for f := 0; f < 10; f++ {
			paths = append(paths, fmt.Sprintf("dir%03d/file%02d.go", d, f))
		}
	}
	original := func(p string) string { return "package main\n\nfunc f() int {\n\treturn 1\n}\n" }
	r := filesRepo(t, paths, original)
	rewrite(t, r, paths, func(string) string { return "package main\n\nfunc f() int {\n\treturn 2\n}\n" })

	var gitTimes []time.Duration
	for i := 0; i < 3; i++ {
		begin := time.Now()
		r.Git("diff", "--name-status", "-z", "-M")
		r.Git("ls-files", "--others", "--exclude-standard", "-z")
		gitTimes = append(gitTimes, time.Since(begin))
	}
	gitTime := testutil.Median(gitTimes)
	report(t, "2000 files: the git commands of the file list alone", gitTime)
	// Most of the open is git itself, so the limit follows the time of git on a loaded machine.
	openLimit := max(2*time.Second, 2*gitTime+500*time.Millisecond)
	var h *harness
	opened := testutil.Best(3, testutil.SpeedLimit(openLimit), func() time.Duration {
		hh, start := newHarnessLazy(t, r, 120, 40, testConfig())
		seen := hh.timedRun(start)
		text := seen["app.loaded[github.com/zeylos/g9t/internal/ui/app.fileResult]"]
		if text == 0 {
			t.Fatalf("no file result: %v", seen)
		}
		h = hh
		return text
	})
	within(t, "2000 files: open of the view, until the first file shows", opened, openLimit)
	if n := len(h.diff().files); n != 2000 {
		t.Fatalf("%d files in the view", n)
	}
	h.keys("<Tab>")
	h.checkKey("2000 files: tree j", keyLimit, samples, "j")
	h.checkKey("2000 files: tree k", keyLimit, samples, "k")
	h.checkKey("2000 files: tree <C-d>", keyLimit, samples, "<C-d>")
	h.checkKey("2000 files: tree G", keyLimit, samples, "G")
	h.checkKey("2000 files: tree gg", keyLimit, samples, "gg")
	h.checkKey("2000 files: tree za", keyLimit, samples, "za")
	h.checkKey("2000 files: tree za again", keyLimit, samples, "za")
	h.checkKey("2000 files: tree J, the next file", nextFileTime, samples, "J")
	var filter []time.Duration
	for i := 0; i < 3; i++ {
		filter = append(filter, h.pressTimes("/", "d", "i", "r", "1", "<CR>", "<Esc>")...)
	}
	within(t, "2000 files: tree filter keys, median", testutil.Median(filter), keyLimit)
	within(t, "2000 files: tree filter keys, slowest", slices.Max(filter), 4*keyLimit)
	h.timeView()
	var views []time.Duration
	for i := 0; i < samples; i++ {
		views = append(views, h.timeView())
	}
	within(t, "2000 files: View", testutil.Median(views), viewLimit)
}

func TestSpeedManyCommits(t *testing.T) {
	skipShort(t)
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	many(t, r, 50000)
	h := newHarness(t, r, 120, 40)

	begin := time.Now()
	h.command("commits")
	within(t, "50000 commits: :commits, first page", time.Since(begin), time.Second)
	if n := h.table().tb.Total(); n != commitPage {
		t.Fatalf("first page has %d rows", n)
	}
	h.checkKey("50000 commits: j", keyLimit, samples, "j")
	h.checkKey("50000 commits: k", keyLimit, samples, "k")

	var pages []time.Duration
	for want := 2 * commitPage; want <= 20*commitPage; want += commitPage {
		_, d := h.timeKeys("G")
		if n := h.table().tb.Total(); n != want {
			t.Fatalf("%d rows, want %d", n, want)
		}
		pages = append(pages, d)
	}
	within(t, "50000 commits: next page, median of 19", testutil.Median(pages), time.Second)
	within(t, "50000 commits: next page, slowest of 19", slices.Max(pages), 2*time.Second)

	var filter [6][]time.Duration
	for run := 0; run < 5; run++ {
		h.keys("gg")
		h.keys("/")
		for i, c := range "many 1" {
			filter[i] = append(filter[i], h.pressTimes(string(c))...)
		}
		h.keys("<Esc>")
	}
	worst := time.Duration(0)
	for _, ds := range filter {
		worst = max(worst, testutil.Median(ds))
	}
	within(t, "2000 loaded rows: filter, one typed character", worst, keyLimit)
	h.keys("<Esc>")
	h.checkKey("2000 loaded rows: j", keyLimit, samples, "j")
	h.checkKey("2000 loaded rows: <C-d>", keyLimit, samples, "<C-d>")
	h.checkKey("2000 loaded rows: gg", keyLimit, samples, "gg")
	h.checkKey("2000 loaded rows: G, with the next page", time.Second, samples, "G")
	h.timeView()
	var views []time.Duration
	for i := 0; i < samples; i++ {
		views = append(views, h.timeView())
	}
	within(t, "2000 loaded rows: View", testutil.Median(views), viewLimit)
}

func TestSpeedManyBranches(t *testing.T) {
	skipShort(t)
	r := branchRepo(t)
	var b strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&b, "create refs/heads/topic/b%03d HEAD\n", i)
	}
	cmd := exec.Command("git", "update-ref", "--stdin")
	cmd.Dir, cmd.Env, cmd.Stdin = r.Dir, r.Env(), strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git update-ref: %v\n%s", err, out)
	}
	h := newHarness(t, r, 120, 40)
	var opens []time.Duration
	for i := 0; i < 5; i++ {
		h.keys("<Esc>")
		begin := time.Now()
		h.command("branches")
		opens = append(opens, time.Since(begin))
	}
	if n := h.table().tb.Total(); n != 304 {
		t.Fatalf("%d rows", n)
	}
	within(t, "300 branches: :branches", testutil.Median(opens), time.Second)
	h.checkKey("300 branches: j", keyLimit, samples, "j")
	h.checkKey("300 branches: G", keyLimit, samples, "G")
	h.checkKey("300 branches: <C-d>", keyLimit, samples, "<C-d>")
}

func heapAfterGC() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func checkGrowth(t *testing.T, name string, at100, at200 uint64) {
	t.Helper()
	t.Logf("SPEED %-58s %7.1f MiB at 100, %7.1f MiB at 200  (limit +20 %%)", name, float64(at100)/(1<<20), float64(at200)/(1<<20))
	if limit := at100 + at100/5 + 2<<20; at200 > limit {
		t.Errorf("%s: the heap grows from %d to %d bytes", name, at100, at200)
	}
}

func TestSpeedMemory(t *testing.T) {
	skipShort(t)
	t.Run("refreshes", func(t *testing.T) {
		h := newHarness(t, dirtyRepo(t), 120, 40)
		var at100, at200 uint64
		for i := 1; i <= 200; i++ {
			h.keys("<C-l>")
			switch i {
			case 100:
				at100 = heapAfterGC()
			case 200:
				at200 = heapAfterGC()
			}
		}
		checkGrowth(t, "memory: 200 refreshes of a diff view", at100, at200)
	})
	t.Run("opened files", func(t *testing.T) {
		var paths []string
		for i := 0; i < 210; i++ {
			paths = append(paths, fmt.Sprintf("d%d/f%03d.go", i%5, i))
		}
		r := filesRepo(t, paths, func(p string) string { return bigSource(60, nil) })
		rewrite(t, r, paths, func(p string) string { return bigSource(60, func(i int) bool { return i%10 == 3 }) })
		h := newHarness(t, r, 120, 40)
		var at100, at200 uint64
		for i := 1; i <= 200; i++ {
			h.run(h.diff().openPath(h.a, paths[i], 0))
			switch i {
			case 100:
				at100 = heapAfterGC()
			case 200:
				at200 = heapAfterGC()
			}
		}
		checkGrowth(t, "memory: 200 opened files", at100, at200)
	})
}
