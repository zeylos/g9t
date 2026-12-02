package overlay

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

type fakeFS map[string][]DirEntry

func (f fakeFS) list(dir string) ([]DirEntry, error) {
	ents, ok := f[dir]
	if !ok {
		return nil, errors.New("open " + dir + ": permission denied")
	}
	return ents, nil
}

func testFS() fakeFS {
	return fakeFS{
		"/":                {{Name: "work"}},
		"/work":            {{Name: "beta"}, {Name: "Alpha", Repo: true}, {Name: ".hidden"}, {Name: "gamma"}, {Name: "locked"}},
		"/work/beta":       {{Name: "inner"}},
		"/work/Alpha":      {{Name: "sub"}},
		"/work/gamma":      nil,
		"/work/.hidden":    {{Name: "x"}},
		"/work/beta/inner": {},
	}
}

func newDP(t *testing.T) *DirPicker {
	t.Helper()
	return NewDirPicker(theTheme(), "/work", testFS().list)
}

func names(p *DirPicker) []string {
	var out []string
	for _, e := range p.shown {
		out = append(out, e.Name)
	}
	return out
}

func typeDP(p *DirPicker, s string) {
	for _, r := range s {
		p.Update(press(string(r)))
	}
}

func TestDirPickerSortsAndHidesDotDirs(t *testing.T) {
	p := newDP(t)
	if got := strings.Join(names(p), ","); got != "Alpha,beta,gamma,locked" {
		t.Fatalf("shown %s", got)
	}
}

func TestDirPickerFilter(t *testing.T) {
	p := newDP(t)
	typeDP(p, "AM")
	if got := strings.Join(names(p), ","); got != "gamma" {
		t.Fatalf("shown %s", got)
	}
	p.Update(press("<BS>"))
	p.Update(press("<BS>"))
	if len(p.shown) != 4 || p.filter != "" {
		t.Fatalf("filter %q, shown %v", p.filter, names(p))
	}
}

func TestDirPickerHiddenRule(t *testing.T) {
	p := newDP(t)
	typeDP(p, ".")
	if got := strings.Join(names(p), ","); got != ".hidden" {
		t.Fatalf("shown %s", got)
	}
	p.Update(press("<BS>"))
	if len(p.shown) != 4 {
		t.Fatalf("hidden directory still shown: %v", names(p))
	}
}

func TestDirPickerLettersGoToFilter(t *testing.T) {
	p := newDP(t)
	for _, k := range []string{"j", "k", "q", "g"} {
		if got := p.Update(press(k)); got == DirPickerCancelled {
			t.Fatalf("%s cancelled the picker", k)
		}
	}
	if p.filter != "jkqg" {
		t.Fatalf("filter %q", p.filter)
	}
}

func TestDirPickerMoveWraps(t *testing.T) {
	p := newDP(t)
	p.Update(press("<Up>"))
	if p.cursor != 3 {
		t.Fatalf("cursor %d after <Up>", p.cursor)
	}
	p.Update(press("<C-n>"))
	p.Update(press("<Down>"))
	p.Update(press("<C-p>"))
	if p.cursor != 0 {
		t.Fatalf("cursor %d", p.cursor)
	}
}

func TestDirPickerDescendAndParent(t *testing.T) {
	p := newDP(t)
	p.Update(press("<Down>"))
	typeDP(p, "b")
	if p.Update(press("<Tab>")) != DirPickerChanged || p.Dir() != "/work/beta" {
		t.Fatalf("dir %s", p.Dir())
	}
	if p.filter != "" || p.cursor != 0 {
		t.Fatalf("filter %q cursor %d", p.filter, p.cursor)
	}
	if p.Update(press("<Left>")) != DirPickerChanged || p.Dir() != "/work" {
		t.Fatalf("dir %s", p.Dir())
	}
	if p.shown[p.cursor].Name != "beta" {
		t.Fatalf("cursor on %s, want beta", p.shown[p.cursor].Name)
	}
	p.Update(press("<Right>"))
	if p.Dir() != "/work/beta" {
		t.Fatalf("<Right> gave dir %s", p.Dir())
	}
}

func TestDirPickerRootHasNoParent(t *testing.T) {
	p := NewDirPicker(theTheme(), "/", testFS().list)
	if p.Update(press("<Left>")) != DirPickerNone || p.Update(press("<BS>")) != DirPickerNone || p.Dir() != "/" {
		t.Fatal("root must stay")
	}
}

func TestDirPickerEnterOnRepoAndPlain(t *testing.T) {
	p := newDP(t)
	if p.Update(press("<CR>")) != DirPickerChosen || p.Selected() != "/work/Alpha" {
		t.Fatalf("repo: selected %q", p.Selected())
	}
	p = newDP(t)
	p.Update(press("<Down>"))
	if p.Update(press("<CR>")) != DirPickerChanged || p.Dir() != "/work/beta" || p.Selected() != "" {
		t.Fatalf("non repo: dir %s selected %q", p.Dir(), p.Selected())
	}
}

func TestDirPickerEnterOnEmptyList(t *testing.T) {
	p := newDP(t)
	typeDP(p, "zzz")
	for _, k := range []string{"<CR>", "<Tab>", "<Right>", "<Down>", "<Up>"} {
		if p.Update(press(k)) != DirPickerNone {
			t.Errorf("%s on an empty list must do nothing", k)
		}
	}
}

func TestDirPickerBackspaceOnEmptyFilterGoesUp(t *testing.T) {
	p := NewDirPicker(theTheme(), "/work/beta", testFS().list)
	p.Update(press("<BS>"))
	if p.Dir() != "/work" || p.shown[p.cursor].Name != "beta" {
		t.Fatalf("dir %s", p.Dir())
	}
}

func TestDirPickerChooseCurrent(t *testing.T) {
	p := newDP(t)
	if got := p.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}); got != DirPickerChosen || p.Selected() != "/work" {
		t.Fatalf("event %d selected %q", got, p.Selected())
	}
}

func TestDirPickerCancel(t *testing.T) {
	for _, k := range []string{"<Esc>", "<C-c>"} {
		if newDP(t).Update(press(k)) != DirPickerCancelled {
			t.Errorf("%s must cancel", k)
		}
	}
}

func TestDirPickerReadError(t *testing.T) {
	p := newDP(t)
	for range 3 {
		p.Update(press("<Down>"))
	}
	p.Update(press("<Tab>"))
	if p.Dir() != "/work" || p.Err() == nil {
		t.Fatalf("dir %s err %v", p.Dir(), p.Err())
	}
	view := plain(p.View(80, 20))
	if !strings.Contains(view, "permission denied") {
		t.Fatalf("no error row:\n%s", view)
	}
	p.Update(press("<Up>"))
	p.Update(press("<Tab>"))
	if p.Err() != nil {
		t.Fatalf("the error stays after a good read: %v", p.Err())
	}
}

func TestDirPickerNoDirectories(t *testing.T) {
	p := newDP(t)
	p.Update(press("<Down>"))
	p.Update(press("<Down>"))
	p.Update(press("<Tab>"))
	if view := plain(p.View(80, 20)); !strings.Contains(view, "no directories") {
		t.Fatalf("no empty row:\n%s", view)
	}
}

func TestDirPickerPaste(t *testing.T) {
	p := newDP(t)
	p.Update(tea.PasteMsg{Content: "be\nta"})
	if p.filter != "beta" {
		t.Fatalf("filter %q", p.filter)
	}
}

func manyFS(n int) fakeFS {
	var ents []DirEntry
	for i := range n {
		ents = append(ents, DirEntry{Name: fmt.Sprintf("d%02d", i)})
	}
	return fakeFS{"/many": ents}
}

func TestDirPickerScrolls(t *testing.T) {
	p := NewDirPicker(theTheme(), "/many", manyFS(30).list)
	for range 12 {
		p.Update(press("<Down>"))
	}
	view := plain(p.View(80, 8))
	if !strings.Contains(view, "d12") || strings.Contains(view, "d00") {
		t.Fatalf("cursor row not in view:\n%s", view)
	}
	if rows := strings.Count(view, "\n") + 1; rows > 8 {
		t.Fatalf("%d rows", rows)
	}
	for range 13 {
		p.Update(press("<Up>"))
	}
	if view := plain(p.View(80, 8)); !strings.Contains(view, "d29") {
		t.Fatalf("wrap to the end not shown:\n%s", view)
	}
}

func TestDirPickerSize(t *testing.T) {
	p := NewDirPicker(theTheme(), "/many", manyFS(30).list)
	if w, h := p.Size(80, 3); w != 0 || h != 0 {
		t.Fatalf("size %dx%d for 3 rows", w, h)
	}
	if v := p.View(80, 3); v != "" {
		t.Fatalf("view %q", v)
	}
	w, h := p.Size(80, 40)
	checkRect(t, p.View(80, 40), w, h)
	w, h = p.Size(50, 4)
	checkRect(t, p.View(50, 4), w, h)
}

func TestDirPickerTitleHome(t *testing.T) {
	p := NewDirPicker(theTheme(), "/work/beta", testFS().list)
	p.SetHome("/work")
	if got := p.title(40); got != "~/beta" {
		t.Fatalf("title %q", got)
	}
	long := "/work/" + strings.Repeat("x", 50)
	if got := tailFit(long, 20); got != "…"+long[len(long)-19:] {
		t.Fatalf("title %q", got)
	}
}

func TestDirPickerGolden(t *testing.T) {
	fs := fakeFS{"/home/nobody/code": {{Name: "g9t", Repo: true}, {Name: "notes"}, {Name: "Scripts"}, {Name: "site", Repo: true}, {Name: ".cache"}}}
	unpainted := theme.New("github", true, colorprofile.ANSI)
	p := NewDirPicker(theTheme(), "/home/nobody/code", fs.list)
	p.SetHome("/home/nobody")
	p.Update(press("<Down>"))
	q := NewDirPicker(unpainted, "/home/nobody/code", fs.list)
	q.SetHome("/home/nobody")
	typeDP(q, "s")
	r := NewDirPicker(theTheme(), "/home/nobody/code", fs.list)
	r.SetHome("/home/nobody")
	r.Update(press("<Down>"))
	r.Update(press("<Down>"))
	r.Update(press("<Tab>"))
	r.Update(press("<Left>"))
	r.Update(press("<Left>"))
	r.Update(press("<Left>"))
	r.Update(press("<Tab>"))
	for name, view := range map[string]string{
		"dirpicker_list":      p.View(80, 30),
		"dirpicker_unpainted": q.View(80, 30),
		"dirpicker_error":     r.View(80, 30),
		"dirpicker_small":     p.View(46, 6),
	} {
		testutil.Golden(t, name, plain(view)+"\n")
	}
}

func TestDirPickerPainted(t *testing.T) {
	mk := func(th *theme.Theme) *DirPicker {
		fs := manyFS(30)
		fs["/many/d01"] = nil
		p := NewDirPicker(th, "/many", fs.list)
		p.Update(press("<Down>"))
		p.Update(press("<Tab>"))
		p.Update(press("<Left>"))
		fs["/many"] = append(fs["/many"], DirEntry{Name: strings.Repeat("long ", 30), Repo: true})
		p.Update(press("<Down>"))
		typeDP(p, "d")
		p.err = errors.New("open /x: permission denied " + longText)
		return p
	}
	c := paintCase{"dirpicker", theme.SurfaceDialog, true,
		func(th *theme.Theme, w, h int) string { return mk(th).View(w, h) },
		func(th *theme.Theme, w, h int) bool { pw, _ := mk(th).Size(w, h); return pw > 0 }}
	for _, dark := range []bool{true, false} {
		th := theme.Default(dark)
		want := themetest.Backgrounds(th.Fill(c.surface).Render(" "))
		for _, w := range []int{0, 1, 2, 3, 5, 12, 19, 20, 40, 80} {
			for _, h := range []int{0, 1, 3, 4, 5, 6, 8, 12, 30} {
				view := c.view(th, w, h)
				ctx := fmt.Sprintf("dark=%v %dx%d", dark, w, h)
				checkShape(t, c, th, ctx, view, w, h)
				if bad := themetest.Unpainted(view); len(bad) != 0 {
					t.Fatalf("%s: unpainted cells:\n%s", ctx, strings.Join(bad, "\n"))
				}
				if bad := themetest.NoForeground(view); len(bad) != 0 {
					t.Fatalf("%s: default foreground:\n%s", ctx, strings.Join(bad, "\n"))
				}
				if got := themetest.Backgrounds(view); len(got) > 0 && !strings.Contains(strings.Join(got, ","), want[0]) {
					t.Fatalf("%s: backgrounds %v lack %v", ctx, got, want)
				}
			}
		}
	}
	unpainted := theme.New("github", true, colorprofile.ANSI)
	if themetest.HasBackground(c.view(unpainted, 80, 20)) {
		t.Error("background code in an unpainted theme")
	}
}

func TestDirPickerFocus(t *testing.T) {
	p := newDP(t)
	p.Focus("beta")
	if got := names(p)[p.cursor]; got != "beta" {
		t.Errorf("cursor on %q, want beta", got)
	}
	p.Focus("missing")
	if got := names(p)[p.cursor]; got != "beta" {
		t.Errorf("cursor on %q after an unknown name, want beta", got)
	}
}

func TestDirPickerPagingKeys(t *testing.T) {
	p := NewDirPicker(theTheme(), "/many", manyFS(30).list)
	p.View(80, 40)
	key := func(c rune) { p.Update(tea.KeyPressMsg{Code: c}) }
	key(tea.KeyPgDown)
	if p.cursor != 10 {
		t.Fatalf("cursor %d after <PageDown>", p.cursor)
	}
	key(tea.KeyEnd)
	if p.cursor != 29 {
		t.Fatalf("cursor %d after <End>", p.cursor)
	}
	key(tea.KeyPgDown)
	if p.cursor != 29 {
		t.Fatalf("cursor %d, <PageDown> must stop at the end", p.cursor)
	}
	key(tea.KeyPgUp)
	if p.cursor != 19 {
		t.Fatalf("cursor %d after <PageUp>", p.cursor)
	}
	key(tea.KeyHome)
	key(tea.KeyPgUp)
	if p.cursor != 0 {
		t.Fatalf("cursor %d after <Home>", p.cursor)
	}
	p.View(80, 8)
	key(tea.KeyPgDown)
	if p.page >= dirPickerRows || p.cursor != p.page {
		t.Fatalf("cursor %d, want the visible height %d", p.cursor, p.page)
	}
}

func TestDirPickerPagingKeysOnEmptyList(t *testing.T) {
	p := newDP(t)
	typeDP(p, "zzz")
	for _, c := range []rune{tea.KeyPgDown, tea.KeyPgUp, tea.KeyHome, tea.KeyEnd} {
		if p.Update(tea.KeyPressMsg{Code: c}) != DirPickerNone {
			t.Errorf("key %d on an empty list must do nothing", c)
		}
	}
}

func TestDirPickerNoDirectoriesAlignsWithLabels(t *testing.T) {
	p := NewDirPicker(theTheme(), "/work/gamma", testFS().list)
	col := func(view, needle string) int {
		for _, l := range strings.Split(view, "\n") {
			if i := strings.Index(l, needle); i >= 0 {
				return len([]rune(l[:i]))
			}
		}
		t.Fatalf("%q not in view:\n%s", needle, view)
		return 0
	}
	empty := col(plain(p.View(80, 20)), "no directories")
	q := newDP(t)
	if got := col(plain(q.View(80, 20)), "Alpha"); got != empty {
		t.Fatalf("label column %d, empty row column %d", got, empty)
	}
}

func TestDirPickerProbesOnlyVisibleRows(t *testing.T) {
	p := NewDirPicker(theTheme(), "/many", manyFS(5000).list)
	calls := map[string]int{}
	p.probe = func(path string) bool { calls[path]++; return strings.HasSuffix(path, "d00") }
	p.SetHome("/")
	typeDP(p, "d")
	p.Focus("d4000")
	p.Update(press("<BS>"))
	if len(calls) != 0 {
		t.Fatalf("%d probes before any draw", len(calls))
	}
	view := plain(p.View(80, 40))
	if len(calls) > dirPickerRows {
		t.Fatalf("%d probes, want at most %d", len(calls), dirPickerRows)
	}
	p.View(80, 40)
	for path, n := range calls {
		if n != 1 {
			t.Fatalf("%s probed %d times", path, n)
		}
	}
	if !strings.Contains(view, pickerMark) {
		t.Fatalf("probe result not drawn:\n%s", view)
	}
	if p.Update(press("<CR>")) != DirPickerChosen || p.Selected() != "/many/d00" {
		t.Fatalf("selected %q", p.Selected())
	}
}

func TestDirPickerFakeListerKeepsRepo(t *testing.T) {
	p := newDP(t)
	if p.probe != nil {
		t.Fatal("a given lister needs no probe")
	}
	if !p.shown[0].Repo || p.shown[0].Name != "Alpha" {
		t.Fatalf("shown %v", p.shown)
	}
}

func TestDirPickerOSDefaultPath(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "repo", ".git"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "plain"), 0o755))
	must(os.WriteFile(filepath.Join(root, "file"), nil, 0o644))
	must(os.Symlink(filepath.Join(root, "plain"), filepath.Join(root, "dirlink")))
	must(os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "broken")))
	must(os.Symlink(filepath.Join(root, "loop2"), filepath.Join(root, "loop1")))
	must(os.Symlink(filepath.Join(root, "loop1"), filepath.Join(root, "loop2")))
	ctl := "bad\x1b[31mname\x07"
	if runtime.GOOS != "windows" {
		must(os.Mkdir(filepath.Join(root, ctl), 0o755))
	}
	locked := filepath.Join(root, "locked")
	must(os.Mkdir(locked, 0o755))
	must(os.Chmod(locked, 0))
	t.Cleanup(func() { os.Chmod(locked, 0o755) })

	p := NewDirPicker(theTheme(), root, nil)
	got := strings.Join(names(p), ",")
	if want := "bad\x1b[31mname\x07,dirlink,locked,plain,repo"; got != want {
		t.Fatalf("shown %q, want %q", got, want)
	}
	for _, e := range p.shown {
		if e.Repo {
			t.Fatalf("listing must not probe: %v", p.shown)
		}
	}
	view := p.View(80, 30)
	if strings.Contains(view, "\x07") || !strings.Contains(plain(view), "bad?[31mname?") {
		t.Fatalf("control characters in the view: %q", view)
	}
	p.Focus("repo")
	if p.Update(press("<CR>")) != DirPickerChosen || p.Selected() != filepath.Join(root, "repo") {
		t.Fatalf("selected %q", p.Selected())
	}

	all, err := ListDirs(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if e.Repo {
			t.Errorf("ListDirs %s: Repo is set", e.Name)
		}
	}
}

func TestDirPickerUnreadableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every directory")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	p := NewDirPicker(theTheme(), root, nil)
	p.Update(press("<Tab>"))
	if p.Dir() != root || p.Err() == nil {
		t.Fatalf("dir %s err %v", p.Dir(), p.Err())
	}
}
