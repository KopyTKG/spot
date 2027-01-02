# spot

**Dialogs and launchers for Wayland, written in TOML and CSS.**

Describe a window in a TOML file (fields, a list, tiles, a search box), style it with GTK
CSS, run `spot config.toml`, and read the answer from stdout or an exit code. The same pieces
build an **application launcher**, a **run bar**, a calculator or a file finder: no code, one
config each.

spot draws one window at a time as a layer-shell overlay, with the keyboard in it, and gets
out of the way: Enter submits, Esc cancels. A small background daemon keeps the window alive
between dialogs so a menu hands over to the next without flicker. It is for the dialog, not for
ambient widgets; [eww](https://github.com/elkowar/eww) and Waybar do that.

```
┌───────────────────────────────────────┐
│ 🔍 = 2+2*10                           │       a launcher: prefix = hands the search
│ ┌───────────────────────────────────┐ │       to a command; the result row is the
│ │ ▦  22                             │ │       answer, Enter copies it
│ │    2+2*10                         │ │
│ └───────────────────────────────────┘ │
└───────────────────────────────────────┘
```

## What it does

- **Dialogs.** `field`, `password`, `text`, `select`, searchable `list` (smart abbreviation
  matching, multi-select), `collapsible` sections and groups, icon `tiles`, `toggle`, `scale`; live `switch`, `segmented` and `button` controls and switch rows
  that apply at once; validation with
  `pattern` / `required`; submit to stdout, JSON, or a command.
- **Quick settings.** [Tiles that switch](docs/toml.md#tiles-that-switch) light up when on, with meters
  beside them. [`examples/components`](examples/components/) demos every component.
- **Menus.** [Pages in one window](docs/toml.md#menus) with Back and a search that reaches into the
  pages below; a page can take its rows from a mod.
- **Launchers.** `type = "apps"` lists the installed applications with icons and starts them through
  a template you control (`uwsm-app -- {exec}`); **sources** hand the search to your own commands
  behind a prefix (`=` calculator, `.` files, `@` web, `>` run); `hide_empty` and a default source
  make a bare run bar. See the [launcher guide](docs/launcher.md).
- **Scriptable.** stdin feeds lists, `{field}` placeholders feed commands, documented exit codes,
  and a **Back** control so menus nest without extra code.
- **Keybind friendly.** `toggle = true` makes the key close what it opened and stops repeats from
  stacking windows; `SPOT_QUERY` opens a launcher already in a mode.
- **Yours to style and place.** Everything visual is [GTK CSS](docs/css.md); `anchor`, `margin_*`
  and `offset_*` put a dialog anywhere. Dialog config and CSS are re-read on every call.
- **Fast.** The daemon keeps the window (and the launcher's app index) warm.

## Mods

A **mod** is a small Lua program the daemon runs for you, in a kernel sandbox, only after you approved
what it asks for. It gets and parses data once and hands it to dialogs, bars and scripts:

```sh
spot mods allow sockets                  # read it, type your password and what you accept
spot watch --waybar sockets.count        # for a bar
spot sockets.toml                        # a dialog: from = "sockets.table"
```

Approvals are written by root, so that nothing running as you can add one. Once, set up the script
that asks for your password: see [approving](docs/modding.md#approving).

Experimental since 0.9; needs Linux with Landlock ABI 11. Start with [`examples/mods`](examples/mods/).

## A quick look

A form:

```toml
# ssh.toml
title  = "SSH"
width  = 420
style  = "ssh.css"
footer = "Enter to connect · Esc to cancel"

[[items]]
type  = "field"
id    = "user"
label = "User"

[[items]]
type  = "field"
id    = "host"
label = "Host"

[[items]]
type    = "field"
id      = "port"
label   = "Port"
default = "22"

[submit]
exec  = "setsid -f xdg-terminal-exec ssh {user}@{host} -p {port}"
spawn = true
```

```sh
spot ssh.toml        # a path, or just: spot ssh   (looks up ~/.config/spot/ssh.toml)
```

A launcher:

```toml
# ~/.config/spot/launcher.toml
title  = ""
width  = 640
style  = "launcher.css"
toggle = true                      # bound to a key: pressing it again closes it

[[items]]
type        = "apps"
id          = "app"
placeholder = "Search apps…   = calc · . files · @ web"

[apps.launch]
command = "uwsm-app -- {exec}"

[[sources]]                        # type "= 2+2": the command prints the rows
name     = "calc"
prefix   = "="
exec     = "/usr/lib/spot/sources/calc.sh {query}"
activate = "wl-copy {value}"
```

```lua
hl.bind("SUPER + SPACE", hl.dsp.exec_cmd("spot launcher"))     -- Hyprland
```

More in [`examples/`](examples/) (indexed in its [README](examples/README.md)): a help screen with
folding sections, a run bar, the launcher source scripts, and [`examples/os/`](examples/os/), runnable
scripts that tie spot to a desktop: a power menu, clipboard history, an emoji picker, a window switcher,
a `sudo` askpass.

## Using it

```
spot [flags] <config>
```

`<config>` is a path to a TOML file, or a bare name that is looked up as
`${XDG_CONFIG_HOME:-~/.config}/spot/<name>.toml`. A relative `style` path resolves against the
TOML's own directory.

| Flag | |
|------|-|
| `-h`, `--help` · `-v`, `--version` | Usage · the version |
| `--back` | Show a [Back control](docs/toml.md#back); Back exits with status 4 (`SPOT_BACK=<command>` does too, and runs the command) |
| `--chain` · `--last` | Another dialog follows: keep the window up for it · nothing follows: release it at once |
| `--sub` | Open on top of the dialog that is showing; it returns when this one closes |
| `--replace` | Take the place of the dialog that is showing, and of those under it: they are cancelled (status 1) and this one is drawn in the same window. For keybinds that switch between menus |
| `--window` | Show it as a normal window, which can be moved, tiled and left open (also `window = true`) |
| `--oneshot` | Do not use the daemon (also `SPOT_NO_DAEMON=1`) |
| `--dismiss` · `--quit` · `--status` | Control the daemon: cancel every dialog and release the window · stop it once idle · report whether it runs |

**Exit codes:** `0` submitted, `1` cancelled (Esc, click outside; nothing printed), `2` usage
error, `3` config or runtime error (message on stderr), `4` Back. With
`[submit] on_error = "exit"` a failing command makes spot exit with that command's status.

**Behaviour.** Enter submits and Esc cancels; in a `text` area Enter inserts a newline and
Ctrl+Enter submits. The layer surface covers the output, so a click outside the dialog closes
it, and while the pointer is outside the dialog fades ([`[opacity]`](docs/toml.md#opacity)).
Concurrent `spot` calls are served by one daemon: a call that arrives while a dialog is up waits
its turn, with `--sub` opens on top of it, or with `--replace` (or `replace = true`) takes its place. The first call starts the daemon; to have it ready
at login, enable the user service the packages ship (`systemctl --user enable --now spot.service`)
or run `spot daemon` from your compositor's autostart. Whether a dialog offers Back is the
*caller's* decision (`SPOT_BACK` in the environment), so one config can return to a menu when a
menu opened it and have no Back when a key did. Details: [`docs/daemon.md`](docs/daemon.md) and
[`docs/toml.md`](docs/toml.md#back); [`examples/back.sh`](examples/back.sh) is a runnable
walk-through.

## Documentation

| | |
|-|-|
| **[`docs/toml.md`](docs/toml.md)** | Reference: every TOML setting, from the window and its placement to each widget, `apps`, `[[sources]]`, `[submit]` and the `SPOT_*` environment variables |
| **[`docs/launcher.md`](docs/launcher.md)** | Guide: build a launcher, a run bar or any search-and-run picker; recipes, keybinds, styling, troubleshooting |
| **[`docs/os-integration.md`](docs/os-integration.md)** | Guide: tie spot to your system with shell scripts (power menu, clipboard, window switcher, `sudo` askpass…), keybinds for Hyprland and sway |
| **[`docs/css.md`](docs/css.md)** | Styling: the class tree, every `.spot-*` class, states, a starter stylesheet |
| **[`docs/daemon.md`](docs/daemon.md)** | The daemon: on demand, the systemd user service, `daemon.toml`, control flags, troubleshooting |
| [`docs/roadmap.md`](docs/roadmap.md) · [`CHANGELOG.md`](CHANGELOG.md) | Where it is going · what changed in each release |

For **every key in one runnable file**, see
[`examples/config-reference.toml`](examples/config-reference.toml).

## Install

From the AUR: `spot-bin` (the prebuilt release binary) or `spot-git` (built from the repository
head). Both install `spot`, the mod host `spot-mod-host` beside it, and the README, docs and example configs to `/usr/share/doc/spot/` and a systemd
user unit for the daemon (not enabled; see
[`docs/daemon.md`](docs/daemon.md#systemd-user-service)). Releases are cut manually; see
[`packaging/aur/README.md`](packaging/aur/README.md).

## Build

Requires Go ≥ 1.26 (see `go.mod`), the GTK4 development headers and the gtk4-layer-shell C library.

```sh
# Arch
sudo pacman -S gtk4 gtk4-layer-shell go

go build -o spot .        # or: just build, which also builds spot-mod-host (for mods)
go test ./...             # or: just test (no display needed)
go test -tags gui ./...   # also the dialog tests; they need a Wayland session (nothing is drawn)
```

The code lives under [`internal/`](internal/), with `main.go` only reading flags:

| Package | What is in it |
|---|---|
| `config` | the TOML formats (dialog and daemon), validation, `SPOT_*` overrides |
| `match` | smart matching and grouped lists |
| `launcher` | the `.desktop` index, launching, frecency, `[[sources]]` |
| `protocol`, `client` | the socket messages and the command line's side of them |
| `scheduler` | which dialog is showing, covered or waiting |
| `daemon` | serving the socket and the one-shot run |
| `mod…`, `sandbox`, `parser`, `provider`, `scan`, `approval`, `luaenv` | mods: reading, approving and running them ([`docs/modding.md`](docs/modding.md)) |
| `ui` | GTK: the window, and one `item_*.go` per widget type |

Only `daemon` and `ui` use GTK. Display tests: `go test -tags gui ./internal/ui ./internal/daemon`.
`just test-mods` runs the mod tests and fails if any is skipped: run it before releasing anything
that touches mods, on a kernel with Landlock ABI 11.

`just build` and `just package` bake the git tag into `spot --version`; a plain `go build`
reports `dev`. To set it by hand: `go build -ldflags "-X main.version=1.2.3" -o spot .`

## License

[MIT](LICENSE)
