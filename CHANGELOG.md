# Changelog

All notable changes to this project go in this file.

The format follows [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/).
This project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.3.0] - 2026-12-20

### Added

- `S` and `U` in the diff body stage and unstage as `s` and `u` do, then move the cursor to the previous hunk, in the way that `K` does. After a `V` selection, the cursor goes to the last changed line that remains before it, or else to the previous hunk. They do nothing in the file tree.
- `a` in the tags table adds a tag on HEAD. A prompt asks for the name, then a text box asks for the message: an empty message gives a lightweight tag and a text gives an annotated tag. It follows `tag.gpgSign` and `tag.forceSignAnnotated`.
- `P` in the tags table pushes the tag under the cursor or the tags of the `V` selection to a remote, after a confirmation. `<C-p>` force pushes them with a lease: `g9t` reads the tags of the remote first, shows the old and the new value of each tag, and moves a tag only when the remote still holds the value that it read. A tag on a remote never moves with `P`.
- The tags table shows the tags of the remotes as rows `<remote>/<name>`. `g9t` reads them by itself the first time in a session that the tags view opens for a repository, with no key. The read is quiet and does not block, `<C-c>` stops it, and each remote has a limit of 30 seconds. The automatic read starts no askpass program: a remote that needs a question from git fails quietly. `f` in the tags table runs the fetch, then reads them again. The rows are read only and live in memory: the read creates no tag in the repository. The plain fetch can still create local tags by tag following, as `git fetch` does. The title shows when the tags were read. This contacts each remote: it is the first entry of the tags view and the key `f`, besides `<C-p>`. Before, `g9t` did not read the tags of a remote.
- `P` and `<C-p>` open a picker of the remotes in a repository with more than one remote. Each row shows its destination: the push goes to the chosen remote and the upstream stays, or `P` sets the upstream of a branch that has none.

### Changed

- After `u`, the cursor goes to the next hunk, as after `s`. After a `V` selection, the cursor goes to the first changed line that remains in the hunk after it, or else before it, or else to the next hunk. Before, it stayed on the same line.
- The top box shows the row `Branch` in place of the row `Review`. It shows the branch name, `<short hash> (detached)`, `<branch> (rebase)` during a rebase, or the name of the unborn branch. The top box no longer shows the counts of the review comments, the pull request number with its thread count and `(not current)`, or `draft file error`. The comment cards and the review table show the state of each comment, and `View: review(N)` shows the total.
- The submit menu opens with `<C-s>` in place of `S`. The keys of the menu are now `<C-s>a`, `<C-s>c`, `<C-s>p` and `<C-s>x`. A second `<C-s>` typed while a text box saves opens the submit menu after the save.
- With more than one remote, `<C-p>` can force push a branch with no upstream to a remote that has a remote-tracking branch for it. Before, `g9t` refused.
- With more than one remote, `P` pushes by name to the chosen remote when git has no single destination. Before, `g9t` showed a warning and pushed nothing.
- With more than one remote, `P` no longer pushes at once and has no confirmation after the picker. `<C-p>` asks for the remote first, then for the confirmation `Force push?`.
- The first push refuses, before the push, a remote with its own push refspec, a mirror remote, a remote with the `vcs` setting, a remote with an invalid name and a remote with no URL. This also applies when the repository has one remote. Before, git itself failed or pushed to a path with the name of the remote.
- Each push (`P`, `<C-p>`) now refuses a remote for which git has no URL (an empty `url` value), because git then pushes into a local path with the name of the remote.
- `P` and `<C-p>` work only in the diff views, the commit table, the branch table and the tags table. They do nothing in each other view, and in each view of a pull request or a merge request (the list, the diff, the commit table and its diffs). The keys view shows no push row over such a view.
- The Go dependencies are at their latest versions, with Bubble Tea v2.4.1.

### Fixed

- After `s` on a `V` selection, the cursor goes to the changed line that the rule names, or else to the nearest changed line. Before, it could land on a context line near the end of a file, in a large file, or when git moved repeated lines.
- The diff views ask git for a minimal diff when each side of the file is 64 KiB or less. Before, a file with many blank lines could show a deleted blank line, and an added one, after a stage of blank lines. A larger file keeps the plain diff. A configured `histogram` or `patience` algorithm is kept, and so is the algorithm of a diff driver for a file type.

## [0.2.0] - 2026-12-12

### Added

- `a` in the remotes table adds a remote. It asks for the URL and the name, then runs `git remote add`. It does not fetch.
- `<C-x>` in the commit table of the current branch runs `git reset --mixed` on the parent of the commit under the cursor, after a confirmation. It refuses a path with a staged change and an unstaged change, a sparse checkout, and a rebase or a merge in progress.
- `:keys` shows a table of all keys, commands and variables of the git prompt, with a filter. `?` opens it with the filter set to the view below.

### Changed

- `r` in the commit table rewords all the commits of the `V` selection in one rebase. A text box opens for each commit, and one confirmation follows the last box.
- A table filter with more than one word shows the rows that contain each word, in any cell.
- The first view is the staged changes when no unstaged change exists, and the commits view when no change exists and no review comment shows in the unstaged changes.

### Removed

- `:help` and the help text view. Use `:keys` or `?`.

## [0.1.0] - 2026-12-02

### Added

- Status view with the tabs of the unstaged and the staged changes, and a file tree.
- Diff view with syntax colours and a stronger background for the changed parts of a line.
- Staging, unstaging and discarding of a hunk or of selected lines.
- Commit box, with amend, and reset authors and reword of commits.
- Tables of branches, tags, commits, stash entries and remotes, with a preview of the files.
- Fetch, push, force push with a lease, pull, branch switch and rebase onto a branch.
- Interactive rebase from the commit table.
- Delete of branches, tags, stash entries and remotes, after a confirmation.
- Review of pull requests with `gh` and of merge requests with `glab` (`:pr` and `:mr`).
- Review threads of the forge, shown as cards in the diff view.
- Submit of a review to GitHub or GitLab: comment, approve or request changes.
- Local review comments on diff lines, a draft file, and a prompt for a coding agent.
- Yank menu to copy references, paths, patches and prompts, and selection with the mouse.
- Themes `github` and `opencode`, each with a dark and a light variant, and a theme picker.
- Commands `:cd` and a directory picker to move to another repository.
- Raw git window with `!` and `!!`, with variables such as `HASH`, `REF` and `FILE`.
- Search and filter, a views table, a help view and a refresh when files change.
- Configuration file `config.toml` for refresh, file tree, diff, theme and copy options.

### Changed

- GoReleaser builds the archives, the checksums and the container image of a release.
- The documentation of the model, the forges, the raw git command and the configuration is in `docs/`.

[Unreleased]: https://github.com/zeylos/g9t/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/zeylos/g9t/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/zeylos/g9t/releases/tag/v0.1.0
