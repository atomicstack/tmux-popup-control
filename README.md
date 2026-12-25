# tmux-popup-control

Current version: **v0.23.0** — see the [release
notes](https://github.com/atomicstack/tmux-popup-control/releases/latest)
for the latest changes.

Built and tested against tmux `next-3.9` at
[`f1cad95e`](https://github.com/tmux/tmux/commit/f1cad95ed745eb6826e9562526b6800018235dbb)
(2026-12-23). tmux-popup-control tracks tmux HEAD; older releases of tmux
are not supported. The OSC 7501 program status display needs a tmux with
OSC 7501 support, which is not in tmux yet (it is developed on the
[`feat/osc-7501-program-status`](https://github.com/atomicstack/tmux/tree/feat/osc-7501-program-status)
branch); without it those labels are simply absent.

A terminal UI for managing tmux sessions, windows, panes, and plugins from
inside a modal tmux floating pane (`new-pane -O`). Built with [Bubble
Tea](https://github.com/charmbracelet/bubbletea) and [Lip
Gloss](https://github.com/charmbracelet/lipgloss) (v2), using a persistent
control-mode connection via
[gotmuxcc](https://github.com/atomicstack/gotmuxcc). Inspired by
[tmux-fzf](https://github.com/sainnhe/tmux-fzf),
[tpm](https://github.com/tmux-plugins/tpm),
[tmux-resurrect](https://github.com/tmux-plugins/tmux-resurrect), and
[extrakto](https://github.com/laktak/extrakto).

## Demo

A tour of the root menu and every submenu (`prefix + Space`) — see
[DEMOS.md](DEMOS.md) for recordings of all the flows: command completion,
session tree, pane switcher, save/resurrect, and extract.

<img src="https://raw.githubusercontent.com/atomicstack/tmux-popup-control/demo-svg/overview.gif?v=6301471" width="100%" alt="root menu overview — animated demo">

## Quick start

Install into `~/.tmux/plugins/tmux-popup-control` with **one** of these:

```sh
# A) prebuilt release — no Go needed. Grab the tarball for your OS/arch from
#    https://github.com/atomicstack/tmux-popup-control/releases/latest
mkdir -p ~/.tmux/plugins/tmux-popup-control
OS=linux ARCH=amd64 tar -xzf tmux-popup-control-${OS}-${ARCH}.tar.gz -C ~/.tmux/plugins/tmux-popup-control

# B) build from source — requires Go
git clone https://github.com/atomicstack/tmux-popup-control \
  ~/.tmux/plugins/tmux-popup-control
cd ~/.tmux/plugins/tmux-popup-control && go mod vendor && make build
```

Then add the init line as the **last line** of `~/.tmux.conf`:

```tmux
run-shell "~/.tmux/plugins/tmux-popup-control/tmux-popup-control install-and-init-plugins"
```

Restart tmux (or run `tmux source-file ~/.tmux.conf`) and press
**`prefix` + `Space`** to open the menu. See [Installation](#installation) for
the full details and [Usage](#usage) for the rest of the keybindings.

## Usage

Once the plugin is installed (see [Installation](#installation)) and tmux is
reloaded, open the main popup menu with **`prefix` + `Space`**
(`prefix` is your tmux prefix — `Ctrl-b` by default). Navigate with the arrow
keys, type to fuzzy-filter the current list, press `Enter` to select, and
`Escape` to step back a level or close the popup.

A handful of keys skip the main menu and jump straight to a specific tool:

| Binding | Opens |
|---|---|
| `prefix` + `Space` | main popup menu |
| `prefix` + `:` | command menu (browse and run any tmux command, with argument completion) |
| `prefix` + `s` | session tree |
| `prefix` + `e` | extract mode (extrakto-style token grabber) |
| `prefix` + `E` | extract mode, limited to the output of the pane's last command (needs OSC 133) |
| `prefix` + `Ctrl-s` | save sessions (resurrect) |
| `prefix` + `Ctrl-r` | restore sessions from a snapshot (resurrect) |

Every binding is configurable — see [Keybindings](#keybindings) for the complete
list plus the env vars and tmux options that override each default.

## Features

### Session management
- **Switch** between sessions with live pane-capture preview, with the
  session tree initially focused on the currently-attached entry
- **New** session creation via inline form
- **Rename** sessions via inline form
- **Kill** sessions
- **Detach** clients from sessions
- Every tmux command targets sessions, windows, and panes by id, so names
  containing `:` or `.` (allowed since tmux next-3.8) work throughout
- **Tree view** — full session/window/pane hierarchy with expand/collapse,
  multi-word fuzzy filtering across the tree, and per-node live previews;
  marks the currently-attached window with a `(current)` suffix and
  singularises the pane count for single-pane windows
- **Program status** — when a program reports its state with OSC 7501 (tmux
  keeps it as `#{pane_program_state}`), session and window rows in the tree say
  how many of their panes are blocked, in error or working, e.g.
  `work (3 windows) [1 blocked, 2 working]`, so a pane waiting on you is
  visible while its session is collapsed
- **Tree styles** — five connector styles for the tree, set with
  `--tree-style` / `@tmux-popup-control-tree-style`; press `ctrl+t` in the
  tree to cycle through them live:

  ```
  classic   ├─ ▶ claude      arrow   ├─▶ claude      box   ├─⊞ claude
            ├─ ▼ work                ├─▼ work              ├─⊟ work
            │   └─ ▶ 0: vim          │ └─▶ 0: vim          │ └─⊞ 0: vim

  compact   ├▸ claude        rounded ├─▸ claude
            ├▾ work                  ├─┬ work
            │└▸ 0: vim               │ ╰─▸ 0: vim
  ```

### Resurrect (save / restore)
- **Save** sessions — auto-timestamped or named snapshots of all sessions,
  windows, panes, layouts, and optionally pane contents; supports
  interval-based autosaves with bounded retention. Floating panes are
  saved and restored on tmux builds with JSON layouts (next-3.9+)
- **Save as…** — inline form to name a snapshot
- **Restore** sessions — from the most recent save, with progress UI;
  merges windows into existing sessions idempotently
- **Restore from…** — pick any snapshot from the picker, with manual vs
  autosaved snapshots colour-coded; restore timestamps include seconds
- **Delete saved** snapshots — multi-select picker for pruning unwanted
  snapshots, gated behind a y/n confirmation before anything is removed

### Window management
- **Switch** windows with live pane-capture preview
- **Rename** windows via inline form
- **Kill** windows (multi-select)
- **Swap** windows
- **Move** windows between sessions (push/pull)
- **Move** the current window interactively — it is pinned to the highlight
  bar in a session/window tree, up/down walks it through every slot in every
  session (showing the index it, and any shuffled neighbours, will land on),
  enter performs the move and esc cancels
- **Link** windows into other sessions
- **Find window by content** — the same search as *find pane by content*
  below, listing each window that has a matching pane
- **Layout** presets with live preview (even-horizontal, even-vertical,
  main-horizontal, main-vertical, tiled)

### Pane management
- **Switch** panes with live pane-capture preview
- **Rename** panes via inline form
- **Kill** panes (multi-select)
- **Swap** panes
- **Join** panes from other windows (multi-select)
- **Break** pane out to its own window
- **Resize** panes (left/right/up/down)
- **Capture** pane scrollback to file with configurable template path
  (supports tmux format variables and strftime tokens)
- **Running command** in pane labels: when the shell marks its commands with
  OSC 133, a pane shows the command line it is running (`make test` rather
  than `make`) in every pane list and in the tree, so you can filter panes by
  what they run; a pane whose last command failed shows `[exit N]`
- **Program status** in pane labels: a pane whose program reports OSC 7501
  status shows it after the command, e.g. `[claude blocked (permission)]`, in
  every pane list and in the tree; type `blocked` to filter for the panes that
  are waiting on you
- **Find pane by content** — type any text to list the panes, across every
  session, whose contents contain it (case-insensitive, searched live as you
  type). The preview scrolls to the match and highlights it; enter switches to
  the pane. Only the visible screen is searched by default; `alt+a` ticks
  **all history** to search each pane's full scrollback

### Plugin management
- **Install** plugins declared via `@plugin` in tmux config (tpm-compatible)
- **Update** plugins via git pull (multi-select, with `[all]` option)
- **Uninstall** plugins with per-plugin confirmation (multi-select, with `[all]` option)
- **Status columns** in update/uninstall submenus and preview panel showing
  installed/undeclared state with color coding
- **`install-and-init-plugins`** CLI subcommand — drop-in replacement for tpm's
  `run '~/.tmux/plugins/tpm/tpm'` in tmux.conf; sources installed plugins at
  startup and opens a deferred popup for any that need installing

### Other menus
- **Customize-mode** — opens tmux's built-in `customize-mode` directly
- **Keybinding** browser — lists all tmux key bindings, filterable
- **Command** browser — lists all tmux commands, filterable, with contextual
  argument completion for flags, flag values, and positional parameters;
  preserves `tmux lscm` flag order, keeps repeatable flags available, uses
  Tab as the only completion accept key, and offers completion for tmux
  option names, hook names, and enumerated option values via a built-in
  catalog covering every documented option, hook, and value with
  descriptions (`set-option`, `set-window-option`, `set-hook`,
  `show-options`, etc.); option and hook names, completion candidates,
  and contextual help text are scope-coloured (server / session / window /
  pane / user), colour values render inline rather than as swatch blocks,
  and a live user-option loader exposes user-defined `@…` options

### Extract (extrakto-style)
- Captures pane text (by default the originating pane's visible screen) and extracts tokens to
  fuzzy-find, then insert or copy — retype paths, URLs, git hashes, and
  command output without reaching for the mouse (works over SSH, since it
  operates on captured text)
- Token categories (in cycle order): **word**, **line**, **path**, **quote**,
  **s-quote**, **quoted** (inner text of `"…"`/`'…'`), **url**, **host**
  (hostname from urls — `scheme://`, `user@host:` scp, etc.), and **all**
  (path ∪ url ∪ quote ∪ s-quote). Patterns ported from extrakto's filter
  definitions
- Grab areas (capture scope): **pane** (current pane, visible screen —
  default), **pane-history** (current pane, full scrollback), **viewport**
  (the visible screen of every pane the current window shows; just the
  current pane while the window is zoomed), **window-history** (every pane,
  full scrollback), and **last-output** (the output of the
  current pane's most recent command that printed anything; needs a shell
  that marks its commands with OSC 133, otherwise the area says so)
- `Ctrl-F` opens the token-mode selector popup and `Ctrl-G` opens the grab-area
  selector popup, each advancing to the next value in the same press; the bottom
  bar shows both as `mode: <current> <^f>   area: <current> <^g>`. Each further
  hotkey press or the arrow keys cycle its selector, re-extracting
  in place while preserving your filter query. The popup auto-dismisses after 1s
  or on `Enter`; `Esc` reverts to the previous value (only one popup opens at a time)
- `Enter` inserts the selection into the originating pane; `Tab` / `Ctrl-Y`
  copies it to a tmux buffer **and the system clipboard**; `Shift-Tab` marks
  multiple tokens (joined with spaces, or newlines for the line/all categories)
- System-clipboard copy detects the host OS and shells out to the native tool
  (`pbcopy` on macOS; `wl-copy`/`xclip`/`xsel` on Linux; `clip` on Windows). The
  tmux buffer stays the source of truth — a clipboard failure never blocks the copy
- Reachable from the root menu or directly via `--root-menu extract` (see the
  keybinding below); quits on `Esc` when invoked directly
- `--menu-args <grab area>` opens a direct invocation on that area;
  `prefix` + `E` uses it to start on **last-output**
- OSC-52 (for remote copy), edit/open actions, and `@extrakto-*` config
  compatibility are planned follow-ups

### UI
- Flat menu style (`--menu-style flat` / `@tmux-popup-control-menu-style flat`):
  the main menu lists every action in one level, each prefixed by its
  category (`window-layout`, `pane-kill`, `session-tree`), so a single filter
  reaches any action. Entries open the same levels as the nested menu; `Esc`
  returns to the list
- Fuzzy-search filtering on every menu level
- Breadcrumb navigation with push/pop menu stack; the breadcrumb is shown in the
  popup pane's title (tmux draws it in the pane border) rather than a header row
- Side-by-side preview panel with ANSI rendering and mouse-wheel scrolling
  (wheel over the panel scrolls it; wheel over the list moves the cursor)
- Menu data follows tmux state live: the popup reacts to control-mode
  notifications and polls only as a safety net; an open list keeps the cursor
  on the same item as entries come and go
- Multi-select with Tab for bulk operations
- Command prompt help line with tmux command summaries under the input field
- Command completion popup with ghost hints, aligned flag/parameter
  descriptions, wraparound navigation, viewport-sized page up/down scoped
  to the popup, stable width across scrolling (hard-capped at 50 visible
  columns so a single long candidate cannot blow the popup across the
  screen), and live tmux-backed value candidates
- Thin vertical-line scrollbar column on every long list (main menu,
  completion popup, session tree), rendered outside row highlighting so
  selection styling never bleeds into the scrollbar glyph
- Mouse support: click a row to move the cursor to it, double click to
  activate it (the same as `Enter`), and scroll the wheel over the list or
  the preview panel. Checkboxes in multi-select lists, tree expand/collapse
  arrows, the "all history" tick box, completion candidates and form fields
  are clickable too. Needs `set -g mouse on` in tmux
- y/n confirmations show bordered **yes** / **no** buttons that highlight
  under the pointer and can be clicked; the `y` and `n` keys still answer them
- Hybrid progress bar with gradient blocks and background fill for
  save/restore operations, smoothed at ~60 fps via a lerped display value
  so bursts of restore events do not look jerky
- Non-selectable header items for menu section grouping

## Not yet implemented

- **Process management** — menu entries exist but no action handlers are wired up
- **Clipboard** — menu entries exist but no action handlers are wired up

## Prerequisites

- go 1.27+
- `tmux` 3.2+ available in `$PATH`

## Installation

tmux-popup-control installs like a tpm plugin, and can also **replace** tpm as
your plugin manager. Put it in `~/.tmux/plugins/tmux-popup-control` using either
a prebuilt release or a source build, then wire it into `~/.tmux.conf`.

### Option A — prebuilt release (no Go required)

Download the tarball for your platform from the
[releases page](https://github.com/atomicstack/tmux-popup-control/releases)
(`tmux-popup-control-<os>-<arch>.tar.gz`, for `darwin`/`linux` ×
`amd64`/`arm64`) and extract it into the plugin directory. Each tarball ships
the `tmux-popup-control` binary alongside `main.tmux`:

```sh
mkdir -p ~/.tmux/plugins/tmux-popup-control
tar -xzf tmux-popup-control-<os>-<arch>.tar.gz \
  -C ~/.tmux/plugins/tmux-popup-control
```

### Option B — build from source (requires Go — see [Prerequisites](#prerequisites))

Clone into the plugin directory, then vendor dependencies and build. The
repository does not commit `vendor/`, and `make build` runs offline, so you
must vendor once first:

```sh
git clone https://github.com/atomicstack/tmux-popup-control \
  ~/.tmux/plugins/tmux-popup-control
cd ~/.tmux/plugins/tmux-popup-control
go mod vendor   # fetch dependencies (online)
make build      # compile ./tmux-popup-control (offline)
```

### Wire it into tmux.conf

With either option in place, add the init line as the **last line** of
`~/.tmux.conf`:

```tmux
# ...your `set -g @plugin '...'` declarations go here (if any)...

# Must be the LAST line. Binds tmux-popup-control's own keys, sources every
# installed plugin, and installs any that are missing on startup:
run-shell "~/.tmux/plugins/tmux-popup-control/tmux-popup-control install-and-init-plugins"
```

You do **not** need to declare tmux-popup-control itself as a `@plugin` — the
init line sources its own `main.tmux` (keybindings) automatically.

Reload tmux (`tmux source-file ~/.tmux.conf`) or restart it, then open the menu
with `prefix + Space` (see [Usage](#usage)).

Each key binding is a single `run-shell -C` that tmux expands and runs inside
the server, so a key press starts no shell and no extra tmux client: just the
binary, in a modal floating pane over the pane you pressed it in. The full
`new-pane` command lives in the `@tmux-popup-control-launch` option, so your own
bindings can reuse it:

```tmux
bind-key -T prefix S run-shell -C '#{E:@tmux-popup-control-launch} --root-menu session:tree --menu-args expanded'
```

## Building and running

The repository keeps Go build artifacts inside the workspace (`.gocache/`,
`.gomodcache/`) so it works cleanly in sandboxed environments. `vendor/` is not
committed and `make build` runs offline (`GOPROXY=off`), so after a fresh clone
run `go mod vendor` once (online) before your first `make build`. Use the
Makefile:

```sh
make build           # builds ./tmux-popup-control (offline; needs vendor/)
make run             # runs the application
make test            # runs all tests
make cover           # runs tests with coverage report
make fmt             # gofmt -w .
make tidy            # go mod tidy
make clean-cache     # removes .gocache/ and .gomodcache/
make update-gotmuxcc # fetches latest gotmuxcc + re-vendors (online)
make update-deps     # updates all deps to latest + re-vendors (online)
make release         # cross-compiles + creates GitHub release via gh
make release VERSION=0.7.0 # release a specific version tag
```

`make release` requires the GitHub CLI (`gh`) to be installed and authenticated.

## Configuration

| Flag | Env var | Tmux option | Purpose |
|---|---|---|---|
| `--socket` | `TMUX_POPUP_CONTROL_SOCKET` | | tmux socket path (falls back to `TMUX_POPUP_SOCKET`, then `$TMUX`) |
| `--root-menu` | `TMUX_POPUP_CONTROL_ROOT_MENU` | | open directly into a submenu (e.g. `window`, `pane:swap`, `session:tree`) |
| `--menu-args` | `TMUX_POPUP_CONTROL_MENU_ARGS` | | arguments for the target menu (e.g. `expanded` for `session:tree`) |
| `--width` | `TMUX_POPUP_CONTROL_WIDTH` | | viewport width in cells (0 = terminal width) |
| `--height` | `TMUX_POPUP_CONTROL_HEIGHT` | | viewport height in rows (0 = terminal height) |
| `--footer` | `TMUX_POPUP_CONTROL_FOOTER` | `@tmux-popup-control-footer` | show keybinding hint row |
| `--verbose` | `TMUX_POPUP_CONTROL_VERBOSE` | | print success messages for actions |
| `--no-preview` | `TMUX_POPUP_CONTROL_NO_PREVIEW` | `@tmux-popup-control-no-preview` | disable the side-by-side preview panel |
| `--menu-style` | `TMUX_POPUP_CONTROL_MENU_STYLE` | `@tmux-popup-control-menu-style` | main menu style: `nested` (default, categories with submenus) or `flat` (every action in one list, e.g. `window-layout`) |
| `--tree-style` | `TMUX_POPUP_CONTROL_TREE_STYLE` | `@tmux-popup-control-tree-style` | session tree connector style: `classic` (default), `arrow`, `box`, `compact`, `rounded`; `ctrl+t` cycles them in the tree |
| `--log-file` | `TMUX_POPUP_CONTROL_LOG_FILE` | | log file path |
| `--trace` | `TMUX_POPUP_CONTROL_TRACE` | | enable verbose JSON trace logging |
| `--debug-to-sqlite` | | | write structured debug runs, events, and spans to `<binary>.debug.sqlite3` next to the executable; debug-only, compiled in only with `make build TAGS=sqlitedebug` (release binaries exit with an error if it is set) |
| | `TMUX_POPUP_CONTROL_AUTOSAVE_ICON` | `@tmux-popup-control-autosave-icon` | icon `@tmux-popup-control-autosave-saving` holds while a save is in progress (default `💾`) |
| | `TMUX_POPUP_CONTROL_AUTOSAVE_INTERVAL_MINUTES` | `@tmux-popup-control-autosave-interval-minutes` | automatic save interval in minutes, read live by tmux; `0` or unset disables autosave |
| | `TMUX_POPUP_CONTROL_AUTOSAVE_MAX` | `@tmux-popup-control-autosave-max` | maximum number of retained autosaves; manual saves are never pruned |
| | `TMUX_POPUP_CONTROL_CLIENT` | | explicit client ID override |
| | `TMUX_POPUP_CONTROL_COLOR_PROFILE` | | force colour profile (`ansi256`, etc.) |
| | `TMUX_POPUP_CONTROL_PANE_FILTER` | `@tmux-popup-control-pane-filter` | tmux filter expression for pane list |
| | `TMUX_POPUP_CONTROL_PANE_FORMAT` | `@tmux-popup-control-pane-format` | custom tmux format string for pane labels (replaces the default, including its program status segment) |
| | `TMUX_POPUP_CONTROL_POPUP_BORDER_LINES` | `@tmux-popup-control-popup-border-lines` | border lines for the popup pane (`new-pane -B`, see `pane-border-lines`); unset uses tmux's default |
| | `TMUX_POPUP_CONTROL_POPUP_BORDER_STYLE` | `@tmux-popup-control-popup-border-style` | border style for the popup pane (`new-pane -S`/`-R`); unset uses `pane-border-style`/`pane-active-border-style` |
| | `TMUX_POPUP_CONTROL_POPUP_STYLE` | `@tmux-popup-control-popup-style` | content style for the popup pane (`new-pane -s`); unset uses `window-style` |
| | `TMUX_POPUP_CONTROL_RESTORE_PANE_CONTENTS` | `@tmux-popup-control-restore-pane-contents` | enable pane content capture during save |
| | `TMUX_POPUP_CONTROL_RESURRECT_FROM` | | snapshot name to restore from in CLI subcommand |
| | `TMUX_POPUP_CONTROL_RESURRECT_NAME` | | snapshot name for save/restore CLI subcommands |
| | `TMUX_POPUP_CONTROL_SESSION_FORMAT` | `@tmux-popup-control-session-format` | custom tmux format string for session labels |
| | `TMUX_POPUP_CONTROL_SESSION_STORAGE_DIR` | `@tmux-popup-control-session-storage-dir` | override save/restore storage directory; supports `$HOME` and other env vars |
| | `TMUX_POPUP_CONTROL_SESSION` | | explicit session name override |
| | `TMUX_POPUP_CONTROL_SWITCH_CURRENT` | `@tmux-popup-control-switch-current` | include current session/window/pane in switch menus |
| | `TMUX_POPUP_CONTROL_TREE_STYLE` | `@tmux-popup-control-tree-style` | default style for trees |
| | `TMUX_POPUP_CONTROL_WINDOW_FILTER` | `@tmux-popup-control-window-filter` | tmux filter expression for window list |
| | `TMUX_POPUP_CONTROL_WINDOW_FORMAT` | `@tmux-popup-control-window-format` | custom tmux format string for window labels |

The autosave interval and the three popup styling settings are consumed by
tmux itself, which only reads options. Their env vars are therefore applied by
`main.tmux`: when one is set in the tmux server's environment, `main.tmux`
copies it into the option each time it is sourced, overriding the value from
`tmux.conf`. On a running server, change the option directly, or use
`tmux set-environment -g` and re-source `main.tmux`.

```sh
# a throwaway server with autosave off
TMUX_POPUP_CONTROL_AUTOSAVE_INTERVAL_MINUTES=0 tmux -L test
```

### Keybindings

`main.tmux` binds prefix keys for common actions. Each is configurable via an
env var or a tmux option in `tmux.conf` (env var takes precedence).

| Env var | Tmux option | Default | Action |
|---|---|---|---|
| `TMUX_POPUP_CONTROL_LAUNCH_KEY` | `@tmux-popup-control-launch-key` | `Space` | open the main popup menu |
| `TMUX_POPUP_CONTROL_KEY_COMMAND_MENU` | `@tmux-popup-control-key-command-menu` | `:` | open the command browser |
| `TMUX_POPUP_CONTROL_KEY_SESSION_TREE` | `@tmux-popup-control-key-session-tree` | `s` | open the session tree |
| `TMUX_POPUP_CONTROL_KEY_PANE_SWITCHER` | `@tmux-popup-control-key-pane-switcher` | `f` | open the pane switcher |
| `TMUX_POPUP_CONTROL_KEY_WINDOW_SWITCHER` | `@tmux-popup-control-key-window-switcher` | `w` | open the window switcher |
| `TMUX_POPUP_CONTROL_KEY_PANE_CAPTURE` | `@tmux-popup-control-key-pane-capture` | `H` | capture pane to file |
| `TMUX_POPUP_CONTROL_KEY_RESURRECT_SAVE` | `@tmux-popup-control-key-resurrect-save` | `C-s` | save sessions |
| `TMUX_POPUP_CONTROL_KEY_RESURRECT_RESTORE_FROM` | `@tmux-popup-control-key-resurrect-restore-from` | `C-r` | restore sessions from a snapshot |
| `TMUX_POPUP_CONTROL_KEY_SESSION_RENAME` | `@tmux-popup-control-key-session-rename` | `$` | rename the current session via inline form |
| `TMUX_POPUP_CONTROL_KEY_WINDOW_RENAME` | `@tmux-popup-control-key-window-rename` | `,` | rename the current window via inline form |
| `TMUX_POPUP_CONTROL_KEY_EXTRACT` | `@tmux-popup-control-key-extract` | `e` | extract tokens from the current pane (extrakto-style) |
| `TMUX_POPUP_CONTROL_KEY_EXTRACT_LAST_OUTPUT` | `@tmux-popup-control-key-extract-last-output` | `E` | extract tokens from the output of the current pane's last command |

### CLI subcommands

| Subcommand | Purpose |
|---|---|
| `save-sessions [--name NAME]` | save all sessions to a snapshot; opens a progress popup |
| `restore-sessions [--from NAME]` | restore sessions from a snapshot; opens a progress popup |
| `autosave-now [--socket PATH]` | internal helper run by the autosave monitor hook; saves, prunes and toggles the status indicator |
| `install-and-init-plugins` | sources installed plugins at tmux startup; opens a deferred install popup for any missing plugins |
| `deferred-install` | internal helper invoked via `run-shell -b`; waits for tmux startup, then opens the install UI in a popup pane |
| `--version` | prints the version string and exits |

### Automatic session saves

Autosaves are disabled by default. Enable them by setting an interval:

```tmux
set -g @tmux-popup-control-autosave-interval-minutes 5
set -g @tmux-popup-control-autosave-max 5
```

tmux schedules them itself. `main.tmux` installs a `set-hook -B` monitor that
tmux evaluates every second and that fires once the server has been up for an
interval past the last save, running `autosave-now` in the background. No
process sleeps between saves, there is one scheduler per server however many
clients are attached, and a changed interval applies immediately.

To see a save in progress, add the indicator option to your status line. It
holds `@tmux-popup-control-autosave-icon` (default `💾`) while a save runs and
for a second afterwards, and is empty otherwise:

```tmux
set -ag status-right "#{@tmux-popup-control-autosave-saving}"
```

Autosaves are stored as `auto-YYYY-MM-DDTHH-MM-SS` snapshots, update the
default restore target, and are pruned independently from manual saves. The
restore-from picker shows both snapshot types and colors them differently so
they are easy to distinguish at a glance.

### Migrating from tpm

Replace the tpm `run` line in `~/.tmux.conf`:

```tmux
# before
run '~/.tmux/plugins/tpm/tpm'

# after
run-shell "~/.tmux/plugins/tmux-popup-control/tmux-popup-control install-and-init-plugins"
```

Keep all `set -g @plugin '...'` declarations unchanged — tmux-popup-control
reads the same format. You don't need to add a declaration for
tmux-popup-control itself; its keybindings are sourced automatically by the
init line.

## Architecture

See `CLAUDE.md` for detailed architecture notes. In brief:

```
main.go                   CLI entry point, config, signal handling, plugin subcommands
internal/config/          CLI flags + env vars → Config struct
internal/app/             wires backend + UI model, runs tea.Program
internal/backend/         keeps tmux state fresh from control-mode change hints, with a safety poll
internal/state/           thread-safe in-memory stores (sessions, windows, panes), fed by typed backend events
internal/tmux/            tmux operations via gotmuxcc control-mode + exec fallback
internal/menu/            the menu node table, loaders, action handlers
internal/cmdparse/        tmux command synopsis parsing, completion analysis, and value resolution
internal/cmdhelp/         checked-in tmux command summaries and flag/parameter help data
internal/resurrect/       save/restore orchestration, storage, pane archives
internal/ui/              Bubble Tea model, split across focused files
internal/ui/state/        per-level items, cursor, filter, selection, viewport
internal/ui/form/         text-input forms (rename, new session, save-as, pane capture)
internal/extract/         extrakto-style token extraction from captured pane text
internal/contentsearch/   substring search over captured pane text (find by content)
internal/clipboard/       system clipboard copy
internal/tmuxopts/        embedded tmux option / command catalog
internal/shquote/         shell-safe quoting and field splitting
internal/format/table/    columnar table formatting with alignment
internal/plugin/          plugin management (discover, install, update, uninstall, source)
internal/theme/           lipgloss styles
internal/logging/         structured JSON log file, trace events, and SQLite debug sink (`sqlitedebug` build tag)
internal/testutil/        integration test helpers
```

## Dependencies

- [bubbletea v2](https://github.com/charmbracelet/bubbletea) — terminal UI framework
- [bubbles v2](https://github.com/charmbracelet/bubbles) — text input, cursor components
- [lipgloss v2](https://github.com/charmbracelet/lipgloss) — terminal styling and layout
- [charmbracelet/x/ansi](https://github.com/charmbracelet/x) — ANSI-aware string operations
- [gotmuxcc](https://github.com/atomicstack/gotmuxcc) — tmux control-mode client (vendored)
- [fuzzysearch](https://github.com/lithammer/fuzzysearch) — fuzzy string matching
