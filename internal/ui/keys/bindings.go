package keys

type Context string

const (
	Global        Context = "global"
	Motion        Context = "motion"
	PushKeys      Context = "push"
	Table         Context = "table"
	TableBranches Context = "table-branches"
	TableTags     Context = "table-tags"
	TableCommits  Context = "table-commits"
	TableStash    Context = "table-stash"
	TableReview   Context = "table-review"
	TablePR       Context = "table-pr"
	TableRemotes  Context = "table-remotes"
	Tree          Context = "tree"
	TreeDiff      Context = "tree-diff"
	DiffBody      Context = "diff-body"
	Card          Context = "card"
	TextView      Context = "text-view"
)

// Binding is one action with its keys. A sequence such as "gg" is one entry in Keys.
type Binding struct {
	Keys   []string
	Action Action
	Hint   string
	Goal   int
}

func b(action Action, hint string, goal int, keys ...string) Binding {
	return Binding{Keys: keys, Action: action, Hint: hint, Goal: goal}
}

func bindingsOf(c Context) []Binding {
	switch c {
	case Global:
		return []Binding{
			b(TUICommand, "prompt", 1, ":"),
			b(GitCommand, "git", 1, "!"),
			b(ShowKeys, "keys", 1, "?"),
			b(Views, "views", 1, "<C-a>"),
			b(Back, "back", 1, "<Esc>"),
			b(SwitchPane, "switch pane", 1, "<Tab>"),
			b(ToggleTree, "toggle tree", 1, "t"),
			b(Refresh, "refresh", 1, "<C-l>"),
			b(Quit, "quit", 1, "<C-c>"),
			b(Yank, "yank", 1, "y"),
			b(Select, "select", 1, "V"),
			b(ShowUnstaged, "show the unstaged changes", 1, "1"),
			b(ShowStaged, "show the staged changes", 1, "2"),
			b(Commit, "commit", 1, "C"),
			b(Fetch, "fetch", 1, "f"),
		}
	case PushKeys:
		return []Binding{
			b(Push, "push", 1, "P"),
			b(ForcePush, "force push", 1, "<C-p>"),
		}
	case Motion:
		return []Binding{
			b(Down, "down", 1, "j", "<Down>"),
			b(Up, "up", 1, "k", "<Up>"),
			b(Top, "first", 1, "gg", "<Home>"),
			b(Bottom, "last", 1, "G", "<End>"),
			b(HalfPageDown, "half page down", 1, "<C-d>"),
			b(HalfPageUp, "half page up", 1, "<C-u>"),
			b(PageDown, "page down", 1, "<C-f>", "<PageDown>"),
			b(PageUp, "page up", 1, "<C-b>", "<PageUp>"),
		}
	case Table:
		return []Binding{
			b(Filter, "filter", 1, "/"),
			b(Open, "open", 1, "<CR>", "l"),
			b(ScrollLeft, "move left", 1, "<Left>", "H"),
			b(ScrollRight, "move right", 1, "<Right>", "L"),
			b(ScrollStart, "move to the start", 1, "0"),
		}
	case TableBranches:
		return []Binding{
			b(MarkBase, "mark base", 1, "b"),
			b(ShowCommits, "commits", 1, "c"),
			b(Pull, "pull", 1, "p"),
			b(SwitchBranch, "switch", 1, "s"),
			b(RebaseBranch, "rebase", 1, "<C-r>"),
			b(DeleteBranch, "delete", 1, "<C-x>"),
		}
	case TableTags:
		return []Binding{
			b(MarkBase, "mark base", 1, "b"),
			b(ShowCommits, "commits", 1, "c"),
			b(ShowMessage, "message", 1, "s"),
			b(AddTag, "add", 1, "a"),
			b(DeleteTag, "delete", 1, "<C-x>"),
		}
	case TableCommits:
		return []Binding{
			b(MarkBase, "mark base", 1, "b"),
			b(ShowMessage, "message", 1, "s"),
			b(Reword, "reword", 1, "r"),
			b(ResetAuthors, "reset authors", 1, "R"),
			b(RebaseInteractive, "rebase -i", 1, "<C-r>"),
			b(ResetMixed, "reset --mixed", 1, "<C-x>"),
		}
	case TableStash:
		return []Binding{
			b(MarkBase, "mark base", 1, "b"),
			b(DropStash, "drop", 1, "<C-x>"),
		}
	case TableReview:
		return []Binding{
			b(EditComment, "edit", 1, "e"),
			b(ResolveComment, "resolve", 1, "r"),
			b(DeleteComment, "delete", 1, "<C-x>"),
			b(Submit, "submit", 1, "<C-s>"),
			b(ShowMessage, "show thread", 1, "s"),
		}
	case TablePR:
		return []Binding{
			b(ShowCommits, "commits", 1, "c"),
			b(ShowMessage, "description", 1, "s"),
		}
	case TableRemotes:
		return []Binding{
			b(Fetch, "fetch", 1, "f"),
			b(AddRemote, "add", 1, "a"),
			b(RemoveRemote, "remove", 1, "<C-x>"),
		}
	case Tree:
		return []Binding{
			b(Filter, "filter the file tree", 1, "/"),
			b(Open, "open", 1, "<CR>", "l", "o"),
			b(CollapseOrParent, "close or parent", 1, "h"),
			b(ToggleDirectory, "toggle directory", 1, "za"),
		}
	case TreeDiff:
		return []Binding{
			b(NextFile, "next file", 1, "J"),
			b(PreviousFile, "previous file", 1, "K"),
			b(Stage, "stage", 1, "s"),
			b(Unstage, "unstage", 1, "u"),
			b(Discard, "discard", 1, "<C-x>"),
			b(Submit, "submit", 1, "<C-s>"),
		}
	case DiffBody:
		return []Binding{
			b(NextHunk, "next hunk", 1, "J"),
			b(PreviousHunk, "previous hunk", 1, "K"),
			b(Search, "search in the diff", 1, "/"),
			b(NextMatch, "next match", 1, "n"),
			b(PreviousMatch, "previous match", 1, "N"),
			b(ToggleContext, "toggle context", 1, "z"),
			b(ToggleWrap, "wrap or cut long lines", 1, "w"),
			b(Comment, "comment", 1, "c"),
			b(NextComment, "next comment", 1, "]"),
			b(PreviousComment, "previous comment", 1, "["),
			b(Submit, "submit", 1, "<C-s>"),
			b(Stage, "stage", 1, "s"),
			b(Unstage, "unstage", 1, "u"),
			b(StageBack, "stage, previous hunk", 1, "S"),
			b(UnstageBack, "unstage, previous hunk", 1, "U"),
			b(Discard, "discard", 1, "<C-x>"),
			b(ScrollLeft, "move left", 1, "<Left>", "H"),
			b(ScrollRight, "move right", 1, "<Right>", "L"),
			b(ScrollStart, "move to the start", 1, "0"),
		}
	case Card:
		return []Binding{
			b(EditComment, "edit", 1, "e"),
			b(ResolveComment, "resolve", 1, "r"),
			b(DeleteComment, "delete", 1, "<C-x>"),
		}
	case TextView:
		return []Binding{
			b(Search, "search", 1, "/"),
			b(NextMatch, "next match", 1, "n"),
			b(PreviousMatch, "previous match", 1, "N"),
			b(ToggleWrap, "wrap or cut long lines", 1, "w"),
			b(ScrollLeft, "move left", 1, "<Left>", "H"),
			b(ScrollRight, "move right", 1, "<Right>", "L"),
			b(ScrollStart, "move to the start", 1, "0"),
		}
	}
	return nil
}

// Bindings returns every binding of c for all goals, in the order of docs/keys.md.
func Bindings(c Context) []Binding {
	src := bindingsOf(c)
	out := make([]Binding, len(src))
	for i, x := range src {
		x.Keys = append([]string(nil), x.Keys...)
		out[i] = x
	}
	return out
}
