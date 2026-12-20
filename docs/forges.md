# Pull requests and merge requests

| TUI command | Forge | Tool |
|---|---|---|
| `:pr` | GitHub | `gh` |
| `:mr` | GitLab | `glab` 1.80 or later |

The command selects the tool. No option selects it, and `g9t` does not read the host name to find the forge.
Log in once with `gh auth login` or `glab auth login`. For a self-hosted GitLab, run `glab auth login --hostname <host>`.
`g9t` takes the host and the repository from the URL of the remote `origin`.

## The table

The table lists the open requests, 100 at most, the newest update first. `<C-l>` loads it again.

| Key | Action |
|---|---|
| `<CR>` | Fetch the head and show the diff against the merge base with the target branch |
| `c` | Fetch the head and show the commits that are not in the target branch |
| `s` | Show the description |
| `y` | Yank menu: `yu` the URL, `yn` the number, `yb` the head branch |
| `/`, `V` | Filter the rows, select rows |

The fetch writes `refs/g9t/pr/<remote>/<number>` and updates the remote-tracking ref of the target branch. It needs git 2.29 or later.
The working tree, the index, `HEAD` and your branches do not change. `g9t` does not delete the ref.

## The review

While a pull request view is open, the review is the review of that pull request.
The draft file is `<git-common-dir>/g9t/pr-<remote>-<number>.json`.
`<Esc>` back to the table gives the review of the working tree again.

The diff view loads the threads of the forge when it opens and on `<C-l>`.

- A thread shows as a card below its line. A thread is read only.
- `c` on a thread card writes a new draft comment on the same lines.
- A thread with no line in the diff shows only in the `:review` table.
- A draft comment on lines that are not in the diff has the flag `not in diff`.

## Submit a review

In a pull request view, the submit menu `<C-s>` sends the draft comments to the forge with your login. This action is public.

| Key | Verdict | GitHub | GitLab |
|---|---|---|---|
| `<C-s>c` | Comment | `COMMENT` | `reviewed` |
| `<C-s>p` | Approve | `APPROVE` | approval after the publish |
| `<C-s>x` | Request changes | `REQUEST_CHANGES` | `requested_changes` |

1. Press the key. A text box opens for the main text of the review.
2. Press `<C-s>`. A confirmation shows the forge, the request, the verdict and the comment counts.
3. Press `y`. `g9t` sends the review one time. It never sends a review again by itself.

- A comment with the flag `not in diff` goes into the main text with its reference.
- After a success, the sent inline comments show as threads.
- After a failure, the draft file does not change.
- A stop, a time limit, a lost connection or a 5xx answer gives `The result is not known`. Look at the forge before you submit again.
- `<C-s>a` copies the draft comments as an agent prompt and marks them as `sent`.

GitLab rules:

- A pending draft comment of yours on the web page blocks the submit.
- GitLab refuses a text with a line that starts with `/`, because GitLab runs it as a command.
- A range goes to its last line, and its text starts with `Lines <start>-<end>:`.

## Credentials

- `gh` and `glab` decide where a credential goes. `g9t` gives them the host of the remote.
- `g9t` removes `GH_HOST`, `GH_REPO` and `GITLAB_REPO` from the environment of the tools.
- For a host that is not `github.com` or `*.ghe.com`, `g9t` also removes `GH_ENTERPRISE_TOKEN` and `GITHUB_ENTERPRISE_TOKEN`.
- A `GITLAB_HOST` that names the host of the remote makes `glab` send `GITLAB_TOKEN` to that host.
- `g9t` sets `GLAB_SEND_TELEMETRY=false`.
