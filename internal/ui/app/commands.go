package app

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/theme"
)

var themeModes = []string{"auto", "dark", "light"}

type command struct {
	name  string
	usage string
	note  string
	// desc marks a command that opens a view. It is the text of the row in the views table.
	desc string
	// tool is the program that the view needs. The views table shows the row only when the program is on PATH.
	tool string
	// raw marks a command that takes the text after its name as one argument, with the spaces kept.
	raw      bool
	minArgs  int
	maxArgs  int
	run      func(a *Model, args []string) tea.Cmd
	complete func(a *Model, done []string) []string
}

func commandTable() []command {
	return []command{
		{name: "diff", usage: "diff [<base> [<compare>]]", desc: "Compare two sides, such as two refs. With no side, it opens the changes view.", maxArgs: 2, run: cmdDiff, complete: completeDiff},
		{name: "branches", usage: "branches", desc: "The branches of the repository.", run: cmdTable("branches")},
		{name: "tags", usage: "tags", desc: "The tags of the repository.", run: cmdTable("tags")},
		{name: "commits", usage: "commits [<ref>]", desc: "The commits of the current branch, or of a ref.", maxArgs: 1, run: cmdTable("commits"), complete: completeRefs},
		{name: "changes", usage: "changes", desc: "The staged and the unstaged changes of the working tree.", run: cmdChanges},
		{name: "stash", usage: "stash", desc: "The stash entries of the repository.", run: cmdTable("stash")},
		{name: "pr", usage: "pr", desc: "The open pull requests of the GitHub repository (gh).", tool: "gh", run: cmdPR(forge.GitHub)},
		{name: "mr", usage: "mr", desc: "The open merge requests of the GitLab project (glab).", tool: "glab", run: cmdPR(forge.GitLab)},
		{name: "review", usage: "review [clear [all]]", desc: "The comments of your review.", maxArgs: 2, run: cmdReview, complete: completeReview},
		{name: "remotes", usage: "remotes", desc: "The remotes of the repository.", run: func(a *Model, _ []string) tea.Cmd { return a.reset(newRemotesScreen(a)) }},
		{name: "theme", usage: "theme [<name>] [<mode>]", note: "With no word, :theme opens the picker of the themes.", maxArgs: 2, run: cmdTheme, complete: completeTheme},
		{name: "cd", usage: "cd [<path>|-]", note: "A path can have spaces. :cd with no path opens a directory picker. :cd - goes back to the previous repository.", raw: true, maxArgs: 1, run: cmdCd, complete: completeCd},
		{name: "keys", usage: "keys", desc: "The keys and the commands of g9t.", run: func(a *Model, _ []string) tea.Cmd { return a.pushKeys(false) }},
		{name: "views", usage: "views", note: "Open the table of the views.", run: func(a *Model, _ []string) tea.Cmd { return a.pushViews() }},
		{name: "q", usage: "q", note: "Quit g9t.", run: func(a *Model, _ []string) tea.Cmd { return a.quitCommand() }},
	}
}

func cmdTable(kind string) func(a *Model, args []string) tea.Cmd {
	return func(a *Model, args []string) tea.Cmd { return a.openTable(kind, args) }
}

func cmdPR(kind forge.Kind) func(a *Model, args []string) tea.Cmd {
	return func(a *Model, _ []string) tea.Cmd { return a.reset(newPRScreen(a, kind)) }
}

func cmdReview(a *Model, args []string) tea.Cmd {
	switch {
	case len(args) == 0,
		len(args) == 1 && args[0] == "clear",
		len(args) == 2 && args[0] == "clear" && args[1] == "all":
		return a.openReview(args)
	}
	return a.warn("Usage: :review [clear [all]]")
}

func themeState(a *Model) string {
	variant := "light"
	if a.isDark() {
		variant = "dark"
	}
	if a.autoTheme() {
		variant += " (auto)"
	}
	return "Theme: " + a.cfg.Theme.Name + ", " + variant
}

func cmdTheme(a *Model, args []string) tea.Cmd {
	var name, mode string
	for _, w := range args {
		switch {
		case slices.Contains(theme.Names, w):
			if name != "" {
				return a.warn("Usage: :theme [<name>] [<mode>]")
			}
			name = w
		case slices.Contains(themeModes, w):
			if mode != "" {
				return a.warn("Usage: :theme [<name>] [<mode>]")
			}
			mode = w
		default:
			return a.warn("Unknown theme: " + w + ". Use " + strings.Join(theme.Names, " or ") + ", and auto, dark or light.")
		}
	}
	if len(args) == 0 && a.openThemePicker() {
		return nil
	}
	if len(args) == 0 {
		return a.info(themeState(a))
	}
	return tea.Batch(a.applyTheme(name, mode), a.info(themeState(a)))
}

// applyTheme sets the name and the mode of the session, and builds the theme. An empty word keeps the present value.
// The mode auto with no answer of the terminal keeps the present variant and asks the terminal.
func (a *Model) applyTheme(name, mode string) tea.Cmd {
	var ask tea.Cmd
	if name != "" {
		a.cfg.Theme.Name = name
	}
	if mode != "" {
		was := a.isDark()
		a.cfg.Theme.Mode = mode
		if mode == "auto" && !a.bgSeen {
			a.dark = was
			ask = a.requestBG
		}
	}
	a.setTheme(a.buildTheme())
	return ask
}

func cmdChanges(a *Model, _ []string) tea.Cmd {
	return a.showDiff(changesPair(), "", "", modeReset)
}

func cmdDiff(a *Model, args []string) tea.Cmd {
	if len(args) == 0 {
		return cmdChanges(a, nil)
	}
	pair := git.Pair{Kind: git.PairSides, Base: parseSide(args[0]), Compare: git.Worktree()}
	if len(args) == 2 {
		pair.Compare = parseSide(args[1])
	}
	return a.showDiff(pair, "", "", modeReset)
}

func parseSide(name string) git.Side {
	switch name {
	case "WORKTREE":
		return git.Worktree()
	case "INDEX":
		return git.Index()
	}
	return git.Ref(name)
}

func completeRefs(a *Model, _ []string) []string { return a.refNames }

func completeDiff(a *Model, _ []string) []string {
	out := append([]string{}, a.refNames...)
	return append(out, "HEAD", "WORKTREE", "INDEX")
}

func completeTheme(_ *Model, done []string) []string {
	out := slices.Clone(theme.Names)
	for _, w := range done {
		if slices.Contains(theme.Names, w) {
			out = nil
		}
	}
	for _, w := range done {
		if slices.Contains(themeModes, w) {
			return out
		}
	}
	return append(out, themeModes...)
}

func completeReview(_ *Model, done []string) []string {
	switch {
	case len(done) == 0:
		return []string{"clear"}
	case len(done) == 1 && done[0] == "clear":
		return []string{"all"}
	}
	return nil
}

func (a *Model) runCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	for _, c := range commandTable() {
		if c.name != fields[0] {
			continue
		}
		args := fields[1:]
		if c.raw {
			args = nil
			if rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), c.name)); rest != "" {
				args = []string{rest}
			}
		}
		if len(args) < c.minArgs || len(args) > c.maxArgs {
			return a.warn("Usage: :" + c.usage)
		}
		return c.run(a, args)
	}
	return a.warn("Unknown TUI command: " + fields[0])
}

// complete returns the ghost text for the text of the prompt.
func (a *Model) complete(line string) string {
	trimmed := strings.TrimLeft(line, " \t")
	if trimmed == "" {
		return ""
	}
	name, rest, hasArgs := trimmed, "", false
	if i := strings.IndexAny(trimmed, " \t"); i >= 0 {
		name, rest, hasArgs = trimmed[:i], trimmed[i+1:], true
	}
	table := commandTable()
	if !hasArgs {
		for _, c := range table {
			if strings.HasPrefix(c.name, name) {
				return strings.TrimPrefix(c.name, name)
			}
		}
		return ""
	}
	for _, c := range table {
		if c.name != name || c.complete == nil {
			continue
		}
		rest = strings.TrimLeft(rest, " \t")
		done, prefix := []string{rest}, rest
		if !c.raw {
			args := strings.Fields(rest)
			n := len(args)
			prefix = ""
			if !strings.HasSuffix(rest, " ") && n > 0 {
				n--
				prefix = args[n]
			}
			if n >= c.maxArgs {
				return ""
			}
			done = args[:n]
		}
		for _, cand := range c.complete(a, done) {
			if strings.HasPrefix(cand, prefix) {
				return strings.TrimPrefix(cand, prefix)
			}
		}
	}
	return ""
}

func (a *Model) loadRefNames() tea.Cmd {
	return load(a, keyRefNames, func(ctx context.Context) ([]string, error) {
		return a.repo.RefNames(ctx)
	})
}
