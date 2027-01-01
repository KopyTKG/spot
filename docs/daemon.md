# The daemon

Since 0.4.0 dialogs are shown by a background process, `spot daemon`, that owns
one layer-shell window. `spot <config>` is a thin client: it hands the config
path, its environment and any stdin to the daemon, waits for the answer, prints
it and exits with the usual [exit status](toml.md#running-it). Scripts do not
change.

## Contents

- [Why a daemon](#why-a-daemon)
- [Running it](#running-it)
  - [On demand (default)](#on-demand-default)
  - [systemd user service](#systemd-user-service)
  - [Compositor autostart](#compositor-autostart)
  - [Without the daemon](#without-the-daemon)
- [`daemon.toml`](#daemontoml)
- [Controlling it](#controlling-it)
- [How dialogs share the window](#how-dialogs-share-the-window)
- [Environment](#environment)
- [Files](#files)
- [Troubleshooting](#troubleshooting)

## Why a daemon

Moving from one dialog to the next reuses the window. A menu that opened a
sub-menu used to destroy one surface and create another, and the fade started
over each time; now the content is swapped in place. The daemon holds no state
of its own: the TOML and CSS are read again on every request, so edits show on
the next open.

## Running it

### On demand (default)

Nothing to set up. The first `spot` call starts `spot daemon` in the background
(that call is a moment slower, once) and later calls reuse it. Two calls that
race to start one end up with a single daemon. Its output goes to
`~/.local/state/spot/daemon.log` (see [`log`](#daemontoml)).

### systemd user service

Starting the daemon at login makes even the first dialog instant, and its
output goes to the journal. The AUR packages install the unit as
`/usr/lib/systemd/user/spot.service`; from a source checkout copy
[`packaging/systemd/spot.service`](../packaging/systemd/spot.service) to
`~/.config/systemd/user/` (and fix the `ExecStart` path if `spot` is not in
`/usr/bin`). Then:

```sh
systemctl --user daemon-reload          # only after copying the file by hand
systemctl --user enable --now spot.service
```

The unit is tied to `graphical-session.target`: it starts once the session is
up and stops with it. That needs a session that reaches the target with
`WAYLAND_DISPLAY` imported into the user manager, which **uwsm** does for
Hyprland, Sway and others. Without such a session manager either import the
variables yourself from the compositor's autostart:

```sh
# Hyprland: hyprland.conf
exec-once = systemctl --user import-environment WAYLAND_DISPLAY XDG_CURRENT_DESKTOP && systemctl --user start spot
```

or use [compositor autostart](#compositor-autostart) instead.

```sh
systemctl --user status spot      # is it running, which build
journalctl --user -u spot -f      # its log
systemctl --user restart spot     # after editing daemon.toml
```

Notes:

- `Restart=on-failure`: a crash brings it back; `spot --quit` stops it until
  the next `spot` call starts one on demand.
- **On demand, through the unit.** The installed spot (`/usr/bin/spot`) starts
  a missing daemon with `systemctl --user start spot.service` when the unit is
  there, so it runs under systemd and not in the cgroup of whatever called
  first (a bar's `spot watch`: stopping the bar's service would kill the
  daemon with it). It needs no `enable` for that. Without the unit, a build
  elsewhere, or a unit that does not bring a daemon up within 3 seconds, the
  caller starts one itself, logging to the [log file](#daemontoml).
- **Upgrades.** After a package upgrade the first `spot` call sees a daemon
  from the old build, stops it and starts the new one, through the unit as
  above.
- **What spot starts outlives it.** The unit has `KillMode=process`: stopping
  or restarting it ends only the daemon, not the apps and terminals started
  from it. Those still count towards the unit's memory and tasks, and
  `systemctl --user status spot` lists them. To give each its own scope, start
  them through `uwsm-app --` or `systemd-run --user --scope` in `[menu]
  terminal` and `[apps.launch] command`.

### Compositor autostart

Without systemd, start it from the compositor:

```ini
# Hyprland
exec-once = spot daemon
# Hyprland under uwsm, so it gets its own scope
exec-once = uwsm-app -- spot daemon
```

```ini
# Sway
exec spot daemon
```

`spot daemon` exits at once (status 0) if one is already running on the same
socket, so a second start is harmless.

### Without the daemon

`--oneshot` or `SPOT_NO_DAEMON=1` shows the dialog in a window of its own, the
pre-0.4 way. spot also falls back to this when no daemon can be reached or
started (for example with no `WAYLAND_DISPLAY`). Chaining and `--sub` then do
nothing.

It does not fall back once the daemon has taken the dialog: a daemon that
stops while the dialog is up (a crash, `kill`) may already have run what was
chosen, so spot exits with status 3 and says the daemon stopped and that what
the dialog was doing may have happened, rather than showing it a second time.

## `daemon.toml`

Optional settings, in `${XDG_CONFIG_HOME:-~/.config}/spot/daemon.toml`. It is
not a dialog: `spot daemon` is the subcommand, so the name never clashes with a
dialog config looked up by name. A commented copy with every key is
[`examples/daemon.toml`](../examples/daemon.toml).

```toml
# ~/.config/spot/daemon.toml
socket = "$XDG_RUNTIME_DIR/spot.sock"
log    = "~/.local/state/spot/daemon.log"
grace  = 120
chain  = 1500
# notify = ""        # no notification when a dialog fails to open
```

| Key | Default | Description |
|-----|---------|-------------|
| `socket` | `$XDG_RUNTIME_DIR/spot.sock` | Unix socket the daemon listens on and clients connect to. `SPOT_SOCKET` overrides it. |
| `log` | `$XDG_STATE_HOME/spot/daemon.log` | Output of a daemon a client starts on demand. Emptied at a start when it has grown past 1 MiB. A daemon run by systemd logs to the journal and does not use it. |
| `grace` | `120` | Milliseconds the window stays mapped, empty, after a dialog closes, waiting for the next one. `0` releases it at once. |
| `keyboard_release` | `false` | `keyboard_release` of dialogs that say nothing of it ([toml.md](toml.md#letting-the-keyboard-go)). |
| `widgets` | | [Desktop widgets](toml.md#desktop-widgets) to put up when the daemon starts: config paths or names. Those already up stay. A change of the list applies while the daemon runs: an added widget is put up, a removed one taken down. Run the daemon from your session's start to have them at login. |
| `layer` | `top` | The layer-shell layer of dialogs that name none: `top`, under fullscreen windows, or `overlay`, above them. A dialog's own `layer` wins. |
| `[animation]` | | The [animation](toml.md#animation) of dialogs that say nothing of it: a table, so write it after the other keys. |
| `chain` | `1500` | Milliseconds an answered `--chain` dialog (or one left with Back) stays on screen while the next dialog starts. |
| `theme_hook` | | A `sh -c` command run each time the [theme](themes.md#following-from-outside) is switched. |
| `notify` | `notify-send` | How to report a dialog that did not open, [see below](#when-a-dialog-does-not-open). `""` turns it off; any other value is a `sh -c` command. |

- Paths expand `$VARS` and a leading `~/`; a relative path is relative to the
  file's directory.
- `grace` and `chain` take 0-60000.
- **Unknown keys are errors**, so a typo is reported instead of silently
  ignored.
- The daemon reads the file **once, when it starts**: restart it after an edit
  (`systemctl --user restart spot`, or `spot --quit`). Clients read it on every
  call, for `socket` and `log`.
- A **broken file** is reported on stderr (the journal, for the service) and
  ignored: spot runs with the defaults rather than refusing to show dialogs.
- `--oneshot` dialogs (and password dialogs, shown by their own process) use
  its `layer` and `notify`; `grace` and `chain` do not apply to them, as the
  process ends with its dialog.

When to change the timing:

- Scripts that take a while between menus (a slow `nmcli`, say) make the window
  vanish and come back: raise `grace`, or call the first dialog with `--chain`.
- A `--chain` dialog that is followed by nothing stays on screen for `chain` ms;
  lower it, or end such flows with `--last`.

### When a dialog does not open

Started from a keybind, a bar or a menu, a dialog with a broken config used to fail silently: the
error went to a stderr nobody reads. When a config cannot be read or is invalid, or the dialog cannot
be shown, **and stderr is not a terminal**, spot also sends a notification naming the file and the
error. stderr and the exit status (3) are the same either way, so scripts are unaffected. Cancelling
a dialog, and a failing command of a dialog, do not notify.

The default is `notify-send` (any notification daemon: mako, dunst, …); without it nothing more
happens. A command of your own gets the text in `$SPOT_NOTIFY_TITLE` and `$SPOT_NOTIFY_BODY`:

```toml
notify = 'printf "%s: %s\n" "$SPOT_NOTIFY_TITLE" "$SPOT_NOTIFY_BODY" >> ~/spot-errors.log'
```

`SPOT_NO_NOTIFY=1` turns it off for one call. A broken `daemon.toml` itself is reported on stderr and
ignored, so the default applies.

### Who can use the socket

Only your own user. The daemon and the client each check the user at the other end of every
connection before sending or running anything, so it does not rest on file permissions alone. Without
`XDG_RUNTIME_DIR` the socket sits in `/tmp/spot-<uid>/`, which is refused unless it is a real
directory of yours that nobody else can enter. When the socket cannot be trusted, spot says so,
leaves the daemon alone and shows the dialog itself. A daemon run as another user (`sudo` pointed at
your socket, say) is refused for the same reason.

### What does not go through the daemon

A dialog with a `password` item is shown by the calling `spot` itself, above the
daemon's dialog if one is up. So are one in a [normal window](toml.md#a-normal-window)
and one with a [backend](toml.md#backend). Run as root, `spot` uses no daemon, and a daemon
refuses to start as root.
The daemon refuses such a dialog from any caller. At most 32 dialogs may wait their
turn.

## Mods (experimental)

Mods have a file of their own, `~/.config/spot/mods.toml`, which a spot without mods does not read:

```toml
mods = ["sockets"]            # providers to run; each must also be approved
mods_dir = "mods"             # optional, relative to this file

[mod.sockets]                 # settings, spot.config in the mod
limit = 10
```

```sh
spot mods allow sockets       # approve it, at a terminal, with your password
spot get sockets.table        # a value; --json for scripts, --fresh to refuse an old one
spot watch --waybar sockets.count   # now and on every change, for a bar
spot mods                     # approved, running or failing
spot mods reload sockets      # start it anew
spot call sockets.refresh     # a request
spot mods log sockets         # what it said, and how it failed
spot mods audit sockets       # what it ran, read, wrote and was refused
```

A mod runs only if it is listed **and** approved as it is now. These settings are read from your home
folder as the system's user database has it, not from `XDG_CONFIG_HOME`; approvals are in
`/var/lib/spot/approvals/`, which only root can write ([approving](modding.md#approving)). The daemon
starts a mod when it is first asked for.

A running or watched mod is checked every two seconds, so that a change or a revocation stops it without
anyone asking. You get a notification when a mod starts failing and one when it works again, at most six
an hour for one mod. For a changed mod the notification says what it newly asks for, or that it asks
for nothing new. A `spot watch` carries on across a restart of the daemon, so after `spot --quit` it
starts a new one. See [modding](modding.md).

## Controlling it

| Command | |
|---------|-|
| `spot daemon` | Run the daemon in the foreground (what the service and on-demand start do) |
| `spot --status` | `spot daemon: running (0.4.0), client 0.4.0`, or `not running` (status 1) |
| `spot --dismiss` | Cancel every dialog shown, covered or waiting (their callers exit 1), and release the window. A `submit.exec` still running is stopped. A password prompt is not the daemon's and stays, unless such a command opened it. Exits 0 if there was one, 1 if not (or no daemon runs), 3 if the daemon could not say within 2 s (it is quitting): `spot --dismiss \|\| hyprctl dispatch 'hl.dsp.window.close()'` closes a dialog if one is open, else the window |
| `spot --quit` | Stop the daemon once the current dialogs are done |
| `SIGTERM` / `SIGINT` | Cancel everything and stop at once (`systemctl --user stop spot`) |

A daemon from a different build is replaced automatically on the next call, so
version mismatches after an upgrade need no action.

## How dialogs share the window

- **One at a time.** A request that arrives while a dialog is up waits its
  turn, in order.
- **`--sub`** opens on top of the dialog that is showing; that one comes back,
  state intact, when the sub-dialog closes. Sub-dialogs nest.
- **`--replace`** (or `replace = true` in the config) takes the place of the
  dialog that is showing and of those under it, which are cancelled with
  status 1, whoever is waiting on them: a script reads that as "no". The
  surface stays mapped. Requests waiting their turn still wait, after it, so
  the next dialog of a `--chain` that was between two dialogs comes once this
  one closes. `toggle` comes first: the same config asked for again closes;
  without it the same config again does nothing. A dialog still running its
  `submit.exec` or a mod call is not replaced; the request waits for it.
  Dialogs shown by their own process (`--oneshot`, `--window`, password dialogs) are not
  the daemon's and are never replaced.
- **Password prompts** go first: while one can be typed into, the window is off
  the screen, whatever it shows, and comes back when the prompt is gone or runs
  its command. See [password](toml.md#password).
- **Grace.** When a dialog closes and nothing is waiting, the window stays
  mapped with the dialog hidden for [`grace`](#daemontoml) ms. A request in
  that time takes over the same surface; otherwise the surface is released.
- **`--chain`** keeps an *answered* dialog visible for up to
  [`chain`](#daemontoml) ms, so a menu hands over without any gap. A cancelled
  one never holds the window. Back holds it the same way, since the dialog it
  returns to is being started.
- **`--last`** releases the window at once.
- **Cancelling.** Esc or a click outside closes the top dialog. If a client is
  killed (Ctrl-C, script ends), its dialog goes with it.
- **`submit.exec`** runs without blocking the daemon, so a command may itself
  call `spot` (typically with `--sub`).

## Environment

Each request carries the caller's environment and working directory.
`SPOT_*` overrides and `submit.exec` / `spawn` commands use **the caller's**,
not the daemon's, so a service with a minimal environment still runs commands
the way the calling script would.

| Variable | Read by | |
|----------|---------|-|
| `SPOT_SOCKET` | client, daemon | Socket path; wins over `daemon.toml`. Run a second, separate daemon with it. |
| `SPOT_NO_DAEMON` | client | Any value: same as `--oneshot` |
| `SPOT_NO_NOTIFY` | client | Any value: no notification when a dialog does not open |
| `WAYLAND_DISPLAY` | client, daemon | Without it the client does not try the daemon; the daemon needs it to draw |
| `XDG_CONFIG_HOME` | client, daemon | Where `spot/daemon.toml` is looked for |
| `XDG_RUNTIME_DIR` | client, daemon | Default socket directory (else `/tmp/spot-<uid>/`, a folder of your own with mode 0700) |
| `XDG_STATE_HOME` | client | Default log directory |

## Files

| Path | |
|------|-|
| `~/.config/spot/daemon.toml` | Optional settings (above) |
| `$XDG_RUNTIME_DIR/spot.sock` | The socket (mode 0600) |
| `$XDG_RUNTIME_DIR/spot.sock.lock` | Held while a daemon runs; makes concurrent starts end with one |
| `~/.local/state/spot/daemon.log` | Output of an on-demand daemon |
| `/usr/lib/systemd/user/spot.service` | The user unit (AUR packages) |

## Troubleshooting

- **Dialogs open in their own window, no chaining.** The daemon could not be
  reached or started. Check `spot --status`, then the log
  (`journalctl --user -u spot` or `~/.local/state/spot/daemon.log`). A common
  cause is a service started before `WAYLAND_DISPLAY` was imported: see
  [systemd user service](#systemd-user-service).
- **The service is active but `spot` starts another daemon.** The two disagree
  on the socket: the service's environment has a different `XDG_RUNTIME_DIR`
  or `SPOT_SOCKET`. Set `socket` in `daemon.toml`, which both read.
- **Edits to `daemon.toml` have no effect.** Restart the daemon.
- **`spot: …daemon.toml: …(using daemon defaults)`** on every call: fix or
  remove the file.
