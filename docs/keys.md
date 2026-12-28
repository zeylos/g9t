# Keys of g9t

The keys view of the program is the source of truth. Press `?` in a view to see its keys, or type `:keys`.
This page describes each view in more detail.
The headings of this page name each part of a view: diff body, comment card, file tree, table, text view.
Each view also has the global keys, the motion keys, and the keys of the input states. See the end of this page.

## Keys view

The keys view is a table of all keys, all TUI commands and the variables of the git prompt. It lists the keys of all views, not only of the view below it. It uses the full width of the body, also over a diff view.

| Column | Content |
|---|---|
| `KEY` | The keys of the binding, separated by `, `. For a command: its usage, for example `:diff [<base> [<compare>]]`. For a variable of the git prompt: `$NAME`. For the mouse: the event. |
| `ACTION` | The hint of the binding, for example `next hunk`. For a command: its note or its description. For a variable: its present value, or `(no value)`. |
| `WHERE` | The place of the row. |

The values of `WHERE`:

- The command of a view with the colon: `:diff`, `:changes`, `:branches`, `:tags`, `:commits`, `:stash`, `:pr`, `:mr`, `:review`, `:remotes`, `:views`, `:keys`. A diff that you open from a table row is a `:diff` view. The changes view has its own place, `:changes`. The yank menu and the submit menu of a view also use the command of the view. Their `ACTION` starts with `yank menu:` or `submit menu:`. A menu row of the second part and of the later parts of the view ends with the name of the part, for example `(file tree)`.
- `global` and `motion`: the keys that work in each view.
- `text-view`: the message view, the output view and the other text views.
- `prompt`, `filter input`, `text box`, `confirmation`, `theme picker`, `remote picker`, `directory picker`, `git output`: the keys of the input states.
- `mouse`, `command` and `git prompt`: the mouse events, the TUI commands, and `!`, `!!` with the variables.

The row order with no filter: global keys, motion keys, each view in the order of the views table (then `:views` and `:keys`), the text view, the input states, the mouse, the commands, the variables. Two rows with the same text in the three columns show as one row. For example, `s`, `stage`, `:changes` is one row for the file tree and the diff body. A row that differs in one column stays, for example `J`, `next hunk`, `:diff` and `J`, `next file`, `:diff`.

`?` opens the keys view with the filter set to the `WHERE` text of the view below: `:changes` over the changes view, `:diff` over each other diff view, `:commits` over the commit table, `text-view` over a message view or an output view. `:keys` opens the view with no filter. Both push the view on the stack. `<Esc>` goes back. If the keys view is on top, `?` and `:keys` do nothing. Over a view of a pull request or a merge request, the keys view shows no `P` and no `<C-p>` row for that place.

The filter is the normal filter of a table (see "Filter of a table"). It shows in the legend. `/` opens the filter input with the present filter text. The first `<Esc>` removes the filter and shows all rows. The second `<Esc>` closes the view. The cursor starts on the first row that shows.

Keys in the keys view: the motion keys, `/`, `<Esc>`, `:`, `!` and the other global keys. `<CR>` does nothing. `y` shows `Nothing to yank here`, because the view has no yank menu. `?` does nothing. `!` uses the variables of the nearest view below. The legend shows `/` only.

The rows of the variables show the values at the moment the view opens.

The section `:changes` lists the keys of the changes view, with one more line, `Marks`: `● staged  ○ unstaged  ◐ staged, then changed`. The section `:diff` lists the keys of each other diff view. It has no `s`, `u`, `S`, `U` and `<C-x>` row, because these keys work only in the changes view.

## Filter of a table

`/` in a table opens the filter input. The filter has words, separated by spaces. A row shows when each word is in some cell of the row. The words can be in different cells. A word with an upper case letter must match the case. Other words ignore the case. For example, the filter `:diff yank` in the keys view shows the rows with `:diff` in one cell and `yank` in a cell. A filter with only spaces is no filter.

## Legend

The legend shows the keys of the current view in at most 5 columns of 4 rows. The keys view lists each key.

| Column | Content |
|---|---|
| 1 | Interface: `<:>` prompt, `<!>` git, `<Tab>` pane, `<?>` keys. `<Tab>` shows only when the file tree can take the focus (the view has its own file tree, the tree shows and the terminal has 60 columns or more; the keys view over a diff shows no `<Tab>`). Else its row (row 3) is empty and `<?>` keeps row 4. |
| 2 | Read actions: open, move between hunks or files, fold (`z`, toggle context), show, commits, mark base, yank, and `t` in the review table. |
| 3 | Search actions: filter or search, next and previous match, `t` (toggle tree). |
| 4 | The extra actions of the view: comment, next and previous comment, reword, submit, or the actions of a comment card. In the commit table it holds `r` (`reword`), `R` (`reset authors`), `<C-r>` (`rebase -i`) and `<C-x>` (`reset --mixed`) in rows 1 to 4. In the branch table it holds `p` (`pull`), `s` (`switch`), `<C-r>` (`rebase`) and `<C-x>` (`delete`) in rows 1 to 4. In the tag table it holds `a` (`add`) in row 1, `P` (`push`) in row 2 and `<C-x>` (`delete`) in row 4. In the stash table it holds `<C-x>` (`drop`) in row 4. In the remotes table it holds `f` (`fetch`) in row 1, `a` (`add`) in row 2 and `<C-x>` (`remove`) in row 4. |
| 5 | The git write actions of the view: commit, push, fetch, and stage or unstage where they work. This is column 5 in the diff view and column 4 in the branch table, the commit table, the tag table, the stash table and the remotes table. |

| View | Column 2 | Column 3 | Column 4 | Column 5 |
|---|---|---|---|---|
| Diff body, changes view | `J` `K` `z` `y` | `/` `n` `N` `t` | `c` `]` `[` `<C-s>` | `C` `P` `s` `u` |
| Diff body, `:diff HEAD INDEX` | `J` `K` `z` `y` | `/` `n` `N` `t` | `c` `]` `[` `<C-s>` | `C` `P` `f` |
| Diff body, a different local diff view | `J` `K` `z` `y` | `/` `n` `N` `t` | `c` `]` `[` `<C-s>` | empty, `P`, `f` |
| Diff body, a diff view of a pull request or a merge request | `J` `K` `z` `y` | `/` `n` `N` `t` | `c` `]` `[` `<C-s>` | empty, empty, `f` |
| Diff body, cursor on a comment card, changes view | `J` `K` `z` `y` | `/` `n` `N` `t` | `e` `r` `<C-x>` `<C-s>` | `C` `P` |
| Diff body, cursor on a comment card, `:diff HEAD INDEX` | `J` `K` `z` `y` | `/` `n` `N` `t` | `e` `r` `<C-x>` `<C-s>` | `C` `P` `f` |
| Diff body, cursor on a comment card, a different local diff view | `J` `K` `z` `y` | `/` `n` `N` `t` | `e` `r` `<C-x>` `<C-s>` | empty, `P`, `f` |
| Diff body, cursor on a comment card, a diff view of a pull request or a merge request | `J` `K` `z` `y` | `/` `n` `N` `t` | `e` `r` `<C-x>` `<C-s>` | empty, empty, `f` |
| Diff, file tree, changes view | `<CR>` `J` `K` `y` | `/` (row 1), `t` (row 4) | `<C-s>` (row 4) | `C` `P` `s` `u` |
| Diff, file tree, `:diff HEAD INDEX` | `<CR>` `J` `K` `y` | `/` (row 1), `t` (row 4) | `<C-s>` (row 4) | `C` `P` `f` |
| Diff, file tree, a different local diff view | `<CR>` `J` `K` `y` | `/` (row 1), `t` (row 4) | `<C-s>` (row 4) | empty, `P`, `f` |
| Diff, file tree, a diff view of a pull request or a merge request | `<CR>` `J` `K` `y` | `/` (row 1), `t` (row 4) | `<C-s>` (row 4) | empty, empty, `f` |
| Branch table | `<CR>` `c` `b` `y` | `/` `t` | `p` `s` `<C-r>` `<C-x>` | none |
| Commit table | `<CR>` `s` `b` `y` | `/` `t` | `r` `R` `<C-r>` `<C-x>` | none |
| Tag table | `<CR>` `s` `b` `y` | `/` `t` | `a` (row 1), `P` (row 2), `<C-x>` (row 4) | none |
| Stash table | `<CR>`, empty, `b`, `y` | `/` `t` | `<C-x>` (row 4) | none |
| Remotes table | `<CR>` (row 1), `y` (row 4) | `/` | `f` (row 1), `a` (row 2), `<C-x>` (row 4) | none |
| Review table | `<CR>` `s` `y` `t` | `/` | `e` `r` `<C-s>` `<C-x>` | none |
| Pull request table | `<CR>` `c` `s` `y` | `/` | none | none |
| Views table | `<CR>` | `/` | none | none |
| Keys view | `/` | none | none | none |
| Text view | `y` (row 4) | `/` `n` `N` | none | none |

`s` shows as `show` in the commit table, the tag table and the review table. `<C-x>` shows as `reset --mixed` in the commit table, as `delete` in the branch table and the tag table, as `drop` in the stash table, and as `remove` in the remotes table. `a` shows as `add` in the remotes table and in the tag table. `p`, `s`, `<C-r>` and `<C-x>` show only when the table body has the focus. In the tag table, `P` shows only when the table body has the focus. The legend shows no `<C-p>`, as for the branch table. In the commit table, `r`, `R`, `<C-r>` and `<C-x>` show only when the table body has the focus. When the file tree has the focus, these hints go away and the keys do nothing. `f` shows as `fetch` in the remotes table. The remotes table has no `t` hint, because it has no file tree. The legend uses short texts: `pane`, `tree`, `context`, `prev hunk`, `prev file`, `prev match`, `prev comment`, `filter`, `search`. The keys view keeps the full texts. For example, `/` is `filter the file tree` in the file tree of a diff and `search in the diff` in the diff body, and the legend shows `filter` and `search`.

A key keeps its row when the focus moves to the file tree, except `J` and `K` in the diff view: they move one row down, under `<CR>`. The keys `/`, `t`, `<C-s>`, `y`, `C`, `P`, `f`, `s` and `u` keep their row. A row stays empty when its key does not work in the tree: with the tree in focus, a table shows `<CR>` on row 1 and `y` on row 4, and the review table shows `<CR>`, an empty row, `y` and `t`. A column with no key does not draw. An empty column takes no width, and the next column draws in its place. No view has an empty column before a column with hints.

When the width is too small, the value of the context block gives way first, down to 10 cells. Then the legend drops the columns from the right. With the body in focus, the changes view draws its 5 columns from 102 cells. `:diff HEAD INDEX` draws its 5 columns from 101 cells. The changes view needs more width because column 5 holds `<s> stage` and `<u> unstage`. A menu replaces the hints while it is open.

## Diff view

The body has focus.

| Key | Action name | Action |
|---|---|---|
| `J` | `next-hunk` | Next hunk |
| `K` | `previous-hunk` | Previous hunk |
| `/` | `search` | Search in the diff |
| `n` | `next-match` | Next match |
| `N` | `previous-match` | Previous match |
| `z` | `toggle-context` | Toggle between the full file and the hunks |
| `w` | `toggle-wrap` | Wrap the long lines, or cut them with `…` |
| `c` | `comment` | Write a comment |
| `]` | `next-comment` | Next comment card or thread card, in the next file with a comment when the file has no more |
| `[` | `previous-comment` | Previous comment card or thread card, in the previous file with a comment when the file has no more |
| `<C-s>` | `submit` | Open the submit menu |
| `s` | `stage` | Changes view only. Stage the `○` and `◐` rows of the hunk under the cursor, or of the selected lines. Then the cursor goes to the next hunk with a `○` or `◐` row. For a `V` selection, see below |
| `u` | `unstage` | Changes view only. Unstage the `●` and `◐` rows of the hunk under the cursor, or of the selected lines. Then the cursor goes to the next hunk with a `●` or `◐` row. For a `V` selection, see below |
| `S` | `stage-back` | Changes view only. Stage as `s` does. Then the cursor goes to the previous hunk with a `○` or `◐` row |
| `U` | `unstage-back` | Changes view only. Unstage as `u` does. Then the cursor goes to the previous hunk with a `●` or `◐` row |
| `<C-x>` | `discard` | Changes view only. Discard the `○` and `◐` rows of the hunk under the cursor, or of the selected lines, after a confirmation. The `●` rows stay, unless the range has `●` rows only: then `<C-x>` discards them from the index and the working tree |
| `<Left>`, `H` | `scroll-left` | Move the body 8 cells to the left (wrap off only) |
| `<Right>`, `L` | `scroll-right` | Move the body 8 cells to the right (wrap off only) |
| `0` | `scroll-start` | Move the body back to the start (wrap off only) |

The changes view shows one merged diff for each file: `HEAD` against the working tree. A mark in front of the sign of each changed row shows its state. `●` is staged. `○` is unstaged. `◐` is staged, then changed in the working tree: the line is in the index only. A hunk can hold rows of the three states. The gutter shows the line numbers of `HEAD` on the left and of the working tree on the right.

`s` stages each `○` and `◐` row of the hunk under the cursor. `u` unstages each `●` and `◐` row. `<C-x>` discards each `○` and `◐` row. The `●` rows stay. With a `V` selection, each key acts on the rows of the selection with the same rule. The hunk stays on the screen and its marks change. When the hunk or the selection has no row for the key, a warning shows and nothing changes. The warning is `Nothing to stage in this hunk`, `Nothing to stage in the selection`, or the same text with `unstage` or `discard`. A range with no changed row shows the same warning.

`<C-x>` on a range that has `●` rows only (level 2) asks `Discard staged lines?`. After the confirmation, the rows of the range equal `HEAD` in the index and in the working tree: a staged added line leaves both, and a staged removed line comes back in both. g9t writes the working tree first, then the index. An unstaged change next to the rows is not a problem: it stays as it is. The message `The working tree changed, but the index did not: …` shows when the index write fails. It also shows when git writes the file in another form than g9t expected. In both cases the lines stay in the index. g9t writes nothing when the file changed after you saw it, when the index is locked, or when the file would come back with a special mode (a link, for example). A link needs its whole staged change. Else the message is `No restore of a file with a special mode.`. g9t refuses the discard when git would change lines outside the range (line-end conversion, filters, `ident`), or when the file is not in the working tree. For a link, the range must hold each staged row of the file, and the file must have no other changed row. The warnings are `No patch for these lines: git changes the line ends or the content of this file when it writes it` and `No patch for these lines: the file is not in the working tree`. A file with the mode 100755 comes back with that mode. This level works on the rows of a hunk or of a selection. On a complete file (a binary file, or a file in the tree), `<C-x>` shows `Nothing to discard in this file`.

The messages count the lines that changed: `Staged hunk (5 lines)`, `Staged 2 lines`, `Unstaged hunk (5 lines)`, `Unstaged 2 lines`, `Discarded hunk (5 lines)` and `Discarded 2 lines`.

Cursor after `s`: it goes to the next hunk that has a `○` or `◐` row, in this file and then in the next files. Cursor after `u`: it goes to the next hunk that has a `●` or `◐` row. `S` and `U` do the same backward. The search does not wrap. With a `V` selection, the cursor goes first to the first useful row after the selection in the same hunk. For `S` and `U`, it goes to the last useful row before the selection. Then the rule above applies. When no useful hunk remains in the direction, the cursor goes to the nearest useful row on the other side of the selection in the same hunk. When the hunk has no useful row, the cursor stays. After `<C-x>`, the cursor keeps its place. `J` and `K` go through each hunk, whatever its state. `S` and `U` work only in the diff body. In the file tree they do nothing.

`s`, `S`, `u`, `U` and `<C-x>` work only in the changes view. In each other diff view, they show a warning: `Stage works in the changes view (:diff)`, `Unstage works in the changes view (:diff)` or `Discard works in the changes view (:diff)`. `S` shows the text of `s`, and `U` shows the text of `u`. On a comment card, `s`, `S`, `u` and `U` show `Not available on a comment card`. `:diff HEAD INDEX` and `:diff INDEX WORKTREE` are ordinary read only pairs: they have no stage key. `:diff HEAD` and `:diff HEAD WORKTREE` open a read only diff. The stage keys work in the changes view only.

A body with no lines (a binary file, a rename, a mode change) acts on the whole file. `s` stages it and `u` unstages it. Its message ends with `(staged)`, `(unstaged)` or `(partly staged)`. A file with a merge conflict accepts `s` on the complete file only. `u` refuses. An untracked file shows each row as `○ +`. The hunk under the cursor is the hunk whose changed lines or three context lines hold the cursor line. This is true in the full file view and in the hunk view.

When the lines have no patch (a large new file), `g9t` shows `No patch for these lines: <cause>`. When the file changed after you saw it, `g9t` shows `The file changed. Try again.`

Cursor on a comment card:

| Key | Action name | Action |
|---|---|---|
| `e` | `edit-comment` | Edit |
| `r` | `resolve-comment` | Resolve |
| `<C-x>` | `delete-comment` | Delete |

Cursor on a thread card (a thread of the forge, in a pull request diff). A thread is read only:

| Key | Action |
|---|---|
| `e`, `r`, `<C-x>` | Show the warning `This thread is on the forge. g9t does not change it.` |
| `c` | Write a new draft comment on the lines of the thread. There is no reply. |
| `yt`, `yf` | Copy the thread with the author of each comment, copy the file path |
| `]`, `[` | Thread cards are in the jump order, with the comment cards |

File tree of the diff view:

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter the file tree |
| `<CR>`, `l`, `o` | `open` | Open |
| `h` | `collapse-or-parent` | Close or parent |
| `za` | `toggle-directory` | Toggle directory |
| `J` | `next-file` | Next file |
| `K` | `previous-file` | Previous file |
| `<C-s>` | `submit` | Open the submit menu |
| `s` | `stage` | Changes view only. Stage the complete file or directory |
| `u` | `unstage` | Changes view only. Unstage the complete file or directory |
| `<C-x>` | `discard` | Changes view only. Discard the unstaged changes of the file or the directory, after a confirmation |

The keys act on the rows that `V` selects. A directory acts on the files that the view lists under it. A discard of a directory also deletes the untracked files in it. `s` on a file with nothing unstaged shows `Nothing to stage in this file`. `u` on a file with nothing staged shows `Nothing to unstage in this file`. In the file tree of a table, the keys show a warning.

The title of the file tree in the changes view is `Changes`. Each file shows once, in this order: the name, the status letter and a mark, for example `log.go M ◐`. The status is the status between `HEAD` and the working tree. `●` means that each change of the file is staged, `○` that no change is staged, and `◐` that the change is partly staged. The name, the letter and the mark have the colour of the letter. The top box shows `Base: HEAD` and `Compare: working tree (<branch>)`. A repository with no change shows `Working tree is clean`.

Yank menu (`y`) of each focus:

- Diff body: `yy` text, `yr` reference, `yp` patch, `yf` file path.
- Comment card: `yt` comment as prompt, `yf` file path.
- Thread card: `yt` thread as text, `yf` file path.
- File tree: `yy` path, `yf` file path, `yp` patch.
- In a pull request view with a sent review that has a URL, each of these menus has `yu`: the URL of the last sent review of this pull request. The URL stays for the session.

Submit menu (`<C-s>`): `<C-s>a` copy the draft comments for an agent. In a pull request view: `<C-s>c` send as a comment, `<C-s>p` send and approve, `<C-s>x` send and request changes. `<C-s>a` marks the comments as `sent`: copy with `yt` first to send them to the forge later.

## Branches

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Open |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |
| `b` | `mark-base` | Mark base |
| `c` | `show-commits` | Commits |
| `p` | `pull` | Run `git pull` on the current branch. The cursor row does not matter. g9t warns when HEAD is detached, when a rebase, a merge or a similar operation runs, or when the branch has no upstream |
| `s` | `switch-branch` | Switch to the branch under the cursor. On a remote branch, git creates a local tracking branch when none exists. g9t warns when the branch is already the current branch |
| `<C-r>` | `rebase` | Rebase the current branch onto the branch under the cursor, after a confirmation. When the rebase stops, the output view shows the output of git and the rebase stays in place. g9t warns when the row is the current branch |
| `<C-x>` | `delete-branch` | Delete the local branch under the cursor or of the `V` selection, after a confirmation. On a remote branch: delete the branch on the remote |

`<CR>` on a branch opens the diff view of the changes in that branch: `base` is the current branch and `compare` is the branch. After `b` on a row, `<CR>` uses the mark as `base`. This works also on the current branch (`compare` is the branch). `<CR>` on the row `Changes` (description `Working tree against HEAD`) opens the changes view, and its preview lists the files of that view. After `b` on a row, `<CR>` on `Changes` opens the diff of the mark against the working tree. This diff is an ordinary read only view.

`<C-x>` works while the table body has the focus. It asks for a confirmation, and the focus starts on `Cancel`. `Changes` is not a branch: `<C-x>` shows the warning `Changes is not a branch. g9t does not delete it.` `g9t` does not delete the current branch, a branch that a worktree uses, or the default branch of a remote.

Yank menu of the table: `yy` branch name, `yh` full hash.

Yank menu of the file tree: `yy` path, `yf` file path.

## Tags

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Open |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |
| `b` | `mark-base` | Mark base |
| `c` | `show-commits` | Commits |
| `s` | `show-message` | Message |
| `a` | `add-tag` | Add a tag on HEAD. Two steps open: the prompt `Tag name:`, then a text box |
| `P` | `push` | Push the tag under the cursor or the tags of the `V` selection to a remote, after a confirmation |
| `<C-p>` | `force-push` | Force push the tags with a lease, after a read of the remote and a confirmation. The legend does not show it |
| `<C-x>` | `delete-tag` | Delete the local tag under the cursor or of the `V` selection, after a confirmation |
| `f` | `fetch` | Run the plain `git fetch`, then read the tags of each remote again and show them as rows (see below) |

`<C-x>` works while the table body has the focus. It asks for a confirmation, and the focus starts on `Cancel`. It deletes the local tag only. `g9t` never deletes a tag on a remote.

Tags of the remotes: a tag of a remote is a row `<remote>/<name>` (for example `origin/1.0.0`) in the same table, with the style of a local row. The rows come after the local tags, as the remote branches come after the local branches in the branch table. Between them, the newest commit comes first and the rows with no local commit come last. No state column and no other view exist. `g9t` reads these tags the first time in a session that the tags view opens for a repository, and again each time you press `f` in the tags table. It reads no remote tag at the start, on a reload, on the automatic refresh or at a later entry of the view. The columns show the commit: `HASH` is the commit of the tag (the peeled commit of an annotated tag). `AGE` and `SUBJECT` show the data of that commit when the repository has it, and they are empty when it does not. A row gets its commit data after `f`, after a write action in g9t, or after `<C-l>`, and g9t keeps that data in memory for the session. Before `<CR>`, `s`, `c` or `b` on a remote row (and before a diff that uses such a row as the mark), g9t asks git whether the commit exists, so a commit that arrived or went outside g9t gives the right result at once. `g9t` reads this data with `git log`, for 1000 hashes at a time, and it keeps the commits that it found. It asks again for the commits that were absent only after a fetch, a read, or the refresh key `<C-l>`, not on a reload or on the automatic refresh. It sets `GIT_NO_LAZY_FETCH=1`, so a partial clone fetches no object. A local tag and a row with the same short name show their two hashes, with no other mark.
- First entry: the first time in a session that the tags view opens for a repository (with `:tags`, with the views table, or in any other way), `g9t` reads the tags of each configured remote by itself, with `git ls-remote --tags`, one remote after the other. This contacts each remote with no key of the user, and git reads the first fetch URL of the remote, not the push URL. One automatic read happens for each repository in a session, also when it failed or was stopped. Later entries of the view start no read: press `f` to read again. The read is quiet and does not block: it is not an action, so you can move, filter, add a tag, delete, push and leave the view while it runs. It shows no message, no warning and no output view, also when a remote fails. The rows show as each remote ends, and the cursor stays on its row. The read never asks a question: it sets `GIT_TERMINAL_PROMPT=0`, has no stdin, and starts git with `GIT_ASKPASS=` (so git skips `core.askPass` and `SSH_ASKPASS` too), `SSH_ASKPASS_REQUIRE=never` and `GCM_INTERACTIVE=never`. The read turns off the askpass program of git and the askpass program of ssh (OpenSSH 8.4 or later). A remote that needs a question from git fails quietly. A question from a different program can still appear: a credential helper with its own window, an ssh-agent confirmation, a security key touch. A credential helper or an ssh agent that answers with no question still works. `f` can ask through the askpass program of the user, as before. Each remote has a limit of 30 seconds: a remote that does not answer fails quietly and the read goes on with the next remote. `f` has no limit. It checks each remote as the read of `f` does, so a remote with no URL, or with the setting `vcs`, is not read. Leaving the view does not cancel it. `:cd` to another repository and quitting cancel it. When you press `f` while it runs, `g9t` cancels it and the `f` flow below runs. `<C-p>` and `P` work while it runs: the automatic read never replaces a set that `<C-p>` or `f` read later, and the rows that a push added during the read stay over its result. See "Title" for the title and "Stop" below for the stop key.
- Stop: `<C-c>` stops the automatic read when it runs and no action runs. The rows that were read stay, and the title names the remotes with no read. The message is `The read of the remote tags stopped. Press <C-c> again to quit.` A stop does not quit `g9t`. When the read ended by itself less than 1 second before the key, `<C-c>` does not quit and the message is `The read of the remote tags already ended.` With no automatic read, `<C-c>` quits as before. While an action runs or stops, `<C-c>` keeps its meaning for the action (it asks to stop the action, or it quits), and the read goes on.
- `f`: it runs the plain `git fetch` as in each other view. When the fetch succeeds, `g9t` reads the tags of each configured remote with `git ls-remote --tags`, one remote after the other, in actions that you can stop. This contacts each remote, and git reads the first fetch URL of the remote, not the push URL. The message row shows `Reading the tags of <remote>...`. When the fetch fails, `g9t` reads no tags. `f` in each other view reads no tag.
- Result: `Read the tags of <remotes>` after a success. When a remote refuses or fails, the other rows still show, and the message names the remotes that failed: `Read the tags of origin. backup failed: <first line of the reason>`. When every remote failed, the message is `Read the tags: <remote> failed: <reason>` and the output view opens with the full reasons, as for a failed fetch (a refusal such as a remote with no URL shows only the warning). When the read ignored remote tag names that git cannot trust, the message adds `The read ignored <k> tag names.` A stop keeps the rows that were read and says `Reading the tags of <remote>: stopped.` followed by the names of the remotes that already failed (`backup failed.`), `The rows that were read stay.`, and the cap and ignored-name notes of the remotes already read. A stop after the last remote was read counts as a success. After a read, the message row shows the fetch summary and the result together (`Fetched: <ref change>. Read the tags of <remotes>`) when the terminal is wide enough, and the result alone otherwise.
- Memory: the rows live in memory for the session, for each repository. The read (`git ls-remote`) creates no tag and no object in the repository. The plain `git fetch` that `f` runs first can create local tags, as `git fetch` does by tag following (`remote.<name>.tagOpt` changes it). A tag whose commit the fetch did not bring stays a row only. The rows are kept for each repository and each fetch URL: when the fetch URL of a remote changes, or the remote is renamed or removed, its rows go at the next load of the table. They stay when you leave the table and open it again. A read of a remote replaces all its rows, so a tag that the remote deleted goes. The automatic read keeps one exception: a tag that a push result added after the read of that remote started stays over the read result.
- Title: while the automatic read runs, the title shows `tags(<n>) · reading the remote tags...`. After a read, the title shows the oldest read time of the remotes: `tags(<n>) · remote tags read <HH:MM>`, where `<n>` counts the local tags and the remote rows. When that read is not of today, the title shows the date too: `remote tags read <YYYY-MM-DD HH:MM>`. When a configured remote has no read, the title ends with its name: `remote tags read 14:32, not origin` (several names are separated by commas). When no remote has a read time after the automatic read (every remote failed or was stopped), the title shows `tags(<n>) · remote tags not read: <remotes>`. A repository with no remote has no suffix.
- Cap: `g9t` keeps at most 10000 rows for each remote, the first ones in the order of the read. The message then adds `<remote>: more than 10000 tags, the table shows 10000.` The read of `<C-p>` cuts at the same cap and adds the same sentence to its dialog.
- Cursor: when a read removes the remote row under the cursor, the cursor goes to the next remote row that remains, else to the previous one, else to the first row of the table.
- Rows of a remote are read only. `<C-x>` on such a row, or on a `V` selection with such a row, shows `<remote>/<name> is a tag of a remote. g9t does not change it.` `P` and `<C-p>` show `Select local tags only.` `a` still adds a tag on HEAD and does not use the row. `<CR>`, `s`, `c` and `b` need the commit in the repository; `s` shows the message of the commit, not of the tag. Without it, they show `The commit of <remote>/<name> is not in the repository. Fetch the tag with git first.` `yy` and `yh` need no object and work. A local tag with a name such as `origin/1.0.0` and a remote row with the same name stay apart: each action uses the kind of the row, not its name.
- `P` and `<C-p>`: the read that `<C-p>` makes for one remote also replaces the rows of that remote. After a successful push, the rows of that remote get the tags that git reported as pushed, moved or already there, with no new read. A refused or failed push adds no row. When the push URL of the remote differs from its fetch URL, a push adds no row, because the rows show what the fetch URL holds.

`a` adds a tag on the commit of HEAD. It works while the table body has the focus, and it ignores the `V` selection. When HEAD has no commit, it shows `HEAD has no commit.` and opens nothing. Else it opens the prompt `Tag name:` at once, also while the table loads and while a git command runs, so that the typed text goes to the prompt. `<CR>` checks the name and the prompt stays open with its text after a refusal. It refuses, in this order: a table that did not load yet (`The view is loading.`), an empty name (`The tag name is empty.`), a name that git does not accept or that starts with `-` (`The tag name "<name>" is not valid.`), a name that a tag already has (`The tag <name> already exists.`) and a running git command (`A git command runs`). A branch can have the same name as the tag.

After a good name, a text box opens with the title `Tag <name> on <hash>: message, or empty for a lightweight tag`. `<C-s>` creates the tag. An empty text, or a text of blanks, gives a lightweight tag when `tag.gpgSign` is not set. Any other text gives an annotated tag, and the text is the message of the tag (`git tag --cleanup=whitespace -F -`: a line that starts with `#` stays, and git removes the blank lines at the start and at the end of the message and the spaces at the end of each line). While git runs, the box stays open. After a success it closes. After a failure it stays open with its text, so that you can save again, except after `HEAD changed. Try again.`: the box closes, because its title names the old commit. `<Esc>` cancels the whole add: it asks for a confirmation only when the box has text, and it writes nothing. The add asks for no confirmation, because it is local and `<C-x>` reverses it. `g9t` never moves a tag (it never uses `-f`) and it never starts an editor. It follows `tag.gpgSign` and `tag.forceSignAnnotated`: git signs the tag by itself, with a GPG key or an SSH key. With `tag.forceSignAnnotated`, an empty text still gives a lightweight tag. A signed tag needs a message, so with `tag.gpgSign` set, `<C-s>` with an empty text shows `tag.gpgSign is set: a signed tag needs a message.` and the box stays open. `g9t` starts git with no `GPG_TTY`, so a key that needs a passphrase that no agent holds fails at once and no tag exists. The message is `The tag signature failed. Unlock the key in gpg-agent or ssh-agent, then try again.` Just before the run, `g9t` checks the name again and checks that HEAD is still on the commit of the title. It shows `HEAD changed. Try again.` or the refusal of the name, with no output view. When git fails (for example, `a/b` when the tag `a` exists), the failure shows as an error. After a success, the message is `Added tag <name> on <hash>`, the table loads again and the cursor goes to the new row.

`P` and `<C-p>` push tags, not the branch (see "Push keys"). They work while the table body has the focus, never in a view of a pull request or a merge request. They push the tag under the cursor, or each tag of the `V` selection (a name once). They work on 20 tags at most: with more, the warning is `Push works on at most 20 tags at one time.` or `Force push works on at most 20 tags at one time.`, and nothing is read or pushed. With no row, they show `No tag under the cursor`. With no remote, they show `No remote`.

- Remote: with one remote, no picker opens. With more than one remote, the remote picker opens (see "Remote picker"). A remote with more than one push URL is a problem row: `g9t` does not push tags to it, because git pushes to each URL on its own and a push can end half done. A remote with a problem for a push is a problem row too. For `<C-p>`, a remote whose fetch URL differs from its push URL is a problem row: `g9t` reads the tags with the fetch URL, so it cannot verify the tag that the push reaches. With one remote, the reason shows as a warning.
- `P`: after the remote choice, a confirmation always opens, because a tag on a remote is hard to remove. The focus starts on `Cancel`, and `y`, `<CR>` and the focus keys wait 0.3 seconds, also when no typed key opened the dialog. The title is `Push tag <name> to <remote>?` or `Push <n> tags to <remote>?`. The lines are `URL: <url>`, one line `<name>  <short commit hash>` for each tag (every tag shows) and `A tag on a remote is hard to remove.` When the terminal is too small to list every tag, the dialog does not open and the message row shows `The terminal is too small for this dialog.` The push never forces and never follows tags. More than one tag go in one atomic push. When the remote does not accept a signed push, the warning is `The remote <r> does not accept a signed push. Set push.gpgSign to false or to if-asked, then try again.` and nothing is pushed. The message is `Pushed tag <name> to <remote>` or `Pushed <n> tags to <remote>`. When the remote has the tag with the same object, the message is `<remote> already has the tag <name>` or `<remote> already has the <n> tags`. With a mix, it is `Pushed <a> tags to <remote>, <b> were already there`. When the remote has a tag with another object, the push fails with a warning `The remote <r> already has the tag <name> with a different value. g9t does not move a tag on a remote.` that ends with `Use <C-p> to move it.` and the remote keeps its tag. With more than one tag the push is atomic, so the warning has `No tag was pushed.` before that last sentence. The messages count only the tags that git reported. When git reports fewer tags than the push sent, the message adds `Git did not report <k> tags. Fetch to see the state of the remote.` (`1 tag` for one tag). When git reports no tag at all, the message is `Git did not report <k> tags for <remote>. Fetch to see the state of the remote.` A tag name in a message or a warning is cut to 40 characters. After a success, the `V` selection is cleared only when it is still the selection of the key press. After a failure, it stays.
- `<C-p>`: after the remote choice, `g9t` reads the tags of the remote in an action that you can stop. The message row shows `Reading the tags of <remote>...`. When each selected tag has the same object on the remote, the message is `<remote> already has the tag <name>` and no dialog opens. Else the confirmation `Force push tag <name> to <remote>?` (or `<n> tags`, the count of the tags that it sends) opens, with the focus on `Cancel`. It lists `URL: <url>` and one line for each selected tag: `<name>  <old commit> -> <new commit>` when the remote has another object, `<name>  new` when the remote has no such tag, and `<name>  no change` when the objects are equal. The lines come in this order: the moved tags, then the new tags, then the tags with no change, each group in the order of the table. When the old and the new commit are equal and the tag objects differ, the line shows the object hashes: `<name>  <old> -> <new> (tag object)`. A tag with no change is not sent. Every moved line and every new line shows, because the push sends these tags. Only the lines with no change can collapse into `and <k> more with no change` (the box lists 5 lines at most, or every line that the push sends when they are more than 5). When the terminal is too small for the lines that the push sends, the dialog does not open and the message row shows `The terminal is too small for this dialog.` A small terminal refuses a large selection for this reason. The same signed push warning as for `P` applies. The lease warning of a push of more than one tag also ends with `No tag was pushed.` When the read ignored remote tag names, a line before the last line says `The read ignored <k> tag names of the remote.` (`1 tag name` for one name). The last line is `The remote tag moves. Clones that have the old tag keep it.` The dialog opens with no typed key before it, so its answer keys wait 0.3 seconds. A key that you type during the read cancels it: `Force push was cancelled: a key came before the confirmation.` A stop of the read opens no dialog. After `y`, the push uses a lease for each tag: it moves a tag only when the remote still holds the object that the read found. When a tag changed on the remote after the read, the warning is `The tag <name> on <remote> changed after the read. Read the remote tags again.` and the remote keeps its value. The message counts the moved tags and the new tags: `Force pushed tag <name> to <remote>` or `Force pushed <n> tags to <remote>`. When the remote got the same tag in the meantime and git has nothing to send, the message is `<remote> already has the tag <name>` or `<remote> already has the <n> tags`. With a mix, it is `Force pushed <a> tags to <remote>, <b> were already there`. The read ignores the remote tag names that hold a control character or bad UTF-8, so `<C-p>` cannot verify a local tag with such a name. `<C-p>` refuses it before the remote choice and before the read, with the warning `The tag <name> has a character that g9t cannot verify on a remote.` `P` still pushes it. A failed read shows a warning for a remote that lists too many tags (`The remote lists too many tags. g9t does not read them.`).
- Checks: `g9t` reads the object of each tag again in the run. A tag that is gone or that holds another object gives `The tag <name> changed. Try again.` A change of the URLs of the remote between the dialog and the run gives `The URLs of the remote changed. Try again.` Nothing is pushed in both cases.
- Signature: `g9t` follows `push.gpgSign`. A key that needs a passphrase question fails with `The push signature failed. Unlock the key in gpg-agent or ssh-agent, then try again.` Unlock the key in gpg-agent or ssh-agent first.
- After a stop of a push, the message row says that the result of the push is not known. A failure of git opens the output view, as for a branch.

Yank menu of the table: `yy` tag name, `yh` full hash.

Yank menu of the file tree: `yy` path, `yf` file path.

## Commits

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Open |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |
| `b` | `mark-base` | Mark base |
| `s` | `show-message` | Message |
| `r` | `reword` | Reword the commit under the cursor, or each commit of the `V` selection |
| `R` | `reset-authors` | Reset the authors of the commit under the cursor or of the `V` selection |
| `<C-r>` | `rebase-interactive` | Start an interactive rebase with the terminal and your editor. The commit under the cursor, or the oldest commit of the `V` selection, is the oldest commit in the todo list |
| `<C-x>` | `reset-mixed` | Reset the branch to the first parent of the commit under the cursor, after a confirmation. The commit and each newer commit leave the branch. Their changes stay in the working tree as unstaged changes |

`R`, `r`, `<C-r>` and `<C-x>` work only in the commit table of the current branch (`:commits`). In another table they show a warning.

With a `V` selection of many commits, `r` opens one text box for each commit, from the oldest to the newest. `<C-s>` keeps the text and opens the next box. A commit with an unchanged text stays as it is. When no text changed, `g9t` shows `No change`. `g9t` refuses an empty text. `<Esc>` cancels all the boxes, and it asks first when an earlier box holds a changed text. One confirmation follows the last box, and one rebase rewords all the changed commits. An answer of no shows the last box again. After a failed rebase, the next `r` offers each failed text once.

`<C-r>` runs `git rebase -i <first parent of the commit>`, or `git rebase -i --root` for a root commit.

`<C-x>` runs `git reset --mixed <first parent of the commit>`. It works on one commit: with a `V` selection of more than one commit, it shows the warning `Reset works on one commit`. The confirmation lists the commits that leave the branch, newest first. It warns when the upstream has one of them, and when the index or the working tree has a change of a tracked file. For a root commit, it runs `git update-ref -d HEAD` and `git read-tree --empty`: the branch has no commit and all files are untracked. The message row then shows `Reset main to no commit (was a1b2c3d)` with the old short hash, because git deletes the reflog of the branch. A merge commit in the range is permitted. The reset removes the commit under the cursor and each commit that the first parent of that commit does not reach. A rebase, a merge, a cherry-pick, a revert or a bisect in progress refuses the reset. A path with a staged change and an unstaged change refuses it with the warning `Some staged changes differ from the working tree. Commit or unstage them first.`, because the reset would lose the staged version. A sparse checkout refuses it with the warning `Reset does not work in a sparse checkout`. After the reset, the table reloads and the cursor goes to the first row.

Colours of the commit table. In the commit table of the current branch (`:commits`), a commit that the upstream has shows its hash in green (`green hash`: on the upstream). A commit that is not on the upstream shows its hash in the usual hash colour (`other hash`: not on the upstream, or no upstream). The usual colour is orange or yellow, as the theme has it; red in a terminal with 16 colours and a light background. With no upstream or with a detached `HEAD`, each hash has the usual colour. In each other commit table, each hash has the usual colour. A terminal with no colour shows no difference. The keys view does not list these colours.

Yank menu of the table: `yy` short hash, `yh` full hash, `ys` subject, `ym` message, `yp` patch.

Yank menu of the file tree: `yy` path, `yf` file path.

## Stash

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Open |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |
| `b` | `mark-base` | Mark base |
| `<C-x>` | `drop-stash` | Drop the stash entry under the cursor or of the `V` selection, after a confirmation |

`<C-x>` works while the table body has the focus. It asks for a confirmation, and the focus starts on `Cancel`. The confirmation lists each entry with its name, its short hash and its message. A drop of the entries of a selection runs from the highest index to the lowest.

Yank menu of the table: `yy` stash name.

Yank menu of the file tree: `yy` path, `yf` file path.

## Remotes

The table of `:remotes`. In the keys view, `<CR>` and `l` are one row, `f` is a row with the hint `fetch`, and `a` is a row with the hint `add`. `f` in the remotes table fetches the remote of the row or of the selection. `a` adds a remote. It has no file tree and no preview. The columns are `REMOTE`, `URL`, `PUSH URL` (it shows only when a row has a value) and `BRANCHES`. It has no `b` key, because a remote is not a ref. The legend rows `Base` and `Compare` are empty. When the table is narrow, `PUSH URL` is the first column that gives way. The legend shows the write column from 76 cells of width, the search column from 61 cells and the read column from 48 cells. In the raw git prompt, `REF` and `HASH` have no value in this table.

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Show the branches of the remote |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |
| `V` | `select` | Select rows. `f` and `<C-x>` use the selection |
| `f` | `fetch` | Fetch the remote under the cursor or of the `V` selection |
| `a` | `add-remote` | Add a remote. Two prompts open: `URL:` and `Name:` |
| `<C-x>` | `remove-remote` | Remove the remote under the cursor or of the `V` selection, after a confirmation |

`<CR>` shows a branches table with only the remote branches that the remote owns. The `View` row shows `remotes(2) > branches(12) origin`. All keys of the branches table work there, and `f` there is the plain `git fetch`. `<Esc>` goes back to the remotes table.

`f` runs `git fetch --multiple --end-of-options <name>...`, also for one remote: without `--multiple`, git reads a name that is not a remote as a path. It adds no `--prune`, no `--tags` and no `--all`. It asks for no confirmation. The refusals come in this order: `The view is loading.`, `A git command runs`, and with no row `No remote under the cursor`. A name that is not valid gives `The remote name "<name>" is not valid. g9t does not fetch it.`

`a` opens the prompt `URL:`, then the prompt `Name:` with a proposed name. The proposed name is `origin` when the repository has no remote. Else it is the owner part of the URL, for example `owner` for `https://host/owner/repo.git`, and it is empty when the URL has no owner part, when the name is not valid or when a remote has the name. `<CR>` in the `Name:` prompt runs `git remote add --end-of-options <name> <url>`. It adds no option, it does not fetch, and it asks for no confirmation. The key `a` opens the prompt `URL:` at once, also while the table loads and while a git command runs, so that the text that the user types goes to the prompt. The checks run at `<CR>`, and the prompt stays open with its text after a refusal. `<CR>` in `URL:` refuses an empty URL (`The URL is empty.`), a URL with a control character, C0 or C1 (`The URL has a control character.`) and a table that did not load yet (`The view is loading.`). `<CR>` in `Name:` refuses, in this order: a table that did not load yet (`The view is loading.`), a name that git does not accept (`The remote name "<name>" is not valid.`), a name that a remote already has, with the case ignored (`The remote <name> already exists.`), a name that nests the name of a remote or that a remote name nests, with the case ignored (`The remote name "<name>" overlaps the remote <other>.`), and a running git command (`A git command runs`). When `g9t` refuses the add just before the run because the remotes changed (for example, a different process added the name), g9t shows only the warning of the error, with no output view, and the table loads again. The prompt does not open again: press `a` again. The prompt removes control characters from a paste or from typed text before the checks: a new line becomes a space. g9t does not check the format of the URL, and it uses no network. After a success, the message is `Added remote <name>`, the table loads again and the cursor goes to the new row. When git fails, the output view opens. Each text of the failure shows the URL in the form of the remotes table, with no password. This is also true when git cuts the text, and when a trace target of the git configuration of the user (for example `trace2.eventTarget = 2`) writes the URL to stderr, also in its JSON escaped form. `g9t` removes the `GIT_TRACE` variables (`GIT_TRACE`, `GIT_TRACE2`, and each variable whose name starts with `GIT_TRACE`) from the environment of this command only, because a trace shows the URL with its password. `a` ignores the `V` selection.

`<C-x>` runs `git remote remove --end-of-options <name>`. It asks for a confirmation, and the focus starts on `Cancel`. The buttons are `Cancel` and `Remove`. `origin` has no special rule. The confirmation counts the remote branches that the remote owns and that git also removes (a ref that two remotes give has no owner and stays), and the local branches that lose their upstream. The last line says: `The repository at the URL does not change.` `g9t` refuses with a warning when a value of the remote is in a file that is not the configuration file of the repository (`A part of the remote <name> is not in the configuration file of the repository. g9t does not remove it.`), when the remotes changed (`The remotes changed. Try again.`), and for a name that is not valid. A URL shows with no password. Only an `ssh` URL keeps the user name. The query string and the fragment go away, except for the schemes `file`, `ssh`, `git`, `git+ssh` and `ssh+git`, where git reads `?` and `#` as a part of the path. The rule ignores the case of the scheme, and a transport helper prefix such as `foo::` does not change it. A mouse click or a wheel event between `<C-x>` and the confirmation cancels the remove, as a key does.

Yank menu of the table: `yy` remote name, `yu` URL.

## Review

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Open |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |
| `e` | `edit-comment` | Edit |
| `r` | `resolve-comment` | Resolve |
| `<C-x>` | `delete-comment` | Delete |
| `<C-s>` | `submit` | Open the submit menu |
| `s` | `show-message` | Show the whole thread under the cursor as text |

Yank menu of the table: `yy` comment, `yr` reference, `yt` agent prompt. On a thread row: `yt` thread as text, `yf` file path.

In a pull request, the table lists the threads of the forge after the comments of the user. The column `STATE` is `thread`, `thread resolved`, `thread outdated` or `thread file`. A draft comment has the flag `not in diff` when a forge does not accept it inline. The comment goes into the main text of the review at the submit.
`<CR>` on a thread row opens the diff on the thread. An outdated thread or a file thread opens its file. A thread with no place, or a thread on a file that is not in the diff of the pull request, shows as text. `e`, `r` and `<C-x>` on a thread row show a warning.

Yank menu of the file tree: `yy` path, `yf` file path. With a sent review that has a URL, the menus of the table have `yu` too.

Submit menu (`<C-s>`): `<C-s>a` copy the draft comments for an agent. In a pull request view: `<C-s>c` send as a comment, `<C-s>p` send and approve, `<C-s>x` send and request changes. `<C-s>a` marks the comments as `sent`: copy with `yt` first to send them to the forge later.

## Pull requests and merge requests

The table of `:pr` (pull requests, tool `gh`) and `:mr` (merge requests, tool `glab`). The command selects the tool. It has no file tree.

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Fetch the head, show the diff |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |
| `c` | `show-commits` | Fetch the head, show the commits of the pull request |
| `s` | `show-message` | Show the description |
| `V` | `select` | Select rows (no action uses the selection) |
| `<C-l>` | `refresh` | Load the table again with the tool of the command |

Yank menu of the table: `yu` URL, `yn` number, `yb` head branch.

In the views of a pull request, the review is the review of that pull request. `<C-s>a` copies the draft comments with the header of the pull request. `P` and `<C-p>` do nothing in these views (see "Push keys").
The diff view of a pull request loads the review threads of the forge when it opens, and again with `<C-l>`. The poll does not load them. After a failed load, the threads are the ones of the last good load. A failed load shows a warning and never opens a view. `<C-l>` loads again, also in the `:review` table.

Keys that you type while `g9t` waits in a short state that it opened are kept in order (256 keys at most). After a good save in a box, `g9t` replays only these keys: the motions, `N`, `h`, `za` (a two-key sequence such as `gg` or `za` replays when both keys are kept), `c`, `e`, `<C-s>` (only as the last kept key, or when the next kept key is `c`, `p` or `x`), the verdict keys of the submit menu (`c`, `p`, `x`), and the text that goes into a box that a replayed key opened. Any other key ends the replay: it and the keys after it are dropped, with the note `The typed keys were dropped.` A first key of a two-key sequence ends the replay too, when no second key follows or when the sequence is not an allowed action. After a failed save, `g9t` drops all kept keys. A replay never answers a confirmation, never uses a menu other than the submit menu, and ends when it starts a load or an action. A replayed `<Tab>` or `y` is dropped, and so is a `<C-s>` that a replayed key sent into a box: it never saves a box. A `<C-s>` typed twice in a box saves once and then opens the submit menu: it sends nothing. A `<C-s>` that another `<C-s>` follows is dropped with the keys after it. `<CR>` and the focus keys (`<Left>`, `<Right>`, `<S-Tab>`, `h`, `l`) never replay into a confirmation. While the login check runs, `g9t` keeps only text and editing keys for the main text box. `<Esc>` or `<C-c>` in the login check drops them.

## Views table

The table of `<C-a>` and `:views`. It lists each command that opens a view. It has no file tree and uses the full width of the body, also over a diff view. `<Tab>` and `t` do nothing there.

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l` | `open` | Open the view, as the typed command with no argument |
| `V` | `select` | Select rows (no action uses the selection) |
| `<Left>`, `H` | `scroll-left` | Move the table to the left (see "Move to the left and to the right") |
| `<Right>`, `L` | `scroll-right` | Move the table to the right (see "Move to the left and to the right") |
| `0` | `scroll-start` | Move the table back to the start |

The columns are `VIEW` and `DESCRIPTION`. The rows follow the order of the command table: `diff`, `branches`, `tags`, `commits`, `changes`, `stash`, `pr`, `mr`, `review`, `remotes`, `keys`. The row `pr` shows only when `gh` is on your `PATH`, and the row `mr` shows only when `glab` is on your `PATH`. The row `changes` opens the changes view, as `diff` does with no argument. The description of `:remotes` is `The remotes of the repository.` The cursor starts on the row of the view that was on top. `<C-a>` and `:views` do nothing on this table. `<Esc>` goes back to the view under it. The legend shows `<CR>` and `/`.

## File tree in a table view

The file tree previews the row under the cursor. Press `<Tab>` to move the focus to it.

| Key | Action name | Action |
|---|---|---|
| `/` | `filter` | Filter |
| `<CR>`, `l`, `o` | `open` | Open |
| `h` | `collapse-or-parent` | Close or parent |
| `za` | `toggle-directory` | Toggle directory |

Yank menu: `yy` path, `yf` file path. `J` and `K` do nothing there.

## Text view (message view and output view)

| Key | Action name | Action |
|---|---|---|
| `/` | `search` | Search |
| `n` | `next-match` | Next match |
| `N` | `previous-match` | Previous match |
| `yy` | `yank` | Yank all text |
| `w` | `toggle-wrap` | Wrap the long lines, or cut them with `…` |
| `<Left>`, `H` | `scroll-left` | Move the body 8 cells to the left (wrap off only) |
| `<Right>`, `L` | `scroll-right` | Move the body 8 cells to the right (wrap off only) |
| `0` | `scroll-start` | Move the body back to the start (wrap off only) |

## Global keys

| Key | Action name | Action |
|---|---|---|
| `:` | `tui-command` | Prompt |
| `!` | `git-command` | Prompt for a raw git command |
| `?` | `keys` | Open the keys view, with the filter set to the place of the view below |
| `<C-a>` | `views` | Table of the views. The legend does not show it |
| `<Esc>` | `back` | Back one view. It does not change the pane focus |
| `<Tab>` | `switch-pane` | Switch pane |
| `t` | `toggle-tree` | Toggle the file tree |
| `<C-l>` | `refresh` | Refresh |
| `<C-c>` | `quit` | Quit. While a write action runs, it asks to stop the action instead. While the automatic read of the remote tags runs and no action runs, it stops the read instead. For 1 second after a read that ended by itself, in the tags table, it does not quit and shows `The read of the remote tags already ended.` It does not quit while a confirmation or the theme picker is open |
| `y` | `yank` | Open the yank menu |
| `V` | `select` | Select |
| `C` | `commit` | Commit the staged changes. Opens a text box. It works only in the changes view and in `:diff HEAD INDEX` |
| `f` | `fetch` | Fetch. In the remotes table: fetch the remote of the row, or of the `V` selection |
| `a` | `add-remote` | In the remotes table only: add a remote |

Notes on these keys:

- `C` works only in the changes view and in `:diff HEAD INDEX`. In each other view, it shows `Commit works in the changes view (:diff)` and opens nothing. `f` works in each view. In the remotes table, `f` fetches the remotes of the row or of the selection. In the tags table, `f` runs the plain `git fetch`, then reads the tags of each remote again (see "Tags"). In each other view, `f` runs the plain `git fetch`. `g9t` adds no `--prune` to any fetch: your git configuration applies.
- `C` shows `Nothing staged` when the index has no change. `g9t` keeps the text of the box as a draft until a commit succeeds. An empty text is refused with `The commit text is empty`, and the box stays open. `<C-s>` checks the index again: with no staged change it shows `Nothing staged` and the box stays open.
- `<C-a>` in the commit box amends the last commit with the staged changes: `git commit --amend --no-edit --cleanup=verbatim`. It asks for no confirmation. The hooks run. The text in the box is not used: it stays as the draft. g9t does not edit the message. Git removes blank lines at the start of the message, a `prepare-commit-msg` or `commit-msg` hook can change it, and git can encode it again when the encoding settings differ. `g9t` refuses, and the box stays open, when a rebase, merge, cherry-pick, revert or bisect runs (`A rebase or a merge is in progress`), when `HEAD` has no commit (`No commit to amend`), when `HEAD` is a merge commit (`The last commit is a merge commit. g9t does not amend it.`), when nothing is staged (`Nothing staged`), when an action runs (`A git command runs`), and when the terminal is too small (`The terminal is too small for this dialog.`). A detached `HEAD` is allowed. Directly before the amend, `g9t` checks again that no operation runs, that `HEAD` and the current branch are as at the check, and that the index still has changes. A difference amends nothing: `The history changed. Try again.` for `HEAD` or the branch, `Nothing staged` for the index, `A rebase or a merge is in progress` for an operation. The result is `Amended <short hash> <subject>`. When the old commit is on the upstream, the result is a warning: `Amended <short hash> <subject>. The old commit is on the upstream: a normal push will fail.` Only a key that you press in an open commit box starts the amend. `g9t` drops a kept or replayed `<C-a>` with the note `The typed keys were dropped.` A `<C-a>` that you press after `C` and before the box shows is the global key: it opens the views table, then the commit box opens over it, and no amend runs. The key does nothing in the first 0.3 seconds after the box opens, while the box saves, and while a question is open. In the commit box, `<C-a>` does not move the cursor to the start of the line. Use `<Home>`. To undo an amend, run `git reflog` and find the reflog entry before the amend. Then run `git reset --soft HEAD@{1}`. `HEAD@{1}` is correct only directly after the amend. `<C-a>` outside a text box opens the views table. In the other text boxes, `<C-a>` moves to the start of the line.
- While an action runs, `C` shows `A git command runs`.

`C` gives `The view is loading.` while the view on top loads for the first time. This includes the start view directly after the start of the program. It also includes the view of `:diff` until its data shows. `C` gives the same text while kept motion keys wait for a load. A refresh of a view that is already loaded (the poll, `<C-l>`) does not refuse `C`.

Keys that you type while a stage, unstage or discard action runs wait in a queue of 64 keys until the view shows the new state. The queue holds motions, `J`, `K`, `s`, `u`, `S`, `U`, `V`, `z`, `w` and `<Tab>`, and replays them in order. A queued `<Tab>` switches the pane and ends the replay: `g9t` drops the keys after it, with the note `The next keys were dropped.` `<Esc>`, `:`, `!`, `<C-x>`, a view change or a failed action clears it. The move keys `<Left>`, `H`, `<Right>`, `L` and `0` run at once. They do not enter the queue and they do not clear it: the kept keys stay and replay as if you did not type the move key.

## Push keys

`P` and `<C-p>` are not global keys. They work only in these views:

- the diff views: the changes view and each other diff view, such as a diff of a pair of refs, also with the focus in the file tree or on a comment card;
- the commit table;
- the branch table, also the branch table of one remote;
- the tag table, while the table body has the focus. There the keys have a different meaning: they push tags (see "Tags").

They do nothing in each other view: no operation starts, no input opens and no message shows. These views are the stash table, the remotes table, the review view, the views table, the keys view and the text views. They also do nothing in each view of a pull request or merge request (the list, the diff, the commit table and its diffs). A diff that you open from the tag table or from the stash table is a normal diff view: the keys work there. The legend of the branch table and of the commit table shows no `P`. The legend of the tag table shows `P push`. The pull request views are the `:pr` and `:mr` tables, the review view of a pull request, and the diff views and the commit table that you open from them.

| Key | Action name | Action |
|---|---|---|
| `P` | `push` | Push the branch. In the tag table: push the tags |
| `<C-p>` | `force-push` | Force push with a lease, after a confirmation. The legend does not show it. In the tag table: force push the tags |

Notes on these keys:

- The push destination follows git: `push.default`, `remote.pushDefault` and `branch.<name>.pushRemote`. With one remote and no single destination from git, `g9t` shows the reason as a warning and pushes nothing. With more than one remote, the picker opens in that case: each row pushes the branch to the branch of the same name on that remote, with the note `the upstream stays <upstream>`. For example, with `push.default=simple` and a branch whose upstream has another name, a plain `git push` refuses. The row `→ origin/<branch>` then creates that branch on the remote. When the branch or the destination changes between the key and the push, `g9t` shows a warning and pushes nothing.
- With one remote, `P` on a branch with an upstream pushes at once. On a branch with no upstream, `P` asks for a confirmation, then runs `git push --set-upstream`. With `push.autoSetupRemote` set, a plain push of a branch with no upstream uses the same confirmation, with the remote that git uses. `<C-p>` asks for the confirmation `Force push?` and shows the destination. `<C-p>` with no upstream shows `No upstream: the first push cannot use force`. The confirmation of a first push does not wait for `y`: it opens after a read, not on a typed key.
- With more than one remote, `P` and `<C-p>` always open the remote picker first (see "Remote picker"). A detached HEAD still gives its warning before the picker.
- `P` has no confirmation after the picker: `<CR>` on a row runs the push. `<C-p>` asks the confirmation `Force push?` after the choice, with the destination of the row and the line `URL: <url>`. In that confirmation, the keys `y`, `<CR>`, `<Tab>`, `<S-Tab>`, `<Left>`, `<Right>`, `h` and `l` wait 0.3 seconds. `n` and `<Esc>` cancel at once.
- After the picker, directly before the push, `g9t` checks again the branch, the push destination, the upstream (when the push sets it) and the URLs of the remote. A difference pushes nothing and shows a warning, for example `The URLs of the remote changed. Try again.`
- When a push fails after git set the upstream, for example when the second push URL fails, the message row shows `Push: failed, but the upstream is now <remote>/<branch>. Read the output.` and the output view opens. After a stop, the message row says that the result of the push is not known.
- Each push refuses a remote for which git has no URL (an empty `url` value), because git then pushes into a local path with the name of the remote.
- `<C-p>` runs `git push --force-with-lease --force-if-includes`. It never runs a plain `--force`.
- The commands run with no terminal, so a passphrase prompt fails. Use `!!commit` or `!!push` then.

## Motion keys

| Key | Action name | Action |
|---|---|---|
| `j`, `<Down>` | `down` | Down |
| `k`, `<Up>` | `up` | Up |
| `gg`, `<Home>` | `top` | First |
| `G`, `<End>` | `bottom` | Last |
| `<C-d>` | `half-page-down` | Half page down |
| `<C-u>` | `half-page-up` | Half page up |
| `<C-f>`, `<PageDown>` | `page-down` | Page down |
| `<C-b>`, `<PageUp>` | `page-up` | Page up |

## Move to the left and to the right

The keys `<Left>`, `H`, `<Right>`, `L` and `0` act on the body: the diff body, each table and the text views. They never move the file tree, the legend, the bars, a dialog, a text box or the raw git window. When the file tree has the focus, they do nothing. In an input state, each key keeps its sense. In the diff body and in a text view, each key press moves the body by 8 cells, and `0` goes back to offset 0. A table has offset 0 for the present layout. The first `<Right>` goes to offset 1, which shows the full layout with no shift. Each larger offset shows the full layout from the cell offset - 1, and each key press moves by 8 cells. `<Left>` from an offset above 1 stops at 1. `<Left>` from 1 goes to 0, and `0` goes to 0. The limit is F - T + 1 when the full layout F is wider than the pane T, 1 when F fits but the present layout hides a column or cuts a cell, and 0 else. A move key runs at once, also while a stage action settles, and it does not enter or clear the queue of kept keys. Only while a review loads, a move key is kept too and can replay. A press at the limit does nothing and shows no message. The legend shows no hint for these keys.

With wrap on, the move keys do nothing in the diff body and in a text view, because no text is hidden, and the offset is 0. A table never wraps, so these keys always work in a table. When you turn wrap off, the offset starts at 0.

## Wrap of long lines

The key `w` (action `toggle-wrap`) wraps the long lines of the view on the screen, or cuts them with `…`. It works in the diff body and in each text view (output, message, description, thread, configuration view). It does nothing in a table, in the file tree, in a dialog, in the text box and in the raw git window. The raw git window keeps the cut and has no move keys and no wrap key.

With wrap on, a long line continues on the next screen rows. A continuation row starts at the indent of the line, at most half of the text width, and it has no line number and no sign. Each row of the cursor line has the cursor colour. `j` and `k` move by lines of the file. The body scrolls by screen rows: the wheel scrolls 3 rows, `<C-d>` and `<C-u>` half a screen, `<C-f>` and `<C-b>` a screen. A comment card shows below the last row of its last line.

Each view has its own setting. The setting stays while the view lives. A new view starts with the value of the option `diff.wrap`. The default is `true`. The legend shows no hint for `w`. The keys view lists it.

## Input states

| State | Key | Action |
|---|---|---|
| Prompt (`:` or `!`) | `<CR>` | Run the text |
| Prompt | `<Tab>` | Accept the ghost completion |
| Prompt | `<Up>`, `<Down>` | Move in the history of the prompt |
| Prompt | `<Esc>`, `<C-c>` | Cancel |
| Git output window | `j`, `k`, `<Down>`, `<Up>`, `<C-d>`, `<C-u>`, `gg`, `G`, wheel | Scroll. The window follows the end of the output until you scroll up |
| Git output window | `y` | Copy the output |
| Git output window | `<C-c>` | Stop the running command (SIGTERM, then SIGKILL after 2 s) |
| Git output window | `<Esc>`, `q` | Close the window after the command ends |
| Filter input, search input | Text keys | Change the text |
| Filter input, search input | `<CR>` | Close the input and keep the result |
| Filter input, search input | `<Esc>`, `<C-c>` | Close the input and remove the filter or the search |
| Text box | `<C-s>` | Save the text |
| Commit box | `<C-a>` | Amend the last commit with the staged changes, with no confirmation. In the other text boxes, `<C-a>` moves to the start of the line |
| Text box, saving | `<C-c>` | In the box of the main text of a review, cancel the preparation and return to the box. In another box, ask `Stop <action>?` when an action runs, else quit `g9t` |
| Text box | `<Esc>` | Cancel. When the text changed, ask for a confirmation first. In the commit box, the question says that the text stays as a draft |
| Text box | `<C-e>` | Move the text to `$VISUAL` or `$EDITOR`, then take the result back |
| Text box | `<CR>` | Add a line |
| Confirmation | `<Left>`, `<Right>`, `<Tab>`, `<S-Tab>`, `h`, `l` | Move the focus to the other button. The focus starts on `Cancel`. In the first 0.3 seconds after a confirmation opens, `<CR>` and the focus keys do nothing. `y`, `n` and `<Esc>` answer at once. With 16 colours or no colour, the focused button has brackets: `[Cancel]` |
| Confirmation | `<CR>` | Answer with the focused button |
| Confirmation | `y` | Run the action |
| Confirmation | `n`, `<Esc>` | Cancel |
| Stop question (`Stop <action>?`) | `<Left>`, `<Right>`, `<Tab>`, `<S-Tab>`, `h`, `l` | Move the focus to the other button. The focus starts on `Stop` |
| Stop question | `<CR>` | Answer with the focused button (`Continue` or `Stop`) |
| Quit question (`Stop <action> and quit?`) | `<Left>`, `<Right>`, `<Tab>`, `<S-Tab>`, `h`, `l` | Move the focus to the other button. The focus starts on `Continue`. The buttons are `Continue` and `Stop and quit` |
| Stop question | `y` | Stop the action |
| Stop question | `n` | Let the action go on |
| Stop question | `<Esc>` | Nothing. The question stays open and a held write request stays held |
| Notice (`Submit review: ended`) | `y`, `n`, `<CR>`, `<Esc>` | Close the notice. It has one button, `OK` |

## Theme picker

`:theme` with no argument opens the picker `Themes`. When the terminal is too small, the picker does not show, the message row shows `The terminal is too small for this dialog.`, and only `<Esc>` and `q` work. Each move applies the theme at once. The picker stays for the session only.

| Key | Action |
| --- | --- |
| `j`, `<Down>`, `<C-n>` | Move down. The move wraps at the end |
| `k`, `<Up>`, `<C-p>` | Move up. The move wraps at the start |
| `g`, `<Home>` | Go to the first row |
| `G`, `<End>` | Go to the last row |
| `<CR>` | Keep the theme and close the picker |
| `<Esc>`, `q` | Close the picker and restore the theme and the mode from before |

## Remote picker

`P` and `<C-p>` open the picker `Push <branch>: select the remote` or `Force push <branch>: select the remote` in a repository with more than one remote. In the tag table the titles are `Push tag <name>: select the remote`, `Push <n> tags: select the remote` and the same two with `Force push`. A tag has no upstream, so a row shows only `<name>  <url>`, with no destination and no note. A row is a problem row when the remote has a problem, has more than one push URL, or (for `<C-p>`) has a fetch URL that differs from its push URL. The cursor starts on the remote of the upstream of the current branch when known, else on `origin`, else on the first row. `<CR>` on a row of the tag table runs the next step of the push of tags (see "Tags"). The guards are the same as below. The branch can have an upstream or not. A detached HEAD gives its warning and no picker.

Each row shows `<name>  <url>  → <destination>`, with a note after a comma, and ` (+N)` after the URL when the remote has more push URLs. The row decides what the push does:

- The branch has an upstream and the row is the push destination that git uses: the push goes to that destination, as before. The destination shows as `origin/feat`, with no note.
- The branch has an upstream and the row is another remote: the push goes to `<remote>/<branch>`, and the upstream does not change. The note is `the upstream stays <upstream>`. This also applies to each row when git has no single push destination.
- The branch has no upstream: `P` pushes to `<remote>/<branch>` and sets the upstream. The note is `sets the upstream`, or `sets the upstream, the next push goes to <remote>` when `branch.<name>.pushRemote` or `remote.pushDefault` names another remote. `<C-p>` pushes to `<remote>/<branch>` and never sets an upstream. It has no note.

A force push needs the remote-tracking ref of the branch on the chosen remote. A row with no such ref is a problem row: it shows `g9t does not know the state of <remote>/<branch>. Fetch first.` A remote that g9t cannot push to also shows its reason in place of the URL. A remote with the setting `vcs` or an unusual name is a problem row, except when it is the push destination of a branch with an upstream: that row pushes. `<CR>` on a problem row shows the reason as a warning and the picker stays open.

The cursor starts on the push destination that git uses, else on `origin`, else on the first row, also when that row is a problem row. The rows have no mark. When a row is wider than the picker, the URL text gets shorter first, down to 12 cells, and the mark ` (+N)` stays after it. The destination and the note stay visible while the row fits with a URL of 12 cells. On a very narrow terminal, `g9t` cuts the row at its end. The picker uses the width of the terminal, with 2 cells of margin on each side when the terminal is wider than 104 cells. It shows the labels again when the terminal changes size, and the cursor stays on its row. `<CR>` on another row runs the push for `P`, and opens the confirmation `Force push?` for `<C-p>`. `<CR>` and the move keys do nothing in the first 0.3 seconds after the picker opens. After each cursor move, `<CR>` does nothing for 0.1 seconds, so that a push never goes to a row that the screen did not show as selected. When the terminal is too small, the picker does not open and the message row shows `The terminal is too small for this dialog.` `y`, `n`, a paste, the mouse and the action keys do nothing in the picker. When the terminal becomes too small while the picker is open, the message row shows the same text, and only `<Esc>` and `q` work. A key that you press between `P` and the picker cancels the push: `Push was cancelled: a key came before the menu.` For `<C-p>`, the text starts with `Force push was cancelled`. With one remote, no picker opens.

| Key | Action |
| --- | --- |
| `j`, `<Down>`, `<C-n>` | Move down. The move wraps at the end |
| `k`, `<Up>`, `<C-p>` | Move up. The move wraps at the start |
| `g`, `<Home>` | Go to the first row |
| `G`, `<End>` | Go to the last row |
| `<CR>` | Select the remote and push (`P`), or open the confirmation (`<C-p>`). A row with a problem gives a warning |
| `<Esc>`, `q` | Close the picker. Nothing is pushed |

## Directory picker

`:cd` with no argument opens the directory picker. It starts in the parent of the repository, with the cursor on the repository. The title shows the directory. Rows that are repositories have a mark. Hidden directories show only when the filter starts with `.`. The picker does not open while a write action runs. When the terminal is too small, the message row shows `The terminal is too small for this dialog.`, and only `<Esc>` and `<C-c>` work.

| Key | Action |
| --- | --- |
| Text, paste | Filter the rows |
| `<Up>`, `<Down>`, `<C-n>`, `<C-p>` | Move the cursor. The move wraps at the ends |
| `<PageUp>`, `<PageDown>` | Move the cursor by one page |
| `<Home>`, `<End>` | Go to the first or the last row |
| `<Tab>`, `<Right>` | Enter the directory under the cursor |
| `<BS>` | Remove the last character of the filter. On an empty filter, go to the parent |
| `<Left>` | Go to the parent |
| `<CR>` | Open the repository under the cursor, or enter a plain directory |
| `<C-o>` | Open the repository that contains the directory shown. A directory outside a repository gives the same warning as `:cd <path>` |
| `<Esc>`, `<C-c>` | Close the picker |

## Mouse

| Event | Action |
|---|---|
| Wheel | Scroll the pane under the pointer. With wrap on, in the diff body and in a text view, it scrolls by 3 screen rows |
| Shift and wheel, horizontal wheel | Move the body to the left or to the right, with the step and the limits of the move keys (see "Move to the left and to the right"). Only the body moves, not the tree and not the legend. With wrap on, in the diff body and in a text view, it does nothing |
| Click | Move the focus to the pane and the cursor to the row or line. A click on any row of a wrapped line puts the cursor on that line |
| Double click | Same as `<CR>` |
| Drag | Select free text in one pane. The release of the button copies the text. It copies the cells of the screen, so a wrapped line copies as several lines, each with the cells of its gutter and its indent (a known limit). Use the yank keys to copy the lines of the file |
| Shift and drag | The selection of the terminal itself |

## Raw git command

`!` opens the prompt with the sign `!`. It has its own history. The command gets your normal environment, plus the variables below.

- `!<text>` runs `sh -c "git <text>"` in the root of the worktree, with no terminal, and shows the output in a floating window.
- `!!<text>` runs the same command with the terminal, for an editor, a pager or a prompt. After the command, any key returns to `g9t`.

At the end of each form, `g9t` refreshes all views.

| Variable | Value | Has a value in |
|---|---|---|
| `HASH` | Full hash of the commit under the cursor | Commit, branch, tag and stash tables |
| `REF` | Branch, tag or `stash@{n}` under the cursor | Branch, tag and stash tables |
| `FILE` | File path, relative to the repository root | File tree, diff body, review view (the comment under the cursor) |
| `RANGE` | Lines on the `compare` side: `12` or `12-34`. Same rule as `yr`. In the review table: the lines of the comment | Diff body, review table |
| `BASE`, `COMPARE` | The two sides of the diff | Diff view, when the side is a ref |
| `BRANCH` | The current branch | All views, when `HEAD` is not detached |
| `UPSTREAM`, `REMOTE` | Upstream of the current branch, and its remote | All views, when an upstream exists |
| `HASHES` | Hashes of the selection, oldest first, separated by spaces | Commit table |
| `FIRST`, `LAST` | Oldest and newest commit of the selection | Commit table |
| `FILES` | Files of the selection, one for each line | File tree |

With `!!`, `<C-c>` and `<C-\>` stop the command, not `g9t`. A signal that ends the wrapper shows `stopped by a signal`. In the keys view, `!` uses the variables of the nearest view below it. A used variable without a value gives a warning, and the command does not run. A variable in single quotes, after `\`, or as `$$` is not used. `g9t` removes each variable without a value from the environment.

## TUI commands

`:diff [<base> [<compare>]]` (with no argument, it opens the changes view), `:changes` (the same view), `:branches`, `:tags`, `:commits [<ref>]`, `:stash`, `:pr`, `:mr`, `:review [clear [all]]`, `:remotes`, `:theme [<name>] [<mode>]` (with no argument, it opens the theme picker), `:cd [<path>]` (with no argument, it opens the directory picker), `:cd -`, `:keys`, `:views`, `:q`. `:help` does not exist. `:pr` always runs `gh` and `:mr` always runs `glab`.
