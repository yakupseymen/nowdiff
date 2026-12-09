# nowdiff

[![CI](https://github.com/yakupseymen/nowdiff/actions/workflows/ci.yml/badge.svg)](https://github.com/yakupseymen/nowdiff/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/yakupseymen/nowdiff)](https://github.com/yakupseymen/nowdiff/releases/latest)
[![npm](https://img.shields.io/npm/v/@yakupseymen/nowdiff)](https://www.npmjs.com/package/@yakupseymen/nowdiff)
[![License: MIT](https://img.shields.io/github/license/yakupseymen/nowdiff)](LICENSE)

**See exactly what changed while you work.** `nowdiff` is a tiny, fast TUI that
sits beside your editor or coding agent and shows every file that changed,
with a live diff preview. It needs no commit, no staging area, and no upfront
configuration.

```
 nowdiff  ~/src/app  [main]  (started 14:02:11)
▌ M internal/server.go      +24 -3
▌ M web/app.tsx             +11 -7
│ A internal/queue.go       +86
│ D docs/old.md             -42
└ R cmd/run.go ← cmd/main.go
```

- **Snapshot by default.** `nowdiff` remembers the tree when it starts, then
  shows everything that changed since — perfect for "what did the agent just
  touch?".
- **Or compare against git HEAD.** `--git` shows uncommitted changes and
  respects `.gitignore`, without requiring a clean tree.
- **Live updates.** File events are debounced (~180 ms); reverted files
  disappear automatically. No flicker, no manual refresh.
- **Compact view.** Press `c` to hide the tree and stack only the changed
  hunks, with context lines and gap markers, in one scrollable pane.
- **Themes and settings.** Press `s` to change the theme, compact mode,
  baseline, watch mode, intervals, and more. Preferences are saved for next
  time.
- **Branch aware and resizable.** Inside a git repository the header shows the
  current branch, and you can drag the divider to resize the file tree.
- **Real previews.** Unified and side-by-side diffs, full files, syntax
  highlighting, pretty-printed JSON, aligned CSV/TSV, image previews, and
  binary metadata.

Works on macOS, Linux, and Windows. No telemetry, no network access.

![nowdiff demo](demo/demo.gif)

## Install

### npm

```sh
npx @yakupseymen/nowdiff@latest
# or
npm install -g @yakupseymen/nowdiff
```

The npm package is a small shim; the correct prebuilt binary for your platform
is installed through optional dependencies (no post-install download).

### Go

```sh
go install github.com/yakupseymen/nowdiff/cmd/nowdiff@latest
```

### Prebuilt binaries

Download the archive for your OS/architecture from
[Releases](https://github.com/yakupseymen/nowdiff/releases) and put `nowdiff`
somewhere on your `PATH`. Checksums are published alongside every release.

## Usage

```sh
nowdiff                 # snapshot the current directory at startup
nowdiff ./path          # snapshot another directory
nowdiff --git           # compare the working tree against HEAD
nowdiff --git ./subdir  # git mode rooted at a subdirectory
```

Press `q` to quit.

### Modes

| Mode | Flag | Baseline |
| --- | --- | --- |
| Since start (default) | `--since-start` | Snapshot taken when `nowdiff` starts |
| Git | `--git` | `git HEAD` |

`r` resets the baseline in since-start mode (after a `y`/`n` confirmation).
The baseline is fixed in git mode, so reset is disabled there.

### Keys

| Key | Action |
| --- | --- |
| `j` / `k` / `↓` / `↑` | Move selection |
| `g` / `G` | Jump to first / last |
| `Ctrl+d` / `Ctrl+u` | Scroll half a page |
| `Enter` / `Space` / `→` | Expand folder, or focus the preview |
| `←` / `h` | Collapse folder, or return to the tree |
| `Tab` | Toggle focus between tree and preview |
| `f` | Follow the most recently changed file |
| `a` | Show all files (not only changed ones) |
| `c` | Toggle compact view (changed hunks only) |
| `s` | Open settings |
| `t` | Cycle sort: path → status → changes |
| `d` | Toggle unified / side-by-side diff |
| `p` | Toggle full file / diff |
| `r` | Reset baseline (since-start mode only) |
| `l` | Open the event log |
| `/` | Filter paths (type, `Enter` to apply, `Esc` to clear) |
| `y` | Copy the selected path to the clipboard |
| `?` | Help |
| `q` | Quit |

The mouse works too: click to select, scroll the tree or preview, drag the
divider between the panes to resize the sidebar, and click `settings` or
`help` in the footer to open them. Modal dialogs keep the current view visible
behind a dimmed backdrop, so theme changes are previewed live.

When `nowdiff` runs inside a git repository, the current branch is shown in the header in both modes (for example `[main]`). Detached HEAD and non-repository directories simply omit it.

### Settings

Press `s` to open the settings overlay. Use `j`/`k` to move and `←`/`→`
(or `Enter`) to change a value. Changes apply live and are saved immediately.

| Setting | Values |
| --- | --- |
| Theme | `default`, `midnight`, `nord`, `gruvbox`, `solarized` |
| Compact view | on / off |
| Baseline | since start / git HEAD |
| Watch mode | fsnotify / polling / off |
| Poll / refresh interval | 250ms – 5s |
| Show all files | on / off |
| Follow newest | on / off |
| Preview mode | unified diff / side-by-side / full file |

Themes recolor the whole UI, including syntax highlighting and diff
backgrounds. Switching the baseline restarts the session and takes a fresh
snapshot (or a fresh `git HEAD` baseline). Watch mode and the refresh interval
apply to the running session without losing the current changes.

Settings are stored in `$XDG_CONFIG_HOME/nowdiff/config.json`, or in the
platform user config directory when `XDG_CONFIG_HOME` is not set (on macOS,
`~/Library/Application Support/nowdiff/config.json`). Command-line flags take
precedence over saved settings. The file is written atomically with `0600`
permissions.

### Compact view

Compact view (`c`) removes the file tree and renders every changed file in a
single scrollable column. Each file gets its own bordered card with a
`1/20`-style position counter, status, path, line stats, and size, and only
changed hunks are shown with three context lines, standard
`@@ -a,b +c,d @@` headers, and `⋯ N unchanged lines` gap markers. Scroll with
`j`/`k`, `g`/`G`, and `Ctrl+d`/`Ctrl+u`. Press `c` again to return to the tree.

### Plain output

`nowdiff` adapts when stdout is not an interactive terminal.

```sh
nowdiff --plain            # live redraw for a TTY, one event per line for pipes
nowdiff --plain --all      # include unchanged files
nowdiff --once             # one snapshot, then exit
nowdiff --json --once      # one JSON snapshot, then exit
nowdiff --json             # newline-delimited events
```

`--json` emits one JSON object per line. The first event is a snapshot:

```json
{"type":"snapshot","root":"/src/app","branch":"main","baseline":"started 14:02:11","stats":{"files":2,"modified":1,"added":1,"deleted":0,"renamed":0,"lines_added":24,"lines_deleted":3},"files":[{"path":"a.go","status":"M","added":24,"deleted":3,"size":812}]}
```

Subsequent events look like:

```json
{"type":"change","time":"2026-12-05T14:03:02Z","file":{"path":"a.go","status":"M","added":2,"deleted":1,"size":912}}
```

### Flags

```
--git                  Compare against git HEAD instead of the session start
--since-start          Compare against a snapshot taken at startup (default)
--plain                Plain output instead of the interactive TUI
--json                 Newline-delimited JSON output (implies --plain)
--once                 Render one snapshot and exit (implies --plain)
--all                  Include unchanged files in the tree
--no-color             Disable colors
--no-default-ignores   Do not skip .git, node_modules, vendor, and caches
--ignore PATTERN       Additional ignore pattern (repeatable, comma-separated)
--no-cache             Do not cache baseline file contents
--keep-cache           Keep the session cache on exit
--cache-dir DIR        Base directory for the content cache
--no-watch             Do not watch for changes (scan once)
--poll                 Poll instead of using fsnotify
--poll-interval D      Polling interval (default 1s)
--theme NAME           Color theme (default, midnight, nord, gruvbox, solarized)
--compact              Start in compact view
--debounce D           Filesystem event debounce (default 180ms)
--max-content-size N   Maximum file size cached in memory or on disk (2MiB)
--max-hash-size N      Maximum file size to hash (64MiB)
--cache-max-size N     Maximum total size of the content cache (2GiB)
--max-diff-bytes N     Maximum bytes diffed per file (8MiB)
--max-diff-lines N     Maximum lines diffed per file (20000)
--version              Print version and exit
```

Sizes accept `512`, `2K`, `4MiB`, `1GB`, and similar forms.

## Ignore rules

`nowdiff` reads nested `.gitignore` and `.nowdiffignore` files, supports
negation (`!keep.log`), and always skips heavy directories such as `.git`,
`node_modules`, `vendor`, `.venv`, `__pycache__`, `.cache`, `dist`, and
`build`. Use `--no-default-ignores` to turn off only the built-in list, and
`--ignore` for one-off patterns.

Hashing is lazy: a file is only re-hashed when its size, mtime, or inode
changes. Content is cached by SHA-256 in the user cache directory, with a
configurable total cap and automatic cleanup of sessions older than 7 days.

## Preview details

- Unified and side-by-side diffs with line numbers.
- Syntax highlighting via Chroma for source files.
- JSON is pretty-printed; CSV and TSV are aligned into columns.
- Images (PNG, JPEG, GIF, WebP, BMP, TIFF) render as 24-bit half blocks. This
  works in any truecolor terminal, including Ghostty, Kitty, iTerm2, WezTerm,
  and Alacritty.
- Binary files show type, size, and a content hash instead of garbage.
- Large files are capped before diffing or hashing; the UI says so.

## Why not just `git diff`?

Because half the time there is no commit to diff against. Coding agents,
scaffolding tools, and experiments edit your tree without touching git.
`nowdiff` answers the more immediate question: **what changed since I started
looking?** It also works in directories that are not git repositories at all.

## Development

```sh
go build ./...
go test ./...
go vet ./...
```

Build a single static binary with `CGO_ENABLED=0`. Releases are built with
GoReleaser for `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`,
and `windows/amd64`.

## License

MIT. See [LICENSE](LICENSE).
