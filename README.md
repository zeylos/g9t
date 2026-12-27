# g9t

`g9t` is a terminal user interface for git, in the style of k9s.
It shows diffs, branches, tags, commits, stash entries and remotes.
You write comments on the lines of a diff and copy them as a prompt for a coding agent.
You run `g9t` on your host machine next to an agent that works in a sandbox.

## What g9t does

- It shows these views: diff, branches, tags, commits, stash entries and remotes. The tags view also shows the tags of the remotes, as read only rows. `g9t` reads them by itself the first time that the view opens in a session, and again after `f`.
- It shows the open pull requests (`:pr` runs `gh`) and merge requests (`:mr` runs `glab`), and reviews them.
- It keeps a local review: comments on diff lines, a draft file, and a prompt for an agent.
- It runs git operations: stage, unstage, discard, commit, push, push tags, fetch, reset authors, reword, reset a branch to a commit, interactive rebase, add a tag, delete branches and tags, drop stash entries, fetch one remote, add a remote, and remove remotes.
- It has a yank menu, mouse selection, search, filter, syntax colours, and a refresh when files change.

![The diff view of g9t with one comment card](docs/screenshot.png)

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
The first screen is the changes view when the repository has any change (staged, unstaged, untracked or conflict).
The changes view shows one merged diff for each file: `HEAD` against the working tree. A mark shows the state of each changed row: `●` staged, `○` unstaged, `◐` staged, then changed.
If the repository has no change, the first screen is the changes view when a review comment shows there.
If no review comment shows there, the first screen is the commits view with the message `Working tree is clean`.
The body shows the first changed file. The file tree, titled `Changes`, shows all changed files. Each file shows its name, its status letter and a mark, for example `log.go M ◐`.
Type `:diff` or `:changes` to open the changes view again.
Press `?` to see the keys. To quit, type `:q` and press `<CR>`, or press `<C-c>`. `:q` while an action runs asks `Stop <action> and quit?`.

## Documentation

| File | Content |
|---|---|
| [docs/model.md](docs/model.md) | The model: `base`, `compare`, the view stack and the panes |
| [docs/keys.md](docs/keys.md) | The keys of each view and the TUI commands |
| [docs/forges.md](docs/forges.md) | Pull requests and merge requests |
| [docs/raw-git.md](docs/raw-git.md) | The raw git command and its variables |
| [docs/configuration.md](docs/configuration.md) | The configuration file and the themes |
| [CHANGELOG.md](CHANGELOG.md) | The changes of each release |

## Licence

MIT. See the file `LICENSE`.
