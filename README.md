# g9t

`g9t` is a terminal user interface for git, in the style of k9s.
It shows diffs, branches, tags, commits, stash entries and remotes.
You write comments on the lines of a diff and copy them as a prompt for a coding agent.
You run `g9t` on your host machine next to an agent that works in a sandbox.

## What g9t does

- It shows these views: diff, branches, tags, commits, stash entries and remotes.
- It shows the open pull requests (`:pr` runs `gh`) and merge requests (`:mr` runs `glab`), and reviews them.
- It keeps a local review: comments on diff lines, a draft file, and a prompt for an agent.
- It runs git operations: stage, unstage, discard, commit, push, fetch, reset authors, reword, interactive rebase, delete branches and tags, drop stash entries, fetch one remote, and remove remotes.
- It has a yank menu, mouse selection, search, filter, syntax colours, and a refresh when files change.

## One screen

This is the diff view at 100 columns, with one comment card. This capture does not show the file tree on the right.

```text
Base:    index
Compare: working tree (feat/log)
View:    diff(5)
Review:  1 draft
────────────────────────────────────────────────────────────────
   1   1   package git
   2   2
   3   3   import "fmt"
   4   4
   5   5   // Log prints a line.
   6   6   func Log(msg string) error {
   7   7       if msg == "" {
   8   8           return fmt.Errorf("empty message")
   9   9       }
  10     -     fmt.Println(msg)
|     10 +     fmt.Println("log2:", msg)
| 11  11       return nil
> ╭─ draft · L10-11 · 0s ──────────────────────────────────────╮
  │ Return the error. Do not log it here.                      │
  ╰────────────────────────────────────────────────────────────╯
  12  12   }
```

## Install

You need git 2.30 or later. The binary has no cgo. Use one of three ways.

1. Download the archive for your system from the GitHub releases page of `zeylos/g9t`. Verify it with `checksums.txt` from the same page. Extract the archive and put `g9t` in a directory of your `PATH`.
2. Build it with Go 1.26 or later:

   ```sh
   go install github.com/zeylos/g9t@latest
   ```

3. Run the container image:

   ```sh
   docker run --rm -it --user "$(id -u):$(id -g)" -v "$PWD":/repo ghcr.io/zeylos/g9t
   ```

   The container image contains `git` but not `gh` or `glab`, so `:pr` and `:mr` do not work in the container.

`CHANGELOG.md` lists the changes of each release.

To build from the source, run `make build`. The command writes the binary `./g9t`.

## Start

```sh
g9t [directory]
g9t --version
g9t --help
```

`g9t` shows the repository of `directory`. The default is the current directory.
The first screen is the diff view of the unstaged changes: `base` is the index and `compare` is the working tree.
The body shows the first changed file. The file tree shows all changed files.
The title of the file tree shows two tabs, `Unstaged - 1   Staged - 2`. Press `2` to see the staged changes and `1` to go back.
Press `?` to see the keys. To quit, type `:q` and press `<CR>`, or press `<C-c>`. `:q` while an action runs asks `Stop <action> and quit?`.

## The model

- `base` is the side that a diff starts from. `compare` is the side with the changes. This is the sense of GitHub.
- A side is the working tree (`WORKTREE`), the index (`INDEX`), or a ref.
- A ref on the `base` side means the merge base of that ref and the `compare` side.
- In the legend, `working tree (feat/log)` and `index (feat/log)` show the side first and the current branch in brackets.
- The legend at the top shows `Base`, `Compare`, the view stack (`View`) and the comment counts (`Review`).
- The legend shows the key hints in at most 5 columns: the interface keys (`:`, `!`, `<Tab>`, `?`), the read actions, the search actions, the extra actions of the view, and the git actions that write. See [docs/keys.md](docs/keys.md). When the width is too small, the value of the context gives way down to 10 cells, then the legend drops the columns from the right. The diff view with body focus shows its 5 columns from 99 cells in the unstaged view, 101 cells in the staged view, and with the cursor on a comment card 96 cells in the unstaged view and 98 cells in the staged view. `<Tab>` shows only when the file tree can take the focus.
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

## Views and TUI commands

Press `:` to open the prompt. `<Tab>` accepts the ghost completion of a command, a ref, a theme name or mode, a directory name for `:cd`, or `:review clear` and `:review clear all`.

| TUI command | Result |
|---|---|
| `:diff [<base> [<compare>]]` | Shows a diff. Without an argument: `INDEX` against `WORKTREE`. |
| `:diff <base>` | `compare` is `WORKTREE`. |
| `:branches` | Shows the branch table. |
| `:tags` | Shows the tag table. |
| `:commits [<ref>]` | Shows the commits of `HEAD` or of the ref. |
| `:stash` | Shows the stash entries. |
| `:pr` | Shows the open pull requests of the GitHub repository. It always runs `gh`. |
| `:mr` | Shows the open merge requests of the GitLab project. It always runs `glab`. |
| `:review` | Shows the comments of the local review, or of the pull request when a pull request view is open. |
| `:review clear` | Removes all sent comments, after a confirmation. |
| `:review clear all` | Removes all comments, after a confirmation. |
| `:remotes` | Shows the remotes of the repository. |
| `:theme` | Opens the picker `Themes` (see the section on the configuration). |
| `:theme <name>` | Selects the theme: `github` or `opencode`. |
| `:theme <mode>` | Selects the mode: `auto`, `dark` or `light`. |
| `:theme <name> <mode>` | Selects the theme and the mode, in any order. |
| `:cd` | Opens a directory picker (see `docs/keys.md`). It starts in the parent of the repository, with the cursor on the repository. |
| `:cd <path>` | Moves `g9t` to the git repository that contains the path. The path can have spaces, a leading `~` and a relative form, from the repository root. |
| `:cd -` | Moves `g9t` back to the repository before the last `:cd`. |
| `:help` | Pushes the help view. |
| `:views` | Pushes the table of the views. |
| `:q` | Ends `g9t`. |

The views table lists each command that opens a view, with a short text. The table has the columns `VIEW` and `DESCRIPTION`. The rows are in this order: `diff`, `branches`, `tags`, `commits`, `stash`, `pr`, `mr`, `review`, `remotes`, `help`. The row `pr` shows only when `gh` is on your `PATH`, and the row `mr` shows only when `glab` is on your `PATH`. `<C-a>` or `:views` opens it. Press `<CR>` on a row to open the view, as when you type the command with no argument. Press `/` to filter and `<Esc>` to go back. The table has no file tree, and it uses the full width of the body: the tree of the view below comes back after `<Esc>`. `<C-a>` opens no table in the prompt, in the search bar or in a text box, where it moves the cursor to the start of the line. It does nothing in a confirmation or in the theme picker. In a menu, such as the yank menu, it closes the menu, as each key that is not a menu key does, and it opens no table.

Examples: `:diff main`, `:diff HEAD INDEX` (the staged changes, the same view as `2` in the unstaged view), `:diff v0.1 v0.2`, `:commits main`.

## Pull requests and merge requests

The command selects the tool. `:pr` shows the open pull requests of a GitHub repository and always runs `gh`. `:mr` shows the open merge requests of a GitLab project and always runs `glab` (version 1.80 or later). The two commands give the same table.
Each tool needs a login. Run `gh auth login` or `glab auth login` once.
`g9t` shows a warning when the tool is missing. It shows an error when the tool has no login or when the host answers with an error. It shows the full text of the error in the output view.

How the command works:

- `g9t` reads the URL of the remote `origin`. It takes the host and the repository path from the URL, and gives them to the tool. It does not read the host name to find the kind of the forge, and no option selects it.
- The views table shows the row `pr` only when `gh` is on your `PATH`. It shows the row `mr` only when `glab` is on your `PATH`. The check runs each time the table opens. The commands `:pr` and `:mr` always work in the prompt. Without the tool, `:pr` shows `gh is not installed` and `:mr` shows `glab is not installed`.
- An http or https URL with a port that is not the default gives an error. An ssh URL loses its port. A URL with no host and no repository path gives `g9t cannot read a host and a repository from the URL of the remote origin.`
- `:pr` needs a path with two parts (`owner/name`). With another path it shows `The repository path <path> is not a GitHub path (owner/name). If the remote is a GitLab, use :mr.`
- When you use the wrong command, the message row shows an error and the output view ends with a hint line. `:pr` in a GitLab clone: `gh` has no login for the host, the error is `gh has no login for <host>. Run: gh auth login --hostname <host>`, and the last line is `If the remote is a GitLab, use :mr.` `:mr` in a GitHub clone: the last line is `If the remote is a GitHub, use :pr.` It shows when `glab` has no login for the host (HTTP 401), and when the host answers the first request with HTTP 404, and when the answer is not JSON. Each other answer (for example 403, 429 or 502) shows the error of the host with no hint.
- `<C-l>` in the table loads the table again with the same tool. The poll and the focus refresh do not load the table, because each load is a request to the forge.

Safety: `gh` sends a credential only to a host that it has a login for. `glab` sends a token only to its default host (`GITLAB_HOST`, the key `host` of its configuration, else `gitlab.com`) or to a host of its configuration file. `g9t` removes `GH_ENTERPRISE_TOKEN` and `GITHUB_ENTERPRISE_TOKEN` for a host that is not `github.com` or `*.ghe.com`. It also removes `GH_HOST`, `GH_REPO` and `GITLAB_REPO`, which select a host or a repository. It keeps `GH_TOKEN`, `GITHUB_TOKEN`, `GITLAB_TOKEN` and `GITLAB_HOST`, and the tools decide where these go: `gh` uses its token variables only for `github.com` and `*.ghe.com`. So a `GITLAB_HOST` that names the host of the remote makes `glab` send `GITLAB_TOKEN` to that host. That is the purpose of the variable.

Other facts: `:pr` on a host with no `gh` login sends no request, because the check `gh auth token --hostname <host>` is local. `:mr` on a host with no `glab` login sends one request, `GET /api/v4/user`, with no credential. A host that answers that request as a GitLab gets the later requests, and a submit then sends the text of the review to it, with no credential. `g9t` sets `GLAB_SEND_TELEMETRY=false` for each call, so `glab` sends no usage data to the host. No option changes this.

Example for a self-hosted GitLab: run `glab auth login --hostname <host>`, then run `:mr` in the clone. No configuration is needed.

The table has the columns `NUMBER`, `TITLE` (a draft has the prefix `Draft: `), `AUTHOR`, `BRANCH`, `STATE` and `AGE`. `STATE` is `approved`, `changes`, `review` or empty. On GitHub it also shows the checks: `✓`, `✗` or `…`.
`TITLE` is the flexible column: it takes the width that the other columns leave. The other columns keep their natural width, up to 16 cells for `AUTHOR` and 24 cells for `BRANCH`. `TITLE` gets at least 30 cells. When the table is too narrow for that, it hides `BRANCH`, then `AUTHOR`. `NUMBER`, `TITLE`, `STATE` and `AGE` always show. At 80 columns the table shows all six columns; at 60 columns it shows `NUMBER`, `TITLE`, `STATE` and `AGE`.
It lists 100 pull requests at most, the newest update first. The table has no file tree.

| Key | Action |
|---|---|
| `<CR>` | Fetch the head of the pull request and show its diff. |
| `c` | Fetch the head and show the commits that are in the pull request and not in the target branch. |
| `s` | Show the description. |
| `y` | Yank menu: `yu` the URL, `yn` the number, `yb` the head branch. |
| `/`, `V` | Filter the rows, select rows. |

`<CR>` runs `git fetch --no-tags --no-write-fetch-head <remote>` with two refspecs: the head into `refs/g9t/pr/<remote>/<number>`, and the target branch into `refs/remotes/<remote>/<branch>`.
The option `--no-write-fetch-head` needs git 2.29 or newer. With an older git, the fetch fails and the message row says so. `FETCH_HEAD` keeps the value of your last fetch.
As in a normal `git fetch`, opening a pull request updates the remote-tracking ref of the target branch. The working tree, the index, `HEAD` and your branches do not change.
The `<remote>` in the ref name is the remote name with each character outside `A-Z a-z 0-9 - _` written as `%XX`. `g9t` does not delete `refs/g9t/pr/<remote>/<number>`. `!for-each-ref refs/g9t` lists the refs.
The ref only keeps the objects alive and serves your own git commands. `g9t` reads the diff, the commit table and the submit with the hash of the head and the hash of the target branch that the fetch gave. Another `g9t` process that moves the ref does not change an open view.
The fetch is a write action: one runs at a time, and the message row shows `Fetch #12...`. The diff view shows the changes of the head against the merge base with the target branch.

While a pull request view is open, the review is the review of that pull request. The draft file is `<git-common-dir>/g9t/pr-<remote>-<number>.json`. A draft file that the other command made does not load. `:mr` on a file of a GitHub pull request review gives `The draft file <path> is a GitHub pull request review. Move or delete it to start a GitLab merge request review of <host>/<repo>.` `:pr` on a file of a GitLab review gives the same text with the words exchanged. In that state, `g9t` loads nothing, sends nothing and writes nothing.
The `Review` row of the legend shows `#12: 2 draft`. A comment on a line of the head has the source `commit` with the hash of the fetched head and the ref `pr-head`.
`Sa` copies the draft comments as an agent prompt with the header `Review of pull request #12 (`head` into `base`).`
The comments of a pull request show only in the views of that pull request. `<Esc>` back to the table gives the review of the working tree again.

### Threads of the forge

The diff view of a pull request loads the review threads of the forge when it opens, and again when you press `<C-l>`. The poll of 2 s does not load them. The `Review` row shows `#12: 2 draft, 3 threads`.

- A thread with a line on the fetched head shows as one card below its line. A thread on a removed line shows below that line, by its number in the old file. The card has its own border colour. The header is `thread · L12-14 · alice · 2h`, with the flag `resolved` when it applies. The body lists each comment with its author and age.
- A thread is read only. `e`, `r` and `<C-x>` on a thread card show the warning `This thread is on the forge. g9t does not change it.` `yt` copies the thread with its authors. `yf` copies the file path. `]` and `[` stop on thread cards.
- `c` on a thread card writes a new draft comment on the same lines. There is no reply and no "resolve thread" action.
- An outdated thread, a file thread, and a thread on a file that is not in the diff have no card. They show only in the `:review` table, with the state `thread outdated`, `thread file` or `thread`. `<CR>` on an outdated thread or a file thread opens its file. `<CR>` on a thread whose file is not in the diff of the pull request opens the thread as a text view. `s` shows the whole thread as text.
- When the forge reports another head than the fetched one, the message row shows `The pull request has new commits. Press <CR> on it in the table to fetch it again.` (`merge request` on GitLab). All threads count as outdated then. GitLab reports the head only when the merge request has at least one thread on a diff line.
- When the load fails, the message row shows the first line of the error as a warning. A failed load never opens a view. The earlier threads stay, and the `Review` row marks them: `#7: 2 draft, 11 threads (not current)`. `<C-l>` in the diff view or in the `:review` table loads again. A good load removes the mark.

A draft comment gets the flag `not in diff` when its lines are not in one hunk of the diff with 3 context lines between the merge base and the head. A comment on a range that starts in one hunk and ends in another one has the flag too: g9t keeps the whole range, and the comment goes into the main text with its range, so no information is lost. A forge does not accept such a comment inline. The comment goes into the main text of the review at the submit. The flag shows in the card header (`draft · L40 · 2m · not in diff`) and in the column `STATE` of `:review`. It never shows in a review of the working tree.

### Submit a review to the forge

In a pull request view, the submit menu `S` has three more keys. They send the draft comments to the forge with your login. This action is public.

| Key | Verdict | GitHub | GitLab |
|---|---|---|---|
| `Sc` | Comment | `COMMENT` | `reviewed` |
| `Sp` | Approve | `APPROVE` | approval after the publish |
| `Sx` | Request changes | `REQUEST_CHANGES` | `requested_changes` |

The steps:

1. `g9t` refuses at once (nothing is sent) when a write action runs, when the draft file has an error, or when no pull request is open.
2. `Sp` and `Sx` on your own pull request give `You cannot approve your own pull request` or `You cannot request changes on your own pull request` (`merge request` on GitLab).
   `Sp` and `Sx` read your login on each use, with the message `Checking the login...`. `g9t` does not keep the login.
   The check is a waiting state with no box. The text and editing keys that you type meanwhile are kept (4096 bytes at most) and go to the main text box when it opens. A kept `<C-s>` or another command key is dropped, with the note: you must look at the box before you save. `<Esc>` or `<C-c>` cancels the check and drops the keys. When the check ends with a refusal or a failure, `g9t` drops the kept keys and the message ends with `The typed keys were dropped.`
3. A text box opens with the title `Review of #12: comment` (or `approve`, `request changes`). The text is the main text of the review. `<C-s>` continues. `<Esc>` cancels, and the next submit of this pull request offers the text again. A box with a changed text asks `Close the box? The text stays for the next submit.` The text stays for the session, also after `<C-l>` in the table. `g9t` does not save it to disk.
   After `<C-s>` the box stays open with the message `Preparing the review...`. The box takes no text while it saves: `g9t` keeps your keys (see below). `<C-c>` cancels the preparation, drops the kept keys and returns to the box. When the plan fails, the box stays open with its text and the message row shows the error.
   Before the confirmation, `g9t` checks the review with the rules of the forge, with no request. GitLab refuses a line that starts with `/` here: the box stays open and the message row shows the reason.
   When the plan is ready, the confirmation replaces the box. The keys that you typed while the box was saving never go to a confirmation: `g9t` drops them and says so. No input state is replaced by another one: when a plan or a login result arrives and another input is open, `g9t` drops the submit and shows `The submit was cancelled: another input was open.`
   Typed keys never go to another receiver than the one that you expect. A short busy state that `g9t` opened keeps your keys (256 keys at most). After a good save, `g9t` replays only these keys: the motions (a two-key motion such as `gg` or `za` replays when both keys are kept), `N`, `c`, `e`, `S` (only as the last kept key, or when the next kept key is `c`, `p` or `x`), the verdict keys `c`, `p`, `x` of the submit menu, and the text that goes into a box that a replayed key opened (`<C-s> S c Please check.`). Any other key (`<C-x>`, `r`, `R`, `P`, `<C-p>`, `C`, `f`, `s`, `u`, `1`, `2`, `!`, `:`, `<CR>`, `<Esc>`, `<C-s>`, `y`, `n`, `<Tab>`, `<Left>`, `<Right>`, `<S-Tab>`, `h`, `l`, `a`) ends the replay (`h` is the exception when the file tree has the focus: it closes the directory): it and the keys after it are dropped, with the note `The typed keys were dropped.` A first key of a two-key sequence ends the replay too, when no second key follows or when the sequence is not an allowed action. `<C-c>` in a saving box is not kept: it asks `Stop <action>?` when an action runs, else it quits. After a failed save, `g9t` drops all kept keys and the box keeps its text. A replay never answers a confirmation and ends when it starts a load or a write action. A review key (`c`, `e`, `r`, `S`, `<C-x>`) that you type while a pull request view still loads, or before the draft file is read, waits too, and so do the keys after it. `<Esc>` drops them.
   `Sp` accepts an empty text. `Sc` and `Sx` need a text or a draft comment: `The review has no comment and no text`. With draft comments and no text, `g9t` sends `Review from g9t.`.
4. The confirmation `Submit the review?` shows the forge, the pull request, the verdict, the number of inline comments, and the number of comments that go into the main text. The buttons are `Cancel` and `Submit`. The focus starts on `Cancel`, so the default answer is no.
5. `y` sends the review as one write action: `Submit review...`. There is no retry. `<C-c>` asks to stop it. `:q` asks `Stop Submit review and quit?` with one more line: `The review can already be on the forge. Check it before you submit again.`
   Just before the request, `g9t` reads the draft file again. When a planned comment changed or is gone, nothing is sent and the message row shows `The comments changed. Submit again.`
   While the stop question is open before the write request starts, `g9t` holds the write. The buttons are `Continue` and `Stop`. The focus starts on `Stop`, because a stop sends nothing. `y` or `<CR>` on `Stop` stops with nothing sent: `Submit review: stopped. Nothing was sent.` `n` or `<CR>` on `Continue` lets the submit go on. `<Esc>` does nothing: the question stays open and the write stays held. The panel shows no `esc` text. When the write request already runs, the question does not hold it.
   When the submit ends while the stop question is open, the question turns into a notice `Submit review: ended` with one button `OK`. `y`, `n`, `<CR>` or `<Esc>` closes it, then the result shows.

A comment goes on its line only when the line is in the diff of the pull request (with 3 lines of context) and the comment belongs to the head of the pull request or to the removed lines of the merge base.
Each other comment is not in the diff. It goes into the main text with its reference. The confirmation shows how many.

Results:

Each end of a submit gives a result that stays readable. The message row shows the short line and keeps it until the next key press (there is no time limit). Each outcome that is not a plain full success also opens a text view `Submit review` with the full result: the pull request, the verdict, the counts, the URL, what was sent, what failed and what you must do. A partial result lists both. When an input is open at the moment of the result, `g9t` shows the result as soon as the input closes. A submit that you stopped, and that was done in fact, shows the success.

- Success: each draft comment that still has the sent text becomes `sent`. A comment that you edited during the request stays a draft: `<n> comments changed during the submit. They stay drafts.` The text draft is cleared, and the message row shows `Review sent: #12 approve, 3 inline comments` with the URL of the review. `g9t` keeps the URL for the session: `yu` in the diff view and in the `:review` table of the pull request copies the URL of the last sent review.
- After a full success, `g9t` loads the threads again. When that load works, it removes the inline comments that went to the forge from the draft file: the forge has them as threads now, and they must not show two times. When the load fails, they stay `sent` until a later load works. Comments that went into the main text and comments that `Sa` marked as `sent` stay.
- A step failed: the draft file does not change. The message row shows the first line of the error. The result view shows the full text. When the pull request has new commits, fetch it again from the table.
- GitLab only: `The comments are published. The approval failed: ...` marks the comments as `sent`. A new `Sp` sends only the approval. `The merge request is approved. The text was not posted: ...` keeps the text draft. `g9t` remembers for the session that this head is approved: a new `Sp` with a text sends only the text (`The merge request is already approved. Only the text is sent.`), and a new `Sp` with no text and no inline comment sends nothing (`The merge request is already approved.`). These two texts appear only when the failed step has a proof of failure (see below). With no proof, the step can have worked: `The comments are published. The result of the approval is not known: <cause>. Check the merge request on GitLab. Then approve on the web page or press Sp again.` and `The merge request is approved. The result of the text is not known: <cause>. Check the merge request on GitLab before you post the text again.` In the second case, `g9t` keeps the text draft and the approval memory, so a new `Sp` can send the text after your check. Do not post the text again before you check: the text can already be public.
- A write request is a definite failure only with a proof that it did not take effect: a 4xx answer of the forge, a missing login, a missing tool, a tool that did not start, or a stop before the tool started. A 5xx answer (for example 502 or 504) is no proof: a proxy can send it after the forge stored the change. A stop before the tool starts shows as `Submit review: stopped. Nothing was sent.` A time limit before the tool starts shows as `The forge did not answer in time.` In both cases nothing was sent.
- A tool did not start (for example, the file has no permission to run): the message row shows `gh did not start: <cause>` or `glab did not start: <cause>`. The request was not sent, so this is a plain failure and not an unknown result. The draft file does not change. Fix the tool and submit again. On GitLab, a start failure of a later request proves only that this request did not go out. After the publish, the approval failure shows as `The comments are published. The approval failed: glab did not start: <cause>. Approve on the web page or press Sp again.` After the approval, the text failure shows as `The merge request is approved. The text was not posted: glab did not start: <cause>. Post the text on the web page.` Before the publish, `g9t` deletes its draft notes. When a delete fails, the message is `<cause>. <n> draft notes stay on GitLab. Delete them in the merge request.` Three more cases exist. First, a create request ended with no proof and two listed drafts match it: `g9t` deletes neither and reports one draft as left. Second, the list of draft notes fails: the message is `<cause>. Some draft notes can stay on GitLab. Delete them in the merge request.` Third, a create request ended with no proof and no listed draft matches it: GitLab can store the draft later, so the message adds `A draft note can stay on GitLab. Delete it in the merge request.` When a delete of a known draft also fails, the message is `<cause>. <m> draft notes stay on GitLab. One more draft note of the lost request can show later. Delete them in the merge request.` In each case the failure is definite, because a draft note is private.
- GitLab only, a second check: just before the publish, `g9t` lists the draft notes again. When the list shows a draft that is not from this submit, `g9t` deletes its own draft notes, sends nothing, and shows the same text as for a pending draft comment. When a delete of its own draft note fails too, the message does not advise a publish: `You have <n> pending draft comments on this merge request on GitLab. <m> draft notes stay on GitLab, and g9t sent them. Do not publish the draft comments on the web page: GitLab then publishes them too. Delete the draft notes of g9t, or delete all the draft notes. Then submit again.` When the list fails, `g9t` deletes its own draft notes by id, sends nothing, and the message is `g9t could not check the draft notes and sent nothing: <cause>. Some draft notes can stay on GitLab. Delete them in the merge request.` The check makes the time window short but does not close it: a draft that you add on the web page after the check goes public with the review. Do not add draft comments on the web page during a submit.
- The result is not known: the request ended with no proof of failure (a stop, a time limit, or a lost connection after the start of the write, or a 5xx answer). The message row shows `The result is not known. Check the pull request on the forge before you submit again.` (`merge request` on GitLab). With a forge answer, the message starts with it: `gh: Bad Gateway (HTTP 502). The result is not known. Check the pull request on the forge before you submit again.` The result view says `Result: the result is not known.` and `The forge can have the review.`, adds `Reason: <cause>` when the cause is not a stop or a time limit, and ends with `What to do:`, `- Check the pull request on the forge.`, `- Do not submit again before you check.` and `g9t does not send the review again.` The draft file does not change. Check the forge first.
- GitLab only, the result is not known after the publish: when the request that publishes the draft notes ends with no proof of failure, the result is not known, also when the list shows all the draft notes and each delete works. The reason: the publish of GitLab is not atomic. GitLab creates the public notes one by one and deletes the draft notes only after it created all of them, so some notes can be public while all draft notes still exist. The only success is: no forge answer and no draft note of this submit left. `g9t` deletes only the draft notes of this submit: the ids that the create answers gave, and one listed draft with an unknown id when its text and its place equal the note of a create request that ended with no proof. It never deletes a draft note that you added on the web page. A draft note of yours does not change the result. The message row shows `The result is not known. Check the merge request on the forge before you submit again.` With a forge answer, the message row starts with it, for example `glab: 502 Bad Gateway (HTTP 502). The result is not known. Check the merge request on the forge before you submit again.` The result view adds `The forge did not find the draft notes of g9t. The review is probably public.` when a delete finds no draft note (HTTP 404), and `g9t could not delete <n> draft notes. Check them on the forge.` when a delete fails. Look at the merge request on GitLab, delete the draft notes that stay, and only then submit again. The inline comments stay drafts in the draft file.

GitLab specifics: a pending draft comment on the web page blocks the submit (publish or delete it first). A comment or main text with a line that starts with `/` is refused, because GitLab runs it as a command.
A range goes to its last line, and its text starts with `Lines <start>-<end>:`. On the Free tier GitLab can store `Sx` as `reviewed`.

`Sa` marks the comments as `sent`, like a submit. Copy with `yt` first when you want to send the same comments to the forge after that.

## Raw git command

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
- `?` lists the variables with their present values. In the help view, `!` uses the variables of the nearest view below it.
- A variable in single quotes, after `\`, or as `$$` is not used.
- With `!!`, `<C-c>` and `<C-\>` stop the command, not `g9t`. If a signal ends the wrapper, the message row shows `stopped by a signal`.

Examples: `!status`, `!!commit`, `!show --stat $HASH`, `!log $FIRST..$LAST`, `!diff $BASE $COMPARE -- $FILE`.

`g9t` removes `GIT_CONFIG` from the environment of each git command that it runs by itself. A `!` command keeps the variable.

## Keys

`?` in the program lists the keys of the view that shows. [docs/keys.md](docs/keys.md) has the same lists.

Global keys:

| Key | Action |
|---|---|
| `:` | Open the prompt for a TUI command |
| `!` | Open the prompt for a raw git command |
| `?` | Push the help view |
| `<C-a>` | Push the table of the views |
| `<Esc>` | Go back one level. It never changes the pane: a view that you left with the tree focused comes back with the tree focused, and a new view opens on the body. |
| `<Tab>` | Move the focus to the other pane |
| `t` | Hide or show the file tree |
| `<C-l>` | Refresh all views |
| `<C-c>` | End `g9t`. It does not quit while a confirmation or the theme picker is open |
| `y` | Open the yank menu |
| `V` | Start or stop a selection |
| `1`, `2` | Show the unstaged view (`1`) or the staged view (`2`). They change the view only in the unstaged view and in the staged view. In each other view, they show a warning. |
| `C` | Commit the staged changes. A text box opens for the message. It works only in the unstaged view and in the staged view. |
| `P` | Push the branch |
| `<C-p>` | Force push the branch, after a confirmation |
| `f` | Fetch. In the remotes table: fetch the remote of the row, or the remotes that `V` selects |

Commit, push and fetch:

- `C` works only in the view of the unstaged changes and in the view of the staged changes. In each other view, `g9t` shows the warning `Commit works in the views of the unstaged and the staged changes (:diff)` and opens nothing. The commit belongs to the stage action that you did just before, so you see the staged changes when you commit.
- `C` checks the index first. With no staged change, `g9t` shows `Nothing staged`. Else a text box opens. `<C-s>` checks the index again, then commits. With no staged change, it shows `Nothing staged` and the box stays open. `<C-e>` opens the editor. `<Esc>` on a box with a changed text asks first: `Close the box? The text stays as a draft.` `g9t` keeps the text until a commit succeeds, so a failed hook does not lose it. `g9t` passes no signing option and no `--no-verify`: your git config decides.
- `<C-a>` in the commit box amends the last commit with the staged changes: `git commit --amend --no-edit --cleanup=verbatim`. It asks for no confirmation. The hooks run. The text in the box is not used: it stays as the draft. g9t does not edit the message. Git removes blank lines at the start of the message, a `prepare-commit-msg` or `commit-msg` hook can change it, and git can encode it again when the encoding settings differ. `g9t` refuses, and the box stays open, when a rebase, merge, cherry-pick, revert or bisect runs (`A rebase or a merge is in progress`), when `HEAD` has no commit (`No commit to amend`), when `HEAD` is a merge commit (`The last commit is a merge commit. g9t does not amend it.`), when nothing is staged (`Nothing staged`), when an action runs (`A git command runs`), and when the terminal is too small. A detached `HEAD` is allowed. Directly before the amend, `g9t` checks again that no operation runs, that `HEAD` and the current branch are as at the check, and that the index still has changes. A difference amends nothing: `The history changed. Try again.` for `HEAD` or the branch, `Nothing staged` for the index, `A rebase or a merge is in progress` for an operation. The result is `Amended <short hash> <subject>`. When the old commit is on the upstream, the result is a warning: `Amended <short hash> <subject>. The old commit is on the upstream: a normal push will fail.` Only a key that you press in an open commit box starts the amend. `g9t` drops a kept or replayed `<C-a>` with the note `The typed keys were dropped.` A `<C-a>` that you press after `C` and before the box shows is the global key: it opens the views table, then the commit box opens over it, and no amend runs. The key does nothing in the first 0.3 seconds after the box opens, while the box saves, and while a question is open. In the commit box, `<C-a>` does not move the cursor to the start of the line. Use `<Home>`. To undo an amend, run `git reflog` and find the reflog entry before the amend. Then run `git reset --soft HEAD@{1}`. `HEAD@{1}` is correct only directly after the amend.
- `P` runs `git push` to the destination that git names: `push.default`, `remote.pushDefault` and `branch.<name>.pushRemote` decide. When git has no single destination, `g9t` shows the reason as a warning and pushes nothing. A branch with no upstream and one remote asks to push with `--set-upstream`. With `push.autoSetupRemote` set, a plain push of a branch with no upstream asks the same first-push confirmation, with the remote that git uses. With no remote, `g9t` shows `No remote`. With several remotes, it shows a warning and the command to type.
- `C`, `P`, `<C-p>` and `f` give `A git command runs` while another action runs. `P`, `<C-p>` and `f` work in each view.
- `<C-p>` runs `git push --force-with-lease --force-if-includes` after a confirmation. The push fails when the remote has commits that you did not fetch. The legend does not show this key.
- `f` runs `git fetch`. In the remotes table, `f` runs `git fetch --multiple --end-of-options <name>...` for the remote of the row, or for the remotes that `V` selects, also for one remote (see "Remotes"). In the help view over the remotes table, `f` is the plain `git fetch`. `g9t` never fetches by itself.
- These actions run with no terminal. A passphrase prompt or a credential prompt fails at once. Use `!!commit` or `!!push` then: the raw git prompt gives git the terminal.
- The legend shows the git write actions in its last column. In the unstaged view and in the staged view, column 5 shows `C`, `P`, the key of the other view (`<2> staged` or `<1> unstaged`), then `s` or `u`. In each other diff view, it shows `P` and `f`. In column 4 of the branch table, it shows `p`, `s`, `<C-r>` and `<C-x>`. In column 4 of the commit table, it shows `r`, `R` and `<C-r>`. These keys show only when the table body has the focus. The tag table and the stash table show `<C-x>` in row 4 of column 4. The remotes table shows `<CR>` in row 1 and `y` in row 4 of column 2, `/` in column 3, and `f` in row 1 and `<C-x>` in row 4 of column 4. Its write column shows from 76 cells of width, its search column from 61 cells, and its read column from 48 cells. The help view always lists them.

Motion keys (table, file tree, diff body, text view):

| Key | Action |
|---|---|
| `j`, `<Down>`, `k`, `<Up>` | One row or line down or up |
| `gg`, `<Home>`, `G`, `<End>` | First or last row or line |
| `<C-d>`, `<C-u>` | Half page down or up |
| `<C-f>`, `<PageDown>`, `<C-b>`, `<PageUp>` | One page down or up |

Keys to move the body to the left and to the right (diff body, tables, text view). In the diff body and in a text view, they work only when wrap is off (see "Wrap of long lines"). In a table, they always work:

| Key | Action |
|---|---|
| `<Left>`, `H` | Move the body 8 cells to the left |
| `<Right>`, `L` | Move the body 8 cells to the right |
| `0` | Move the body back to the start |

Table keys:

| Table | Key | Action |
|---|---|---|
| All | `/` | Filter the rows |
| All | `<CR>`, `l` | Open the row |
| Branches, tags, commits, stash | `b` | Mark the row as `base`, or remove the mark. `<CR>` on a branch uses the mark as `base` |
| Branches, tags | `c` | Show the commits of the row |
| Tags, commits | `s` | Show the message |
| Commits | `r` | Reword the commit under the cursor |
| Commits | `R` | Reset the authors of the commit or of the `V` selection |
| Commits | `<C-r>` | Start an interactive rebase with the terminal (see "Interactive rebase") |
| Branches | `<C-x>` | Delete the local branch, or the branch on the remote for a remote branch row, after a confirmation (see "Delete branches, tags and stash entries") |
| Tags | `<C-x>` | Delete the local tag, after a confirmation |
| Stash | `<C-x>` | Drop the stash entry, after a confirmation |
| Remotes | `<CR>`, `l` | Show the branches of the remote |
| Remotes | `f` | Fetch the remote of the row, or the remotes that `V` selects |
| Remotes | `<C-x>` | Remove the remote, after a confirmation (see "Remotes") |
| Review | `e` | Edit the comment |
| Review | `r` | Resolve a sent comment |
| Review | `<C-x>` | Delete the comment, after a confirmation |
| Review | `S` | Open the submit menu |

File tree keys:

| Key | Action |
|---|---|
| `/` | Filter the files |
| `<CR>`, `l`, `o` | Open a file in the body, or open or close a directory |
| `h` | Close a directory, or go to the parent |
| `za` | Open or close a directory |
| `J`, `K` | Show the next or previous file (diff view only) |
| `S` | Open the submit menu (diff view only) |
| `s`, `u`, `<C-x>` | Stage, unstage, discard the file or the directory (diff view only) |

Diff body keys:

| Key | Action |
|---|---|
| `J`, `K` | Next or previous hunk. At the end of a file: the next or previous file |
| `/`, `n`, `N` | Search, next match, previous match |
| `z` | Toggle between the full file and the hunks |
| `w` | Wrap the long lines, or cut them with `…` |
| `c` | Write a comment on the cursor line or on the selection |
| `]`, `[` | Next or previous comment card |
| `S` | Open the submit menu |
| `s`, `u`, `<C-x>` | Stage, unstage, discard the hunk under the cursor, or the selected lines |

The diff body has a scrollbar in its last column. The thumb `┃` shows the place of the viewport in the diff, and the track is `│`. When the whole diff fits on the screen, the column stays empty.

The scrollbar is for display only. A click on it selects nothing and moves nothing. A drag on it selects no text. The mouse wheel over it scrolls the diff. With wrap, the position of the thumb is an estimate for the rows that g9t did not draw yet. The estimate becomes exact when you scroll over the rows.

In the diff body, a removed line and the added line that replaces it show the changed parts on a stronger background. The stronger background is the same on the cursor row, in a `V` selection and on the other rows. A search match shows on top of it. There is no stronger background when the two lines are too different, for a line of more than 2000 bytes, for a hunk of more than 2000 lines, and in a terminal with 16 colours or fewer.

Stage, unstage and discard:

- After `s` stages a hunk in the diff body, the cursor goes to the next hunk, as with `J`. At the last hunk of a file, it goes to the first hunk of the next file. At the last hunk of the last file, the cursor stays in the file. After `s` stages selected lines, the cursor goes to the first changed line that remains in the hunk after the selection, or else before it. If no changed line remains, the cursor goes to the next hunk. `s` in the file tree does not use this rule. A key or a click during the stage cancels the move of the cursor, but a horizontal scroll does not.
- `s` and `<C-x>` work in the view of the unstaged changes (`:diff`). `u` works in the view of the staged changes (`:diff HEAD INDEX`). In each other view, `g9t` shows a warning.
- The loop to stage and commit: press `s` to stage a hunk. Press `2` to see the staged changes. Press `u` to unstage an error. Press `1` to go back to the unstaged changes. Press `C` to commit.
- `1` and `2` show the other view in place: the view stack does not grow, and `<Esc>` goes where it went before. The focus stays on the same pane. The new view opens the same file when the other list has it, and else its first file. `1` and `2` are global keys, so that the warning shows in each view, also in a table and in the help view. `2` in the staged view and `1` in the unstaged view change nothing, and give no warning when the view is ready. In each other view, they show `<1> and <2> work in the views of the unstaged and the staged changes (:diff)`.
- The title row of the file tree shows the tabs `Unstaged - 1   Staged - 2` in the two views. The active tab has the style of the title and the other tab is dim. With 16 colours or `NO_COLOR`, the active tab has brackets: `[Unstaged - 1]  Staged - 2`, or ` Unstaged - 1  [Staged - 2]` when the staged tab is active. The tabs need 26 cells, or 27 cells with no painted colours when the staged tab is active. A narrow tree cuts the title with `…`. The mouse does not use the tabs.
- `1` and `2` give `A git command runs` while an action runs. They give `The view is loading.` while the view loads. They never go into the queue of kept keys and they never replay. They drop the kept keys with `The next keys were dropped.`, so that a kept `s` never acts on the other list. A kept or replayed `1` or `2` ends a replay with `The typed keys were dropped.`
- `C` gives `The view is loading.` in each of these cases: a switch (`1` or `2`) is pending; the view on top loads for the first time (also the start view directly after the start of the program, and the view of `:diff` until its data shows); kept motion keys wait for a load. A refresh of a view that is already loaded (the poll, `<C-l>`) does not refuse `C`. When the result of a switch arrives while a text box or a confirmation is open (for example `C`, then `2` before the commit box shows), the switch does not happen: `Switch was cancelled: another input was open.`
- In the file tree, the keys act on the file, on the directory, or on the rows that `V` selects. In the diff body, they act on the selected lines, or on the hunk under the cursor.
- `<C-x>` asks for a confirmation. The dialog names the file or the directory, the number of changed lines, and the untracked files that `g9t` deletes. The buttons are `Cancel` and `Discard`. The focus starts on `Cancel`, so the default answer is no.
- `<C-x>` does not discard a file with a merge conflict. `s` on such a file, in the tree or in the body, stages the whole file and marks it as resolved.
- A hunk or a line patch belongs to the diff that you saw. When the file changed before the action runs, `g9t` shows `The file changed. Try again.` and changes nothing.
- Keys that you type while an action runs, or before its refresh shows the new state, wait in a queue of 64 keys: motions, `J`, `K`, `s`, `u`, `V`, `z`, `w`, `<Tab>`. They run in order when the view is fresh, so `s s s` stages three successive hunks of the same file. When the cursor goes to the next file, `g9t` drops the keys that remain, with the note `The next keys were dropped.` A queued `<Tab>` switches the pane and ends the replay: the keys after it are dropped with the note `The next keys were dropped.` `1` and `2` are not queued: they drop the queue. `<Esc>`, `:`, `!`, `<C-x>` or a failed action clears the queue (the move keys `<Left>`, `H`, `<Right>`, `L` and `0` do not); a failed action then adds `The next keys were dropped.` to its message.
- While a view loads for the first time, `s`, `u`, `<C-x>`, `r`, `R`, `1` and `2` show `The view is loading.` and do nothing.
- A dialog that cannot draw all its lines does not open. `g9t` shows `The terminal is too small for this dialog.` When the terminal shrinks while a dialog is open, `y`, `<CR>` on the button of the action, and `<C-s>` in a text box show the same warning until the dialog fits. The focus keys (`<Left>`, `<Right>`, `<Tab>`, `<S-Tab>`, `h`, `l`) show the same warning and do not move the focus. `n`, `<Esc>` and `<CR>` on `Cancel` still cancel.
- A confirmation is a dialog with two buttons. The panel has no border and the page behind it is dimmed. The title is at the top left in bold, and a muted `esc` is at the top right. The lines of the question are below the title. The two buttons are at the bottom right: first the button that cancels, then the button of the action. The button of the action names the action: `Discard`, `Push`, `Force push`, `Reset authors`, `Reword`, `Submit`, `Delete`, `Drop`, `Remove` or `Close`. The other button is `Cancel`. The focused button has a filled background. The focus starts on `Cancel`. The panel is at least 44 and at most 60 cells wide, and never wider than the terminal; a longer line wraps.
- `<Left>`, `<Right>`, `<Tab>`, `<S-Tab>`, `h` and `l` move the focus to the other button. `<CR>` answers with the focused button. `y` runs the action. `n` and `<Esc>` cancel. A kept or replayed key never answers a dialog. In the first 0.3 seconds after a confirmation opens, `<CR>` and the focus keys do nothing. `y` that you type in the short time between the open and the draw can answer.
- A stop question has the buttons `Continue` and `Stop` (or `Stop and quit`). The focus starts on `Stop`. The quit question (`Stop <action> and quit?`) is the exception: its focus starts on `Continue`. A notice has one button `OK`.
- A terminal with 16 colours or no colour has no backgrounds. There the panel keeps a border, the focused button shows in reverse video and in brackets (`[Cancel]`), and `g9t` does not dim the page.

Comment card keys (the cursor is on a card):

| Key | Action |
|---|---|
| `e` | Edit the comment |
| `r` | Resolve a sent comment |
| `<C-x>` | Delete the comment, after a confirmation |

Other contexts:

| Context | Keys |
|---|---|
| Text view (message, help) | Motion keys, `/`, `n`, `N`, `yy` copies all text |
| Prompt | `<CR>` run, `<Tab>` accept the ghost text, `<Up>`, `<Down>` history, `<Esc>` or `<C-c>` cancel |
| Filter input, search input | `<CR>` keep, `<Esc>` or `<C-c>` remove |
| Text box | `<C-s>` save, `<C-a>` amend the last commit (commit box only), `<Esc>` cancel, `<C-e>` open the editor, `<CR>` add a line |
| Confirmation | `<Left>`, `<Right>`, `<Tab>`, `<S-Tab>`, `h`, `l` move the focus, `<CR>` answer with the focused button, `y` run the action, `n` or `<Esc>` cancel |
| Stop question (`Stop <action>?`) | The focus keys move the focus, `<CR>` answers with the focused button (the focus starts on `Stop`, but on `Continue` for the quit question), `y` stop the action, `n` let it go on. `<Esc>` does nothing: the question stays open |
| Theme picker (`:theme`) | `j`, `k`, `<Down>`, `<Up>`, `<C-n>`, `<C-p>`, `g`, `G`, `<Home>`, `<End>` move the cursor and preview, `<CR>` keep, `<Esc>` or `q` restore |
| Directory picker (`:cd`) | Type to filter, `<Up>`, `<Down>`, `<C-n>`, `<C-p>` move, `<PageUp>`, `<PageDown>` page, `<Home>`, `<End>` first or last, `<Tab>`, `<Right>` enter the directory, `<BS>` on an empty filter or `<Left>` parent, `<CR>` open a repository (or enter a plain directory), `<C-o>` open the directory shown, `<Esc>` or `<C-c>` cancel |
| Submit menu | `Sa` copy all draft comments; in a pull request `Sc`, `Sp`, `Sx` send the review |

Mouse:

| Event | Action |
|---|---|
| Wheel | Scroll the pane under the pointer. With wrap on, in the diff body and in a text view, it scrolls by 3 screen rows |
| Shift and wheel, horizontal wheel | Move the body to the left or to the right, with the step and the limits of the move keys. The tree and the legend do not move. With wrap on, in the diff body and in a text view, it does nothing |
| Click | Move the focus and the cursor. A click on any row of a wrapped line puts the cursor on that line |
| Double click | Same as `<CR>` |
| Drag | Select free text and copy it when you release the button. A wrapped line copies as several lines (see "Limits") |
| Shift and drag | The selection of the terminal itself |

The wheel with shift over the body moves the body to the left and to the right. The wheel with shift over the file tree does nothing.

Move to the left and to the right: this applies when wrap is off. Wrap is on at the start, and the key `w` cuts the long lines of the view (see "Wrap of long lines"). With wrap on, the move keys and the wheel with shift do nothing in the diff body and in a text view, because no text is hidden. A table never wraps, so the move keys always work there. For a small screen, the keys `<Left>`, `H`, `<Right>` and `L` move the body by 8 cells, and `0` goes back to the start. The body is the diff body, the table of a view and the text view. The file tree, the legend, the bars, the dialogs and the raw git window do not move. In the diff body, the code moves, and the line numbers and the comment cards stay. The first text cell of a row shows `…` when non-blank text of the row is hidden on the left, also when the whole text of the row is hidden. A row with no text, or with only blanks hidden, shows no `…`. The last cell shows `…` when text is hidden on the right.

A table at offset 0 shows the present layout. The first `<Right>` goes to offset 1, which shows the full layout with each column and no shift. Each larger offset shows the full layout from the cell offset - 1, and each key press moves by 8 cells. `<Left>` from an offset above 1 stops at 1, `<Left>` from 1 goes to 0, and `0` goes to 0. A press at the limit does nothing. A move key runs at once, also while a stage action settles, and it does not enter or clear the queue of kept keys. Only while a review loads, a move key is kept too and can replay. When the file tree has the focus, these keys do nothing, and `h` and `l` keep their sense there. In an input state, each key keeps its sense: `<Left>` and `<Right>` move the cursor of an input line. Each view keeps its own offset. A new file starts at 0, and a refresh of the same file keeps the offset. The legend shows no hint for these keys, and the help view lists them.

Wrap of long lines: the key `w` wraps the long lines of the view on the screen, or cuts them with `…`. It works in the diff body and in each text view (help, output, message of a commit or a tag, description of a pull request, thread, configuration view). It does nothing in a table, in the file tree, in a dialog, in the text box and in the raw git window. These never wrap.

- With wrap on, a long line continues on the next screen rows. A continuation row starts at the indent of the line, at most half of the text width. It has no line number and no sign.
- Each row of the cursor line has the cursor colour. The cursor is still one line of the file: `j` and `k` move by lines.
- The body scrolls by screen rows, also inside a line that is taller than the screen. The wheel scrolls by 3 rows. `<C-d>` and `<C-u>` move half a screen. `<C-f>` and `<C-b>` move a screen.
- Each view has its own setting. `w` changes only the view on the screen. The setting stays while the view lives. The keys `1` and `2` keep it.
- A new view starts with the value of the option `diff.wrap`. The default is `true`.
- With wrap on, `j` on the last line scrolls the body down by one row while the end of that line is below the screen, and `k` on the first line scrolls up in the same way. `gg` shows the first row of the body, also when it is a row of hidden lines.
- With wrap on, `c` first scrolls the body so that the last row of the lines of the comment is on the screen. The text box then opens below it when the body has room.
- `w` has the rule of `z` for the queue of kept keys: after `s`, `u` or `<C-x>`, while the view waits for its new state, it is kept and replays in order. While a view that a command or a switch opens loads for the first time (at the start, after `:diff`, after `1` or `2`), `w` and `z` wait with the kept motion keys. They apply to the new view when it shows and it is a diff view; a table ignores them. An open that fails, `<Esc>`, and a second open that replaces the first one drop them. A `z` that you type in the file tree pane during the load is lost, because `z` starts the key `za` there. While a comment saves, a kept `w` ends the replay with `The typed keys were dropped.` When a text box opens after a wait, a kept `w` goes into the text box as a letter. In each other case `w` runs at once.
- The legend shows no hint for `w`. The help view lists it.

Yank menu: `y` opens the menu. The legend shows the entries. A second key copies the text.
The text applies to the `V` selection when one exists. In other cases it applies to the cursor.

| View | Keys | Text |
|---|---|---|
| Diff body | `yy`, `yr`, `yp`, `yf` | Plain text, reference, patch, file path |
| Comment card | `yt`, `yf` | The comment as an agent prompt, file path |
| Thread card, thread row | `yt`, `yf` | The thread with its authors, file path |
| File tree of the diff view | `yy`, `yf`, `yp` | Path, file path, patch of the file |
| File tree of a table | `yy`, `yf` | Path, file path |
| Branches | `yy`, `yh` | Branch name, full hash |
| Tags | `yy`, `yh` | Tag name, full hash |
| Commits | `yy`, `yh`, `ys`, `ym`, `yp` | Short hash, full hash, subject, message, patch |
| Stash | `yy` | The name of the entry |
| Remotes | `yy`, `yu` | Remote name, URL |
| Review | `yy`, `yr`, `yt` | Comment text, reference, agent prompt |
| Text view | `yy` | All the text |

When the body shows a message and no lines (a binary file, a rename with no change, a large file, `No changes`), `yy` and `yp` copy nothing and show a warning.

## Reset authors and reword

In the commit table of the current branch, a commit that the upstream has shows its hash in green. A commit that is not on the upstream shows its hash in the usual hash colour (orange or yellow, as the theme has it; red in a terminal with 16 colours and a light background). With no upstream, each hash has the usual colour. In each other commit table, each hash has the usual colour. A terminal with no colour shows no difference.

To reset the authors:

1. Select the commits with `V`, or leave the cursor on one commit.
2. Press `R` and read the confirmation. Press `y`, or move the focus to `Reset authors` and press `<CR>`.
3. Each selected commit gets the author of the git configuration. The author date becomes the current time.
4. Each commit that is newer than the oldest selected commit gets a new hash.
5. The git configuration decides the signature. `g9t` passes no signing option.
6. When the commits were already pushed, push again with `<C-p>` and force.

To reword, press `r` on one commit. Edit the text and press `<C-s>`. An empty text is refused. A text that is the same as before changes nothing. When git fails, for example a `commit-msg` hook refuses the text, the repository stays as before. The next `r` on the same commit offers the failed text once.

`R` and `r` work only in the commit table of the current branch (`:commits`, with no ref or with the name of the current branch). In the table of another ref, they show a warning. The confirmation shows `Branch: <name>` and the selected commits (at most five, then `and <n> more`). A failed reword shows the cause in the message row and ends the output view with `g9t aborted the rebase. The repository is as before.` `R` and `r` also refuse when staged changes exist: `Staged changes exist. Commit or unstage them first.` They refuse when `HEAD` is detached, when a rebase or a merge is in progress, when the range from the oldest commit to `HEAD` has a merge commit, and when the commit is not in the history of `HEAD`.

## Interactive rebase

Press `<C-r>` in the commit table of `HEAD`. This table is `:commits` with no ref, `:commits HEAD`, `:commits <current branch>`, or `:commits refs/heads/<current branch>`. With a detached `HEAD`, only the first two forms work. In the table of another ref, `g9t` shows the warning `Rebase -i works in the commit table of the current branch (:commits)`. The keys `r` and `R` have more refusals than `<C-r>`: a detached `HEAD`, staged changes and merge commits.

- The commit under the cursor is the oldest commit in the todo list. With a `V` selection, the oldest selected commit is that commit. A merge commit is the exception: see below.
- `g9t` runs `git rebase -i <first parent of that commit>`. For a root commit, it runs `git rebase -i --root`. For a merge commit, it uses the first parent. Git then leaves the merge commits out of the todo list, unless `--rebase-merges` or `rebase.rebaseMerges` applies.
- `g9t` gives the terminal to git, as the `!!` git prompt does. Git opens your editor for the todo list. The configuration of git selects the editor.
- Your environment and your configuration apply, for example `rebase.autoSquash` and `rebase.autoStash`.
- `<C-r>` asks for no confirmation. To cancel, delete all lines of the todo list in the editor. Git then prints `error: nothing to do`, changes nothing, and exits with code 1. The message row shows `git rebase -i: exit code 1`.
- A detached `HEAD` is permitted. `g9t` does not check for uncommitted changes: git reports them in the terminal.

After git ends, the terminal shows `g9t: exit code <n>. Press a key to return.` Then `g9t` reads all views again. The message row shows one of these messages:

- `The interactive rebase is complete` (info), when the rebase is complete.
- `The rebase stopped. Run !!rebase --continue or !!rebase --abort` (warning), when a rebase is in progress after git ends. A conflict, `edit` or `break` stops the rebase.
- `git rebase -i: exit code <n>` (warning), in each other case.

`g9t` has no keys for continue, skip and abort. Run them with the `!!` git prompt, for example `!!rebase --continue`.

`g9t` refuses with a warning and runs nothing when:

- a rebase, merge, cherry-pick, revert or bisect is in progress: `A rebase or a merge is in progress`;
- another git command runs: `A git command runs`;
- the commit is not in the history of `HEAD`: `The commit is not in the history of HEAD`;
- the commit is unknown: `The commit is unknown`;
- the view loads: `The view is loading.`

## Pull, switch and rebase branches

These keys work in the branch table, when the table body has the focus.

| Key | What it does |
|---|---|
| `p` | Runs `git pull` on the current branch. `pull.rebase` and `pull.ff` apply. |
| `s` | Checks out the branch of the row. On a remote row, it creates a local tracking branch and checks it out. |
| `<C-r>` | Rebases the current branch onto the branch of the row, after a confirmation. |

- `g9t` never stashes. Git refuses a switch that would lose local changes, and `g9t` shows the output.
- `<C-r>` asks `Rebase <current> onto <branch>?`. The result is `Rebased <current> onto <branch>`. A conflict leaves the rebase in progress, and the output view shows the git output. Resolve it with git.
- `g9t` refuses these cases with a warning: a detached `HEAD`, a running rebase, merge, cherry-pick, revert or bisect, a branch with no upstream (`p`), `pull.rebase=interactive` (`p`), the current branch as the target of `s`, and the current branch as the target of `<C-r>`.
- Before the write, `g9t` checks again that the current branch is the same as at the check. A difference gives `The history changed. Try again.`
- `<C-l>` refreshes all views. `<C-r>` does not refresh.

## Delete branches, tags and stash entries

Press `<C-x>` in the branch table, the tag table or the stash table. The key acts on the row under the cursor, or on the rows that `V` selects. A confirmation opens first. The focus starts on `Cancel`.

| Table | What `<C-x>` does | Buttons |
|---|---|---|
| Stash | Drops the entries with `git stash drop` | `Cancel`, `Drop` |
| Branches, local row | Deletes the local branch with `git branch -D` | `Cancel`, `Delete` |
| Branches, remote row | Deletes the branch on the remote with `git push` and a lease | `Cancel`, `Delete` |
| Tags | Deletes the local tag with `git update-ref -d`, which checks the value of the tag | `Cancel`, `Delete` |

- The delete of a branch is a forced delete. It also deletes a branch that is not merged. Git also removes the configuration and the reflog of that branch.
- `3 commits only here` in the confirmation means: three commits of the branch are reached by no ref outside your selection. A ref is each branch, remote branch, tag, the stash, each other ref, and `HEAD`. When a count shows, the last line of the confirmation says: `No other branch or tag has the commits that are only here.` With no count, other refs have all the commits.
- For a remote branch, the confirmation names the remote. `g9t` deletes the branch only when it still has the commit that the confirmation showed, as your last fetch saw it. The push has a lease for this. When the push URL of the remote differs from its fetch URL, the confirmation adds the line `The push URL of <remote> is <url>.`, with no password. Only an `ssh` URL keeps the user name. The query string and the fragment go away, except for the schemes `file`, `ssh`, `git`, `git+ssh` and `ssh+git`, where git reads `?` and `#` as a part of the path. The rule ignores the case of the scheme, and a transport helper prefix such as `foo::` does not change it. `g9t` refuses a remote with no URL, and a remote with more than one push URL. It also refuses with `The branches changed. Try again.` when a URL of the remote changed after the confirmation.
- When the branch changed on the remote after your last fetch, git reports `stale info`. The branch stays. Press `f` to fetch, then try again. `stale info` also shows when the branch is already gone on the remote. Run `git fetch --prune` then.
- A selection with remote and local branches deletes the remote branches first. When this step fails, `g9t` deletes no local branch.
- `g9t` refuses the current branch, a branch that a worktree uses, and the default branch of a remote. It knows this default branch from the local ref `origin/HEAD`. Without this ref, the server decides. `Unstaged changes` and `Staged changes` are not branches.
- A `pre-push` hook runs for a delete on a remote, and `pushurl` applies, as for each push.
- Tags are local only. `g9t` never deletes a tag on a remote, and it does not read the tags of a remote. To delete a tag on a remote, use a raw git command, for example `!push origin :refs/tags/v1.0`.
- Before the first write, `g9t` checks again that each stash entry, branch or tag is the one that the confirmation showed. When one changed, `g9t` shows `The stash changed. Try again.`, `The branches changed. Try again.` or `The tags changed. Try again.` and deletes nothing. When an entry changes during the action, the entries before it are already deleted, and the output view lists them.
- `g9t` never runs a delete again after a failure.
- The confirmation opens only when you press no key between `<C-x>` and the end of the check. A mouse click or a wheel event counts as a key. Else `g9t` shows `Delete was cancelled: a key came before the confirmation.` (`Drop was cancelled: ...` for the stash) and deletes nothing. When the view changed, it shows `Delete was cancelled: the view changed.`
- `<C-c>` and `y` stop a running delete. The message row shows `Delete: stopped` or `Drop: stopped`. After a stop, the output view lists each entry that git deleted before the stop, under `Deleted before the stop:`, with the full hashes. The line `The result of the push to <remote> is not known. Fetch to see the state of the remote.` shows only when the stop came while a push ran and git did not report the result for each branch of that remote. When git printed some output, it shows after the list.

To get an entry back, use the hash in the message row. The message shows the short hash that git gives (it follows `core.abbrev`), for example `Deleted the branch fix-load (was bb156d9)`. Git keeps the objects until `git gc` removes the unreachable ones.

| Deleted | Command to get it back |
|---|---|
| Branch | `git branch <name> <hash>` |
| Branch on the remote | `git push <remote> <hash>:refs/heads/<branch>` |
| Tag | `git tag <name> <hash>` (for an annotated tag, the hash is the tag object) |
| Stash entry | `git stash store -m "<text>" <hash>` |

When `g9t` deletes more than one entry and commits stay with no ref, it also opens the output view. It lists each deleted entry with its full hash, and the last line gives the command to get an entry back. A branch on a remote shows as `<remote>  <branch>  <full hash>`, for example `origin  topic  <full hash>`. In the command, `<branch>` is the name on the remote with no `refs/heads/`. A stash message names the entry as it was at the time of the drop. Press `yy` to copy the text.

## Remotes

`:remotes` shows the remotes of the repository, one row for each name that `git remote` prints, in that order. The command clears the view stack, as `:stash` does. The table has no file tree and no preview.

| Column | Content |
|---|---|
| `REMOTE` | The name of the remote |
| `URL` | The first fetch URL of the remote, with no password. Only an `ssh` URL keeps the user name. The query string and the fragment go away, except for the schemes `file`, `ssh`, `git`, `git+ssh` and `ssh+git`, where git reads `?` and `#` as a part of the path. The rule ignores the case of the scheme, and a transport helper prefix such as `foo::` does not change it. When the remote has more URLs, ` (+<n>)` follows it |
| `PUSH URL` | The push URLs, in the same form. The cell is empty when the push URLs, in the form that the table shows, are equal to the URLs. The column shows only when one row or more has a value. It is the first column that gives way when the table is narrow |
| `BRANCHES` | The number of remote branches that the remote owns. A remote owns a ref under `refs/remotes/` when one of its fetch refspecs gives that ref (a negative refspec applies), the ref is not symbolic, and no other remote gives the same ref. A symbolic ref does not count (the usual case is `<remote>/HEAD`). This is also the number of remote branches that `git remote remove` removes |

An empty table shows `No remotes`. A first load that fails shows the first line of the error in place of this text. A refresh that fails keeps the rows and shows a warning. The `View` row shows `remotes(<n>)`. The rows `Base` and `Compare` of the legend are empty. The help view of the table has one row for `<CR>` and `l`, and a row for `f` (`fetch`). In the raw git prompt, `REF` and `HASH` have no value in this table. `REMOTE` and `UPSTREAM` keep their sense. The table has no `b` key, because a remote is not a ref. The motion keys, the move keys, `/`, `V` and the mouse work as in each table. The `w` key does nothing. `y` opens the yank menu: `yy` copies the name of the remote and `yu` copies the URL, with no ` (+<n>)` part. With a selection, the text has one line for each row.

The table loads again after each action that can change refs or the configuration (commit, push, fetch, a delete, a remove, a `!` command), on `<C-l>`, on focus, and when the poll of the refs sees a change. It does not load again after stage, unstage and discard. The poll reads refs, not the configuration. A change of a URL from outside shows only after one of the other triggers.

| Key | Action |
|---|---|
| `<CR>`, `l` | Show the branches of the remote |
| `f` | Fetch the remote of the row, or each remote that `V` selects |
| `<C-x>` | Remove the remote of the row, or each remote that `V` selects, after a confirmation |
| `y` | Yank menu: `yy` the name, `yu` the URL |

### The branches of one remote

`<CR>` on a remote shows a branches table with only the remote branches of that remote. The count in the `BRANCHES` column and the rows of this table agree. A ref that two remotes give has no owner: no count has it, and no table of one remote shows it. The table has no row `Unstaged changes`, no row `Staged changes` and no local branch. The `View` row shows `remotes(2) > branches(12) origin`. A mark of `b` from the plain branches table stays valid there. Each key of the branches table works there: `<CR>`, `c`, `b`, `y`, `/`, `V`, `t`, `p`, `s`, `<C-r>`, `P` and `<C-x>`, which deletes the branch on the remote. `f` there runs the plain `git fetch`. A refresh keeps the scope. When the remote has no branch, or goes away, the table shows `No branches`. `<Esc>` goes back to the remotes table.

### Fetch a remote

`f` in the remotes table fetches the remote of the cursor row. With a `V` selection, it fetches each selected remote in one command. The command is `git fetch --multiple --end-of-options <name>...`, also for one remote. With `--multiple`, git accepts only a configured remote. Without it, git reads a name that is not a remote as a path and fetches from that directory. `g9t` adds no `--prune`, no `--tags` and no `--all`. Your git configuration applies, as for the plain `f`. The fetch is a write action with the label `Fetch`. It asks for no confirmation. The stop question is `Stop Fetch?`. The refusals come in this order: `The view is loading.` (the first load of the table), `A git command runs`, and with no row under the cursor `No remote under the cursor`. A name that is not valid gives the warning `The remote name "<name>" is not valid. g9t does not fetch it.` One bad name stops the fetch of all names. The `V` selection clears after the fetch. In each other view, `f` stays `git fetch` with no argument.

### Remove a remote

`<C-x>` in the remotes table removes the remote of the row, or each remote that `V` selects. It runs `git remote remove --end-of-options <name>` after a confirmation. The remote `origin` has no special rule: its confirmation is the same as the confirmation of each other remote. `g9t` runs no prune and no network command. The repository at the URL does not change.

1. `g9t` refuses at once with `A git command runs`, with `The view is loading.`, or, with no row under the cursor, with `No remote under the cursor`.
2. A check runs in the background, with no write command and no network command. It reads each selected remote again. When a remote is gone, or its URLs, push URLs or fetch refspecs differ from the table, `g9t` shows `The remotes changed. Try again.` When a value of the remote is in the global configuration, in an included file, or in the configuration of one worktree, `g9t` shows `A part of the remote <name> is not in the configuration file of the repository. g9t does not remove it.` Git would remove only the part in the repository file and report no error. A name that is not valid gives `The remote name "<name>" is not valid. g9t does not remove it.` Each refusal is a warning with no output view.
3. The confirmation opens only when you press no key and use no mouse click or wheel after `<C-x>`, the view does not change and no other input is open. Else `g9t` removes nothing and shows `Remove was cancelled: a key came before the confirmation.`, `Remove was cancelled: the view changed.` or `Remove was cancelled: another input was open.`
4. The focus starts on `Cancel`. The buttons are `Cancel` and `Remove`. Press `y` to remove.
5. After `y`, `g9t` does the complete check again and compares it with the confirmation, also the counts. A difference gives `The remotes changed. Try again.` and `g9t` removes nothing. Then `g9t` reads each remote again and runs `git remote remove <name>`, in the order of the table. `g9t` never runs a remove again.
6. The views refresh. The `V` selection clears. The mark of `b` goes away when its ref is gone. `g9t` forgets the host and the repository that it read for `:pr` and `:mr`, so that the next load reads the URL of the remote again. After a remove of `origin`, `:pr` and `:mr` give the warning `No remote named origin`, and the pull request table shows the same text as its empty text.

The confirmation has these parts:

| Part | Text |
|---|---|
| Title | `Remove the remote?` or `Remove <n> remotes?` |
| Entries | `<name>  <URL>`, five at most, then `and <n> more` |
| Line, when the count is above 0 | `Git also removes <n> remote branches from this repository.` or `Git also removes 1 remote branch from this repository.` The count is the sum for all selected remotes |
| Line, when a local branch has its upstream on a selected remote | `The local branch <name> loses its upstream.` for one, `<n> local branches lose their upstream.` for more |
| Last line, always | `The repository at the URL does not change.` |

Results:

| Case | Text |
|---|---|
| One remote | `Removed the remote <name> (was <URL>)`. With an empty URL: `Removed the remote <name>` |
| More than one remote | `Removed <n> remotes` |
| Progress | `Remove...` |
| Stop | `Stop Remove?`, then `Remove: stopped` |

The output view opens when `g9t` removed more than one remote, or when a removed remote had a `PUSH URL` value or more than one URL. It shows the title line `Removed:`, then one line `<name>  <url>` for each URL and `<name>  push  <url>` for each push URL. A removed remote with no URL has a line with only its name. Then comes an empty line and `To add a remote again: git remote add <name> <url>`. After a stop, `g9t` reads the remotes again and the output view shows `Removed before the stop:` with the same lines. After a failure, the message row shows the cause line and the output view shows the git output. When some remotes were removed before the failure, the output view lists them under `Removed before the failure:`, with the same lines and the line `To add a remote again: git remote add <name> <url>`. The output view always opens when the remove of a remote was in work at a stop and that remote is still there. It then ends with `The remove of <name> was stopped.` and `Git can already have removed its remote branches and the upstream of local branches. Fetch to get the remote branches back.` The output view of a failure always ends with `The remove of <name> failed.` and `Git can already have removed its remote branches and the upstream of local branches. Fetch to get the remote branches back.` The run reads each remote again before it removes it, so it can find a change after it removed some remotes. This also shows as a failure with the list `Removed before the failure:`. After each run, also a good one, `g9t` reads the list of remotes again. A remote that is still there is never reported as removed. When `g9t` cannot read the list of the remotes after a run, the output view has the line `g9t cannot read the list of the remotes. These remotes can already be removed:` and one line for each name that the run tried. An error of the check that is not a refusal shows as a warning with no output view. After each remove run that started (good, failed or stopped), `g9t` forgets the host and the repository that it read for `:pr` and `:mr`, so that the next load reads the URL of the remote again.

Limits:

- A URL shows with no password. Only an `ssh` URL keeps the user name. The query string and the fragment go away, except for the schemes `file`, `ssh`, `git`, `git+ssh` and `ssh+git`, where git reads `?` and `#` as a part of the path. The rule ignores the case of the scheme, and a transport helper prefix such as `foo::` does not change it. The command `git remote add` of the output view then needs the secret, the user or the cut part again.
- `git remote remove` also removes the `branch.<name>.remote` and `branch.<name>.merge` settings of the local branches that follow the remote. The confirmation counts these branches.
- A remove also drops the `branch.<name>.pushRemote` settings and `remote.pushDefault` that name the remote, and each other setting of the remote (`tagOpt`, `prune`, `push` refspecs). The confirmation does not list them, and `git remote add` does not bring them back.
- The private refs `refs/g9t/pr/<remote>/*` of the pull request view stay.
- The table has no add, no rename and no change of a URL. Use `!remote add <name> <url>` for that.
- `g9t` does not support a remote with the same name as a path, and it does not support the legacy files `.git/remotes/` and `.git/branches/`. The table shows what `git remote` prints.

## The review loop with a coding agent

1. Look at the changes of the agent in the diff view.
2. Put the cursor on a line. Press `c` to write a comment. For a range, press `V`, move, then press `c`.
3. Type the text. Press `<C-s>` to save. The card shows below the line with the state `draft`.
4. Press `S`, then `a`. `g9t` copies all draft comments as one prompt. The cards become `sent`.
5. Paste the prompt in the coding agent.
6. The agent changes the code. `g9t` shows the new changes after the next poll (2 s).
7. A `sent` card stays on the screen. When the text of its lines changes, the card gets the flag `stale`.
8. Press `r` on a `sent` card to resolve it. This removes the comment.
9. `:review` lists all comments. `<CR>` on a row opens the file at that comment.

The agent prompt looks like this:

```text
Review of the working tree on branch `feat/log`. 2 comments.
Verify each comment against the current code before you change the code.

internal/git/log.go:12-14
Return the error. Do not log it here.

internal/ui/table.go:80
This loop runs for each frame. Move it to the load step.
```

With one comment, the header ends with `1 comment.` On a detached `HEAD`, the header names the short hash.
`g9t` sorts the comments by path, then by line.
A comment on the index gets ` (staged content)` after the reference. A comment on a commit gets ` (at <short hash>)`.
A stale comment gets ` (the lines changed after this comment)`.
`Sa` with no draft comment gives a warning and copies nothing.

## Copy a reference for an agent

| Keys | Copies |
|---|---|
| `yr` | A reference: `path:12` or `path:12-34` |
| `yf` | The file path |
| `yp` | A patch of the hunk, or of the selected lines |
| Mouse drag | Free text |

All paths are relative to the repository root.
The `copy` options give the form of a reference. For the mention form of Claude Code, use `file = "@{path}"`, `line = "@{path}#L{line}"` and `range = "@{path}#L{start}-{end}"`.

## The draft file

`g9t` keeps the comments of a local review in `<git-dir>/g9t/review.json`.
The file is under the git directory. It is not in the working tree.
An agent in a sandbox that shares the repository can read the file. Only `g9t` writes to it.
`g9t` writes a temporary file and renames it. Before each write, it reads the file again and merges the comments by `id`.

```json
{
  "version": 1,
  "target": { "kind": "worktree" },
  "comments": [
    {
      "id": "47a1eb59",
      "state": "draft",
      "path": "internal/git/log.go",
      "source": { "kind": "worktree" },
      "start_line": 10,
      "end_line": 11,
      "line_text": ["\tfmt.Println(\"log2:\", msg)", "\treturn nil"],
      "body": "Return the error. Do not log it here.",
      "created_at": "2026-11-22T18:22:34Z",
      "updated_at": "2026-11-22T18:22:34Z"
    }
  ]
}
```

`source.kind` is `worktree`, `index` or `commit`. A comment on a removed line uses the `base` side.

## Configuration

The file is `$XDG_CONFIG_HOME/g9t/config.toml`. When `XDG_CONFIG_HOME` has no value, the file is `~/.config/g9t/config.toml`.
The format is TOML. The file is optional. `g9t` reads it at start only.
An unknown option or a wrong value gives a warning at start, and `g9t` uses the default.
A syntax error gives the message `Config error: line N: <cause>`, and `g9t` uses the default values for all options.
The full text (path, line, cause) opens in a text view on top of the first view. Press `<Esc>` to close it.

| Option | Default | Sense |
|---|---|---|
| `refresh.status_interval` | `"2s"` | The interval of the status poll. `"0"` stops the poll. |
| `refresh.refs_interval` | `"2s"` | The interval of the ref snapshot. `"0"` stops it. |
| `tree.side` | `"right"` | The side of the file tree: `"right"` or `"left"`. |
| `tree.width` | `40` | The width of the file tree in columns (10 to 200). |
| `diff.full_file` | `true` | `true`: the body shows the full file. `false`: it shows the hunks. |
| `diff.context` | `3` | The number of context lines in the hunk form. |
| `diff.wrap` | `true` | The start value of the wrap of long lines in each diff view and each text view. `false`: cut with `…`. The key `w` changes it for one view. |
| `theme.name` | `"opencode"` | The theme: `"github"` or `"opencode"`. |
| `theme.mode` | `"auto"` | The variant of the theme: `"auto"`, `"dark"` or `"light"`. `"auto"` asks the terminal. |
| `copy.file` | `"{path}"` | The template of a reference to a file. |
| `copy.line` | `"{path}:{line}"` | The template of a reference to one line. |
| `copy.range` | `"{path}:{start}-{end}"` | The template of a reference to a line range. |

An interval that is not `"0"` must be at least `"100ms"`.

The command selects the forge tool: `:pr` runs `gh`, `:mr` runs `glab`. No option selects it.

`g9t` has two themes: `github` and `opencode`. Each theme has a dark and a light variant. `theme.name` selects the theme. `g9t` paints its own background on each cell of the screen: the panes, the legend, the bars, the message row and the dialogs. A transparent terminal shows the background of the theme.
The `opencode` theme is the default theme of the opencode project. On a light background, some of its colours are below the contrast floor (for example the muted text and the blue). `g9t` shows them a little darker than opencode does.
The default theme is `opencode` and the default mode is `auto`. The command `:theme` with no argument opens the picker `Themes`. It lists each theme with each mode: `opencode · dark`, `opencode · light`, `opencode · auto`, `github · dark`, `github · light` and `github · auto`. A bar `┃` and a filled background show the cursor row. A mark `▪` shows the row that was active when the picker opened. `g9t` does not dim the page behind the picker, so you can see the theme. Each move of the cursor applies the theme at once. `j`, `<Down>` and `<C-n>` move down. `k`, `<Up>` and `<C-p>` move up, and the move wraps at the ends. `g` and `<Home>` go to the first row. `G` and `<End>` go to the last row. `<CR>` keeps the theme and closes the picker: the message row shows the state line, for example `Theme: opencode, dark`. `<Esc>` or `q` closes the picker and restores the theme and the mode that were active before. When the terminal is too small for the picker, the picker does not show and the message row shows the warning `The terminal is too small for this dialog.` Then only `<Esc>` and `q` work: they close the picker and restore the theme. `<C-c>` does not quit while the picker is open.
`:theme <name>`, `:theme <mode>` and `:theme <name> <mode>` change the theme and the mode with no picker. The choice stays for the session only. `g9t` does not write it to the configuration file. To keep a theme, set `theme.name` and `theme.mode`.
With `"auto"`, `g9t` asks the terminal at start if it is dark or light. The mode `"dark"` asks the terminal no question. When the terminal gives no answer at start, `g9t` uses the dark variant. After `:theme auto`, `g9t` keeps the present variant until the terminal answers. `"dark"` and `"light"` ignore the terminal.
The theme has three surfaces, each with its own background: the body (diff, tables, file tree, and the full-screen text views such as the help), the panels (legend with the menu hints, bars, prompt bar, search bar and message row), and the dialogs (confirmation, text box and raw output window).
`g9t` computes the colours of the cursor row, the selection and the search matches from the theme. An added line has a green tint. A removed line has a red tint.
A terminal with 256 colours gets the same theme. `g9t` converts each colour to the nearest of the 256 colours. The row backgrounds (added, removed, cursor, selection) have fixed colours of the 256, because the nearest colours are not different enough.
A terminal with only 16 colours gets no background from `g9t`. `g9t` uses the colours and the text attributes of the terminal. A run with `NO_COLOR` has no colour: `g9t` uses only text attributes. In these two cases the two themes look the same, because `g9t` uses no theme colour. In the commit table, the green hash of a pushed commit is the green of the terminal with 16 colours, and a terminal with no colour shows no difference between a pushed commit and a commit that is not pushed.

The program also limits the file tree to 35 % of the terminal width (rounded down), so that the body keeps at least 20 columns.
The file tree is never narrower than 20 columns, and it is hidden when the terminal is narrower than 60 columns.

```toml
[refresh]
status_interval = "2s"
refs_interval = "2s"

[tree]
side = "left"
width = 36

[diff]
full_file = true
context = 3
wrap = false

[theme]
name = "opencode"
mode = "auto"

[copy]
file = "@{path}"
line = "@{path}#L{line}"
range = "@{path}#L{start}-{end}"
```

## How g9t talks to git

- `g9t` runs the `git` command only. It uses no git library.
- `g9t` uses the network only when you press a key. These keys use it: `f` (`git fetch`, also for one remote or more in the remotes table), `P` and `<C-p>` (`git push`), `<C-x>` on a remote branch (`git push`), and the pull request commands: `git fetch` for `<CR>` and `c` in the pull request table, and `gh` or `glab` for the table and the description. The remove of a remote uses no network.
- While the terminal has focus, `g9t` polls `git status` and the refs each 2 s. It refreshes all views when the terminal gets focus.
- A terminal that does not report focus makes `g9t` poll all the time.
- Git writes only after your action: stage, unstage, discard, commit, push, fetch, reset authors, reword, interactive rebase, delete a branch, delete a tag, drop a stash entry and remove a remote. `g9t` also writes the draft file under the git directory.
- The delete of a branch on a remote runs `git push` after your confirmation. `g9t` never deletes a tag on a remote.

## Limits

- A mouse drag copies the cells of the screen, so a wrapped line copies as several lines, each with the cells of its gutter and its indent. Use the yank keys to copy the lines of the file.
- A step of the wheel or of a page counts screen rows. The number of file lines that one step passes changes with the width of the terminal.
- The raw git window keeps the cut with `…`. It has no move keys and no wrap key.
- A table does not wrap. A long cell gets an ellipsis.
- There is no side-by-side diff.
- The stronger background of changed parts marks no moved line. It compares only a removed line with an added line of the same block.
- A file above 1 MB or 20,000 lines shows hunks only, with no syntax colours.
- The tab width is 4.
- The fixed background needs a terminal that fills erased cells with the current background colour (the capability `bce`). Most terminals do this. GNU `screen` does it only with `defbce on`; without it, some empty cells show the background of the terminal.
- At start, `g9t` draws the first frame only when it knows the colour profile and, only with `mode = "auto"`, the answer of the terminal (dark or light). A limit of 150 ms ends this wait.
- `g9t` runs on Linux and macOS only.

## Build and test

| Command | Result |
|---|---|
| `make build` | Builds `./g9t` with the version from `git describe` |
| `make install` | Installs the binary with `go install` |
| `make test` | Runs all tests |
| `make short` | Runs `go test -short ./...` |
| `make speed` | Runs the speed tests in strict mode, one package at a time |
| `make race` | Runs the tests with the race detector (needs cgo) |
| `make lint` | Checks `gofmt` and runs `go vet` |
| `make golden PKG=./internal/ui/table` | Updates the golden files of one package |

The speed tests have two modes. In normal mode, each time limit is four times larger, and each test uses the median or the best of a few runs, so a loaded machine does not make a test fail.
With `G9T_SPEED=strict` the tests apply the exact limits. Use `make speed` on a quiet machine for this.

## Colours

The values of the two themes come from the `github` theme and the `opencode` theme of the opencode project (MIT licence, copyright opencode). The colours of `github` are the GitHub Primer colours. The file `THIRD_PARTY_LICENSES.md` has the licence text.

## Licence

MIT. See the file `LICENSE`.
