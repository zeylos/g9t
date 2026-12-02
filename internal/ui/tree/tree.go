// Package tree is the file tree component: a passive pane that shows changed files as a tree.
package tree

import (
	"cmp"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const loadingTail = " (loading)"

// Item is one changed file.
type Item struct {
	Path   string // relative to the repository root, with "/" separators
	Status byte   // 'A' 'M' 'D' 'R' 'C' 'T' 'U' '?'; 0 means no letter
}

type fileNode struct {
	name, key, path string
	status          byte
	parent          *node
}

type node struct {
	name, key, path string
	parent          *node
	dirs            []*node
	files           []*fileNode
	children        map[string]*node
}

type row struct {
	dir   *node
	file  *fileNode
	depth int
}

type rowKey struct {
	path string
	dir  bool
}

func (r row) key() rowKey {
	if r.dir != nil {
		return rowKey{r.dir.path, true}
	}
	return rowKey{r.file.path, false}
}

// Model is the state of the file tree.
type Model struct {
	th            *theme.Theme
	width, height int
	title         string
	tabs          []string
	activeTab     int
	loading       bool
	focused       bool
	filter        string
	current       string

	items  []Item
	root   *node
	rows   []row
	files  []string
	closed map[string]bool

	emptyText string

	cursor    int
	offset    int
	anchor    rowKey
	hasAnchor bool
}

// New returns an empty tree.
func New(th *theme.Theme) *Model {
	return &Model{th: th, root: &node{}, closed: map[string]bool{}}
}

func (m *Model) SetTheme(th *theme.Theme) { m.th = th }

func (m *Model) SetEmptyText(s string) { m.emptyText = s }

func (m *Model) SetSize(width, height int) {
	m.width, m.height = max(width, 0), max(height, 0)
	m.clamp()
}

// SetTitle sets one title and removes the tabs.
func (m *Model) SetTitle(s string) { m.title, m.tabs = s, nil }

// SetTabs shows the labels as the title. The active tab has the title style, each other tab is dim.
func (m *Model) SetTabs(labels []string, active int) {
	m.title, m.tabs, m.activeTab = "", labels, active
}

func (m *Model) SetLoading(on bool) { m.loading = on }

func (m *Model) SetFocused(on bool) { m.focused = on }

func (m *Model) Filter() string { return m.filter }

func (m *Model) Current() string { return m.current }

func (m *Model) Len() int { return len(m.files) }

func (m *Model) Files() []string { return slices.Clone(m.files) }

func (m *Model) First() (string, bool) {
	if len(m.files) == 0 {
		return "", false
	}
	return m.files[0], true
}

// SetItems builds the tree from items. It keeps one item for each path: the item with status 'U', else the first one. It does nothing when the items equal the last items.
func (m *Model) SetItems(items []Item) {
	items = uniquePaths(items)
	if slices.Equal(items, m.items) {
		return
	}
	m.items = items
	full := build(m.items, "")
	m.pruneClosed(full)
	m.rebuild(m.cursorKey())
}

// SetFilter shows only the files whose path contains s. The case rule is the one of text.Contains.
func (m *Model) SetFilter(s string) {
	s = text.Clean(s)
	if s == m.filter {
		return
	}
	m.filter = s
	m.rebuild(m.cursorKey())
}

// SetCurrent marks the file that the body shows. Without focus, the cursor follows it.
func (m *Model) SetCurrent(path string) {
	m.current = path
	if path != "" && !m.focused {
		m.reveal(path)
	}
}

// MoveTo puts the cursor on the file, with or without focus.
func (m *Model) MoveTo(path string) { m.reveal(path) }

func (m *Model) reveal(path string) {
	key := m.cursorKey()
	opened := false
	for dir := range m.closed {
		if strings.HasPrefix(path, dir+"/") {
			delete(m.closed, dir)
			opened = true
		}
	}
	if opened {
		m.flatten()
		m.restoreAnchor()
		m.cursor = m.indexOf(key)
	}
	if i := m.indexOf(&rowKey{path, false}); i >= 0 {
		m.cursor = i
	}
	m.clamp()
}

// Step moves the current file by delta in tree order. The cursor follows the new current file, with or without focus.
func (m *Model) Step(delta int) (string, bool) {
	if len(m.files) == 0 {
		return "", false
	}
	i := slices.Index(m.files, m.current)
	switch {
	case i < 0 && delta >= 0:
		i = 0
	case i < 0:
		i = len(m.files) - 1
	default:
		i += delta
		if i < 0 || i >= len(m.files) {
			return "", false
		}
	}
	m.current = m.files[i]
	m.reveal(m.current)
	return m.current, true
}

// Handle runs a motion or tree action and reports whether the action is one of them.
func (m *Model) Handle(a keys.Action) bool {
	body := max(m.height-1, 1)
	switch a {
	case keys.Down:
		m.move(1)
	case keys.Up:
		m.move(-1)
	case keys.Top:
		m.cursor = 0
	case keys.Bottom:
		m.cursor = len(m.rows) - 1
	case keys.HalfPageDown:
		m.pageMove(max(body/2, 1))
	case keys.HalfPageUp:
		m.pageMove(-max(body/2, 1))
	case keys.PageDown:
		m.pageMove(body)
	case keys.PageUp:
		m.pageMove(-body)
	case keys.Select:
		switch {
		case len(m.rows) == 0:
			return false
		case m.hasAnchor:
			m.hasAnchor = false
		default:
			m.anchor, m.hasAnchor = m.rows[m.cursor].key(), true
		}
	case keys.CollapseOrParent:
		m.collapseOrParent()
	case keys.ToggleDirectory:
		if r, ok := m.cursorRow(); ok && r.dir != nil {
			m.toggle(r.dir)
		}
	default:
		return false
	}
	m.clamp()
	return true
}

// Open acts on the cursor row. On a file it returns the path and true.
func (m *Model) Open() (string, bool) {
	r, ok := m.cursorRow()
	if !ok {
		return "", false
	}
	if r.dir != nil {
		m.toggle(r.dir)
		m.clamp()
		return "", false
	}
	return r.file.path, true
}

// CursorPath returns the path of the cursor row. For a merged directory row it is the deepest directory.
func (m *Model) CursorPath() (path string, isDir bool, ok bool) {
	r, ok := m.cursorRow()
	if !ok {
		return "", false, false
	}
	k := r.key()
	return k.path, k.dir, true
}

func (m *Model) HasSelection() bool { return m.hasAnchor }

func (m *Model) ClearSelection() bool {
	had := m.hasAnchor
	m.hasAnchor = false
	return had
}

// Selected returns the files under the selected rows, or under the cursor row without a selection.
func (m *Model) Selected() []string {
	if len(m.rows) == 0 {
		return nil
	}
	lo, hi := m.cursor, m.cursor
	if i, ok := m.anchorIndex(); ok {
		lo, hi = min(i, m.cursor), max(i, m.cursor)
	}
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, r := range m.rows[lo : hi+1] {
		if r.file != nil {
			add(r.file.path)
			continue
		}
		r.dir.walkFiles(func(f *fileNode) { add(f.path) })
	}
	return out
}

// Click moves the cursor to the row at y. Row 0 of the component is the title.
func (m *Model) Click(y int) bool {
	i := y - 1 + m.offset
	if y < 1 || i >= len(m.rows) || y > m.height-1 {
		return false
	}
	m.cursor = i
	m.clamp()
	return true
}

// Scroll moves the view by delta rows. The cursor stays inside the view.
func (m *Model) Scroll(delta int) {
	body := max(m.height-1, 0)
	m.offset = max(min(m.offset+delta, len(m.rows)-body), 0)
	if body > 0 {
		m.cursor = max(min(m.cursor, m.offset+body-1), m.offset)
	}
	m.clamp()
}

func (m *Model) move(d int) { m.cursor += d }

func (m *Model) pageMove(d int) {
	old := m.cursor
	m.cursor = max(min(m.cursor+d, len(m.rows)-1), 0)
	m.offset += m.cursor - old
}

func (m *Model) cursorRow() (row, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return row{}, false
	}
	return m.rows[m.cursor], true
}

func (m *Model) cursorKey() *rowKey {
	r, ok := m.cursorRow()
	if !ok {
		return nil
	}
	k := r.key()
	return &k
}

func (m *Model) indexOf(k *rowKey) int {
	if k == nil {
		return -1
	}
	for i, r := range m.rows {
		if r.key() == *k {
			return i
		}
	}
	return -1
}

func (m *Model) anchorIndex() (int, bool) {
	if !m.hasAnchor {
		return 0, false
	}
	i := m.indexOf(&m.anchor)
	return i, i >= 0
}

func (m *Model) restoreAnchor() {
	if _, ok := m.anchorIndex(); !ok {
		m.hasAnchor = false
	}
}

func (m *Model) clamp() {
	m.cursor = max(min(m.cursor, len(m.rows)-1), 0)
	body := max(m.height-1, 0)
	if body > 0 {
		if m.cursor < m.offset {
			m.offset = m.cursor
		} else if m.cursor >= m.offset+body {
			m.offset = m.cursor - body + 1
		}
	}
	m.offset = max(min(m.offset, len(m.rows)-body), 0)
}

func (m *Model) toggle(d *node) {
	if m.filter != "" {
		return
	}
	key := m.cursorKey()
	if m.closed[d.path] {
		delete(m.closed, d.path)
	} else {
		m.closed[d.path] = true
	}
	m.flatten()
	m.restoreAnchor()
	m.cursor = max(m.indexOf(key), 0)
}

func (m *Model) collapseOrParent() {
	r, ok := m.cursorRow()
	if !ok {
		return
	}
	if r.dir != nil && m.filter == "" && !m.closed[r.dir.path] {
		m.toggle(r.dir)
		return
	}
	parent := r.parentNode()
	if parent == nil || parent.parent == nil {
		return
	}
	for i := m.cursor - 1; i >= 0; i-- {
		if m.rows[i].dir == parent {
			m.cursor = i
			return
		}
	}
}

func (r row) parentNode() *node {
	if r.dir != nil {
		return r.dir.parent
	}
	return r.file.parent
}

func (m *Model) rebuild(key *rowKey) {
	m.root = build(m.items, m.filter)
	m.files = m.files[:0]
	m.root.walkFiles(func(f *fileNode) { m.files = append(m.files, f.path) })
	m.flatten()
	m.restoreAnchor()
	i := m.indexOf(key)
	if i < 0 && m.current != "" {
		i = m.indexOf(&rowKey{m.current, false})
	}
	if i < 0 && len(m.files) > 0 {
		i = m.indexOf(&rowKey{m.files[0], false})
	}
	m.cursor = max(i, 0)
	m.clamp()
}

func (m *Model) flatten() {
	m.rows = m.rows[:0]
	var walk func(n *node, depth int)
	walk = func(n *node, depth int) {
		for _, d := range n.dirs {
			m.rows = append(m.rows, row{dir: d, depth: depth})
			if m.filter != "" || !m.closed[d.path] {
				walk(d, depth+1)
			}
		}
		for _, f := range n.files {
			m.rows = append(m.rows, row{file: f, depth: depth})
		}
	}
	walk(m.root, 0)
}

// pruneClosed moves the closed state of a gone directory to the merged directory whose chain holds it.
func (m *Model) pruneClosed(full *node) {
	if len(m.closed) == 0 {
		return
	}
	alive := map[string]*node{}
	var walk func(n *node)
	walk = func(n *node) {
		for _, d := range n.dirs {
			alive[d.path] = d
			walk(d)
		}
	}
	walk(full)
	for p := range m.closed {
		if alive[p] != nil {
			continue
		}
		delete(m.closed, p)
		for path, d := range alive {
			if strings.HasPrefix(path, p+"/") && len(p) >= len(path)-len(d.name) {
				m.closed[path] = true
			}
		}
	}
}

func uniquePaths(items []Item) []Item {
	at := make(map[string]int, len(items))
	out := make([]Item, 0, len(items))
	for _, it := range items {
		i, dup := at[it.Path]
		switch {
		case !dup:
			at[it.Path] = len(out)
			out = append(out, it)
		case it.Status == 'U':
			out[i].Status = 'U'
		}
	}
	return out
}

func (n *node) walkFiles(fn func(*fileNode)) {
	for _, d := range n.dirs {
		d.walkFiles(fn)
	}
	for _, f := range n.files {
		fn(f)
	}
}

func build(items []Item, filter string) *node {
	root := &node{}
	for _, it := range items {
		if filter != "" && !text.Contains(it.Path, filter) {
			continue
		}
		n := root
		rest := it.Path
		for {
			i := strings.IndexByte(rest, '/')
			if i < 0 {
				break
			}
			seg := rest[:i]
			rest = rest[i+1:]
			child := n.children[seg]
			if child == nil {
				if n.children == nil {
					n.children = map[string]*node{}
				}
				child = &node{name: seg, path: it.Path[:len(it.Path)-len(rest)-1]}
				n.children[seg] = child
			}
			n = child
		}
		n.files = append(n.files, &fileNode{name: rest, key: strings.ToLower(rest), path: it.Path, status: it.Status})
	}
	finalize(root, true)
	return root
}

func byKey(ak, an, bk, bn string) int {
	if c := cmp.Compare(ak, bk); c != 0 {
		return c
	}
	return cmp.Compare(an, bn)
}

func finalize(n *node, isRoot bool) {
	for _, c := range n.children {
		finalize(c, false)
		n.dirs = append(n.dirs, c)
	}
	n.children = nil
	if !isRoot && len(n.dirs) == 1 && len(n.files) == 0 {
		only := n.dirs[0]
		n.name += "/" + only.name
		n.path = only.path
		n.dirs, n.files = only.dirs, only.files
	}
	for _, c := range n.dirs {
		c.key = strings.ToLower(c.name)
	}
	slices.SortFunc(n.dirs, func(a, b *node) int { return byKey(a.key, a.name, b.key, b.name) })
	slices.SortFunc(n.files, func(a, b *fileNode) int { return byKey(a.key, a.name, b.key, b.name) })
	for _, c := range n.dirs {
		c.parent = n
	}
	for _, f := range n.files {
		f.parent = n
	}
}

// View returns height lines of width cells.
func (m *Model) View() string {
	if m.height == 0 {
		return ""
	}
	lines := make([]string, 0, m.height)
	lines = append(lines, m.titleLine())
	body := m.height - 1
	if len(m.rows) == 0 && body > 0 {
		empty := m.emptyText
		if m.filter != "" && len(m.items) > 0 {
			empty = "No matches"
		}
		lines = append(lines, m.th.Pane(m.th.TableEmpty).Render(text.Fit(text.Clean(empty), m.width)))
	}
	lo, hi, selecting := m.cursor, m.cursor, false
	if i, ok := m.anchorIndex(); ok {
		lo, hi, selecting = min(i, m.cursor), max(i, m.cursor), true
	}
	for i := m.offset; len(lines) < m.height && i < len(m.rows); i++ {
		lines = append(lines, m.renderRow(m.rows[i], i == m.cursor, selecting && i >= lo && i <= hi))
	}
	for len(lines) < m.height {
		lines = append(lines, m.th.Pane(lipgloss.NewStyle()).Render(text.Fit("", m.width)))
	}
	return strings.Join(lines, "\n")
}

type titleSegment struct {
	text string
	dim  bool
}

func (m *Model) titleSegments() []titleSegment {
	if len(m.tabs) == 0 {
		return []titleSegment{{text: " " + text.Clean(m.title)}}
	}
	var segs []titleSegment
	for i, label := range m.tabs {
		active := i == m.activeTab
		open, shut := " ", " "
		if active && !m.th.Painted() {
			open, shut = "[", "]"
		}
		if i == len(m.tabs)-1 && shut == " " {
			shut = ""
		}
		if i > 0 {
			segs = append(segs, titleSegment{text: " "})
		}
		segs = append(segs, titleSegment{text: open + text.Clean(label) + shut, dim: !active})
	}
	return segs
}

func (m *Model) titleLine() string {
	if m.width <= 0 {
		return ""
	}
	tail := ""
	if m.loading && m.width >= text.Width(loadingTail) && (len(m.tabs) == 0 || m.width > text.Width(loadingTail)) {
		tail = loadingTail
	}
	w := m.width - text.Width(tail)
	if len(m.tabs) == 0 {
		label := " " + text.Clean(m.title)
		title := m.th.Pane(m.th.TreeTitle)
		var line string
		if lw := text.Width(label); lw+2 <= w {
			line = title.Render(label) + m.th.Pane(m.th.TreeGuide).Render(" "+strings.Repeat("─", w-lw-1))
		} else {
			line = title.Render(text.Fit(label, w))
		}
		if tail != "" {
			line += m.th.Pane(m.th.TableDim).Render(tail)
		}
		return line
	}
	segs := m.titleSegments()
	total := 0
	for _, sg := range segs {
		total += text.Width(sg.text)
	}
	title := m.th.Pane(m.th.TreeTitle)
	style := func(sg titleSegment) lipgloss.Style {
		if sg.dim {
			return m.th.Pane(m.th.TableDim)
		}
		return title
	}
	var line string
	if total <= w {
		for _, sg := range segs {
			line += style(sg).Render(sg.text)
		}
		if total+2 <= w {
			line += m.th.Pane(m.th.TreeGuide).Render(" " + strings.Repeat("─", w-total-1))
		} else {
			line += title.Render(strings.Repeat(" ", w-total))
		}
	} else {
		line = m.cutTitle(segs, w)
	}
	if tail != "" {
		line += m.th.Pane(m.th.TableDim).Render(tail)
	}
	return line
}

// cutTitle cuts the joined text of the segments one time. The cut shows as an ellipsis in the style of the segment that it cuts.
func (m *Model) cutTitle(segs []titleSegment, w int) string {
	var joined strings.Builder
	for _, sg := range segs {
		joined.WriteString(sg.text)
	}
	keep := text.Width(ansi.Truncate(joined.String(), w-1, ""))
	var line string
	for i, sg := range segs {
		st := m.th.Pane(m.th.TreeTitle)
		if sg.dim {
			st = m.th.Pane(m.th.TableDim)
		}
		sw := text.Width(sg.text)
		if sw <= keep && i < len(segs)-1 {
			line += st.Render(sg.text)
			keep -= sw
			continue
		}
		line += st.Render(ansi.Truncate(sg.text, keep, "") + "…")
		break
	}
	if pad := w - text.Width(line); pad > 0 {
		line += m.th.Pane(m.th.TreeTitle).Render(strings.Repeat(" ", pad))
	}
	return line
}

func statusStyle(th *theme.Theme, s byte) lipgloss.Style {
	switch s {
	case 'A', 'C':
		return th.StatusAdded
	case 'D':
		return th.StatusDeleted
	case 'R':
		return th.StatusRenamed
	case '?':
		return th.StatusUntracked
	case 'U':
		return th.StatusConflict
	}
	return th.StatusChanged
}

type part struct {
	text  string
	style lipgloss.Style
}

func (m *Model) renderRow(r row, isCursor, selected bool) string {
	th := m.th
	style := func(base lipgloss.Style) lipgloss.Style {
		switch {
		case isCursor && m.focused:
			return th.RowStyle(base, true, false)
		case isCursor:
			return th.RowStyleIdle(base)
		case selected:
			return th.RowStyle(base, false, true)
		}
		return th.RowStyle(base, false, false)
	}
	pad := style(lipgloss.NewStyle())

	var name string
	nameStyle := th.TreeFile
	var letter byte
	current := false
	lead := " "
	if r.dir != nil {
		name, nameStyle = r.dir.name, th.TreeDir
	} else {
		name, letter = r.file.name, r.file.status
		if letter == 'D' {
			nameStyle = th.StatusDeleted
		}
		if r.file.path == m.current {
			current = true
			lead = "▎"
			nameStyle = nameStyle.Inherit(th.TreeCurrent)
		}
	}
	prefix := []part{{lead, th.TreeGuide}}
	if current {
		prefix[0].style = th.TreeMarker
	}
	for range r.depth {
		prefix = append(prefix, part{"│ ", th.TreeGuide})
	}
	if r.dir != nil {
		sign := "▾ "
		if m.filter == "" && m.closed[r.dir.path] {
			sign = "▸ "
		}
		prefix = append(prefix, part{sign, th.TreeDir})
	}

	w := m.width
	letterW := 0
	if letter != 0 && w >= 2 {
		letterW = 2
	}
	avail := w - letterW
	name = text.Clean(name)
	pw := 0
	for _, p := range prefix {
		pw += text.Width(p.text)
	}
	var b strings.Builder
	used := 0
	if pw >= avail {
		var whole string
		for _, p := range prefix {
			whole += p.text
		}
		whole = text.Truncate(whole, avail)
		b.WriteString(style(th.TreeGuide).Render(whole))
		used = text.Width(whole)
	} else {
		for _, p := range prefix {
			b.WriteString(style(p.style).Render(p.text))
		}
		cut := text.Truncate(name, avail-pw)
		if cut != "" {
			b.WriteString(style(nameStyle).Render(cut))
		}
		used = pw + text.Width(cut)
	}
	if n := avail - used; n > 0 {
		b.WriteString(pad.Render(strings.Repeat(" ", n)))
	}
	if letterW > 0 {
		b.WriteString(pad.Render(" "))
		b.WriteString(style(statusStyle(th, letter)).Render(string(rune(letter))))
	}
	return b.String()
}
