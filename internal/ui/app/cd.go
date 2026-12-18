package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

// repoOpened is the result of a :cd that found a repository. seq is the cdSeq of the command.
type repoOpened struct {
	seq  int
	repo *git.Repo
}

type repoOpenFailed struct {
	seq  int
	text string
}

type dirPickerState struct {
	p *overlay.DirPicker
}

// openDirPicker is the :cd command with no argument. The picker starts in the parent of the repository.
func (a *Model) openDirPicker() tea.Cmd {
	if why := a.cdBlocked(); why != "" {
		return a.warn(why)
	}
	root := a.repo.Root()
	p := overlay.NewDirPicker(a.th, filepath.Dir(root), a.dirLister)
	if home := a.getenv("HOME"); home != "" {
		p.SetHome(home)
	}
	p.Focus(filepath.Base(root))
	if w, h := p.Size(a.dialogW(), a.geo.bodyH); w <= 0 || h <= 0 {
		return a.warn(tooSmallDialog)
	}
	a.input = &dirPickerState{p: p}
	return nil
}

// fits reports whether the picker shows. A picker that does not show only takes the keys that cancel it.
func (s *dirPickerState) fits(a *Model) bool {
	w, h := s.p.Size(a.dialogW(), a.geo.bodyH)
	return w > 0 && h > 0
}

func (s *dirPickerState) update(a *Model, msg tea.Msg) tea.Cmd {
	if !s.fits(a) {
		switch m := msg.(type) {
		case tea.KeyPressMsg:
			if name := keys.Name(m); name != "<Esc>" && name != "<C-c>" {
				return a.warn(tooSmallDialog)
			}
		case tea.PasteMsg:
			return a.warn(tooSmallDialog)
		}
	}
	switch s.p.Update(msg) {
	case overlay.DirPickerChosen:
		a.closeInput()
		return a.cdTo(s.p.Selected())
	case overlay.DirPickerCancelled:
		a.closeInput()
	}
	return nil
}

func cmdCd(a *Model, args []string) tea.Cmd {
	if len(args) == 0 {
		return a.openDirPicker()
	}
	if why := a.cdBlocked(); why != "" {
		return a.warn(why)
	}
	path := a.prevRoot
	if args[0] == "-" {
		if path == "" {
			return a.warn("No previous repository")
		}
	} else {
		var err error
		if path, err = a.resolvePath(args[0]); err != nil {
			return a.warn(err.Error())
		}
	}
	return a.cdTo(path)
}

// cdTo opens the repository that contains path. The result comes as repoOpened or repoOpenFailed.
func (a *Model) cdTo(path string) tea.Cmd {
	if why := a.cdBlocked(); why != "" {
		return a.warn(why)
	}
	a.cdSeq++
	seq := a.cdSeq
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
		defer cancel()
		fail := func(text string) tea.Msg { return repoOpenFailed{seq: seq, text: text + ": " + path} }
		info, err := os.Stat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return fail("No such directory")
		case err != nil:
			return repoOpenFailed{seq: seq, text: "Cannot open " + path + ": " + firstLine(err)}
		case !info.IsDir():
			return fail("Not a directory")
		}
		repo, err := git.Open(ctx, path)
		switch {
		case errors.Is(err, git.ErrNotRepository):
			return fail("Not a git repository")
		case err != nil:
			return repoOpenFailed{seq: seq, text: "Cannot open " + path + ": " + firstLine(err)}
		}
		return repoOpened{seq: seq, repo: repo}
	}
}

// cdBlocked returns the reason why the repository cannot change now, or an empty text.
func (a *Model) cdBlocked() string {
	if why := a.cdBusy(); why != "" {
		return why
	}
	if a.input != nil {
		return "Close the dialog before :cd"
	}
	return ""
}

// cdBusy returns the reason why a running command blocks :cd, or an empty text.
func (a *Model) cdBusy() string {
	switch {
	case a.op != nil && a.op.stopping:
		return "A git command stops"
	case a.opBusy() || a.execBusy:
		return opBusyText
	case a.op != nil:
		return "A git command stops"
	}
	return ""
}

// resolvePath expands a leading ~/, makes the path absolute from the repository root and cleans it.
func (a *Model) resolvePath(p string) (string, error) {
	if isUserHome(p) {
		return "", errors.New("Cannot expand ~user")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home := a.getenv("HOME")
		if home == "" {
			return "", errors.New("HOME is not set")
		}
		p = filepath.Join(home, p[1:])
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.repo.Root(), p)
	}
	return filepath.Clean(p), nil
}

// switchRepo replaces the model with a new model of the repository. The old model stops all its work first.
func (a *Model) switchRepo(m repoOpened) (tea.Model, tea.Cmd) {
	if why := a.cdBusy(); why != "" {
		return a, a.warn(why)
	}
	if a.input != nil {
		return a, a.warn("Repository not changed: a dialog is open")
	}
	root := m.repo.Root()
	if root == a.repo.Root() {
		return a, a.info("Repository: " + root)
	}
	a.stopPoll()
	a.cancelLoads()
	a.Shutdown()
	n := New(Options{
		Dir:         root,
		Repo:        m.repo,
		Config:      a.cfg,
		Getenv:      a.getenv,
		Executable:  a.executable,
		ForgeRunner: a.forgeRunner,
	}).(*Model)
	n.carry(a)
	init := n.Init()
	n.holdTheme, n.holdProfile = false, false
	n.sync()
	return n, tea.Batch(init, n.info("Repository: "+root))
}

func (a *Model) cancelLoads() {
	for key, cancel := range a.cancels {
		cancel()
		delete(a.cancels, key)
	}
}

// carry copies the state of old that is not about its repository.
func (a *Model) carry(old *Model) {
	a.width, a.height = old.width, old.height
	a.dark, a.profile, a.bgSeen = old.dark, old.profile, old.bgSeen
	a.th = a.buildTheme()
	a.focused, a.treeHidden = old.focused, old.treeHidden
	a.history, a.gitHistory = old.history, old.gitHistory
	a.prevRoot = old.repo.Root()
	a.requestBG = old.requestBG
	if old.bgSeen {
		a.requestBG = nil
	}
	a.now, a.trace, a.after = old.now, old.trace, old.after
	a.remoteTags = old.remoteTags
	a.clip, a.native, a.quit, a.exec = old.clip, old.native, old.quit, old.exec
	a.dirLister, a.readDir = old.dirLister, old.readDir
	a.shell, a.rawStart, a.opSpawn, a.onPath = old.shell, old.rawStart, old.opSpawn, old.onPath
	a.tagReadSpawn, a.entryReadOff = old.tagReadSpawn, old.entryReadOff
	a.hlLines, a.hlTimeout, a.maxFileBytes = old.hlLines, old.hlTimeout, old.maxFileBytes
	a.inheritCounters(old)
}

// inheritCounters sets each guard counter above the one of old, so a result that old started never looks current.
func (a *Model) inheritCounters(old *Model) {
	a.pollGen = old.pollGen + 1
	a.stackGen = old.stackGen + 1
	a.screenID = old.screenID + 1
	a.rawSeq = old.rawSeq + 1
	a.copySeq = old.copySeq + 1
	a.cdSeq = old.cdSeq + 1
	a.msg.id = old.msg.id + 1
	a.opSeq = old.opSeq + 1
	a.userSeq = old.userSeq + 1
	a.keyCount = old.keyCount + 1
	a.rv.epoch = old.rv.epoch + 1
	a.rv.gen = old.rv.gen + 1
	a.rv.writes = old.rv.writes + 1
	base := max(old.rv.order.Load(), old.rv.applied) + 1
	a.rv.applied = base
	a.rv.order.Store(base)
	floor := old.seqFloor
	for _, s := range old.seqs {
		floor = max(floor, s)
	}
	a.seqFloor = floor + 1
}

func completeCd(a *Model, done []string) []string {
	partial := done[0]
	if partial == "~" {
		return []string{"~/"}
	}
	dirPart, elem := "", partial
	if i := strings.LastIndex(partial, "/"); i >= 0 {
		dirPart, elem = partial[:i+1], partial[i+1:]
	}
	dir := a.repo.Root()
	if dirPart != "" {
		var err error
		if dir, err = a.resolvePath(dirPart); err != nil {
			return nil
		}
	} else if isUserHome(partial) {
		return nil
	}
	var out []string
	for _, name := range a.subdirs(dir) {
		if strings.HasPrefix(name, elem) && (!strings.HasPrefix(name, ".") || strings.HasPrefix(elem, ".")) {
			out = append(out, dirPart+name+"/")
		}
	}
	return out
}

// subdirs returns the names of the directories in dir. A prompt reads each directory once, because the ghost text asks at each frame.
func (a *Model) subdirs(dir string) []string {
	if names, ok := a.cdCache[dir]; ok {
		return names
	}
	read := a.readDir
	if read == nil {
		read = overlay.ListDirs
	}
	var names []string
	if entries, err := read(dir); err == nil {
		for _, e := range entries {
			names = append(names, e.Name)
		}
	}
	if a.cdCache == nil {
		a.cdCache = map[string][]string{}
	}
	a.cdCache[dir] = names
	return names
}

// isUserHome reports whether p starts with ~user, a form that g9t does not expand.
func isUserHome(p string) bool {
	return strings.HasPrefix(p, "~") && p != "~" && !strings.HasPrefix(p, "~/")
}
