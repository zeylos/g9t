# Configuration

The file is `$XDG_CONFIG_HOME/g9t/config.toml`, or `~/.config/g9t/config.toml`. The format is TOML. The file is optional.
`g9t` reads the file at start only. A wrong option gives a warning, and `g9t` uses the default.

| Option | Default | Sense |
|---|---|---|
| `refresh.status_interval` | `"2s"` | The interval of the status poll. `"0"` stops the poll. |
| `refresh.refs_interval` | `"2s"` | The interval of the ref snapshot. `"0"` stops it. |
| `tree.side` | `"right"` | The side of the file tree: `"right"` or `"left"`. |
| `tree.width` | `40` | The width of the file tree in columns (10 to 200). |
| `diff.full_file` | `true` | `true`: the body shows the full file. `false`: it shows the hunks. |
| `diff.context` | `3` | The number of context lines in the hunk form. |
| `diff.wrap` | `true` | The start value of the wrap of long lines. The key `w` changes it for one view. |
| `theme.name` | `"opencode"` | The theme: `"github"` or `"opencode"`. |
| `theme.mode` | `"auto"` | The variant: `"auto"`, `"dark"` or `"light"`. `"auto"` asks the terminal. |
| `copy.file` | `"{path}"` | The template of a reference to a file. |
| `copy.line` | `"{path}:{line}"` | The template of a reference to one line. |
| `copy.range` | `"{path}:{start}-{end}"` | The template of a reference to a line range. |

An interval that is not `"0"` must be at least `"100ms"`.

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

## Themes

- `:theme` opens a picker. Each move of the cursor shows the theme at once.
- `:theme <name>`, `:theme <mode>` and `:theme <name> <mode>` select with no picker.
- The choice stays for the session only. To keep it, set `theme.name` and `theme.mode`.
- A terminal with 256 colours gets the nearest colours.
- A terminal with 16 colours, or a run with `NO_COLOR`, gets no theme colour.
