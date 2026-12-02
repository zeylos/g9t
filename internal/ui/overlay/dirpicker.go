package overlay

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	dirPickerRows = 10
	dirPickerHint = "<CR> open   <Tab> enter   <BS> up   <C-o> here"
)

// DirEntry is one subdirectory. Repo is true when it holds a .git entry.
type DirEntry struct {
	Name string
	Repo bool
}

// DirLister lists the subdirectories of a directory.
type DirLister func(dir string) ([]DirEntry, error)

// ListDirs lists the subdirectories of dir on the disk and leaves Repo false. It follows a symlink to a directory.
func ListDirs(dir string) ([]DirEntry, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []DirEntry
	for _, e := range ents {
		isDir := e.IsDir()
		if e.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(dir, e.Name()))
			isDir = err == nil && info.IsDir()
		}
		if isDir {
			out = append(out, DirEntry{Name: e.Name()})
		}
	}
	return out, nil
}

func hasGit(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

type DirPickerEvent int

const (
	DirPickerNone DirPickerEvent = iota
	DirPickerChanged
	DirPickerChosen
	DirPickerCancelled
)

// DirPicker is a dialog to browse the subdirectories of a directory and to choose one.
type DirPicker struct {
	th     *theme.Theme
	fsys   DirLister
	dir    string
	all    []DirEntry
	shown  []DirEntry
	filter string
	cursor int
	offset int
	err    error
	chosen string
	home   string
	page   int
	probe  func(path string) bool
	probed map[string]bool
}

// NewDirPicker makes a picker that starts in startDir. A nil fsys means ListDirs.
func NewDirPicker(th *theme.Theme, startDir string, fsys DirLister) *DirPicker {
	p := &DirPicker{th: th, page: dirPickerRows}
	if fsys == nil {
		fsys = ListDirs
		p.probe = hasGit
	}
	if home, err := os.UserHomeDir(); err == nil {
		p.home = home
	}
	if abs, err := filepath.Abs(startDir); err == nil {
		startDir = abs
	}
	p.fsys, p.dir = fsys, filepath.Clean(startDir)
	p.load(p.dir)
	return p
}

// Focus moves the cursor to the entry name. It does nothing when no shown entry has this name.
func (p *DirPicker) Focus(name string) {
	for i, e := range p.shown {
		if e.Name == name {
			p.cursor = i
			return
		}
	}
}

func (p *DirPicker) SetTheme(th *theme.Theme) { p.th = th }

// SetHome sets the directory that the title shows as "~". The default is the user home directory.
func (p *DirPicker) SetHome(dir string) { p.home = dir }

func (p *DirPicker) isRepo(e DirEntry) bool {
	if e.Repo || p.probe == nil {
		return e.Repo
	}
	full := filepath.Join(p.dir, e.Name)
	if v, ok := p.probed[full]; ok {
		return v
	}
	if p.probed == nil {
		p.probed = map[string]bool{}
	}
	v := p.probe(full)
	p.probed[full] = v
	return v
}

// Selected returns the absolute path that the user chose. It is empty before the event DirPickerChosen.
func (p *DirPicker) Selected() string { return p.chosen }

// Dir returns the directory that the picker shows.
func (p *DirPicker) Dir() string { return p.dir }

// Err returns the error of the last failed directory read, or nil.
func (p *DirPicker) Err() error { return p.err }

func (p *DirPicker) load(dir string) bool {
	ents, err := p.fsys(dir)
	if err != nil {
		p.err = err
		return false
	}
	p.err = nil
	p.dir = dir
	p.probed = nil
	p.all = append([]DirEntry(nil), ents...)
	sort.SliceStable(p.all, func(i, j int) bool {
		a, b := strings.ToLower(p.all[i].Name), strings.ToLower(p.all[j].Name)
		if a != b {
			return a < b
		}
		return p.all[i].Name < p.all[j].Name
	})
	p.filter = ""
	p.refilter()
	return true
}

func (p *DirPicker) refilter() {
	p.shown = p.shown[:0:0]
	query := strings.ToLower(p.filter)
	showHidden := strings.HasPrefix(p.filter, ".")
	for _, e := range p.all {
		if strings.HasPrefix(e.Name, ".") && !showHidden {
			continue
		}
		if strings.Contains(strings.ToLower(e.Name), query) {
			p.shown = append(p.shown, e)
		}
	}
	p.cursor, p.offset = 0, 0
}

func (p *DirPicker) enter() DirPickerEvent {
	if len(p.shown) == 0 {
		return DirPickerNone
	}
	p.load(filepath.Join(p.dir, p.shown[p.cursor].Name))
	return DirPickerChanged
}

func (p *DirPicker) parent() DirPickerEvent {
	up := filepath.Dir(p.dir)
	if up == p.dir {
		return DirPickerNone
	}
	from := filepath.Base(p.dir)
	if !p.load(up) {
		return DirPickerChanged
	}
	for i, e := range p.shown {
		if e.Name == from {
			p.cursor = i
		}
	}
	return DirPickerChanged
}

func (p *DirPicker) move(to int) DirPickerEvent {
	if len(p.shown) == 0 || to == p.cursor {
		return DirPickerNone
	}
	p.cursor = to
	return DirPickerChanged
}

func (p *DirPicker) typed(s string) DirPickerEvent {
	s = text.Clean(strings.NewReplacer("\r", "", "\n", "").Replace(s))
	if s == "" {
		return DirPickerNone
	}
	p.filter += s
	p.refilter()
	return DirPickerChanged
}

func (p *DirPicker) Update(msg tea.Msg) DirPickerEvent {
	if paste, ok := msg.(tea.PasteMsg); ok {
		return p.typed(paste.Content)
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return DirPickerNone
	}
	n := len(p.shown)
	switch keys.Name(k) {
	case "<Esc>", "<C-c>":
		return DirPickerCancelled
	case "<C-o>":
		p.chosen = p.dir
		return DirPickerChosen
	case "<CR>":
		if n == 0 {
			return DirPickerNone
		}
		if p.isRepo(p.shown[p.cursor]) {
			p.chosen = filepath.Join(p.dir, p.shown[p.cursor].Name)
			return DirPickerChosen
		}
		return p.enter()
	case "<Tab>", "<Right>":
		return p.enter()
	case "<Left>":
		return p.parent()
	case "<BS>":
		if p.filter == "" {
			return p.parent()
		}
		r := []rune(p.filter)
		p.filter = string(r[:len(r)-1])
		p.refilter()
		return DirPickerChanged
	case "<Down>", "<C-n>":
		return p.move((p.cursor + 1) % max(n, 1))
	case "<Up>", "<C-p>":
		return p.move((p.cursor + n - 1) % max(n, 1))
	case "<PageDown>":
		return p.move(min(p.cursor+p.page, max(n-1, 0)))
	case "<PageUp>":
		return p.move(max(p.cursor-p.page, 0))
	case "<Home>":
		return p.move(0)
	case "<End>":
		return p.move(max(n-1, 0))
	}
	if k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
		return p.typed(k.Text)
	}
	return DirPickerNone
}

type dirShape struct {
	panel
	labelCol int
	listed   int
	errRow   bool
}

func (p *DirPicker) shape(maxWidth, maxHeight int) (dirShape, bool) {
	pn, ok := newPanel(p.th, maxWidth, panelMaxWidth, 1)
	inside := maxHeight - borderCells(p.th)
	if !ok || inside < 4 {
		return dirShape{}, false
	}
	errRow := p.err != nil && inside >= 5
	listed := min(inside-3, dirPickerRows)
	if errRow {
		listed = min(inside-4, dirPickerRows)
	}
	return dirShape{panel: pn, labelCol: max(pn.pad, 1) + 2, listed: listed, errRow: errRow}, true
}

// Size returns the size of the picker. It is 0x0 when the title, the filter, one list row and the hint do not fit.
func (p *DirPicker) Size(maxWidth, maxHeight int) (w, h int) {
	s, ok := p.shape(maxWidth, maxHeight)
	if !ok {
		return 0, 0
	}
	h = 3 + s.listed + 2*len(s.top())
	if s.errRow {
		h++
	}
	return s.width, h
}

func (p *DirPicker) title(width int) string {
	dir := p.dir
	if home := p.home; home != "" && home != "/" {
		if dir == home {
			dir = "~"
		} else if strings.HasPrefix(dir, home+string(filepath.Separator)) {
			dir = "~" + dir[len(home):]
		}
	}
	return tailFit(text.Clean(dir), width)
}

func tailFit(s string, width int) string {
	if text.Width(s) <= width {
		return s
	}
	if width <= 1 {
		return text.Truncate(s, width)
	}
	r := []rune(s)
	w, i := 1, len(r)
	for i > 0 && w+text.Width(string(r[i-1])) <= width {
		i--
		w += text.Width(string(r[i]))
	}
	return "…" + string(r[i:])
}

func (p *DirPicker) filterRow(s dirShape) string {
	th := p.th
	prompt := "> "
	if s.inner < len(prompt)+2 {
		prompt = ""
	}
	typed := tailFit(p.filter, max(s.inner-len(prompt)-1, 0))
	body := th.Dialog(th.MenuText)
	used := len(prompt) + text.Width(typed)
	row := s.text(th.TableDim, prompt, len(prompt)) + s.text(body, typed, text.Width(typed))
	if used < s.inner {
		row += body.Reverse(true).Render(" ")
		used++
	}
	return s.line(row + s.space(s.inner-used))
}

func (p *DirPicker) row(s dirShape, i int) string {
	th := p.th
	e := p.shown[i]
	rowW := s.inner + 2*s.pad
	label := text.Truncate(text.Clean(e.Name), max(rowW-s.labelCol, 0))
	markCol := s.labelCol - 2
	mark := " "
	if p.isRepo(e) {
		mark = pickerMark
	}
	body := th.Dialog(th.MenuText)
	markStyle := th.Dialog(th.PickerMark)
	bar := th.Dialog(lipgloss.NewStyle()).Render(" ")
	if i == p.cursor {
		body = th.ButtonFocus
		markStyle = th.PickerMark.Reverse(!th.Painted())
		if th.Painted() {
			markStyle = markStyle.Background(th.ButtonFocus.GetBackground())
		}
		bar = th.Dialog(th.PickerBar).Render(pickerBar)
	}
	budget := max(rowW-1, 0)
	lead := min(max(markCol-1, 0), budget)
	rest := body.Render(strings.Repeat(" ", lead))
	budget -= lead
	if markCol >= 1 && budget >= 1 {
		rest += markStyle.Render(mark)
		budget--
	}
	rest += body.Render(text.Fit(" "+label, budget))
	if th.Painted() {
		return bar + rest
	}
	return SideRow(th, theme.SurfaceDialog, th.DialogBorder, bar+rest)
}

func (p *DirPicker) dimRow(s dirShape, inset int, msg string) string {
	th := p.th
	rowW := s.inner + 2*s.pad
	row := th.Dialog(lipgloss.NewStyle()).Render(strings.Repeat(" ", min(inset, rowW))) +
		th.Dialog(th.TableDim).Render(text.Fit(text.Clean(msg), max(rowW-inset, 0)))
	if th.Painted() {
		return row
	}
	return SideRow(th, theme.SurfaceDialog, th.DialogBorder, row)
}

func (p *DirPicker) View(maxWidth, maxHeight int) string {
	s, ok := p.shape(maxWidth, maxHeight)
	if !ok {
		return ""
	}
	p.page = s.listed
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+s.listed {
		p.offset = p.cursor - s.listed + 1
	}
	p.offset = max(min(p.offset, len(p.shown)-s.listed), 0)
	out := append(s.top(), s.titleRow(p.title(s.inner-len(escHint)-escGap), true), p.filterRow(s))
	for r := 0; r < s.listed; r++ {
		i := p.offset + r
		switch {
		case i < len(p.shown):
			out = append(out, p.row(s, i))
		case len(p.shown) == 0 && r == 0:
			out = append(out, p.dimRow(s, s.labelCol, "no directories"))
		default:
			out = append(out, s.blank())
		}
	}
	if s.errRow {
		out = append(out, p.dimRow(s, s.labelCol-1, p.err.Error()))
	}
	out = append(out, s.line(s.text(p.th.TableDim, dirPickerHint, s.inner)))
	out = append(out, s.bottom()...)
	return strings.Join(out, "\n")
}
