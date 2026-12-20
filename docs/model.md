# The model of g9t

- `base` is the side that a diff starts from. `compare` is the side with the changes. This is the sense of GitHub.
- A side is the working tree (`WORKTREE`), the index (`INDEX`), or a ref.
- A ref on the `base` side means the merge base of that ref and the `compare` side.
- In the legend, `working tree (feat/log)` and `index (feat/log)` show the side first and the current branch in brackets.
- The legend at the top shows `Base`, `Compare`, the view stack (`View`) and the current branch (`Branch`). `Branch` shows the branch name, `<short hash> (detached)` on a detached HEAD, `<branch> (rebase)` while a rebase runs, and the name of the branch to come in a repository with no commit. A pull request view still shows the local current branch.
- The legend shows the key hints in at most 5 columns: the interface keys (`:`, `!`, `<Tab>`, `?` for the keys view), the read actions, the search actions, the extra actions of the view, and the git actions that write. See [keys.md](keys.md). When the width is too small, the value of the context gives way down to 10 cells, then the legend drops the columns from the right. The diff view with body focus shows its 5 columns from 101 cells in the unstaged view, 103 cells in the staged view, and with the cursor on a comment card 96 cells in the unstaged view and 98 cells in the staged view. `<Tab>` shows only when the file tree can take the focus.
- A bar with a border shows below the legend. It shows the keys that open an input, or the active filter or search. `:` and `/` type in this bar. On a terminal under 16 rows, the bar hides until an input opens.
- `<CR>` on a row pushes a view on the view stack. `<Esc>` pops it.
- A TUI command starts again: it clears the view stack and shows its view.
- Two panes show: the body and the file tree. One pane has focus. `<Tab>` moves the focus. `t` hides the file tree.
- In a table, the file tree previews the files of the row under the cursor. The remotes table has no file tree and no preview.
- `b` marks a row as `base`. Then `<CR>` on a second row opens the diff from the mark to that row. This works also on `Unstaged changes` and `Staged changes`: the mark goes away after the view opens.
- In `:branches`, `<CR>` on a branch shows the changes in that branch. If you are on `main`, `<CR>` on `feature` shows the changes in `feature`, as a pull request from `feature` to `main`. The legend shows `Base: main` and `Compare: feature`.
- In `:branches`, `<CR>` on the current branch shows the working tree against `HEAD`. With a mark, the row is the branch and not the working tree. Use `Unstaged changes` to see the working tree against the mark.
- A branch at the same commit as the current branch gives the warning `<name> and main are at the same commit`. A branch that is behind the current branch opens a view with no file.
- In `:tags`, `<CR>` on a tag shows the working tree against the tag.
