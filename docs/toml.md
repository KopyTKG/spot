# TOML reference

Your editor can check these files as you write them: [editors.md](editors.md).

A spot config is one TOML file. Top-level keys describe the window, `[opacity]`
tunes the fade, `[[items]]` are the widgets (top to bottom, in file order) and
`[submit]` says what happens on Enter.

```toml
title = "SSH"
width = 420
style = "theme.css"

[[items]]
type = "field"
id   = "host"

[submit]
stdout = "{host}"
```

For a single commented file with every key and its default, see
[`examples/config-reference.toml`](../examples/config-reference.toml).

## Contents

- [Running it](#running-it)
- [Window](#window)
- [`[opacity]`](#opacity)
- [`[animation]`](#animation)
- [`[back]`](#back)
- [`[backend]`](#backend)
- [Actions](#actions)
- [The config's folder](#the-configs-folder)
- [Setups: approving what your configs run](#setups-approving-what-your-configs-run)
- [Opening another dialog](#opening-another-dialog)
- [Parts in files of their own](#parts-in-files-of-their-own)
- [Items](#items)
  - [Common keys](#common-keys)
  - [`field`](#field) · [`password`](#password) · [`text`](#text) · [`select`](#select)
  - [`list`](#list) · [`apps`](#apps) · [`tiles`](#tiles) · [`toggle`](#toggle) · [`scale`](#scale) · [`stepper`](#stepper)
  - [`collapsible`](#collapsible)
  - [Validation](#validation)
- [`[apps]`](#apps-1) · [`[[sources]]`](#sources)
- [`[submit]`](#submit)
- [Menus](#menus)
  - [Built-in actions](#built-in-actions)
- [Environment overrides](#environment-overrides)

## Mods

`from`, `call`, `run` and `parse` connect items to [mods](modding.md#in-a-dialog), which are in
development. A value that a mod or a parser chose is never pasted into `submit.exec`: read it from
`$SPOT_VALUE_<ID>`. A value starting with `-` stops the submit unless the item sets
`allow_leading_dash = true`.

`[submit]` can do two things without a shell:

```toml
[submit]
copy = "{row}"                 # put it on the clipboard (needs wl-clipboard)

[submit]
call = "network.connect"       # or: make a mod's request, instead of exec
args = ["{row}", "{band}"]     # its arguments
```

A `password` item cannot be used in `copy` or `args`.

## Running it

A first argument of `daemon`, `get`, `watch`, `call`, `parse` or `mods` is a command, not a config. A
config with one of those names is opened by its path: `spot ./watch.toml`.

**A config is a program.** It can run commands when a dialog opens (`state`), as you
type (`[[sources]]`), and when you submit. Open only configs you would run as a
script, and read one from someone else first.

A dialog with a `password` item is always shown by the calling process, never by the
daemon, so the password does not pass through it. See [`password`](#password) for what that
means for the other dialogs. A dialog takes at most 8 MB on stdin.

```
spot [flags] <config>
```

`<config>` is a path. An argument that is not an existing file, has no `/` and
no `.toml` suffix is looked up as `${XDG_CONFIG_HOME:-~/.config}/spot/<name>.toml`
(`spot power` opens `~/.config/spot/power.toml`).

| Flag | |
|------|-|
| `-h`, `--help` | Usage |
| `-v`, `--version` | Print the version |
| `--back` | Show a [Back control](#back); Back exits with status 4 |
| `--chain` | Another dialog follows this one: keep the window up for it |
| `--last` | Nothing follows: release the window immediately |
| `--sub` | Open on top of the dialog that is showing; it returns when this one closes |
| `--replace` | Take the place of the dialog that is showing, and of those under it: they are cancelled (status 1) and this one is drawn in the same window. For keybinds that switch between menus |
| `--window` | Show it as a [normal window](#a-normal-window). Not with `--sub` or `--replace` |
| `--oneshot` | Do not use the daemon (also `SPOT_NO_DAEMON=1`) |
| `--dismiss`, `--quit`, `--status` | Control the daemon: cancel everything and release the window / stop it once idle / report whether it runs |

Dialogs are shown by a background daemon, started on first use, so chained
dialogs reuse one window. `--chain`, `--last`, `--sub` and the daemon controls
are described in [`daemon.md`](daemon.md), with the systemd service and
`daemon.toml`.

| Exit code | Meaning |
|-----------|---------|
| `0` | Submitted |
| `1` | Cancelled (Esc or a click outside the dialog); nothing is printed |
| `2` | Usage error (bad flag, missing or extra argument) |
| `3` | Config or runtime error (unreadable file, invalid TOML, bad `pattern`, GTK failure); message on stderr |
| `4` | [Back](#back): the Back control, Backspace on an empty search or on tiles, or Alt+Left; nothing is printed |

With `on_error = "exit"` a failing `exec` command makes spot exit with *that
command's* status instead.

Enter submits and Esc cancels. In a [`text`](#text) item Enter inserts a
newline; Ctrl+Enter submits. F5 or Ctrl+R reads every state and every
[list that is fed](#lists-that-update) again. When the caller offers [Back](#back), Backspace
(on tiles, a list, or an empty search box) and Alt+Left go back. The layer surface covers the whole output, so a
click outside the dialog cancels it.

**Moving around.** Up and Down go from item to item; Left and Right work within one: a slider, the
segments of a `segmented`, a row of tiles. Home on a tile goes to the first one, with the top of the dialog in view where both fit. Enter or Space flips or presses what the keyboard is on (in a list with switch rows, Space does so
while the search is empty).
In a `list` and a `text` item they move through the rows and lines, and go on to the next item past the
first or last one. With several lists, the keys are for the one the keyboard is in. The focused control
has `:focus-visible` to style.

## Window

| Key | Default | Description |
|-----|---------|-------------|
| `title` | none | Heading shown at the top, also the window title |
| `anchor` | `center` | Where the dialog sits: `center`, `top`, `bottom`, `left`, `right`. Combine with spaces: `top right` |
| `margin_top`, `margin_bottom`, `margin_left`, `margin_right` | `0` | Pixels kept free between the dialog and that screen edge. They only matter on an edge the anchor sits on (`anchor = "top"` + `margin_top = 120` puts it 120 px from the top) |
| `offset_x`, `offset_y` | `0` | Shift the dialog from where the anchor puts it, in pixels; **+ is right / down, − left / up**, whatever the anchor. Works on a centred axis too (`offset_y = -80` lifts a centred dialog 80 px above the middle). It is added to the margins and never pushes the dialog past an edge |
| `width` | natural | Dialog width in px |
| `height` | natural | Dialog height in px |
| `style` | none | CSS file, relative to this TOML (or absolute). See [css.md](css.md) |
| `footer` | none | Small text at the bottom |
| `toggle` | `false` | For dialogs bound to a key (a launcher, a menu): pressing the key again **closes** the dialog instead of opening another, and repeated or held-down presses never pile up in the queue. Matched by config file; the repeat exits with status 1. While the dialog, one it covers or one on top of it runs its `submit.exec` or a mod call, the key does nothing: closing would stop the command halfway |
| `replace` | `false` | For dialogs bound to a key: asked for while another dialog is showing, this one **takes its place** instead of waiting. The one showing, and any it covers, are cancelled (status 1); the window stays up, so nothing flickers. Waiting requests keep waiting. With `toggle` too, the same key again closes it and another key switches; without it, the same key again does nothing. A dialog still running its `submit.exec` or a mod call, on screen or covered, is not replaced: the request waits until the command is over, and then replaces the dialog if it is still up (the command failed and `on_error = "show"` kept it). Asked for again meanwhile, it still waits as one request; another replacing dialog asked for meanwhile waits in its place. The same as `spot --replace`. **Whatever is showing is cancelled**, also a dialog a script waits on, which then reads status 1 as "no": bind it to launchers and menus |
| `window` | `false` | Show it as a [normal window](#a-normal-window) instead of an overlay |
| `layer` | `layer` in [daemon.toml](daemon.md), else `top` | The layer-shell layer: `top`, under fullscreen windows, or `overlay`, above them (a launcher or a menu over a game or a fullscreen video). A dialog opened from another, or with `--sub`, takes the layer of the one it covers unless it names its own `bottom` or `background` makes it a [desktop widget](#desktop-widgets). |
| `placement` | | `under`, `above` or `reserve`: a [desktop widget](#desktop-widgets) and [where it is relative to windows](#windows-under-above-or-beside) |
| `workspace` | all | Widget: the [workspaces](#workspaces) it is shown on, such as `6` or `[6, "web"]` |
| `order` | `0` | Widget with `placement = "reserve"`: its place in the shared strip, lower first |
| `monitor` | | Widgets only: a monitor's name (`DP-1`), or `all` for one on each |
| `keyboard_release` | `keyboard_release` in [daemon.toml](daemon.md), else `false` | Hyprland: an `exclusive` dialog [lets the keyboard go](#letting-the-keyboard-go) while the pointer is on another monitor |
| `keyboard` | `exclusive` | Layer-shell keyboard mode: `exclusive` (always has keys), `on-demand` (focus like a normal window), `none` |

### A normal window

With `window = true`, or `spot --window <config>` for any config, the dialog is a window like those of other
programs: the compositor places it, and it can be moved, resized, tiled and left open. It suits a monitor or a settings
page; launchers, menus and questions are better as the overlay.

- It runs in a process of its own. Overlay dialogs show beside it as always, and `--dismiss` and `replace` do not
  touch it.
- **It closes** with the compositor's key for that, with Esc, or when it is submitted. Enter does not close a window that has no
  `[submit]` of its own, and a click elsewhere never does.
- `width` and `height` are the size it starts with. The items take the width they are given, a list the height that
  is left, and what does not fit scrolls.
- What goes wrong is said under the title, where it shows whatever the window's size.
- It has no title bar. Drag it by any free spot, or with your compositor's keys.
- With `toggle = true`, asking for it again closes it; without, another window opens.
- What a menu entry, a tile or a button opens with `dialog = "..."` shows in the same window, with Back.
- `anchor`, the margins and offsets, `layer`, `keyboard` and `replace` do nothing. It does not fade while the pointer is
  elsewhere, unless `[opacity]` says so.
- A dialog with a password is never a window, and opens as an overlay from one. One with a `[backend]` opens as a
  program of its own. In both cases the window stays as it is, and that dialog has no Back, as the window is still there.
- **Window rules:** its class (`app_id`) is `dev.kopy.spot.c_<name>`, from the file's name with everything but letters and
  digits as `_`. In Hyprland, `hyprctl clients` shows it.
- Classes: `.spot-window` also has `.spot-windowed` ([css.md](css.md)).

Example: [monitor.toml](../examples/components/monitor.toml).

### Letting the keyboard go

With `keyboard_release = true` an overlay dialog takes the keyboard when it opens, as always, and lets it go when
the pointer moves to another monitor, so that a window there can be typed in. The dialog stays open, and takes the
keyboard again when the pointer is back over it. A password prompt never lets go. It needs Hyprland, which is asked
where the pointer is; elsewhere the key does nothing.

### Desktop widgets

`placement`, or `layer = "bottom"` (under the windows) or `"background"` (under those too), makes a config a widget:

- It is shown by a process of its own and stays until turned off: **asking for it again turns it off**. Esc,
  `--dismiss`, `replace` and clicks beside it do not touch it, and it does not fade.
- Its surface is only as large as the widget, placed by `anchor` and the margins (an offset on a centred axis does
  nothing). `monitor` picks the monitor, `all` puts one on each, also on one connected later. A widget whose
  monitor is not there is hidden until it is.
- `keyboard` is `none` unless it says `on-demand`. It cannot be a menu or a window, ask for a password, or print
  to a caller (`submit.stdout`, `submit.format`).
- Its layer namespace is `spot-widget-<config name>`, for the compositor's layer rules.
- `spot.css` beside your configs, if there is one, is loaded first; the widget's `style` only says what differs.
- `widgets = ["clock", "temps"]` in [daemon.toml](daemon.md) puts them up when the daemon starts.
- It **follows its files**: when the config, a file it includes, its stylesheet or `spot.css` changes, it loads them
  again by itself. A change that would not open (it does not parse, is not a widget any more, or a
  [setup](#setups-approving-what-your-configs-run) has not approved it) leaves what is up as it is, says so in the log,
  and is loaded once it would open, for example after `spot configs allow`. Asking for the widget turns it off
  all the same, also with its file broken or gone. A widget whose config stays gone for a
  few seconds closes. A widget with rows from stdin does not reload.
- Commands, stylesheets and backends are checked against a [setup's approval](#setups-approving-what-your-configs-run) as a dialog's are.

#### Windows: under, above or beside

| `placement` | The widget | `layer` |
|---|---|---|
| `"under"` | is below windows | `bottom` (default) or `background` |
| `"above"` | stays over windows | `top` (default, fullscreen windows still cover it) or `overlay` |
| `"reserve"` | has a strip of the monitor that windows are laid out around | `bottom` (default), or any |

```toml
placement = "reserve"
anchor = "top right"   # the strip is on the right
order = 1              # its place in the strip, lower first
```

Widgets with `placement = "reserve"` on the same monitor and edge **share one strip** and stack in it by `order`, then by
file name. The strip is as wide as the widest of them, margins counted, so they need no hand-counted margins. A side
in `anchor` makes it a column; else `top` or `bottom` makes it a row. `anchor = "bottom right"` stacks from the bottom.
The strip takes the whole edge that bars and panels leave, and is given back when its last widget is hidden or turned off. Widgets that do not
fit along it run off the screen, and the log says so.

#### Workspaces

To change it without editing the config, [place the widget](#placing-a-widget).

`workspace = 6`, `workspace = "web"` or `workspace = [6, "web"]` shows the widget only while its monitor shows one of
those workspaces; without `monitor` it follows them to whichever monitor does. Turning it on and off works as ever,
also while it is hidden. With `placement = "reserve"`, windows are laid out again as it comes and goes. This needs
Hyprland or Sway; elsewhere the widget shows on all workspaces and the log says so.

#### Managing widgets

`spot widgets` lists every widget: each config of the config folder that is one, and those of `widgets` in
`daemon.toml`. It says whether each is up, off, hidden (and why) or failed (and why), and whether its setup's approval
blocks it, and by which files. [`spot manage`](modding.md#the-manager) shows the same.

```sh
spot widgets                  # list; --json for scripts
spot widgets disable clock    # off, and kept off: also at the next start
spot widgets enable clock     # allowed again; one listed in daemon.toml starts
spot widgets hide clock       # keep it running, out of sight
spot widgets show clock       # bring it back, or put it up
spot widgets log clock        # why it did not open, and what it said
```

A widget is named by its file without `.toml`, or by its path. What is disabled is kept in
`~/.local/share/spot/disabled`, not in `daemon.toml`: that file may be part of an approved setup. `widgets` there says
what is on by default.

#### Placing a widget

Where a widget sits can be changed without editing its config, which may be part of an approved setup:

```sh
spot widgets place clock 6 8             # on workspaces 6 and 8
spot widgets place clock all             # on every workspace
spot widgets place clock --monitor DP-3  # a monitor's name; all: one on each; any: none named
spot widgets place clock --reset         # back to what the config says
```

Workspaces and monitor are changed each on its own, and take numbers and plain names only. What is said stands in place
of [`workspace` and `monitor`](#workspaces) until it is reset, is kept in `~/.local/share/spot/placement.json`, and
needs no approval: it changes nothing of what the widget runs. A widget that is up moves by itself, by opening anew as
it does when its files change. One that cannot right now (its changed files are not approved) moves once it can, and one
whose rows come from stdin when it is started next.

In [`spot manage`](modding.md#the-manager) the chosen widget has a switch for each workspace, several at once, and for
the monitor. Switching only stages the change, marked as unsaved: **Apply** writes it and moves the widget once,
**Discard** drops it. **As the config says** stages taking it back. What is staged stays with its widget while you look
at others, and closing the window asks once before losing it. The command line applies at once. `spot widgets` marks such a widget `placed by you`, and
`--json` has `placed`.

#### While unseen

While it cannot be seen it reads nothing on its `refresh`, and reads once as soon as it is seen again. On Hyprland
that means: off its workspaces, the screen off, a fullscreen window on its monitor, or, for one under the windows,
windows covering all of it. That last does not count while `decoration:active_opacity` or `inactive_opacity` is below
1, as it shows through. A window that is see-through by itself (a terminal with a transparent background) is not
known to be: the widget behind it holds the value it had. Other compositors decide what is covered themselves. A clock and a watched file cost no
command and go on. For pushed values give it a
[`[backend]`](#backend) or a mod. Example: [widget.toml](../examples/components/widget.toml).

## `[opacity]`

The dialog fades while the pointer is outside it. This is **on by default**
(85% outside, 100% inside); `[opacity]` overrides the values, and
`outside = 100` turns the fade off.

| Key | Default | Description |
|-----|---------|-------------|
| `inside` | `100` | Opacity in % (0–100) while the pointer is over the dialog |
| `outside` | `85` | Opacity in % while the pointer is outside it |
| `transition` | `150` | Fade time in ms (`0` is instant) |

The dialog starts at `inside` until the pointer first moves.

Pressing a key hides the mouse pointer and stops tracking it: the dialog stays
at `inside`, and nothing under the pointer is highlighted or selected, until the
pointer actually moves again (or is clicked or scrolled). Each dialog starts in
that state.

```toml
[opacity]
inside     = 100
outside    = 55
transition = 250
```

## `[animation]`

How what changes moves. **Off unless written**, in a dialog or in [daemon.toml](daemon.md#daemontoml) for all of
them; a dialog's keys win over the daemon's.

```toml
[animation]          # for both ways
style    = "slide"
duration = 150
```

`[animation.in]` and `[animation.out]` set what comes in and what goes out each on its own, key by key over
`[animation]`:

```toml
[animation.in]
style    = "slide-up"
duration = 200

[animation.out]
style    = "fade"
duration = 80
```

With only one of the two tables written, and no key in `[animation]`, only that way moves.

| Key | Default | Description |
|-----|---------|-------------|
| `style` | `slide` | `slide` (from the side) · `slide-up` · `slide-down` · `zoom` · `fade` · `custom` · `none`. Going back moves the other way |
| `duration` | `150` | In ms, at most 2000; `0` is off |

For any other movement, `custom` says it in CSS. In `[animation.in]`, `from` is what the new thing starts from; in
`[animation.out]`, `to` is what the old one ends at. `back` is the same for going back (and, going out, for closing),
and is `from` or `to` unless written:

```toml
[animation.in]
style = "custom"
from  = "opacity: 0; transform: translateX(80px) rotate(4deg);"
back  = "opacity: 0; transform: translateX(-80px) rotate(-4deg);"

[animation.out]
style = "custom"
to    = "opacity: 0; transform: scale(0.8);"
```

`custom` in `[animation]` itself takes `from` and `back`, for both: what goes out moves the opposite way. CSS that
GTK does not know is reported in the log, and nothing moves.

It applies to a dialog opening, closing and taking another's place, to the pages of a menu, to [`tabs`](#tabs), and
to the selected application's icon growing (`icon_size_selected`, timed as what comes in).

Where one dialog takes another's place and both ways move, **the card resizes** from the old size to the new (not with
`custom`, whose CSS says itself what moves). With `[animation.in]` on, the **rows of a list** and of a menu page ease in
and slide to their new places as you type and as groups fold open and closed; a row that goes is gone at once.

Nothing typed waits: what comes in has the keyboard from the start, and what leaves is a picture that takes no
input. A dialog shown without the daemon ends the out `duration` later, once it has left. In a window and a widget
only what comes in moves, and nothing moves where GTK's animations are off.

## `[back]`

A dialog can offer **Back**: a `‹ Back` button in a header row next to the
title, Backspace on tiles, a list or an empty search box, and Alt+Left
anywhere. Back ends the dialog with exit status **4**, prints nothing, and runs
the command in `SPOT_BACK` if there is one.

Whether to offer it is the *caller's* call, not the config's: only the caller
knows if there is somewhere to go back to. Nothing is shown unless one of these
is set, so the same dialog has Back when a menu opened it and none when a
keybind did:

| Caller says | Effect |
|-------------|--------|
| `spot --back cfg.toml` | Show Back; status 4 on use. For scripts that handle navigation themselves |
| `SPOT_BACK='arch-menu system' spot cfg.toml` | Show Back, **and** run that command when it is used |

`SPOT_BACK` is an environment variable, so it is inherited: a menu that
launches a script with it set gives every dialog that script opens a Back that
returns to the menu. The command runs with the caller's environment minus
`SPOT_BACK` itself, so the dialog it opens does not offer a Back of its own to
where it already is.

`[back]` only tunes the control:

| Key | Default | Description |
|-----|---------|-------------|
| `label` | `‹ Back` | Button text |
| `show` | `auto` | `auto` shows it when the caller asked; `never` refuses, whatever the caller says (a top-level menu, say) |

```toml
[back]
label = "‹ Settings"
```

Backspace only goes back when it could not be deleting text: on tiles, a list,
or a search box that is already empty. In a field, password or text area it
stays an ordinary edit key. Esc is unchanged and still closes the dialog (exit
status 1, and no command is run).

## `[backend]`

A program of your own that runs as long as the dialog is open. It **publishes values**, which items show with
`from`, and **answers requests**, which items make with `call`, as a [mod](modding.md#in-a-dialog) does. It suits a window
whose parts belong together: one program knows the state, and says so the moment something changes, where `state` and
`on_change` start a command for each reading. Any language will do, and there is nothing to approve beyond the config.

```toml
window = true

[backend]
name = "centre"
run  = "\"$SPOT_CONFIG_DIR/control-centre.py\""

[[items]]
type = "scale"
id   = "volume"
from = "centre.volume"
call = "centre.set_volume"
```

| Key | |
|-----|---|
| `name` | What comes before the dot in `from`, `call`, `submit.call` and a menu page's `from`: lowercase letters, digits, `-` and `_`. A name belongs to one thing: with the name of an installed mod the dialog does not open |
| `run` | The command that starts it, in the caller's environment and directory, as you and in no sandbox |

Such a dialog is shown by a process of its own, so `--sub`, `replace` and `--dismiss` do not apply. Dialogs it opens in the same
window may use the backend's values and requests too. The values are the dialog's: `spot get` does not know them.

### What they say

One JSON object a line, over the program's stdin and stdout. **Nothing else may go to stdout**; stderr is free, and is passed on.

| From the program | Meaning |
|---|---|
| `{"protocol": 1}` | Needed, as the first line: which version it speaks |
| `{"publish": "volume", "data": 40}` | A value, now and whenever it is another: what the item takes, such as a number, a text, `true`, or [rows](modding.md#in-a-dialog) for a list |
| `{"publish": "volume", "error": "no sound card"}` | It cannot be known now, and why: the item says so |
| `{"reply": 7, "data": null}` | Request 7 is done; `data` only where rows are asked for |
| `{"reply": 7, "error": "no such device"}` | Request 7 failed: the control goes back to where it was |

| To the program | Meaning |
|---|---|
| `{"request": 7, "name": "set_volume", "args": ["45"]}` | What an item's `call` asks. `args` are texts: the value of a control, the key and value of a row, or `submit.args` |

- Publish the new value, then reply: the control goes by the value.
- Requests may be answered in any order, each within 30 seconds. Before the first value of an item has come, the dialog waits for it up to 5 seconds.
- Names of values are lowercase letters, digits and `_`. A line may be up to 16 MB.
- **Flush after each line.** Many languages hold back what goes to a pipe (Python: `print(..., flush=True)`).
- **End when stdin ends**: the dialog was closed. A program that does not is told with SIGTERM after half a second, and killed
  half a second later, together with what it started. Something meant to outlive it needs a session of its own (`setsid`).

### When it ends or goes wrong

**The dialog stays open.** It says what happened and the last line the program wrote to stderr, and the values it had are marked as
unknown. Lists keep their rows. **F5** (or Ctrl+R) starts it again. It is never started again by itself.

Spot stops it, with the same result, when it writes a line that is not a JSON object, one over 16 MB, or no `protocol` first, when it closes its
output, and when it does not read what it is asked. Passing over a bad line would let a half broken program look as if it works.

### Versions

The number is raised only when something that exists changes its meaning. New messages and fields are added without it, so **pass over
messages and fields you do not know**; spot does the same. `$SPOT_BACKEND` holds the newest version the running spot speaks.

Example: [control-centre](../examples/control-centre/), sound, screen and power in one window.

## Actions

More than one thing to do with what is on screen. Name a set once under `[actions]`, then use it
with `actions = "name"`:

```toml
[actions]
network = [
  { label = "Settings…", terminal = "nmtui" },
  { label = "Forget",    exec = 'nmcli connection delete "$SPOT_VALUE"', key = "ctrl+d", stay = true },
]

[[items]]
type    = "list"
id      = "saved"
run     = "nmcli -g NAME connection show"
actions = "network"
```

A **right click**, the **Menu key** or **Shift+F10** opens the menu; arrows and Enter choose, Esc
closes it. A `key` works with or without the menu.

`actions` goes on | what is acted on | `$SPOT_VALUE`
---|---|---
a list or `apps` item | the row | the row (its key; the desktop id of an application)
a tile, or a `tiles` item for all its tiles | the tile | its `value`
any other item | the item | its value now
a menu entry, or a `[page.*]` for its rows | the row | the entry's text; a mod row's key

`$SPOT_LABEL` is the text shown. Neither is ever pasted into a command: write `"$SPOT_VALUE"`.
A value from a command, a mod or standard input that starts with a dash is refused unless the item
says `allow_leading_dash = true`.

Key of an action | |
---|---
`label` | its text
`exec`, `terminal`, `open` | exactly one: run a command, run it in a terminal, open a file or URL
`hold` | `terminal`: wait for Enter before it closes
`confirm` | a question asked first
`stay` | `exec`: keep the dialog open, show an error under it, and read its states again, and the rows of a list fed by `run` or `from` (see [Lists that update](#lists-that-update))
`key` | `ctrl+` or `alt+` with a letter, digit, `delete` or `enter`; or `F1` to `F12`

Without `stay` the dialog closes as with Esc: nothing is submitted (a menu exits 0, as for its
entries). A meter or graph has actions on right click only, since the keyboard does not stop on it. Not on
`password`, `separator` or `multi` lists.

Only your config defines actions: rows from a command or a mod cannot add or change one. Share a
set between dialogs with `include = ["actions/*.toml"]` at the top; such a file holds `[actions]`
and `[page.*]` tables only.

## The config's folder

Commands run in the folder `spot` was called from, not the config's. `$SPOT_CONFIG_DIR` is the
folder of the config that was opened (links followed), so a setup can be cloned anywhere and still
find its own scripts:

```toml
state = '"$SPOT_CONFIG_DIR/quick.sh" state wifi'
exec  = 'spot "$SPOT_CONFIG_DIR/other.toml"'
```

Every command of a dialog or menu has it, terminal entries too. A config that is not a file
(`spot <(generate)`) has none.

## Setups: approving what your configs run

A config runs commands as you, with no sandbox: a cloned setup's configs can do anything a shell
script can. A **setup** is a folder with a `setup.toml` naming the folders that hold its configs,
styles and scripts:

```toml
# setup.toml, at the root of the setup
covers = ["spot-config", "bin", "lib"]
```

Every file in them, and `setup.toml`, gets a SHA-256 when you approve the setup. A config in a
setup does not open until the setup is approved, nor after any of its files changed, until you
approve it again. No folder is exempt, your own included, and nothing in a setup can turn this off.

```sh
spot configs                # the setup your spot config is in: approved or not, what it runs
spot configs allow          # read it, and approve it: asks for your password
spot configs diff           # what changed since you approved it
spot configs revoke         # take the approval back
spot configs edit           # editing mode, below
```

Give a setup's folder, or any file or folder in it, to name another one. `~/.config/spot` may be a
link into the setup; links are followed. A config with no `setup.toml` above it is in no setup.

Approving goes through the same escalator and root writer as mods ([approving](modding.md#approving)):
the writer reads the files itself and shows the covered folders, every file, what changed, and
every command the configs run, grouped:

- **not checked:** the line does not start with a plain program (`VAR=1 x`, `{exec}`, a shell
  word such as `eval`, `exec` or `[`), or starts more than one (`;`, `&&`, `|`, a newline,
  `$( )`), so spot cannot tell what it runs;
- **not covered:** a program outside the covered folders; system programs are the package
  manager's business;
- **covered:** a file in a covered folder, by its path (`"$SPOT_CONFIG_DIR/quick.sh"`, `~/…`
  through a link into the setup), or by a name a covered folder holds a program of. In an include,
  `$SPOT_CONFIG_DIR` is the folder of whichever config opened it: covered only if it is from each.

Every file of the setup that reads as a config is listed, whatever it is called. After the commands,
**ACTIONS** lists the [built-in actions](#built-in-actions) its menus and buttons do, with their
values: no commands, but approving the setup approves them too.

Type the setup folder's name to approve it. [`spot manage`](modding.md#the-manager) shows the same,
and approves there with your password or security key, several at once.

### When its configs run

A file belongs to the setup of the nearest `setup.toml` above it (links followed:
`~/.config/spot` may lead into a cloned setup), and is used only as that setup was approved
([the design](framework.md#fingerprints-for-configs-and-scripts)).

- **When a config opens**, it, every file it includes and its CSS must each be as approved in the
  setup they lie in, and so must that setup's `setup.toml`; compared on what `spot` read. A
  `dialog = "…"` config is checked the same way when it is opened. If one is not, the dialog does
  not open, and a notification names the setup; `spot configs diff <setup>` shows why. A setup with
  no approval opens nothing, and a config in a setup that is no plain file (a pipe) does not open.
- **Before each command** (`exec`, `run`, `default_run`, `state`, `on_change`, `preview`, sources,
  actions, menu entries and their `terminal` lines, Back, apps launched through a template), the
  program the command names is found as `sh` would find it: its first word, with
  `$SPOT_CONFIG_DIR`, `$HOME` or `~` put in, against the command's folder or on its `PATH`, links
  followed. If that file lies in a covered folder of **any** setup, that one file must be as that
  setup approved it; one that is new is not. This holds for a config in no setup too, and for one in
  another setup. A program in a setup with no approval does not run at all. A command that is
  refused does not run: a notification says why (once for each reason), and the dialog stays open
  and says it too.
- A first word is followed only when it is a plain one: `bin/x`, `"$SPOT_CONFIG_DIR/quick.sh"`,
  `'/opt/my tools/x'`. Anything else (`VAR=1 x`, `exec x`, `(x)`, `x"y"`, `$(…)`) is not followed,
  and a program outside the covered folders is not checked: both run as before.
- Behind these wrappers, and only these, the program is the word after the wrapper's options, and it
  is checked as a first word would be (the wrapper is checked too, as a program of its own); up to
  three deep, as in `uwsm-app -t scope -- setsid -f x`:
  - `uwsm-app [-s slice] [-t scope|service] [-a name] [-u unit] [-d text] [-p Property=value] [-S out|err|both] -- x`,
    not a Desktop Entry (`x.desktop`);
  - `setsid [-f] [-w] [-c] [--] x` (or `--fork`, `--wait`, `--ctty`);
  - `systemd-run --user [--scope] [-q] [-G] [-d] [-u unit] [-p Property=value] [--description=text] [--slice=slice] [-E NAME[=value]] [--] x`;
  - `env [-i] [NAME=value …] x`, with `-i` only when `x` is a path;
  - `xdg-terminal-exec [--] x`.

  A property (`-p`) is one that does not change where or how the program is found (`Type`,
  `ExitType`, `CollectMode`, `StandardOutput`, `StandardError`, `KillMode`, `KillSignal`,
  `TimeoutStopSec`, `SendSIGHUP`, `Description`, `CPUWeight`, `CPUQuota`, `IOWeight`, `MemoryHigh`,
  `MemoryMax`, `TasksMax`, `Nice`). A variable (`env NAME=value`, `-E`) may not be one that decides
  where a program is found or what is loaded with it: not `PATH`, `HOME`, `SHELL`, `IFS`, `BASH_ENV`,
  `ENV`, `LD_*`, `XDG_*`, `PYTHON*`, `PERL*`, `RUBY*`, `LUA_*`, `GIO_*`, nor any `…PATH` or
  `…_OPTIONS`. Where the program is looked for on another `PATH` than spot's, only a path names it
  (`/…`, `~/…`, `$HOME/…`, `$SPOT_CONFIG_DIR/…`): behind `xdg-terminal-exec`, since the terminal
  searches places of its own; and behind a wrapper inside a user service (`systemd-run --user`
  without `--scope`, `uwsm-app` without `-t scope`), which finds it on the user manager's `PATH`. A
  bare name there makes the line not checked. The wrapper's own words must be plain (no
  quotes, `$` or patterns), and `x` a name or a full path, not one from the current folder (`bin/x`).
  An option not listed, or anything else, makes the line not checked: spot never guesses where the
  program is. No other wrapper is followed (`sh -c`, `bash -c`, `exec`, `nohup`, `timeout`, `sudo`,
  `doas`, `pkexec`, `flatpak` …), and the list is not set in a config or anywhere else.
- A config with no `setup.toml` above it is in no setup: it opens as before, and only the programs
  its commands name are checked, where they lie in a setup. A folder that was approved as a setup
  and has lost its `setup.toml` still counts as one: nothing in it opens or runs.
- A `setup.toml` makes a setup wherever it is. One that was left above your configs by mistake keeps
  them from opening: the notification names it, to approve with `spot configs allow <folder>` or to
  remove.
- `daemon.toml`'s `notify` command, where `daemon.toml` lies in a setup, is used only when that file
  and the program the command names are as approved; else `notify-send` says what there is to say.

What is not checked:

- Only the file a command names, when it starts. What that script runs or sources itself (`lib/`,
  other `bin/` scripts) is not checked then, nor is the moment between the check and the start.
- A program run through any wrapper but those listed above (`nohup x`, `sh -c 'x'`) is the
  wrapper's: the script behind it is not checked.
- A keybinding, a bar or a shell that starts a covered script runs it, changed or not.

Nothing turns the check off: no option, variable or key in a config.

### Editing mode

Working on your own setup would mean a password after every save. Editing mode lets changed files
of one setup load for a while instead:

```sh
spot configs edit                # for 30 minutes
spot configs edit ~/dots --for 1h30m
spot configs edit --stop         # end it now
spot configs                     # says "editing until 15:30" while it is on
```

- It is turned on like an approval: through the escalator and root's writer, with your password and
  the setup's name typed at the terminal. The setup must be approved already. `--for` takes whole
  minutes, written as `30m`, `1h` or `1h30m`; at most 2 hours. `--stop` asks for the password, not
  the name.
- Until then, files of that setup that differ from its approval load and run: its configs, what they
  include, their CSS, `setup.toml`, and covered programs its commands name. Mods, and other setups,
  are checked as always. Links in covered folders, files outside them and a removed `setup.toml` are
  refused as ever.
- Every dialog and menu of the setup says that editing mode is on, and until when, in a
  `.spot-editing` line at the top; so does any other that loads a changed file of it, such as an
  include. No stylesheet changes or hides that line. A dialog already open when editing mode is
  turned on does not get the line. `spot manage` says it in the setup's state.
- When it ends, files that changed stop loading, in dialogs already open too, until you approve them
  with `spot configs allow`, which shows everything that changed since you last approved the setup,
  not only what changed while editing.
- **The limit**, said when it is turned on: until it ends, anything running as you can change these
  files unnoticed until the next approval, where it appears in the differences.

Only a record root's writer wrote turns it on, and it counts only if root's and not writable by
others, for the setup it names, for at most 2 hours, and until its end. No option, variable or file
in your home or a repository does.

## Opening another dialog

`dialog = "other.toml"` on a menu entry or a plain tile shows that config in the same window, with
no second process and no gap:

```toml
[[page.main.entry]]
label  = "Toggle"
dialog = "quick.toml"        # beside this config; ~/ and absolute paths work too
```

**Back** (the button or Alt+Left; Backspace too where there is no text to delete) returns to where
you were, with the search and selection as they were, and states read again. Any other end of the
opened dialog closes both, and its own `[submit]` runs as usual. What it prints to standard output
goes nowhere, so a dialog a script reads from is still run by that script. The menu's key, pressed
while it is up (`toggle = true`), closes everything. A dialog that asks for a password is started as
a process of its own, as `exec = "spot …"` would, and the menu's key does not close it.

## Parts in files of their own

An `[[items]]` entry that only says `include` is replaced by the items of that file, right there:

```toml
[[items]]
type = "field"
id   = "name"

[[items]]
include = "parts/network.toml"   # its items appear here; wildcards allowed, sorted

[submit]
stdout = "{name} {ssid}"         # ids from included files work as any other
```

`parts/network.toml` holds `[[items]]` only. It can include further files, named relative to
itself, up to 5 deep. All of them lie below the folder of the dialog that is opened (links that lead
outside it are refused), and a file cannot include itself. Menus take more pages with
[`include`](#menus) at the top of the file.

## Items

### Layout

Items stand one below the other, in the order they are written. `row`, `column` and `grid` place some
of them otherwise, `tabs` shows one of them at a time, and `split` two with a divider between them. A container names its items by `id`, and may name other containers, so `[[items]]`
stays one flat list:

```toml
[[items]]
type  = "row"
items = ["power", "levels"]      # side by side, equally wide

[[items]]
type  = "column"
id    = "levels"
label = "Levels"
items = ["cpu", "mem"]           # one below the other

[[items]]
type = "switch"
id   = "power"
# ...and the meters cpu and mem
```

| Key | Default | |
|-----|---------|---|
| `items` | needed | The ids of the items in it, in order. For `tabs`, the pages; a `split` has two |
| `columns` | `2` | `grid`: how many side by side, up to 12 |
| `label`, `id` | none | A heading over it; the name another container uses |

- The container decides where its items are; where they are written does not matter. Each is in one
  container at most, and an item without an `id` (a `separator`) can be given one to be placed.
- Everything else of an item is as without a container: its value, `{id}`, its checks.
- Up and Down go to the nearest item above or below, Left and Right to one beside it, where the item
  has no use for these keys itself (a slider, segments and text have). Tab goes through all of them.
- Set the dialog's `width` so that there is room. Not in menus.

**Tabs** are for a window with several groups of settings ([a normal window](#a-normal-window)), though an
overlay can have them too. Each item of a `tabs` is a page, usually a `column` or a `row`; its `label` is the
name on its tab, and is not said again over the page.

```toml
[[items]]
type  = "tabs"
items = ["sound", "power"]

[[items]]
type  = "column"
id    = "sound"
label = "Sound"
items = ["muted", "volume"]
# ...and power, muted and volume
```

- The first page shows when the dialog opens. A click on a tab shows its page; so do **Ctrl+Tab** and
  **Ctrl+Page Down** (the next, round), **Ctrl+Shift+Tab** and **Ctrl+Page Up** (the one before) and **Ctrl+1**
  to **Ctrl+9**. The keyboard then goes to the page's first item. Tab, Up and Down stay on the page.
- Every page is there from the start: what is on a hidden one keeps its value, and the submit has it. If it is
  `required` and empty, its page comes forward.
- A hidden page is read when the dialog opens, then not every `refresh` while it is hidden: its states are read
  again when its tab is shown, and from then on. F5 reads those of the page shown. What follows a mod's or a backend's value keeps following it.
- The window is as high as its highest page, so it does not jump. Tabs cannot be inside tabs.

**A split** is two parts with a divider to drag: a list and the details of the row chosen in it.

```toml
[[items]]
type     = "split"
position = 40                        # the first part's share at first, in percent
items    = ["devices", "device"]

[[items]]
type    = "list"
id      = "devices"
options = ["speakers", "headphones"]

[[items]]
type  = "column"
id    = "device"
items = ["volume"]

[[items]]
type      = "scale"
id        = "volume"
state     = 'my-sound get "$SPOT_VALUE_DEVICES"'
on_change = 'my-sound set "$SPOT_VALUE_DEVICES" {value}'
```

| Key | Default | |
|-----|---------|---|
| `position` | `50` | How much the first part has at first, in percent, 10 to 90. Where you drag the divider stays while the dialog is open, not the next time |
| `vertical` | `false` | The second part below the first, not beside it |

- **The second part follows the first.** When the row chosen in a list of the first part changes, what the second
  shows is read again, a moment later, once (going down a list, or typing in its search, reads it at the row that
  stays). Its commands have that row as `$SPOT_VALUE_<ID>` of the list ([live controls](#live-controls)).
- Neither part can be made smaller than it needs. **F6** and **Shift+F6** go to the other part; side by side, Up and
  Down go by place, as in a `row`.
- What shows a mod's or a backend's value (`from`) keeps following that value; a new choice does not change
  which value it is. Following a choice is for commands (`state`, `run`).

### Common keys

`show_if = "test -e /sys/class/power_supply/BAT0"` on an item, a tile or a menu entry leaves it out unless the
command exits 0. It is run once, as the dialog opens; all of them together have 2 s to answer, and one that cannot
be run or has not answered by then
leaves the thing shown, and the log says why. A hidden item's value is empty, and a heading or a container left
with nothing goes too.

| Key | Applies to | Description |
|-----|------------|-------------|
| `type` | all | `field`, `password`, `text`, `select`, `list`, `apps`, `tiles`, `toggle`, `scale`, `stepper`, `switch`, `segmented`, `button`, `separator`, `meter`, `graph`, `image`, `info`, and the containers `row`, `column`, `grid`, `tabs`, `split` ([layout](#layout)). An unknown type is skipped with a log line |
| `id` | all | Name used in `{id}` templates and as the JSON key |
| `label` | all | Shown above the widget. For `toggle`, `switch` and `button` it is the text of the control; for `tiles` it is a section heading; for `info` it stands beside the value |
| `placeholder` | field, password, text, list | Greyed-out hint text |
| `query` | list, apps | Text the search box starts with (`SPOT_QUERY` overrides it) |
| `hide_empty` | list, apps | Hide the results list while it has no rows: just a search bar until you type something that matches (a Spotlight / run-dialog look) |
| `default` | field, text, select, list, tiles, toggle, scale, stepper, switch, segmented | Initial value. For `tiles` it is a tile `value`; for `toggle` `true` or `false`; for `scale` and `stepper` a number; for a multi `list` the options joined by `separator` |
| `default_run` | field, text, select, list, tiles, toggle, scale, stepper, segmented | A command whose output is the value to start with: its last line (all of it for `text`). Run when the dialog opens, limited by `timeout`. If it fails the item starts empty and says why. `SPOT_DEFAULT_<ID>` from the caller wins, and then it is not run |
| `required` | field, password, text, select, list | An empty value blocks submission |
| `pattern` | field, password, text, select, list | A non-empty value must match this [Go regexp](https://pkg.go.dev/regexp/syntax). Unanchored: write `^...$` |
| `error` | any validated item | Message shown under the item when it is invalid |

### `field`

Single-line text entry.

```toml
[[items]]
type        = "field"
id          = "user"
label       = "User"
placeholder = "name"
default     = "root"
```

### `password`

Masked entry. Takes `placeholder`, `required`, `pattern`, `error`. No `default`.

A dialog with a password is shown by the process that asked for it, never by the daemon, and
always on the `overlay` layer, above the daemon's dialogs. While it is up, what is typed is the
password, so no other spot dialog takes the keyboard: one asked for meanwhile, from a key or a
script, waits off the screen and appears when the prompt is gone, and a second password prompt
waits for the first. While the prompt runs its `submit.exec` nothing is typed into it, so others do
appear then: the command may itself open a dialog. If the command fails and the prompt stays, it
takes the keyboard back. Being a process of its own, it is not one of the daemon's dialogs:
`toggle`, `replace` and `layer` do not apply to it, and only Esc, Enter, a click outside or the end
of whoever started it closes it. `spot --dismiss` leaves it up too, unless a dialog of the daemon
opened it from its `submit.exec`: that command is stopped, and the prompt with it.

```toml
[[items]]
type     = "password"
id       = "pw"
label    = "Password"
required = true
error    = "Enter a password"
```

### `text`

Multi-line text area. Enter inserts a newline, Ctrl+Enter submits.

| Key | Default | Description |
|-----|---------|-------------|
| `height` | `120` | Minimum content height in px |

```toml
[[items]]
type        = "text"
id          = "note"
label       = "Note"
placeholder = "Anything else?"
height      = 80
```

### `select`

Dropdown.

| Key | Description |
|-----|-------------|
| `options` | Array of strings |
| `default` | One of the options |

```toml
[[items]]
type    = "select"
id      = "shell"
options = ["fish", "bash", "zsh"]
default = "fish"
```

### `list`

Searchable list: type to filter, Up/Down to move, Enter to pick.

| Key | Default | Description |
|-----|---------|-------------|
| `options` | none | Array of strings |
| `stdin` | `false` | Read newline-delimited options from stdin instead (dmenu style) |
| `headers` | none | Column names: rows are `A<tab>B<tab>…`, shown as aligned cells under them. See [Tables](#tables) |
| `details` | `false` | Rows are `NAME<tab>DETAIL`: the name, with the detail under it. The value is the name; searching matches both. Classes `.spot-detail`, `.spot-app-name`, `.spot-app-comment` |
| `check` | `false` | A tick box on every row: Tab ticks and moves on, Space ticks while the search is empty. Ticks stay while you search, and are listed under the list. The value is every ticked row (joined like `multi`), or the selected row when none is ticked. Also on `apps` with `[[sources]]`: `{value}` in `activate` is then each ticked value, quoted, one after another |
| `run` | none | A command whose output lines are the rows (or, with `parse`, what a [mod parser](modding.md) reads). Like rows from `stdin`, they are never pasted into `submit.exec`: read `$SPOT_VALUE_<ID>`. A row starting with `-` stops the submit unless `allow_leading_dash` |
| `refresh` | none | With `run` or `from`: read the rows again every so many ms while the dialog is open, at least 500. See [Lists that update](#lists-that-update) |
| `height` | `320` | Minimum list height in px |
| `match` | `contains` | How typing filters: `contains` (case-insensitive substring) or `smart` (see below) |
| `multi` | `false` | Allow selecting several rows |
| `separator` | newline | Joins the selection of a `multi` list in `{id}` templates |

With `multi = true`: click or Ctrl+click rows; from the search box Up/Down moves
focus into the list, where Space toggles a row and Shift/Ctrl+arrows extend the
selection. Only rows that match the current search count. In
[JSON output](#submit) a multi list is an array of strings.

```toml
[[items]]
type      = "list"
id        = "tags"
multi     = true
separator = ","
options   = ["red", "green", "blue"]
```

```sh
printf '%s\n' alpha beta gamma | spot menu.toml    # stdin = true
```

#### Tables

`headers` turns a list into a table: each row is split at its tabs into cells, lined up under the
column names. It is still a list: search, `multi`, `check`, a mod's switch rows, row actions, `preview` and
[updating](#lists-that-update) all work as before. The value is the first column (a mod's row: its
key), so make that one tell the rows apart: rows that share it submit the same value, and with
`check` are ticked together.

```toml
[[items]]
type    = "list"
id      = "mount"
headers = ["Mount", "Size", "Used", "Use%"]
run     = "df -h --output=target,size,used,pcent | tail -n +2 | awk -v OFS='\\t' '{print $1, $2, $3, $4}'"
refresh = 5000
```

- **Widths** are measured over every row, not only the ones on screen, so columns do not move as
  you scroll or search. A column is at most 360 px wide and ends in `…` beyond it (hover shows it
  all); the last one takes the rest of the row. Extra fields go into the last column. A table wider
  than the dialog scrolls sideways, the header with it.
- **Sorting:** click a header, or press Alt+1 to Alt+9, to sort by that column; again to reverse;
  a third time to show the rows as they came. Numbers sort as numbers (`9` before `10`), sizes by
  their size (`500K` before `3 MB` before `2G`), and either way come before text such as `-`. The
  selected row stays selected, and so do picked rows. A `smart` search still ranks by match.
- A column of numbers only is aligned right.
- **From a mod**, a row gives its cells as `cells` (see [the API](modding.md#publishing)); tabs in
  a label are not split, so that a mod's text cannot make columns of its own.
- Not with `details`, a grouped list or `switches = true` (whose lines use their tabs for a key and
  a state); at most 12 columns. A mod's rows can be switches with cells: `cells` and `state`.
- **Classes:** `.spot-table` on the list, `.spot-table-header` and `.spot-table-head` (a header,
  `.spot-sorted` when sorted by it), `.spot-cells` on a row's cells and `.spot-cell` on each.

#### Lists that update

A list whose rows come from `run` (with or without `parse`) or a mod's value (`from`) is read
again while the dialog is open:

- on F5 or Ctrl+R, after an action with `stay`, and after a switch of the dialog is flipped;
- every `refresh` ms, when the list says so;
- with `from`, whenever the mod has a new value: nothing to set.

What you were doing stays: the selected row stays selected wherever it moves (found by its key,
else its name); so do the picked rows of a `multi` list, ticks, folded groups and what is typed in
the search. A row that went away takes its tick with it. Only the rows that changed are drawn
again, so the list keeps its scroll. A reading that fails is said under the dialog and the rows
shown stay; the next one that works takes the words away. One reading runs at a time, and
`refresh` skips a turn while the last one is still running or the dialog is busy.

```toml
[[items]]
type    = "list"
id      = "download"
run     = "ls -t ~/Downloads"
refresh = 2000
```

**Smart matching** (`match = "smart"`) works like abbreviations on a network
device CLI: type a few letters and Enter picks the best hit. Each
whitespace-separated term of the query has to match, case and icons are
ignored, and a single-select list is reordered best match first:

| Typed | Finds | Why |
|-------|-------|-----|
| `rem` | `Remote` | prefix of the text |
| `fire` | `System Firewall` | prefix of a word |
| `sf` | `System Firewall` | word initials |
| `rmt` | `Remote` | letters in order, gaps allowed |
| `sys fw` | `System Firewall` | every term must match |

Prefix matches rank above initials, above substrings, above scattered letters;
ties keep the original order. A `multi` list filters the same way but is not
reordered (reordering would drop the rows you already selected).

### `collapsible`

A header that shows and hides other items. It is a container, like `row` or `tabs`: it names its
items by id.

```toml
[[items]]
type  = "collapsible"
label = "Advanced"          # what the header says
items = ["proxy", "retries"]
open  = false               # open the first time (the default is closed)

[[items]]
type = "field"
id   = "proxy"

[[items]]
type = "stepper"
id   = "retries"
```

| Key | Default | Meaning |
|-----|---------|---------|
| `label` | none | The header's text, needed without `grouped`. With it, a title over the blocks (and a tab's name) |
| `items` | none | The ids of the items under the header: any items but another `collapsible` |
| `open` | `false` | Whether it starts open the first time |
| `grouped` | `false` | A header for each group of one list or tiles item, see [below](#grouped) |

Enter, Space or a click on a header opens and closes it; Right opens, Left closes. Up and Down go
through the headers and what is under the open ones. A closed item still has its value, and a
`required` one that stops the submit opens its header.

What you open and close is remembered for each config and header, in
`$XDG_STATE_HOME/spot/open` (`~/.local/state/spot/open`); `open` only says how it starts before
that.

#### Grouped

`grouped = true` takes **one** item, whose rows are `GROUP<TAB>ROW`, and gives every group a header
with its count. Lines without a tab belong to no group and stay at the top. Groups appear in the
order they first occur.

```toml
[[items]]
type    = "collapsible"
grouped = true
items   = ["key"]

[[items]]
type  = "list"
id    = "key"
match = "smart"
stdin = true
```

```sh
printf 'Yazi\tj  move down\nYazi\tk  move up\nmpv\tSPACE  pause\n' | spot help.toml
```

**A list** stays one list with header rows, so one search covers all groups:

| Do | Effect |
|----|--------|
| Enter, click or double-click a header | Fold / unfold that group |
| Right / Left on a header (search empty) | Unfold / fold it |
| Left on a row (search empty) | Fold its group and land on its header |
| Type | Searches **inside folded groups too**: every group with a match opens, showing only the matches. The group name is part of what a row matches, so `yazi seek` finds the rows of the Yazi group. Clear the search and the folds come back |
| Enter on a row | Submits it: `{id}` and `stdout` get the row **without** its group |

`default` names a group or a row of one: that group starts open, with it selected. A grouped list
takes no `multi`, `switches`, `check`, `details`, `headers`, `from` or `parse`.

**Tiles** from `run` are a block per group, each a header and a grid. The lines are as for other
[tiles](#tiles) with the group in front: `GROUP<TAB>LABEL<TAB>KEY…`. One tile of all the blocks is
the picked one. In an overlay dialog the blocks scroll once taller than the tiles item's `height`
(400 without one, or with `picture`); a window scrolls as a whole. With `refresh` or F5 a group that
is new gets its block then. The dialog starts on the picked tile; a `default` in a closed group
opens that group.

Style a grouped list's lines with `.spot-group-header` and `.spot-group-row`, headers of blocks and
plain collapsibles with `.spot-fold-header` (see [css.md](css.md)). Example:
[`examples/help.toml`](../examples/help.toml).

#### Coming from 0.27

`collapsible = true`, `collapsed` and `group_separator` on a list are gone, and a config with one of
them does not open. Put the list in a collapsible:

```toml
[[items]]
type    = "collapsible"
grouped = true
open    = true              # only where you had collapsed = false
items   = ["key"]
```

The separator is always a tab.

### `apps`

> A step-by-step guide with recipes is in [`launcher.md`](launcher.md); this section is the reference.

An application launcher: the installed applications (freedesktop `.desktop`
entries) as a searchable list; Enter **launches the selected one** and closes.
The index is cached by the daemon and rebuilt only when an applications
directory changes. It is the building block for a launcher menu in any style:
what is scanned, how apps are started and how it looks are all configuration
([`[apps]`](#apps-1) + CSS), none of it Go.

| Key | Default | Description |
|-----|---------|-------------|
| `placeholder` | none | Hint text in the search box |
| `height` | `320` | Minimum list height in px |
| `match` | `smart` | Matching mode (see `list`); `apps` is always ranked |

Icons come from the icon theme by name (`Icon=firefox`) or from an absolute file
path in the entry. The flatpak icon directories, `~/.local/share/icons` and the
`icons` folder next to each scanned applications folder are searched even when the
session's `XDG_DATA_DIRS` does not list them; an icon that cannot be found falls back
to a generic application icon. Style the rows with `.spot-app`, `.spot-app-icon`,
`.spot-app-name` and `.spot-app-comment` (see [css.md](css.md)).

The search matches the name first, then the generic name, comment, keywords and
desktop id (a match there ranks below a name match). With no query the list is
ordered by how often and how recently you launched things (`frecency`), then by
name. The item's value is the **desktop id** (`org.mozilla.firefox`), so
`submit.exec` / `submit.stdout` can use `{app}` (the item id) instead of the
default launch.

```toml
[[items]]
type        = "apps"
id          = "app"
placeholder = "Search apps…"
```

`browse = true` shows the applications by category in two cards that cascade, as an application menu:
[app browser](launcher.md#app-browser).

### `tiles`

A grid of large icon-and-label buttons. Clicking a tile, or pressing Enter on
it, picks it **and submits the whole dialog**, unless the tile [switches something](#tiles-that-switch).

| Key | Default | Description |
|-----|---------|-------------|
| `columns` | `3` | Tiles per row |
| `default` | first tile | `value` of the tile selected initially |
| `current` | none | `value` of the tile that is the live setting (say, the power profile in use). It gets a persistent `● active` badge and the `.spot-active` class, whatever is selected. `SPOT_CURRENT_<ID>` sets it from a script. `"default"` badges the tile the dialog starts on, so `default_run` can both pick and mark the current setting |

Each tile is an `[[items.tiles]]` table:

| Key | Description |
|-----|-------------|
| `icon` | Large text above the label (Nerd Font glyph, emoji, a few letters...) |
| `label` | Caption. Omit it to centre the icon alone |
| `value` | What the item evaluates to when this tile is chosen |
| `class` | CSS classes for this tile. Every tile also has `spot-value-<value>` (other characters as `-`) |
| `state`, `on_change` | See [tiles that switch](#tiles-that-switch) |
| `from`, `call` | The same with a mod |

```toml
[[items]]
type    = "tiles"
id      = "action"
label   = "Power"
columns = 3

[[items.tiles]]
icon  = "L"
label = "Lock"
value = "lock"
```

**Several sections.** Repeat `[[items]]` with `type = "tiles"`. Every section
always has a value (its selected tile), so a submit needs to say which section
you used: `{_active}` expands to the `id` of the section last interacted with.

```toml
[submit]
stdout = "{_active} {action} {battery}"
```

#### Tiles that switch

A tile with a `state` shows whether something is on, for a grid of quick settings:

```toml
[[items.tiles]]
label     = "Waybar"
value     = "waybar"
state     = "my-settings get waybar"             # prints on or off
on_change = "my-settings set waybar {value}"     # {value} is on or off
```

- Picking it **flips it and keeps the dialog open**; the states are then all read again.
- It shows "On" or "Off" and has `.spot-on` while on, `.spot-busy` while changing.
- While the state is **unknown** (not read yet, the command failed or printed something else) it has
  `.spot-unknown`, and picking it asks again instead of guessing. An old state is never kept on show.
- `on_change` should return only once the change has happened; the state is read right after.
- With `state` alone the tile only shows: picking it submits like any tile.
- `from = "mod.value"` and `call = "mod.request"` do the same with a [mod](modding.md); `{value}` goes
  to the request as its argument.
- `timeout` on the item bounds the commands (ms, default 10000).

#### Tiles from a command or a mod

Instead of `[[items.tiles]]`, the tiles can come from `run`, `run` with `parse`, or `from`, as the
rows of a list do. A grid of workspaces that shows which one is active and goes to the one picked:

```toml
[[items]]
type      = "tiles"
id        = "workspace"
columns   = 5
run       = "my-workspaces"                        # 1<TAB>1<TAB>on, 2<TAB>2<TAB>off ...
on_change = "hyprctl dispatch workspace {key}"     # the dialog stays; without it a pick submits {id}
refresh   = 1000
```

- A line of `run` is `LABEL<TAB>KEY<TAB>on|off<TAB>ICON`, then the lines of a [card](#cards); all but the label can be left out. The key
  is the tile's value (the label when there is none) and the icon a name from the icon theme. Rows of
  `from` and `parse` have the same `label`, `key`, `state` and `icon`.
- A tile with a state shows it. With `on_change` (for `run`) or `call` (for `from`) picking it
  switches it and the dialog stays open: the command gets `{key}` and the new `{value}`
  (`on` or `off`), the request the two as its arguments. A tile without a state is an ordinary choice.
- The tiles are read again on F5 or Ctrl+R, after a switch and an action with `stay`, every `refresh`
  ms (at least `500`), and as a mod's value changes. The tile the keyboard is on and the picked one
  stay, by their key.
- When a reading fails, why is said and the tiles stay, but their states show `…` until one works.
- With no tiles to choose from, Enter does nothing. A key starting with `-` is not given to
  `on_change`, `call` or an action unless `allow_leading_dash = true`.

#### Cards

Tiles from a command or a mod can hold a picture and a short list, for workspaces with their windows:

```toml
[[items]]
type    = "tiles"
id      = "workspace"
columns = 3
run     = "my-workspaces"                 # Web<TAB>1<TAB>on<TAB><TAB>Firefox<TAB>Signal
picture = "my-thumbnail {key}"            # prints a file
height  = 120
```

- What follows the icon on a line of `run`, divided by tabs, is the list; in rows of `from` and
  `parse` it is `cells`. Up to 8 lines are shown, then how many more there are.
- `picture` runs for each tile, one after the other, with the tile's `{key}` (also in `$SPOT_VALUE`),
  and prints the file to show (absolute, `~/`, or relative to where the dialog was called from).
  Which files are taken is as for an [`image`](#image). It runs again whenever the tiles are read
  again, so let it be quick; a file that has not changed is not loaded again.
- Only the config names that command: a mod's rows give text, never a picture. A key starting with
  `-` is not given to it unless `allow_leading_dash = true`.
- `height` is the picture's, in px (default 120).

#### Moving things onto tiles

A row of a list, or a tile, can be moved onto a tile: a window to a workspace, a file to a folder.

```toml
[[items]]
type    = "tiles"
id      = "space"
run     = "my-workspaces"
accepts = ["window"]                  # what may be put on these tiles, by id
on_drop = "my-move {value} {key}"     # {value} to the tile {key}

[[items]]
type    = "list"
id      = "window"
run     = "my-windows"
headers = ["Window", "Space"]
```

- **With the mouse:** drag the row onto a tile. Let go anywhere else and nothing happens.
- **With the keyboard:** Ctrl+X picks up the selected row or the tile under the cursor, and the keyboard goes to the
  tiles. The arrow keys choose one, Enter or Ctrl+V puts it there, and Esc puts it back. Ctrl+X still cuts marked
  text, and an [action](#actions) with the key `ctrl+x` goes first.
- `accepts` names `list` (not `multi`) and `tiles` items of the dialog. It may name the tiles themselves, to move one
  onto another.
- `on_drop` gets what the row or tile is worth when picked as `{value}` (also in `$SPOT_VALUE`), the tile's value as
  `{key}` and the item's id as `{id}`, each quoted for the shell. A mod can do it: `spot call my.move {value} {key}`.
  The dialog stays open, a failure is said under it, and everything shown is read again.
- A value that starts with a dash, from a command or a mod, is not moved without `allow_leading_dash` on its item.
- It works inside one dialog only: nothing can be dragged to or from another program. The lines in a
  [card](#cards) cannot be dragged by themselves; put a list beside the cards.
- Classes: `.spot-takes`, `.spot-drop`, `.spot-moving` ([css.md](css.md)). Example:
  [workspaces.toml](../examples/components/workspaces.toml).

### `toggle`

A checkbox labelled with `label`.

| Key | Default | Description |
|-----|---------|-------------|
| `on` | `"true"` | Value substituted when checked |
| `off` | `"false"` | Value substituted when unchecked |
| `default` | `false` | Initial state |

```toml
[[items]]
type  = "toggle"
id    = "sudo"
label = "Run as root"
on    = "sudo "
off   = ""
```

### `scale`

Horizontal slider with the value shown.

| Key | Default | Description |
|-----|---------|-------------|
| `min` | `0` | Lower bound (must not exceed `max`) |
| `max` | `100` | Upper bound |
| `step` | `1` | Increment |
| `default` | `min` | Initial value, clamped into range |

```toml
[[items]]
type    = "scale"
id      = "vol"
min     = 0
max     = 100
step    = 5
default = 50
```

### `stepper`

An exact number with − and + beside it: a timeout, a port, a count (from 0.20). A slider is too rough for
these, and a `field` gives no bounds.

| Key | Default | Description |
|-----|---------|-------------|
| `min` | none | Lowest number |
| `max` | none | Highest number (not below `min`) |
| `step` | `1` | What − and + add or take, greater than 0 |
| `default` | `0` | The number to start with, kept within `min` and `max` |
| `format` | `{value}` | Its text, with `{value}` once where the number goes |

```toml
[[items]]
type      = "stepper"
id        = "wait"
label     = "Screen off after"
min       = 1
max       = 120
format    = "{value} min"
state     = 'my-idle get'
on_change = 'my-idle set {value}'
```

- **+** and **−** step it, **Page Up** and **Page Down** ten steps, and so do the two buttons; a step stops at
  `min` and `max`. Up and Down go to the next item, as off a slider.
- The number can be typed, with or without the words of `format` (`30` or `30 min`). It is taken on Enter or when the
  keyboard leaves it. A text that is not a number within the bounds is marked `.spot-invalid` and not taken; leaving
  puts the number back. Once something is typed, + and − are part of it, so `-3` can be typed.
- What is submitted, and handed to `on_change`, is the number alone, without `format`.
- **Live** like the other controls ([below](#live-controls)): `state` and `on_change`, or `from` and `call`, and
  `refresh`. A run of steps applies once, a quarter of a second after the last. Enter on a typed number applies it and
  the dialog stays; in a form (no `on_change` or `call`) Enter takes it and submits.

### Live controls

`switch`, `segmented`, `scale`, `stepper` and list rows with switches can **apply at once**, with the dialog
staying open. `toggle` is different: it only changes what is submitted.

| Key | Description |
|-----|-------------|
| `state` | Command that prints the current value. Run when the dialog opens and again after every change made in it (of any control: one setting may change another) |
| `on_change` | Command that applies a new value. `{value}`, `{id}` and `{key}` are shell-quoted; the value is also in `$SPOT_VALUE` |
| `timeout` | ms a command may take before it is killed and reported (default `10000`) |
| `refresh` | Read `state` (or `from`) again every so many ms while the dialog is open, at least `500`. Not set: only when the dialog opens, after a change, and on F5 or Ctrl+R |

- Commands run with `sh -c` in the caller's environment and directory, off the UI thread. They have every
  item's value as it is now as `$SPOT_VALUE_<ID>`, as a submit does (from 0.20), so one can be of what is chosen in
  another, as in a [split](#layout). So do the commands of lists and tiles read while the dialog is open.
- The value is the **last line** printed. For a switch, `on` / `off`, `true` / `false`, `1` / `0`,
  `yes` / `no` and the item's own `on` / `off` all count.
- If `on_change` fails (non-zero exit), the control goes back to what it showed and the error
  output appears under the dialog.
- Without `state`, `on_change` may print the value it settled on.
- A control keeps its value for `[submit]`, if there is one. Enter on a focused switch, segment or
  button activates it rather than submitting; Up and Down move between controls (not off a slider).
- A change made elsewhere while the dialog is open shows with `refresh`, and for a mod's value
  (`from`) as soon as the mod has it, in any dialog. Else it waits for the next
  change made in the dialog, or F5.
- `refresh` skips a turn while the last reading still runs, the control is being changed or the
  dialog is busy. A control that only goes into `[submit]` (no `on_change` or `call`) is not read
  again by it once you have picked something.

Complete examples: [`settings.toml`](../examples/settings.toml), [`switches.toml`](../examples/switches.toml).

### `switch`

| Key | Default | Description |
|-----|---------|-------------|
| `look` | `"switch"` | `"switch"` (a sliding switch after the label), `"button"` (a button that stays pressed while on) or `"checkbox"` |
| `on`, `off` | `"true"`, `"false"` | Value for each position |
| `default` | `false` | Position until `state` has been read |

```toml
[[items]]
type      = "switch"
id        = "dnd"
label     = "Do not disturb"
look      = "button"
state     = "my-settings get dnd"
on_change = "my-settings set dnd {value}"
```

### `segmented`

A few options side by side, one of them chosen.

| Key | Description |
|-----|-------------|
| `options` | Values (required) |
| `labels` | What each shows, as many as `options` (default: the value) |

### `button`

| Key | Default | Description |
|-----|---------|-------------|
| `label` | required | Its text |
| `exec` | required | The command |
| `action` | | Instead of `exec` (or `call`): a [built-in action](#built-in-actions), `{ do = "<kind>.<action>", <its arguments> }`. It is waited for; what fails is shown as a failed command is |
| `close` | `false` | `true`: start the command detached and close the dialog (status 0, nothing printed); with `action`, close once it is done. `false`: wait for it, keep the dialog and read every state again |
| `timeout` | `10000` | ms, only for `close = false` |

### `separator`

A line between groups of items, under its `label` if it has one.

### `image`

A picture in the dialog: a file, or the file a command names, asked again after changes and every
`refresh` ms, like a meter.

```toml
[[items]]
type   = "image"
id     = "qr"
state  = "./make-qr.sh"     # prints a path; or file = "logo.png" (~/ or beside the config)
height = 240
```

Only plain files up to 8 MB and 16 megapixels (PNG, JPEG, GIF, SVG, XPM); the size is read from the
header before anything is decoded, and what does not pass is said under the item. A mod cannot name
the file. Actions get the path as `$SPOT_VALUE`. Classes: `.spot-image`, `.spot-image-note`.

### Preview beside a list

```toml
[[items]]
type          = "list"
id            = "pkg"
run           = "pacman -Qq"
preview       = 'pacman -Qi "$SPOT_VALUE"'
preview_width = 420
```

`preview` is run for the selected row of a list or `apps` item and its output shown beside, as plain
text (colour codes and control characters are removed). The row is in `$SPOT_VALUE` and
`$SPOT_LABEL`, never in the command's text; one from a command, mod or stdin that starts with a dash
is refused unless `allow_leading_dash = true`. It runs when the selection has rested for a moment,
is stopped when the selection moves on or after `timeout`, and only the first 64 KB are shown. With
`preview_type = "image"` the command prints the path of a picture. Make the dialog's `width` wide
enough for both. Classes: `.spot-preview`, `.spot-preview-text`, `.spot-preview-row`.

### `clock`

The time, with no process started for it. `format` is as for `date` (default `%H:%M`); it is looked at every second.

### `file`

What a file holds, shown again whenever it changes: text (the first 64 kB), or the picture for a `.png`, `.jpg`,
`.gif`, `.webp`, `.bmp` or `.svg`. Name it with `file` (`~/`, or relative to the config's folder), or with `state`,
a command that prints the path. `height` is its height in pixels.

### `meter`

A bar that shows a number without changing it: battery, disk use, progress.

```toml
[[items]]
type   = "meter"
label  = "Battery"
state  = "cat /sys/class/power_supply/BAT0/capacity"
format = "{value} %"
```

| Key | Default | |
|-----|---------|---|
| `state`, or `from` | one is needed | A command printing the number (a trailing `%` is fine), or a mod's value |
| `min`, `max` | `0`, `100` | The ends of the bar; a number outside is shown as it is, with the bar full or empty |
| `format` | `{value}` | The text beside the bar |
| `refresh` | none | Read it again every so many ms while the dialog is open, at least `500` |
| `warn_below`, `warn_above` | none | Below or above this number the row has the class `.spot-meter-warn`, and the bar is amber |
| `crit_below`, `crit_above` | none | The same with `.spot-meter-crit` and red; it takes the place of the warning |

```toml
[[items]]
type       = "meter"
label      = "Disk"
state      = "df --output=pcent / | tail -1"
format     = "{value} %"
refresh    = 5000
warn_above = 80
crit_above = 95
```

It is read when the dialog opens, after every change made in it, every `refresh` ms, and a mod's
value as the mod gives a new one. The limits are in the meter's own numbers, and a number equal to
one is not past it. A value that cannot be read shows `…`, not an old number, and no limit is
marked. Hovering shows the formatted text, with the number under it when the text does not hold it. Classes: `.spot-meter-row`, `.spot-meter` (a `progressbar`),
`.spot-meter-text`, `.spot-unknown`.

### `graph`

The last readings of a number as a line: the processor, the network, a temperature.

```toml
[[items]]
type       = "graph"
label      = "Load"
state      = "cut -d' ' -f1 /proc/loadavg"
refresh    = 2000
warn_above = 8
```

| Key | Default | |
|-----|---------|---|
| `state`, or `from` | one is needed | As for a [meter](#meter) |
| `refresh` | needed | ms between two readings, at least `500`. Each moves the graph on by one |
| `points` | `60` | How many readings it shows, from 2 to 2000: with `refresh = 1000`, a minute |
| `height` | `48` | In px |
| `min` | `0` | The number at the bottom. Without it, the lowest reading shown if that is under 0 |
| `max` | the highest reading shown | The number at the top. Say `100` for a percentage, or a quiet processor fills the graph |
| `format` | `{value}` | The text beside it, which is the newest reading |
| `warn_below`, `warn_above`, `crit_below`, `crit_above` | none | As for a [meter](#meter), by the newest reading, with `.spot-graph-warn` and `.spot-graph-crit` |

It starts empty each time the dialog opens, and nothing is written to disk. A reading that fails is a
gap in the line, never a zero. F5, a change made in the dialog or a mod's new value corrects the
newest reading and does not move the graph. Hovering shows the lowest and highest reading. Classes:
`.spot-graph-row`, `.spot-graph`, `.spot-graph-line`, `.spot-graph-fill`, `.spot-graph-text`,
`.spot-unknown` ([colours](css.md)). Example: [graphs.toml](../examples/components/graphs.toml).

### `info`

A value beside its label, which nobody can change here: an address, a kernel, whether something runs.

```toml
[[items]]
type    = "info"
label   = "Address"
state   = "hostname -i"
refresh = 5000
copy    = true
```

| Key | Default | |
|-----|---------|---|
| `value`, `state` or `from` | exactly one is needed | The text itself, a command printing it (its last line), or a mod's value |
| `copy` | `false` | A click, or Enter on the row, copies the value to the clipboard (`wl-copy`), and the row says so for a moment. Without it the keyboard does not stop on the row |
| `refresh` | none | Read it again every so many ms while the dialog is open, at least `500` |

It is read as a [meter](#meter) is. A value that cannot be read shows `…`, and why is said under the
dialog; an empty one shows `–`. A long value is cut with an ellipsis, and hovering shows all of it.
The value is not part of what the dialog submits. Actions get it as `$SPOT_VALUE`. Classes:
`.spot-info-row`, `.spot-info-label`, `.spot-info-value`, `.spot-unknown`, `.spot-copied`.

### Lists with switches

`switches = true` on a plain `list` takes rows `LABEL<TAB>KEY<TAB>STATE`. A row whose state is on or
off shows a switch: Enter or a click flips it and the list stays open, with the search and the
selection as they were. A row without a state is an ordinary choice; `{id}` is the selected row's
`KEY` (the label when there is none).

`on_change` gets the row's `{key}` and the new `{value}`. `state`, if set, prints `KEY<TAB>on|off`
lines for the rows to follow. Not with `multi` or in a grouped list.

### Validation

On submit, every item with `required` or `pattern` is checked. If any fails,
**nothing is run or printed**, the failing items get the `.spot-invalid` class
(and their `error` message appears under them), and the first one takes focus.
The class clears as soon as the item is edited. See [css.md](css.md#validation-and-errors)
for styling it.

```toml
[[items]]
type     = "field"
id       = "port"
required = true
pattern  = "^[0-9]+$"
error    = "Port must be a number"
```

## `[apps]`

Configures the [`apps`](#apps) item. Every key is optional.

| Key | Default | Description |
|-----|---------|-------------|
| `paths` | XDG data dirs + flatpak exports | Directories scanned for `.desktop` files (`~` works). Earlier directories win when two hold the same desktop id |
| `exclude` | none | Globs matched against the desktop id **or** the name, case-insensitive: `["*Setup*", "org.kde.kcm_*"]` |
| `desktop` | `$XDG_CURRENT_DESKTOP` | Desktop names that `OnlyShowIn` / `NotShowIn` are checked against |
| `icons` | `true` | Show each app's icon: a row is then icon, name and the comment under it. `false` gives plain `Name  —  comment` lines |
| `icon_size` | `32` | Icon size in px |
| `icon_size_selected` | `icon_size` | Icon size of the selected row, so the highlighted app can be larger than the rest (the text size is CSS: `.spot-list row:selected .spot-app-name`) |
| `show_comment` | `true` | Show the comment (under the name, or after it without icons) |
| `max_results` | `0` | Cap on the list (`0` = all) |
| `frecency` | `true` | Rank by launch count and recency, kept in `$XDG_STATE_HOME/spot/frecency.json` |

Hidden entries (`NoDisplay`, `Hidden`), entries whose `TryExec` is missing and
entries for other desktops are never shown. The default `paths` include the
flatpak export directories even when the session `XDG_DATA_DIRS` lacks them.

### `[apps.launch]`

How an app is started. It is **not** GIO's launcher: spot runs the command you
give, so `uwsm-app`, `systemd-run` or any wrapper stays under your control, and
the app starts detached (its own session, no stdio) so it outlives the dialog.

| Key | Default | Description |
|-----|---------|-------------|
| `command` | `{exec}` | Command template. `{exec}` is the entry's `Exec` line, already resolved and shell-quoted: do not put quotes around it |
| `terminal` | `xdg-terminal-exec {exec}` | Wraps apps with `Terminal=true`; its result becomes the `{exec}` of `command` |
| `cwd` | the entry's `Path=`, else the caller's | Working directory (`~` works) |
| `env` | none | Extra environment, a table of `NAME = "value"` |

The `Exec` field codes are resolved per the Desktop Entry spec: `%f %F %u %U`
take the [target](#opening-a-file-or-url) and vanish without one, `%i` becomes `--icon <icon>`, `%c` the
name, `%k` the `.desktop` path and `%%` a percent sign.

#### Opening a file or URL

`SPOT_TARGET` hands a file or URL to the application you pick:

```sh
SPOT_TARGET=~/notes.md spot launcher
SPOT_TARGET=https://example.org spot launcher
```

| In the entry's `Exec` | Gets |
|---|---|
| `%f`, `%F` | the absolute path (a `file://` URL is turned back into one; any other URL stays as it is) |
| `%u`, `%U` | a `file://` URI, percent-encoded; a URL stays as it is |
| neither | the path, as an extra last argument |

A relative path is relative to the directory `spot` was run in. It arrives as one argument whatever
characters it contains, provided the templates do not quote `{exec}`: inside `sh -c "{exec}"` a
file name could run commands. An override whose command has no `{exec}` gets no target. The
launched application does not inherit `SPOT_TARGET`. The list is not filtered by what can open the
target.

### `[[apps.override]]`

Replaces the whole command of one app, by desktop id. `{exec}` still works:

```toml
[apps.launch]
command = "uwsm-app -- {exec}"

[[apps.override]]
id      = "org.mozilla.firefox"
command = "uwsm-app -- firefox --new-window"
```

Example: [`examples/launcher.toml`](../examples/launcher.toml).

### Open with

With `rank = "mime"` in `[apps]` and a file or URL in `$SPOT_TARGET`, the list is ordered for it:
the current default (marked *Default*), then **Recommended** (applications whose `MimeType=` names the
type, or one the type is a kind of, and those you picked for it before), then **Other
applications**. Typing searches all of them as one list. Enter opens the target with the pick.

`spot` asks `xdg-mime` for the type and the default as the dialog opens; a caller may name the type
itself with `$SPOT_MIME`. [Actions](#actions) have `$SPOT_MIME` and `$SPOT_MIME_DEFAULT` too, so
*Set as default* is one line; after a `stay` action the default is asked again and the mark moves.
What else can be done with the file (a command of your own, making it executable) is likewise an
action you write: spot does not do it by itself. See
[`examples/open-with.toml`](../examples/open-with.toml). Classes: `.spot-app-default`,
`.spot-app-recent`, `.spot-heading`.

## `[[sources]]`

> The guide, with ready-made calculator, file, web-search and run sources, is [`launcher.md`](launcher.md#sources).

Prefixes that hand the launcher's search to a **command**. When the text in an
[`apps`](#apps) item starts with a source's prefix, the prefix is stripped, the
command runs for the rest (debounced, an older run is cancelled) and its output
replaces the app list. Each `[[sources]]` table is one source:

| Key | Default | Description |
|-----|---------|-------------|
| `name` | none | A label for messages, and `$SPOT_SOURCE` |
| `prefix` | required, unless `default` | What you type first: `=`, `.`, `@`, `>`. No whitespace. The longest matching prefix wins, so `=` and `==` can coexist |
| `default` | `false` | The source for everything typed **without** another source's prefix (at most one, and it takes no prefix). With a default source the dialog does not list apps at all: it is a bar that feeds your command, like a run dialog. See [`examples/run.toml`](../examples/run.toml) |
| `exec` | required | Run with `sh -c` in the caller's environment. The query is in `$SPOT_QUERY` and as `{query}` (shell-quoted). A non-zero exit is fine: whatever it printed is the answer |
| `activate` | print the value | Run when you press Enter on a row. `{value}`, `{label}` and `{query}` are shell-quoted. The command starts detached, then the dialog closes. Empty: the value is printed to stdout and the dialog closes |
| `icon` | none | Icon theme name shown on every row of this source (no icon column without it) |
| `delay` | `150` | Milliseconds to wait after the last keystroke before running |
| `min_chars` | `1` | Shortest query (without the prefix) that runs; below it the list is empty |
| `max_results` | `50` | Rows kept |
| `timeout` | `5000` | Milliseconds before the command is killed (its whole process group) |

The command prints one row per line: `label`, `label<TAB>value` or
`label<TAB>value<TAB>comment` (shown under the label). `value` defaults to the
label. Empty lines are skipped.

```toml
[[sources]]
name     = "calc"
prefix   = "="
exec     = "qalc -t -- {query} | head -n 1"       # "= 2+2" shows 4
activate = "wl-copy {value}"

[[sources]]
name     = "files"
prefix   = "."
exec     = "my-file-search {query}"               # prints  ~/docs/a.pdf<TAB>/home/me/docs/a.pdf
activate = "xdg-open {value}"
```

Sources work only on an `apps` item. To open the launcher already in a mode, set
`SPOT_QUERY`: `SPOT_QUERY=". " spot launcher`. Example:
[`examples/launcher.toml`](../examples/launcher.toml).

## Menus

A config with `[page.<name>]` tables is a **menu**: pages of entries in one window, with Back and a
search that reaches into the pages below. It has no `[[items]]` and no `[submit]`.

```toml
title  = "Menu"
width  = 320
style  = "spot.css"
toggle = true

[menu]
placeholder = "Search…"
height      = 480

[[page.main.entry]]
label = "Capture"
page  = "capture"

[[page.main.entry]]
label    = "Update"
terminal = "sudo pacman -Syu"
hold     = true

[page.capture]
title = "Capture"

[[page.capture.entry]]
label = "Region"
exec  = "hyprshot -m region"
```

| `[menu]` | Default | |
|----------|---------|---|
| `start` | `main` | The first page; its title is the config's `title` unless it has its own |
| `placeholder` | | Text of the empty search box |
| `height` | `320` | Height of the list, px |
| `terminal` | `xdg-terminal-exec` | The command that opens a terminal; spot adds `sh -c <command>` |
| `columns` | `1` | Show pages as a grid of tiles this many wide (up to 12); `1` is a list. A page can set its own |
| `search` | `true` | `false`: no search box while nothing is typed, for a small menu of tiles. Typing still searches: the box comes with the first key (a dead key, compose and an input method work as in a shown box) or a paste, and goes when it is empty again. Shortcuts and a space start no search. `placeholder` is then never seen, and a live page (`live = true`) shows no hint that it waits for typing |

A page has a `title` (default: its name) and one or more `[[page.<name>.entry]]`. An entry has a
`label` and **exactly one** of:

| Key | Does |
|-----|------|
| `page` | Goes to that page |
| `exec` | Closes the menu and runs a shell command |
| `terminal` | Closes the menu and runs a shell command in a terminal. With `hold = true` the terminal waits for Enter before closing |
| `open` | Closes the menu and opens a file or URL (`xdg-open`; no shell, `~` is not expanded) |
| `dialog` | Shows another config in this window, with Back to here |
| `action` | Does one of spot's [built-in actions](#built-in-actions) |
| `state` with `on_change` | A [switch](#headings-switches-search-words-confirm) |

With `back = true`, an `exec` entry's command gets `SPOT_BACK`, so a dialog it opens has a Back to
this page, and the menu's window is kept for it.

**As a grid.** With `columns`, a page shows tiles: the glyph in front of a label large, the rest
below. The arrows move around it (Left and Right once the search is empty), and typing turns it into
the list, so that search results keep their way. Style it like [`tiles`](#tiles): `.spot-tile`,
`.spot-tile-icon`, `.spot-tile-label`, with `.spot-cursor` on the chosen one and `.spot-menu-grid` on
the grid. Make the window wide enough (`width`).

**Keys:** Enter picks; Back is Backspace on an empty search, Alt+Left or the button, and lands on the
entry you came through; F5 or Ctrl+R fetches a fed page's rows again; Esc closes. A double click picks.

**Search** ([smart matching](#list)) shows the matches on the page first, then those on pages below
it, with the way to them ("Install › Terminal › Kitty"). Words of the way match too.

**Opening a page:** `spot --page setup menu.toml`. Back then goes up as if you had walked there.

**Includes:** `include = ["menu/*.toml"]` reads more pages from files below the config's folder
(links that lead outside it are refused). An included file holds `[page.*]` tables only, and a page
is defined once.

**A menu is a program:** its commands run as you, with no check. Open only menus you would run as a
script.

### Built-in actions

An entry can do one of spot's own actions instead of running a command. It is written as an action,
not as a command line: `do` names it, the other keys are its arguments. (These are not the
[actions](#actions) of a right click, which are sets of commands.)

```toml
[[page.look.entry]]
label  = "Gaps"
action = { do = "hyprland.look.gaps", toggle = [[5, 10], [0, 0]] }
```

Enter does it; the menu waits (at most 10 seconds), then closes, or says in it what refused or
failed and stays. Esc while it waits gives the action up and closes the menu, as Esc does (status
1): what the action had done by then stays done, and a program it started is stopped. A dialog
that ends gives up its buttons' actions the same way. (A page's `call` to a mod is not given up:
the mod's function runs on, so Esc is ignored until it answers.) The
actions there are, and the arguments each takes, are listed in
[modding.md](modding.md#built-in-actions): the same ones a mod asks for, but a config needs no
permission for them.

- `action` is one of the keys an entry does exactly one of: not beside `exec`, `terminal`, `open`,
  `page`, `dialog` or a switch. `confirm` goes with it.
- A config whose action does not exist, or whose arguments are not the action's, does not open:
  the error names the page and the entry. That is an unknown key, a value of the wrong type or out
  of range (each of a list's values against its own range: `set = [60, 10]` for gaps says
  `set: in must be from 0 to 50`), neither or both of `set` and `toggle` (or of `step` and `index`
  for `hyprland.input.layout`, of `id`, `name` and `step` for `audio.output.default` and `hyprland.workspace.focus`, of `set`,
  `percent` and `step` for `brightness.set`; at most one of `add`, `remove` and `toggle` for
  `notify.mode`), a `service.start`, `.stop` or `.restart` of a unit that is no
  `.service` or is spot's own, an `open.url` port outside 1–65535, an `app.launch` id that is not letters, digits, `_ . -` ending in
  `.desktop`, and `terminal.open`, which only a
  mod can use (a menu entry runs its command itself, with `terminal`). A mod that asks for the same
  is refused with the same words. It is checked again each time it is done.
- A [`button`](#button) takes `action` too, instead of `exec` or `call`.
- An action is not a command: the [review of a setup](#setups-approving-what-your-configs-run) lists
  it apart, with its values, and approving the setup approves it. Its values are in the config
  file, so changing one is a change to the setup.

### Pages fed by mods

A page can take its rows from a [mod](modding.md). They come before the entries written on it.

```toml
[page.sockets]
from = "sockets.table"                 # a provider's value
exec = 'wl-copy -- "$SPOT_VALUE"'      # what picking any of its rows does

[page.remote]
run   = "cat ~/.ssh/config"            # your command, run as you
parse = "ssh-groups"                   # a parser mod turns its output into rows
then  = "hosts"                        # picking a row goes there

[page.hosts]
run   = "cat ~/.ssh/config"
parse = "ssh-hosts"
group = true                           # only rows whose `group` is the key just picked
exec  = 'xdg-terminal-exec ssh "$SPOT_VALUE"'
```

| Key | |
|-----|---|
| `from`, `ask`, or `run` (with or without `parse`) | Where the rows come from: a mod's value; what a mod's request returns; your command. Without `parse` each line of `run` is a row; `LABEL<TAB>KEY` gives it a key of its own |
| `then`, `exec`, `terminal` or `call` | **Exactly one:** go to a page; run a command; run it in a terminal (`hold` works); make a mod's request with the row's key |
| `group` | Show only the rows whose `group` is the key picked on the page before |
| `check` | Tick several rows (below). Not with `then` |
| `live` | What is typed is a query for `run` or `ask`, not a filter (below). `delay` (ms, default 150) and `min_chars` (default 1) go with it |
| `timeout` | ms before `run` or `ask` is given up: 10000, on a live page 5000; for `ask` at most 5000, the time a mod's request may take |
| `refresh` | With `from` or `run` (not `ask`, not `live`): fetch the rows again every so many ms while the page is shown, at least 500. The selected row stays, by its key |
| `allow_leading_dash` | Let a key that starts with `-` reach the action |

**A row never becomes part of a command.** It is in `$SPOT_VALUE` (its key) and `$SPOT_LABEL`; write
them in double quotes. A key starting with `-` is refused unless the page allows it.

Rows are fetched when the page is first opened and kept while the menu is open: once, or once per
pick and per query (below). While they are on the way the page is empty. If they cannot be had, the page says why and its written entries still work, and they are not kept:
the page asks again when it is opened again. F5 or Ctrl+R fetches the page shown again, not while
any are still on the way (the rows shown stay, and can be searched, until the new ones come; the selected row stays by
its key, and a ticked row that went is no longer ticked); `refresh` does so every so many ms. The search covers
a fed page's rows only while you are on it.

**The pick before.** A page reached through `then` gets the row picked there: in `$SPOT_PICKED` (its
key) and `$SPOT_PICKED_LABEL`, for its `run` and for its `exec` and `terminal`; as the first argument
of its `ask`. Its rows are fetched for each pick (once each: Back and the same pick again shows them at
once). A `group` page instead fetches once, with no pick, and shows the rows of the pick. The entries
written on such a page get `$SPOT_PICKED` and `$SPOT_PICKED_LABEL` too ("Install every version of
it").

```toml
[page.tools]
run  = "mise registry"
then = "versions"

[page.versions]
run      = 'mise ls-remote -- "$SPOT_PICKED"'
terminal = 'mise use --global -- "$SPOT_PICKED@$SPOT_VALUE"'
```

**`ask`** is the mod side of `run`: the rows are what the mod's request returns (a list of rows, as a
value), asked with the pick before as `args[1]` (`""` on a page reached otherwise) and, on a live
page, the query as `args[2]`. A request that a later `call` needs the pick for can put it in its keys
(`"node@22.1.0"`).

**Ticks.** With `check = true`, Tab ticks a row and moves on, and Space ticks one while the search is
empty; a click on the box does too. Ticks stay while you search, and the line under the list says what
is ticked. Enter acts on the ticked rows, or on the selected one when none is ticked:

- `exec` and `terminal` get every key in `$SPOT_VALUES` and every label in `$SPOT_LABELS`, one a line,
  in the order ticked; `$SPOT_VALUE` stays the selected row. Read them into a list, not as words:
  `mapfile -t keys <<<"$SPOT_VALUES"; pacman -Rs -- "${keys[@]}"`. Several keys of which one has more
  than a line are refused.
- `call` gets every key as an argument.

`mapfile` and `<<<` are bash's; `sh` is bash on Arch, elsewhere write `bash -c '…'` or read the
lines with `while read -r`. Switch rows are not ticked.

A page with ticks, or a live one, is shown as a list, whatever `columns` says.

**Live pages.** With `live = true` the search box asks: what you type goes to `run` (in
`$SPOT_QUERY`, never pasted into the command) or to `ask`, `delay` ms after the last key and once at
least `min_chars` (at least 1) are typed, and the rows are its answer as it is, not filtered. Until
the rows of what is typed are there, Enter picks nothing: not a row of the query before, nor a
written entry. A run still going when
you type again is stopped, with what it started. Ticks stay from one query to the next, so you can
search, tick, and search again. `exec` and `terminal`, and the entries written on the page, also get
the query in `$SPOT_QUERY`. A mod answers one request at a time and one typed over still runs in
it, so a live `ask` page asks once at a time: what is typed meanwhile is asked when the answer
comes. Not with
`from` (a value takes no query) or `group`.

```toml
[page.aur]
title     = "Install from the AUR"
run       = 'yay -Ssq -- "$SPOT_QUERY" | head -n 200'
live      = true
min_chars = 2
check     = true
terminal  = 'mapfile -t p <<<"$SPOT_VALUES"; yay -S -- "${p[@]}"'
hold      = true
```

## `[submit]`

| Key | Default | Description |
|-----|---------|-------------|
| `exec` | none | Shell command template, run on submit |
| `spawn` | `false` | `exec` only: fire and forget, then close |
| `stdout` | none | Template printed to stdout on submit |
| `format` | none | `"json"`: print every item's value as one JSON object. Cannot be combined with `stdout` |
| `on_error` | `show` | `exec` without `spawn`: what to do when the command exits non-zero, `show` or `exit` |

### Templates

`{id}` becomes that item's current value; `{_active}` becomes the id of the last
tiles section used. Substitution happens in one pass, so a value that happens to
contain `{other}` is not expanded again.

**`{id}` is pasted into the command as it is, not quoted.** A value holding `$(…)`
or `;` runs. Use `{id}` for `stdout`; in `exec` read the value from the
environment instead:

| Variable | Holds |
|----------|-------|
| `SPOT_VALUE_<ID>` | the value of the item `id` (upper-cased, other characters as `_`) |
| `SPOT_ACTIVE` | what `{_active}` would be |

```toml
[submit]
exec = 'ping -c 1 -- "$SPOT_VALUE_HOST"'    # quotes around it, "--" before it
```

Quoted like this nothing in a value can run. `--` keeps a value starting with `-`
from being read as an option, where the program supports it. This matters most for
values you did not type yourself, such as file or network names. For rows from `stdin`, and from a mod
or parser, `{id}` in `exec` is refused.

### `exec`

Without `spawn`, `exec` runs to completion before the dialog closes, and its
stdout is passed through. If it exits non-zero:

- `on_error = "show"`: the dialog stays open and the command's stderr appears
  in a `.spot-error` label, so the input can be fixed and retried. Nothing is
  printed.
- `on_error = "exit"`: the dialog closes, stderr is written through and spot
  exits with the command's status.

While it runs the dialog takes no input. Esc stops it: everything in the command's process group
gets SIGTERM, what is still there after 2 seconds is killed, and then the dialog is cancelled
(status 1). So does anything else that ends the dialog meanwhile: a click outside,
`spot --dismiss`, its caller going away, and for a dialog shown by its own process (`--oneshot`, a
password) a signal or Ctrl-C to that process. What Esc cannot stop is a program that left the
group: one started with `setsid`, or by a service manager or another daemon the command asked.

A command is over when nothing holds its output open: a program it leaves running (`prog &`) keeps
the dialog up until it ends or closes its output. Esc then stops that program, and the dialog ends
with the result of the command itself, which had finished. Start what should outlive the dialog with
`spawn = true`, or give it an output of its own (`prog >/dev/null 2>&1 &`).

The command has no terminal to read from, also when spot was started in one.

### JSON output

`format = "json"` prints one object with every item's value, properly escaped:

```sh
$ spot ssh.toml
{"_active":"","host":"box","port":"22","user":"me"}
$ spot ssh.toml | jq -r .host
box
```

Every value is a string, except a `multi` list, which is an array of strings.
`_active` is always present (empty when there are no tiles).

### Headings, switches, values, search words, confirm

```toml
[[page.system.entry]]
heading = "Toggles"                      # a title; the arrows pass it by

[[page.system.entry]]
label     = "Night light"
state     = "pgrep -x hyprsunset >/dev/null && echo on || echo off"
on_change = "night-light {value}"        # "true" or "false", unless on / off say otherwise
look      = "switch"                     # "switch" | "button" | "checkbox"

[[page.system.entry]]
label     = "Wi-Fi"
page      = "wifi"
value_run = "nmcli -t -f NAME connection show --active | head -n1"   # shown after the label: "Wi-Fi   home"

[[page.system.entry]]
label      = "Power"
dialog     = "power.toml"
value_from = "power.profile"             # a mod's or a backend's value, followed as it changes

[[page.system.entry]]
label    = "Remove"
keywords = "uninstall delete"            # found by these, which are not shown
page     = "remove"

[[page.system.entry]]
label   = "Reboot"
exec    = "systemctl reboot"
confirm = "Reboot now?"
```

- **`heading`** is an entry of its own, with no other keys, on pages shown as a list. In a search it
  shows only above entries that match, and the entries keep their order under it.
- **A switch** is an entry with `state` and `on_change`. Enter flips it and the menu stays, with the
  search and the selection. The state is read when the page is shown and again after a flip; one that
  cannot be read shows `…` and is not changed on a guess.
- **A value** beside a row says what it is set to now, so it need not be opened to see (from 0.20). `value_run`
  is a command, its last line shown; `value_from` a mod's or a backend's value (`<mod>.<value>`). Any entry but a
  switch, which shows where it stands, takes one of them. It is read when the row is shown, on F5 and when the
  menu comes back from what the row opened, which may have changed it; a `value_from` of the page shown follows
  the mod as it tells of a new value. One that cannot be read, or that the mod gives as an old one, shows `…`,
  never what it was, and the reason is said under the menu. A search finds the label, not the value. On a page
  shown as a grid the value is under the tile's label. `value_run` runs in the caller's environment, as `exec`
  does, and may take 10 s.
- **`keywords`** are found by whole words or their beginnings (`unin` finds `uninstall`).
- **`confirm`** asks before `exec`, `terminal`, `open`, `dialog` or `action`. *Cancel* is chosen to begin with, so
  Enter twice does nothing. [Actions](#actions) take `confirm` too.
- A page fed by a mod can give `"heading": true` rows, and switch rows (`"state": true`) when the
  page has `call`: flipping one calls `<mod>.<request>(key, "true"|"false")` and asks for the rows
  again. A mod never gives a command.

## Environment overrides

Let one shared config be parameterised per call.

| Variable | Effect |
|----------|--------|
| `SPOT_TITLE` | Replaces `title` |
| `SPOT_FOOTER` | Replaces `footer` |
| `SPOT_PLACEHOLDER` | Placeholder of the first field, password, text, list or apps item |
| `SPOT_QUERY` | Text the search box of the first list or apps item starts with: `SPOT_QUERY="= " spot launcher` opens the launcher already in calculator mode |
| `SPOT_TARGET` | A file or URL to open with the application picked in an `apps` item: [details](#opening-a-file-or-url) |
| `SPOT_DEFAULT` | Default of the first item that takes one (field, text, select, list, tiles, toggle, scale, switch, segmented) |
| `SPOT_CURRENT_<ID>` | `current` of the `tiles` item with that `id`, same naming as `SPOT_DEFAULT_<ID>` |
| `SPOT_BACK` | Show [Back](#back) and run this command when it is used. Empty means unset |
| `SPOT_DEFAULT_<ID>` | Default of the item with that `id`, upper-cased with non-alphanumerics as `_` (`battery-mode` becomes `SPOT_DEFAULT_BATTERY_MODE`). Wins over `SPOT_DEFAULT` |

```sh
SPOT_TITLE="Delete 3 files?" SPOT_DEFAULT=no spot confirm.toml
SPOT_DEFAULT_BATTERY=balanced spot power.toml
```
