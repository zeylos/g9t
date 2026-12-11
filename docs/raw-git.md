# Raw git command

Press `!` to open the prompt for a raw git command. It has its own history. A raw git command has no confirmation.

- `!<text>` runs `sh -c "git <text>"` in the root of the worktree, in the background, with no terminal. The output shows in a floating window while the command runs. The window stays open after the end. Press `<Esc>` or `q` to close it.
- `!!<text>` runs the same command with the terminal of `g9t`: an editor, a pager, `add -p`, a credential prompt. When it ends, `g9t` shows `g9t: exit code <n>. Press a key to return.`

In both forms, the message row shows `git <text>: exit code <n>` at the end, and `g9t` refreshes all views.

The window has these keys: `j`, `k`, `<C-d>`, `<C-u>`, `gg`, `G` and the wheel scroll. `y` copies the output. `<C-c>` stops the command, not `g9t`. The window keeps the last 10,000 lines or 2 MB. A command in the window has no stdin and no terminal. An editor or a prompt fails at once, and the window then tells you to run the command with `!!`.

These variables are in the environment of the command:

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

- The text can use `$NAME` or `${NAME}`. When a used variable has no value in the view, `g9t` shows a warning and does not run the command.
- `g9t` removes each variable without a value from the environment, also when your shell exports it.
- A path can contain a space: write `"$FILE"`. `$FILES` has one path for each line.
- `?` lists the variables with their present values, in the rows with `git prompt` in the column `WHERE`. In the keys view, `!` uses the variables of the nearest view below it.
- A variable in single quotes, after `\`, or as `$$` is not used.
- With `!!`, `<C-c>` and `<C-\>` stop the command, not `g9t`. If a signal ends the wrapper, the message row shows `stopped by a signal`.

Examples: `!status`, `!!commit`, `!show --stat $HASH`, `!log $FIRST..$LAST`, `!diff $BASE $COMPARE -- $FILE`.

`g9t` removes `GIT_CONFIG` from the environment of each git command that it runs by itself. A `!` command keeps the variable.
