# Changelog

Releases are tagged `vX.Y.Z`; each has a GitHub release with the `spot-linux-x64`, `spot-mod-host-linux-x64` and (from 0.11.0)
`spot-approve-linux-x64` binaries, and the AUR packages `spot-bin` / `spot-git` follow. The reference for every key is in [`docs/`](docs/).

## 0.28.0 — 2027-01-02

**Breaking:** `collapsible = true`, `collapsed` and `group_separator` on a list are gone, and a config with one of them no
longer opens. Put the list in `[[items]]` with `type = "collapsible"`, `grouped = true` and `items = ["<its id>"]`
([how](docs/toml.md#coming-from-027)). There is no automatic migration.

- **`collapsible` is a container** ([#108](https://github.com/KopyTKG/spot/issues/108)): a header that shows and hides any
  items, opened and closed with Enter, Left, Right or a click.
- **Grouped tiles:** `grouped = true` on tiles from `run` gives a block per `GROUP<TAB>…` group, scrolling once taller than
  `height`. Grouped lists work as the collapsible lists did.
- What you open and close is remembered per config, in `~/.local/state/spot/open`.

## 0.27.1 — 2027-01-02

- **Fixed:** in a window lower than its grids of tiles, the keyboard could not get back to the titles above the first
  row ([#109](https://github.com/KopyTKG/spot/issues/109)). A section's title now comes into view with its first row,
  Up from the very top row shows the top of the dialog, also with a field or list above the tiles, and Home goes to the
  first tile.

## 0.27.0 — 2027-01-02

An app browser beside the launcher, for looking around what is installed.

- **App browser** ([#107](https://github.com/KopyTKG/spot/issues/107)): an apps item with `browse = true` shows the
  applications by category, from a corner of the screen. Resting the pointer on a category opens its applications
  beside it; the keyboard does everything too, and typing searches them all. `examples/os/app-browser.toml` is ready to
  bind to a key or a bar button ([app browser](docs/launcher.md#app-browser)).
- **Right click** pins an application to the top of the launcher, hides it, or moves it to another category. It is kept
  in `~/.local/share/spot`; no `.desktop` file changes and no approval is needed.

## 0.26.2 — 2027-01-01

- **Apply placement in one step** ([#106](https://github.com/KopyTKG/spot/issues/106)): in `spot manage`, switching a
  widget's workspaces or monitor now only stages the change, marked as unsaved. **Apply** moves the widget once,
  **Discard** drops it, and closing the window asks before losing it. `spot widgets place` still applies at once.

## 0.26.1 — 2027-01-01

Move a widget to other workspaces or another monitor without editing its config.

- **Place widgets** ([#105](https://github.com/KopyTKG/spot/issues/105)): `spot widgets place <name> 6 8`, `all`,
  `--monitor <name>` and `--reset`, and switches for each in `spot manage`. A widget that is up moves by itself, and no
  new approval is needed ([placing a widget](docs/toml.md#placing-a-widget)).
- **Fixed:** widgets with `placement = "reserve"` and no `monitor` shared one strip's bookkeeping across all monitors,
  and logged GTK errors.

## 0.26.0 — 2027-01-01

Themes: switch the look of everything spot shows, live. And a launcher of only what you pick.

**New**

- **Pick what the launcher shows** ([#104](https://github.com/KopyTKG/spot/issues/104)): the app center has a second way, "Show only what I pick", beside hiding
  what is switched off. What is installed later is marked new there. Both lists are kept.
- **Seven themes** come with spot: graphite, ember, redline, paper, phosphor, glacier and block.
  `spot theme <name>` switches dialogs and widgets that are up without restarting them; `spot theme none` goes
  back ([#102](https://github.com/KopyTKG/spot/issues/102)).
- **Your own themes**, a folder with ten colours and a stylesheet. `spot manage` shows every file, and on your
  password or security key installs them into `/etc/spot/themes`, which only root can write
  ([themes](docs/themes.md#your-own)).
- **Switch from spot itself:** the built-in action `theme.set` for buttons and menu entries
  ([`examples/themes.toml`](examples/themes.toml)).
- **The rest of your desktop can follow:** `theme_hook` in `daemon.toml`, and `spot theme --json`.

**Changed**

- A config's own `style` and `spot.css` still win over the theme. Write them with the colour names (`@accent`,
  `@surface`, …) to have them follow it.
- A folder `themes` in spot's config folder is read as themes, not looked through for widgets.
- A launcher kept up as a widget or window takes up within a second what is hidden or picked meanwhile.
- An app center with `icons = false` has switches too.
- In `hidden-apps` a comment needs a space after `#`.
- The Go module is `github.com/KopyTKG/spot`, where the repository is.

## 0.25.0 — 2026-12-31

Widgets and mods are managed in one place, and approving happens there too. The terminal commands work as before.
If you installed `/etc/spot/escalate` from an older example without a password popup, update it from
`/usr/share/spot/escalate.example`: approving in `spot manage` has no terminal to ask at.

**New**

- **Widgets in `spot manage`**, with their setup, monitor, workspace, placement and state: up, off, hidden or failed,
  and what blocks them ([#100](https://github.com/KopyTKG/spot/issues/100)).
- **Disable and enable** widgets and mods, show and hide widgets, and read a widget's log. Also
  `spot widgets [list|enable|disable|show|hide|log]`, with `--json`, and `spot mods enable|disable`
  ([#100](https://github.com/KopyTKG/spot/issues/100)).
- **Approve and revoke inside `spot manage`**, with your password or security key, several at once. Root's writer
  records only what has the fingerprints listed ([#101](https://github.com/KopyTKG/spot/issues/101)).

**Changed**

- `spot manage` no longer opens a terminal, and `spot manage approve|revoke` are gone: use `spot mods allow` and
  `spot configs allow` there. Approving in the window gives up one guarantee, that root draws what you read: see
  [the manager](docs/modding.md#the-manager).
- A mod's root command cannot be `spot-approve`.
- A notification about a changed mod or setup opens `spot manage` on it.
- `spot manage` has a new look and fits a narrow window.
- A running widget whose config file is deleted now closes.

## 0.24.1 — 2026-12-31

**Fixed**

- A widget's reserve strip no longer squeezes a bar: it takes what bars and panels leave
  ([#99](https://github.com/KopyTKG/spot/issues/99)).

## 0.24.0 — 2026-12-31

Widgets can be limited to workspaces, stay over windows or have them laid out around them, and the rest of the
animations: cards resize and list rows move. Existing configs keep working; one with `[animation]` now also sees its
rows move.
A running widget now also reloads by itself as its files are edited.

**New**

- **`placement`:** a widget `under` windows, `above` them, or in a strip it `reserve`s. Widgets reserving the same
  edge share one strip and stack in it by `order` ([#97](https://github.com/KopyTKG/spot/issues/97)).
- **`workspace`:** a widget shown only on chosen workspaces, on Hyprland and Sway
  ([#97](https://github.com/KopyTKG/spot/issues/97)).
- **Widgets reload** when their config, includes or stylesheets change; a change that would not open leaves the last
  good one up. A change to `widgets` in `daemon.toml` applies without a restart
  ([#98](https://github.com/KopyTKG/spot/issues/98)).
- **Animations, the rest:** a dialog taking another's place resizes the card smoothly, and list rows ease in and
  reflow while typing and as groups fold ([#93](https://github.com/KopyTKG/spot/issues/93)).

**Fixed**

- A widget that is up is turned off also when its config no longer opens.
- On Hyprland, a widget under windows also stops reading while they cover all of it
  ([#96](https://github.com/KopyTKG/spot/issues/96)).

## 0.23.0 — 2026-12-30

More animation: what goes moves out as what comes moves in, and each way is set on its own. Existing configs keep
working; one with `[animation]` now also sees its dialogs move as they open and close.

**New**

- **More animation styles:** `slide-up`, `slide-down`, `zoom`, and `custom`, where `from` and `back` say in CSS what
  comes in starts from.
- **Out as well as in:** a dialog moves in as it opens and out as it closes, and what a dialog, a menu page or a tab
  replaces leaves as the new one comes. `[animation.in]` and `[animation.out]` set each way on its own
  ([#93](https://github.com/KopyTKG/spot/issues/93)).

## 0.22.0 — 2026-12-30

**New**

- **`[animation]`:** dialogs, menu pages and tabs slide or fade in, and the selected app's icon grows; off unless
  written, per dialog or in `daemon.toml` ([#93](https://github.com/KopyTKG/spot/issues/93)).

**Fixed**

- A desktop widget no longer reads on its `refresh` while it cannot be seen
  ([#96](https://github.com/KopyTKG/spot/issues/96)).
- A `monitor = "all"` widget starts the process of a monitor again when it ends
  ([#94](https://github.com/KopyTKG/spot/issues/94)).
- Asking for a widget twice at the same moment turns it off
  ([#95](https://github.com/KopyTKG/spot/issues/95)).

## 0.21.0 — 2026-12-30

Desktop widgets, an app center, and entries that show only where they apply. Existing configs keep working, with one
addition to launchers: a right click or Ctrl+Delete on an application removes it from the list.

**New**

- **Desktop widgets:** `layer = "bottom"` or `"background"` is a widget under the windows, up until turned off, with
  `monitor`, a layer namespace of its own, `spot.css` as the shared base style, and `widgets` in `daemon.toml` for
  login ([widgets](docs/toml.md#desktop-widgets), [#91](https://github.com/KopyTKG/spot/issues/91)).
- **Items:** `clock`, and `file`, a text or picture file shown again as it changes
  ([#91](https://github.com/KopyTKG/spot/issues/91)).
- **App center:** `manage = true` on an apps item switches applications on and off in the launcher; "Open with"
  still offers all ([app center](docs/launcher.md#app-center), [#89](https://github.com/KopyTKG/spot/issues/89)).
- **`keyboard_release`:** on Hyprland an overlay lets the keyboard go while the pointer is on another monitor; off
  unless set, per dialog or in `daemon.toml` ([#90](https://github.com/KopyTKG/spot/issues/90)).
- **`show_if`:** a command that says whether a menu entry, tile or item is there
  ([#88](https://github.com/KopyTKG/spot/issues/88)).

**Fixed**

- A dialog that stays up after a failed submit keeps the keyboard in the field it was in; it had to be tabbed back to.

## 0.20.0 — 2026-12-23

Settings windows: tabs, split views, a number stepper, and menu rows that say what they are set to. Existing configs keep
working.

**New**

- **Tabs:** `type = "tabs"` shows one of its items at a time, each a page named on its tab: for a window with
  several groups of settings. Ctrl+Tab, Ctrl+Page Up/Down and Ctrl+1 to 9 go between them; a hidden page keeps its
  values for the submit and is not read again until it is shown ([tabs](docs/toml.md#layout),
  [#82](https://github.com/KopyTKG/spot/issues/82)). The control centre is on three tabs.
- **Split views:** `type = "split"` puts two parts side by side, or one above the other, with a divider to drag
  (`position`, `vertical`). The second follows the row chosen in a list of the first: it is read again when the
  choice changes. F6 goes between them ([#83](https://github.com/KopyTKG/spot/issues/83)). Demo:
  `examples/components/split.toml`.
- **Number stepper:** `type = "stepper"` is an exact number with − and + beside it, with `min`, `max`, `step`,
  `default` and `format` (`{value} min`). The number can be typed too and is checked against the bounds; + and −,
  Page Up and Page Down step it. Live like the other controls (`state` / `on_change`, `from` / `call`, `refresh`),
  a run of steps applying once ([#84](https://github.com/KopyTKG/spot/issues/84)). In the controls demo.
- **A menu row's current value:** `value_run` (a command's last line) or `value_from` (a mod's or a backend's value)
  on an entry shows what it is set to now after its label, dimmer: "Wi-Fi   home". It is read when the row is
  shown, on F5 and when the menu comes back from what the row opened; a mod's value is followed. One that cannot be
  read shows `…`, never an old one; a search finds the label, not the value
  ([#85](https://github.com/KopyTKG/spot/issues/85)). In the components demo menu.

**Changed**

- Commands run while a dialog is open (`state`, `on_change`, a list's `run`) have every item's value as
  `$SPOT_VALUE_<ID>`, as a submit has.

## 0.19.2 — 2026-12-23

Two fixes for dialogs that open in a process of their own. Existing configs keep working.

- A menu entry or a tile that opens a dialog in a process of its own (one with a `[backend]`, a password, or a window
  opened from an overlay) lets go of the screen at once; the menu stayed on screen behind it for 1.5 s
  ([#87](https://github.com/KopyTKG/spot/issues/87)).
- A normal window stays open when a menu entry or a tile in it opens such a dialog, as a window closes only when you
  close or submit it; it used to close. That dialog then has no Back, as the window is still there.

## 0.19.1 — 2026-12-23

0.19.0 was tagged but never built: a test failed where nobody reaps ended processes, as in the build's container. This is
0.19.0 with that test fixed; spot itself is the same.

- The test that a backend's programs end with its dialog counts only those still running, not ended ones nobody reaped.

## 0.19.0 — 2026-12-20 (not released)

Dialogs as normal windows, and programs behind them. Existing configs keep working.

**New**

- **Window mode:** `window = true` in a config, or `spot --window`, shows a dialog as a normal window that can be moved,
  tiled and left open, beside the overlay. With `toggle`, asking for it again closes it. A password is still always asked for in an overlay
  ([a normal window](docs/toml.md#a-normal-window), [#27](https://github.com/KopyTKG/spot/issues/27)).
- **Backends:** `[backend]` names a program of yours that runs as long as the dialog is open. It publishes values for `from`
  and answers `call`, in JSON lines, in any language. When it ends, the dialog stays open and says why, and F5 starts it again
  ([the protocol](docs/toml.md#backend), [#27](https://github.com/KopyTKG/spot/issues/27)).
- Two examples: a [monitor](examples/components/monitor.toml) to leave open, and a small
  [control centre](examples/control-centre/) for sound, brightness and power, which needs `python3`.

**Changed**

- A dialog in a process of its own (`--oneshot`, a window) follows a mod's value as it changes, as the daemon's dialogs do.

## 0.18.0 — 2026-12-19

Dialogs that stay current, items side by side, and one dialog taking another's place. Existing configs keep working.

**New**

- `refresh` on `switch`, `segmented`, `scale`, `meter` and `image` reads their value again every so many ms while the
  dialog is open; one fed by a mod (`from`) follows its value. A slider being dragged and a value picked for the submit
  are left alone ([#79](https://github.com/KopyTKG/spot/issues/79)).
- `warn_below`, `warn_above`, `crit_below` and `crit_above` on a `meter`: past one the bar is amber or red, with the
  classes `.spot-meter-warn` and `.spot-meter-crit`.
- `type = "info"`: a label and one value, from `value`, `state` or `from`; `copy = true` makes picking the row copy it
  ([#80](https://github.com/KopyTKG/spot/issues/80)).
- `tiles` from `run`, `run` + `parse` or `from`, read again while open; with `on_change` or `call` a pick switches and the
  dialog stays. Enough for a grid of workspaces ([#76](https://github.com/KopyTKG/spot/issues/76)).
- Such tiles can be cards: a short list in each, and a `picture` that a command of the config names; a mod still cannot
  ([#77](https://github.com/KopyTKG/spot/issues/77)).
- `type = "row"`, `"column"` and `"grid"` place other items, named by their ids; the arrow keys go by where items are
  ([#26](https://github.com/KopyTKG/spot/issues/26)).
- `type = "graph"`: the last readings of a number as a line, with `points`, `height` and the limits of a meter
  ([#81](https://github.com/KopyTKG/spot/issues/81)).
- `accepts` and `on_drop` on `tiles`: drag a row of a list or a tile onto a tile, or pick it up with Ctrl+X and put it
  down with Enter ([#78](https://github.com/KopyTKG/spot/issues/78)).
- `replace = true` in a config, or `spot --replace`: a dialog takes the place of the one on screen, in the same window,
  instead of waiting behind it. The one replaced is cancelled; one running its command is waited for ([#74](https://github.com/KopyTKG/spot/issues/74)).
- `layer = "overlay"` in a dialog or `daemon.toml` shows dialogs above fullscreen windows ([#75](https://github.com/KopyTKG/spot/issues/75)).
- A new [example](examples/mods): a firewall dialog for ufw, from a parser, a mod and no script.

**Changed**

- Esc stops a running `submit.exec`, with what it started, and cancels the dialog. A program that a submit leaves running
  is not waited for past 2 s.
- While a password prompt is up, no other spot dialog takes the keyboard, and a second prompt waits for the first, so a
  password is never typed into another dialog.
- What a failed `submit.exec` printed is no longer added to the answer when the dialog stays open (`on_error = "show"`).
- A root command too long for the password popup to show in full is refused, not cut.
- A dialog that uses mods is checked for trust before any of its commands runs, not only before its mods.

**Fixed**

- In a list, Enter, the arrows, Tab and shortcuts pressed right after typing act on the rows of what is typed, not on those
  shown before it.
- A mod's switch row in a menu whose call fails shows the mod's last position at once, and why it failed stays shown.
- A password item shows its `placeholder`.
- The message of a reading that failed goes away once one works.
- A `--oneshot` dialog uses the `layer` of `daemon.toml`.
- Mod hosts: programs of a pipeline that could not be started whole are ended, nothing a mod started is left behind when it
  is stopped, and the leftovers of a daemon that is gone are found also when its process id was taken by another program.
- `spot mods check` warns about a file redirected in without `-`, as about a pipe.

## 0.17.0 — 2026-12-09

Lists that update while open, and tables ([#26](https://github.com/KopyTKG/spot/issues/26)).

- A list fed by `run` (with or without `parse`) or a mod's value (`from`) is read again while the dialog is open: on
  F5 or Ctrl+R (new in dialogs), after an action with `stay`, after a switch is flipped, and every `refresh` ms. A
  list with `from` follows its value: a new one the mod gives is shown at once. The selected row, picked rows, ticks,
  folded groups, the search and the scroll stay; a reading that fails is said and the rows shown stay.
- A menu page fed by `from` or `run` takes `refresh` too. Fetching a page again (F5 or `refresh`) keeps the selected
  row by its key, keeps the rows shown and searchable until the new ones come, and unticks rows that went.
- `headers = ["Port", "Proto", "Process"]` turns a list into a table: rows split at their tabs into aligned cells under
  a header. Click a header or press Alt+1 to Alt+9 to sort by it (numbers and sizes by their value); columns of numbers
  align right; a wide table scrolls sideways. A mod's rows give their columns as `cells`.
- Ticks of a list are kept by the row's name, so a detail that changes keeps its tick.

## 0.16.3 — 2026-12-08

- The root password popup can be styled: `/etc/spot/askpass.css`, used only when it is root's alone. Your own
  stylesheets are not, since CSS can hide the command the popup asks you to read.

## 0.16.2 — 2026-12-06

- A program a unit names without a folder (Waybar's unit reloads with `kill`) is checked where systemd may find it:
  every folder of the unit's `ExecSearchPath`, else of systemd's built-in folders, never your `PATH`. Each folder must be
  one no approved mod may write, and every file of that name in them is checked. Restarting such a unit was refused as
  "not a full path".

## 0.16.1 — 2026-12-06

- Restarting or stopping a service no longer counts a unit that stops when unneeded (`StopWhenUnneeded`, such as
  `graphical-session.target`) as stopped while a unit that keeps running still needs it. Restarting Waybar, which like
  `spot.service` is part of `graphical-session.target`, was refused as touching spot's own unit, though the session
  keeps the target running. Service actions now run one at a time, so two can't each count on a unit the other stops.

## 0.16.0 — 2026-12-06

- `[menu] search = false` hides a menu's search box until you type: the first key brings it (the key itself, so dead
  keys, compose and input methods work as in a shown box; Ctrl+V and Shift+Insert paste), and it goes when it is
  empty again. Typing searches as ever. For small menus of tiles, where an
  empty box only takes room.

## 0.15.1 — 2026-12-06

- Root commands run with root's `PATH` (`/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`), never the daemon's, whatever sudoers says:
  spot gives it to the escalator, an old one in `/etc/spot` too, and the example escalator sets it itself. sudo keeps
  the caller's `PATH` unless sudoers sets `secure_path`. Arch's default sudoers sets it, but an edited one, another
  distribution or another escalator may not, and a root command that is a script (`paccache` runs `find`, `xargs`, `rm`
  by name) would then run a program from `~/.local/bin` or a mise shim as root.

## 0.15.0 — 2026-12-06

- Mods can tell where the disk space went, and clean caches (#70):
  - `disk.read` (`[permissions.disk] read`): the filesystems mounted, with size, used and free, as `df` shows them.
  - `spot.size(path)` with a new `[permissions.size]` table: what a folder takes on disk and its biggest entries, as
    `du` counts it. The kernel lets the mod list such a folder and nothing more, so no file there is read.
  - `spot.remove(path)`: a file, a link or a folder with all in it, inside a folder of `write`; never a granted folder
    itself, never across a mount. A `write` grant may now list its folder too, and mods approved before get both
    without being asked again: the approval now says so of a write grant in a sensitive place.
  - `disk.read` looks at each mount for at most half a second (a hung network mount cannot hold the daemon), never at
    an automount point, and leaves out a mount hidden under another.

## 0.14.4 — 2026-12-06

- A menu page whose rows could not be had (a mod not running yet, a command that failed or timed out,
  a cancelled password) asks again when it is opened again, rather than showing the same error until
  the menu is closed; rows that came are still kept. F5 or Ctrl+R fetches the page shown again (#72).

## 0.14.3 — 2026-12-06

- `hyprland.monitor.set`: `mirror = "none"` stops mirroring (Hyprland keeps a mirror until a rule
  clears it). A set on a monitor that is off used to fail with "it is off" (Hyprland kept it off)
  and now turns it on; `disabled = false` alone does just that. Both are read back. A display mod
  can now go from Mirror, or from the laptop screen alone, back to Extend.
- A monitor named `none` (a headless output) no longer makes every other monitor read as mirroring
  it, or a set mirror it.

## 0.14.2 — 2026-12-06

- **After an upgrade, an old client no longer stops the new daemon.** A `spot watch` (waybar's)
  still running the replaced binary was told the daemon is of another version, stopped it, started
  it again and was told the same, without end: thousands of daemons in minutes. A client whose own
  binary was replaced leaves the daemon alone, and a watch restarts itself as the new spot.
- Starting the daemon no longer closes the client's stdin: it wrapped fd 0 as "/dev/null", and Go
  closed it once the wrapper was collected, then the daemon connection that took fd 0 after it. A
  long-lived watch could hang, its waybar module frozen.
- A daemon a client started is waited on: a long-lived `spot watch` no longer keeps every daemon it
  started that exited as a zombie process.
- A client that starts a daemon appends to the log instead of emptying it (one that lost the race
  emptied the running daemon's); the daemon that runs starts the log anew past 1 MB.

## 0.14.1 — 2026-12-06

- **`spot --dismiss` says whether it closed anything** ([#71](https://github.com/KopyTKG/spot/issues/71)):
  exit 0 when a dialog was shown or waiting, 1 when there was none or no daemon runs (it was 0 for both),
  3 when a quitting daemon could not say. It no longer waits without end on a daemon that does not answer.
  A key can close a dialog if one is open, else the window: `spot --dismiss || hyprctl dispatch 'hl.dsp.window.close()'`.
- **Focus, workspaces, bindings and apps for mods** ([#69](https://github.com/KopyTKG/spot/issues/69)):
  - `hyprland.window.focus` focuses a window by address, and goes to its workspace (grant `window`).
  - `hyprland.workspace.focus` goes to a workspace by `id`, `name`, or `step` next/prev (grant `window`).
  - `hyprland.read.binds` lists key bindings: keys, description, dispatcher's name, submap and flags,
    never what a binding runs (grant `read`).
  - `app.launch` (dangerous) starts an app by its desktop entry's id, listed in the new
    `[permissions.app]`: the entry file spot found and checked, through `uwsm-app` or `gio launch`.
    Refused while a mod may write the entry, the program its `Exec` runs or a file it names, where
    D-Bus activation finds what it starts, or what chooses programs. With `hyprland.read.clients` and `hyprland.window.focus`, a mod can focus an
    app if it is open and start it if not ([modding.md](docs/modding.md#built-in-actions-service-process-notify-clipboard-open-terminal-app-audio-brightness-disk)).
- `hyprland.read.workspaces`: a named workspace (whose id Hyprland gives as null) is no longer said to
  be active whenever another named one is.

## 0.14.0 — 2026-12-06

Menu pages fed by mods or commands can do what took a picker script before
([#64](https://github.com/KopyTKG/spot/issues/64), [toml.md](docs/toml.md#pages-fed-by-mods)):

- **The pick before:** a page reached through `then` gets the row picked there in `$SPOT_PICKED`
  and `$SPOT_PICKED_LABEL` (for its `run`, `exec` and `terminal`), and its rows are fetched for
  each pick, once each. A `group` page keeps one fetch, filtered. A then-target page with `run` that
  was fetched once before is now fetched per pick.
- **`ask = "<mod>.<request>"`:** the rows are what a mod's request returns, asked with the pick
  (`args[1]`) and a live page's query (`args[2]`) ([modding.md](docs/modding.md#requests)).
- **`check = true`:** Tab and Space tick rows, which stay while you search; `exec` and `terminal`
  get their keys in `$SPOT_VALUES` and labels in `$SPOT_LABELS`, one a line, and `call` gets them as
  its arguments.
- **`live = true`:** the search box is a query for `run` (`$SPOT_QUERY`) or `ask`, after `delay`
  (150 ms) once `min_chars` (1) are typed; a run typed over is stopped, and Enter waits for the rows
  of what is typed. `timeout` sets how long `run` or `ask` may take.
- What a mod or a command gives is still never pasted into a command: the picks, keys and query
  are only in the environment or a request's arguments.

## 0.13.1 — 2026-12-06

The launcher's ready-made sources are installed, so a config can use them without copying
them onto the PATH ([launcher.md](docs/launcher.md#recipes)):

- `calc.sh`, `files.sh`, `web.sh` and `run.sh` from `examples/sources/` are in
  `/usr/lib/spot/sources/` (spot-bin, spot-git); the example configs name them by that path.
- New, `run-command.sh`: what a run row does on Enter. It starts the command like an app
  (through `uwsm-app` when installed); one that fails within 2 s is run again in a terminal
  (`xdg-terminal-exec`, else `$TERMINAL -e`) that stays open until Enter, and a later failure is
  a notification. `examples/launcher.toml` and `run.toml` use it.
- `web.sh` reads its engines, `Name | URL` lines, from `$SPOT_WEBSEARCH` or
  `$XDG_CONFIG_HOME/spot/websearch.conf` (`~/.config`), and keeps its built-in list when
  neither has anything in it; a last line without a newline counts.

## 0.13.0 — 2026-12-06

More built-in actions ([#67](https://github.com/KopyTKG/spot/issues/67)), so that the last of
hypr-setup's scripts can be mods ([modding.md](docs/modding.md#built-in-actions-service-process-notify-clipboard-open-terminal-app-audio-brightness-disk),
[hyprland-actions.md](docs/hyprland-actions.md)):

- `audio.read.outputs` and `audio.output.default`: PipeWire's outputs, and the default one, set by
  id, name, or the next or previous. `[permissions.audio]` `read`, `output`.
- `brightness.read` and `brightness.set`: backlights and LEDs, set through logind without root, to a
  value, a percentage, or a step up, down or around. `[permissions.brightness]` `read`, and each
  device by its name or the function at the end of an LED's name (`kbd_backlight`).
- `notify.mode`: mako's modes, read or turned on, off or the other way (do-not-disturb).
  `[permissions.notify]` `mode`; the review says a mode can hide spot's own notifications too.
- `hyprland.window.opaque`: a window opaque or not, whatever the opacity of windows. `window`.
- `hyprland.read.clients`: every window, its title private as `read.window`'s is. `read`.
- A root command whose entry says `output = true` hands what it prints to the mod, which reads it
  with `root.output` once it has ended: text, at most 1 MiB, read once. The review says so;
  turning it on or off is approved again. What it printed is dropped when the mod is reloaded,
  changed or revoked.
- `output` is now a key of a root command, so a hole may no longer be called `{output}`: a mod that
  had one must rename it, and is approved again.
- The review's warning "It can read private things AND reach the network" counts window titles
  (`hyprland` `read`), the clipboard and a root command's output too.

## 0.12.1 — 2026-12-05

- `hyprland.look.nightlight` works: hyprsunset answers and keeps its connection open, and every night light
  action waited for it to close, then failed as "not answering".
- The installed spot starts a missing daemon through `spot.service` when the unit is there, not as a child of
  whatever called first: a daemon started by a bar's `spot watch` was killed when the bar's service stopped.
- `hyprland.read.look` says the night light too: hyprsunset's temperature, 0 when it is off, left out when it is not running
  (a socket a killed hyprsunset left behind counts as not running).

## 0.12.0 — 2026-12-05

Actions ([#36](https://github.com/KopyTKG/spot/issues/36), [#37](https://github.com/KopyTKG/spot/issues/37)),
setups and the manager ([#55](https://github.com/KopyTKG/spot/issues/55) to
[#61](https://github.com/KopyTKG/spot/issues/61)).

**After upgrading:** mods and configs keep working; nothing has to be approved again. To use root
commands, install the new example escalator over your old one, since it has the password popup:
`sudo install -D -m 755 -o root -g root /usr/share/spot/escalate.example /etc/spot/escalate`. A mod
that newly asks for more (a root command, an action) is approved again as any changed mod is.

**Built-in actions** ([modding.md](docs/modding.md#built-in-actions), [hyprland-actions.md](docs/hyprland-actions.md))

- Mods and menus can do things without a command line: Hyprland (gaps, opacity, layout,
  nightlight, monitors, windows, touchpad, keyboard layout, reload, and reading their state), user
  services, signals to your own processes, notifications, the clipboard, opening a URL on a listed
  host, a listed command in a terminal. A mod asks with `spot.act`; a menu entry or button with
  `action = { do = "…", … }`.
- Every value is typed and bounded, checked as a config opens and as a mod asks, and again when it
  is done; a mod gets only what its approval grants, and every action is in its audit log.
- Actions that start something outside the sandbox (a service, the browser, a terminal) refuse while
  an approved mod could change what would run; the approval review marks write grants to where things
  run later (your PATH, autostart, systemd, applications) as dangerous.
- A Hyprland action takes at most 2 s; a monitor change Hyprland did not apply is an error that says
  so. Esc while a menu's action runs gives it up.

**Root commands** ([modding.md](docs/modding.md#root-commands))

- A mod lists each command it may run as root in `[[permissions.root]]`, word for word, with typed
  holes (`port`, `ports`, `ip`, `int`, `name`, or a list of values). The approval shows them in full,
  marked dangerous. `root.run` builds the words from the approval and the checked values and hands
  them to your escalator; no shell, nothing a value can turn into an option.
- Without a terminal the example escalator asks in a popup in the middle of the screen
  (`/usr/lib/spot/spot-askpass`), showing the exact command first; the password goes to sudo alone.
- One root command at a time, at most 5 minutes; when it ends the mod's `root_ended` is called with
  its status. Every one is in the audit log, with its words.
- Configs cannot use it: a menu entry runs its own command.

**Setups and the manager**

- A folder with a `setup.toml` is a setup: its configs do not open until you approve it
  (`spot configs allow`), nor after a file changed (`spot configs diff`, `revoke`). `spot configs
  edit` lets you change your own setup for up to two hours. Configs in no setup are unchanged.
- The commands a setup's configs run are checked against the approval, also behind `uwsm-app --`,
  `setsid` and `systemd-run`.
- `spot manage` shows every mod and setup, what they ask for, and what changed; approving opens a
  terminal.
- Approval records are readable by you alone (an ACL), not your whole group.

**Fixes**

- `spot.service` no longer kills apps started from spot when it restarts.
- A dialog is not shown again when the daemon stopped after taking it; spot says what may have
  happened instead.
- At the writer's prompt, an arrow key interrupted by one of Go's own signals no longer reads as Esc.
- No program spot starts is looked for on your PATH.

## 0.11.1 — 2026-12-01

The writer's screen, for [#33](https://github.com/KopyTKG/spot/issues/33). Nothing to approve again.

- `spot mods allow` now shows the approval **full screen**, like a file manager: one page for the
  review, one for what changed, one for each file, scrolled with the arrow keys and PgUp/PgDn,
  `←` `→` or Tab between pages. What to type stays at the bottom; Esc refuses. Long lines wrap and
  are never cut off.
- In a terminal under 40×12 the writer prints everything one after the other as before, and says why.
- Before the password prompt, spot says in a line how much the mod asks for instead of printing the
  whole review: the writer shows it all.
- Esc refuses only when no more of a key follows, so an arrow key that arrives in pieces over a slow
  link no longer refuses.

## 0.11.0 — 2026-12-01

Approvals only root can write ([#33](https://github.com/KopyTKG/spot/issues/33)).

**Approve your mods again after upgrading:** earlier approvals count for nothing, and mods do not run
until then. First install an escalator ([approving](docs/modding.md#approving)).

- Approvals can be written only by root, in `/var/lib/spot/approvals/`: a program running as you can
  no longer add or change one. `spot mods allow` and `revoke` go through `/etc/spot/escalate`, a
  script of yours that asks for your password; spot runs no `sudo` itself. An example is in
  `/usr/share/spot/escalate.example`.
- The writer, `/usr/lib/spot/spot-approve`, reads the mod itself and shows what it records: the lines
  that changed, and every file when you type `show`.
- Each file of a mod is read once, so that what is shown is what is recorded and run.
- A mod can no longer hide or dress up what is shown: a stray byte no longer replaces a file's text
  with "(not text)", long files get their full diff, and control characters in a permission's name or
  in `mods_dir` are refused.
- Known limit: a program already running as you can write over the writer's screen while it waits.

## 0.10.13 — 2026-11-30

- Tiles with `current = "default"` badge the tile the dialog starts on, as found by `default_run`.

## 0.10.12 — 2026-11-30

- **`type = "image"`:** a picture in a dialog, from a file or a command.
- **`preview`** on lists and `apps`: a command's output for the selected row, beside the list.
- A collapsible list opens at its `default` group or row.

## 0.10.11 — 2026-11-30

- A menu's hidden `keywords` match whole words and their beginnings only, no longer letters
  scattered over them.

## 0.10.10 — 2026-11-30

- **Open with:** `[apps] rank = "mime"` orders the applications for `$SPOT_TARGET`: default,
  recommended, others. See `examples/open-with.toml`.

## 0.10.9 — 2026-11-30

- **`dialog = "other.toml"`** on a menu entry or a tile opens it in the same window: no second
  process, no gap, and Back returns to where you were.

## 0.10.8 — 2026-11-30

- **`default_run`:** an item starts with what a command prints, with no wrapper script.
- **`$SPOT_CONFIG_DIR`:** commands of a config can find the files beside it, wherever `spot` was
  called from. The component demos now run from anywhere.

## 0.10.7 — 2026-11-30

- **Two-line rows:** `details = true` on a list shows `NAME<tab>DETAIL` as a name with the detail
  under it.
- A long row of a list ends in `…` instead of running out of it.

## 0.10.6 — 2026-11-30

- A long label no longer pushes the switch of a menu row out of sight.
- A meter's tooltip no longer repeats a number its text already shows.

## 0.10.5 — 2026-11-30

- **Menus:** section headings, switch rows (`switch`, `button` or `checkbox` look), hidden search
  `keywords`, and `confirm`. A mod's page can give headings and switch rows, never a command.
- **Actions:** `[actions]` sets, used by `actions = "name"` on items, tiles, menu entries and pages.
  Right click, Menu key, Shift+F10 or a shortcut of their own. Dialogs can `include` files of them.
- **Mouse:** hovering a meter shows its exact number; a tile or control is dimmed while its change
  runs, without any CSS of your own.
- **Includes for dialogs:** `[[items]]` with only `include = "file.toml"` is replaced by that file's
  items. Misspelled keys in included files are now warned about, menu pages too.
- **Editor support:** a JSON Schema for dialogs, menus, `daemon.toml`, `mods.toml` and `mod.toml`,
  installed in `/usr/share/spot/schema/`. See [docs/editors.md](docs/editors.md).

## 0.10.4 — 2026-11-30

- **Tick several rows:** `check = true` on a list, or on `apps` with sources. Ticks stay while you
  search; Enter acts on all of them.
- Of several picked rows, each is checked for a leading dash, not only the first.

## 0.10.3 — 2026-11-30

- **Rows from a command:** a list or a menu page with `run` and no `parse` shows one row per line, so a
  dialog needs no wrapper script to pipe them in.
- Tiles show when the pointer is over them, also without a stylesheet that says so.
- The component demos are readable on a light system theme, and their *Charge* button no longer lowers
  the battery.

## 0.10.2 — 2026-11-28

- **Menus can be a grid:** `columns` under `[menu]`, or per page, shows entries as tiles; typing turns
  them into the list. Lists stay the default.

## 0.10.1 — 2026-11-28

- **Tiles that switch** (`state` / `on_change`, or `from` / `call`): they light up while on, flip in
  place, and show an unreadable state as unknown, never as the old one.
- **`type = "meter"`:** a bar for a number, such as battery or disk use.
- **Per-tile CSS:** a `class` key, and `spot-value-<value>` on every tile.
- **Controls work from the keyboard.** The focused control is now marked; Up and Down leave a slider
  instead of moving it, and get past a tile grid; Left and Right move between segments; keys in an open
  drop-down stay there.
- **More than one list in a dialog works:** all keys went to the last one, whichever you were in. Up and
  Down now leave a list or text area past its ends, and reach into a multi-select list, which they could
  not before.
- **Component demos:** [`examples/components`](examples/components/) is a menu that opens a demo of
  every component, changing nothing real.

## 0.10.0 — 2026-11-28

- **Menus:** a config with `[page.<name>]` tables is a tree of pages in one window, with Back that
  returns to the entry you came through, a search that reaches into the pages below, includes, and
  `spot --page <name>`. See [`docs/toml.md`](docs/toml.md#menus).
- **Menu pages fed by mods:** rows from a provider, or from a parser reading your command's output,
  with the action written once in the config. A row never becomes part of a command.
- Without a `systemd` user session, `spot mods check` reported the memory of the mod host's supervisor
  instead of the host's.
- **A config that may need a change:** `{id}` of a `stdin = true` list in `submit.exec` is now refused
  (0.9 warned). Write `"$SPOT_VALUE_<ID>"` instead.
- Without a `systemd` user session, `spot mods check` reported the memory of the wrong process.

## 0.9.3 — 2026-11-27

- `spot get --fresh`: fail, printing nothing, when only an old value of a mod can be had, so that a
  script cannot take it for the answer.

## 0.9.2 — 2026-11-27

- **Icons from a mod disappeared:** `spot get` and `watch`, with `--waybar` too, replaced or escaped the
  private-use characters that icon fonts such as Nerd Fonts are made of, so a bar module showed nothing.

## 0.9.1 — 2026-11-27

What was left over from 0.9 ([#32](https://github.com/KopyTKG/spot/issues/32)).

- **Mods on Fedora:** the sandbox now grants `/usr/lib64` and Fedora's certificate folders; HTTPS from a
  mod failed there.
- Without a `systemd` user session, programs that detach themselves are now stopped with their mod.
- A script of your own that a mod runs is checked again right before each run.
- Rows from a mod may have an `icon`, a name from the icon theme.
- The daemon serves at most 256 callers at once. A custom socket path in a folder that others can change
  (not yours or root's, or group or world writable without the sticky bit) is refused. The launch
  history file is not read through a symbolic link.
- Built with Go 1.26.10.

## 0.9.0 — 2026-11-27

**Daemon mods (experimental).** A mod is a small Lua program the daemon runs for you: it gets and
parses data once and hands it to dialogs, bars and scripts. Nothing runs until you list it and
approve it. See [`examples/mods`](examples/mods/) and [`docs/modding.md`](docs/modding.md); the API may
change until menu trees (0.10) have used it.

- **Two kinds:** parsers turn text into records and can touch nothing; providers publish values and
  answer requests under permissions that each state a reason.
- **Sandboxed by the kernel:** each mod runs in its own `spot-mod-host` process, under Landlock and a
  seccomp filter, with memory and task limits. Mods need Linux with Landlock ABI 11; without it no mod
  runs, and everything else works as before.
- **Approval** at a terminal, typing every program and every new or dangerous permission. A change to
  any file of a mod voids it. A scanner refuses code that hides what it does and flags what deserves a
  look; read the mod anyway.
- **Command line:** `spot get`, `spot watch` (also `--waybar`), `spot call`, `spot parse`, and
  `spot mods` (`allow`, `show`, `diff`, `revoke`, `check`, `log`, `audit`, `reload`). Configured in
  `mods.toml`.
- **Dialogs:** `from` and `call` on lists, `switch`, `segmented`, `scale` and `button`; `run` with
  `parse`.

Also for dialogs without mods:

- `[submit] copy` puts a value on the clipboard (needs `wl-clipboard`) with no shell; `call` and `args`
  make a mod's request instead of `exec`.
- Keys that nothing reads, such as a misspelling, are now warned about.
- A `stdin` list whose value `submit.exec` pastes unquoted is warned about; a later release will refuse
  it. Use `$SPOT_VALUE_<ID>`.
- A literal `\n` in a failure message no longer becomes a line break in its notification.
- `get`, `watch`, `call`, `parse` and `mods` are now commands: a config of such a name is opened by its
  path.

Packages now also install `spot-mod-host`.

## 0.8.5 — 2026-11-27

The rest of the audit ([#31](https://github.com/KopyTKG/spot/issues/31)).

- Choosing in an empty tile section no longer crashes the daemon.
- **No more freezes on awkward input:** thousands of identical switch rows took minutes to build, and
  a long repetitive row made every keystroke slow.
- Limits on stdin (8 MB), config files, waiting dialogs, requests read at once and image dimensions.
- A value holding a NUL byte stops the submit instead of leaving `SPOT_VALUE_<ID>` empty.
- The daemon itself refuses password dialogs; a process asking for a password writes no core dump.
- Only a real socket is removed at the socket path; `~name` working folders are no longer mangled;
  temporary and log files are opened safely; the examples quote `$XDG_RUNTIME_DIR`.

## 0.8.4 — 2026-11-27

Security, from an audit ([#31](https://github.com/KopyTKG/spot/issues/31)):

- **Passwords no longer pass through the daemon.** A dialog with a `password` item is shown by the
  calling process.
- **`SPOT_VALUE_<ID>`** hands values to `submit.exec` and `spawn` in the environment, where quoting
  works; `{id}` is still pasted unquoted. The examples use the variables.
- The daemon refuses to run as root; requests, command output, stylesheets and images are bounded in size; the socket is never briefly open to
  others.
- A relative `SPOT_TARGET` is made absolute even when the caller's folder is unknown.

## 0.8.3 — 2026-11-27

- The daemon's log and the launch history (`frecency.json`) are readable by their owner only (mode
  0600), including ones left by an earlier release.

## 0.8.2 — 2026-11-26

- **Security: the daemon socket is checked.** The client and the daemon verify that the other end is
  your own user, and the fallback socket used without `XDG_RUNTIME_DIR` moved into a private folder
  (`/tmp/spot-<uid>/`) whose ownership is checked.

## 0.8.1 — 2026-11-26

- **A dialog that does not open says so.** A broken or missing config used to fail silently from a
  keybind; when stderr is not a terminal spot now also sends a notification (`notify` in
  `daemon.toml`, `SPOT_NO_NOTIFY`).
- Without a display spot exits with status 3 and says why, not with 1 (which means cancelled).

## 0.8.0 — 2026-11-26

- **Controls that apply at once.** `state` and `on_change` on a new `switch` (look: switch, button
  or checkbox), a new `segmented` control and `scale`; a new `button` and `separator`; and
  `switches = true` on lists. The dialog stays open, states are read again after each change, and a
  failed change is not shown as done.

## 0.7.4 — 2026-11-26

- **Open a file or URL with the picked app.** `SPOT_TARGET=<path or URL> spot launcher` fills the
  entry's `%f %F %u %U`.
- The app index reads `MimeType=`.

## 0.7.3 — 2026-11-26

- Releases are built in an Arch Linux container (`.jenkins/Dockerfile`): the bindings 0.7.2 moved to need
  GLib 2.88 or newer. The release binary needs the same. 0.7.2 was tagged but never released.

## 0.7.2 — 2026-11-26

- **The daemon no longer leaks memory.** Closed dialogs and their list rows are freed.
- The source is split into packages under `internal/` (no change in behaviour).

## 0.7.1 — 2026-11-25

- **A hidden pointer no longer highlights anything.** While the cursor is hidden (a dialog just
  opened, or the keyboard is in use), the tile, row or button under it gets no hover style, and
  collapsible lists no longer move their selection there.
- **Docs and examples overhaul** (no changes to spot itself). A rewritten README; a launcher guide
  ([`docs/launcher.md`](docs/launcher.md)); a guide to tying spot to the system
  ([`docs/os-integration.md`](docs/os-integration.md)); a roadmap replacing the old planning notes; this
  changelog; an examples index; runnable source scripts in `examples/sources/`; and `examples/os/`, shell
  scripts that connect spot to a desktop (power menu, clipboard history, emoji picker, sockets table,
  window switcher, a `sudo` / `ssh` askpass).

## 0.7.0 — 2026-11-24

- **Run bar.** `default = true` on a `[[sources]]` entry makes it take everything typed without
  a prefix and replaces the app list; `hide_empty = true` hides the results list while it has no rows.
  Together: a config that is just a search box (`examples/run.toml`).
- **Placement.** `margin_top`, `margin_bottom`, `margin_left`, `margin_right` and `offset_x`,
  `offset_y` position any dialog from its anchor. All optional; nothing set means centred as before.

## 0.6.0 — 2026-11-23

- **Dynamic sources.** `[[sources]]` on an `apps` item: a prefix (`=`, `.`, `@`, `>`) hands the
  search to a command that runs as you type (debounced, cancelled when the query moves on, killed as
  a process group on timeout). Rows are `label[<TAB>value[<TAB>comment]]`; Enter runs `activate` with
  `{value}`, `{label}`, `{query}` shell-quoted.
- `query` / `SPOT_QUERY` pre-fill the search box, so a keybind can open the launcher in a mode.

## 0.5.0 — 2026-11-23

- **The apps module.** `type = "apps"`: an application launcher built from the `.desktop` index
  (locale names, `OnlyShowIn` / `NotShowIn` / `TryExec`, exclude globs), `Exec` field codes per the
  Desktop Entry spec, launch templates (`[apps.launch]`, `[[apps.override]]`), detached launching,
  smart-match ranking plus frecency, a daemon-cached index, icons with a two-line row and
  `icon_size_selected`.
- **Collapsible lists.** `collapsible = true`: `GROUP<TAB>ROW` options fold under headers; typing
  searches inside folded groups.
- **`toggle = true`**: a dialog bound to a key closes when asked for again, and repeats never queue.
- **Daemon settings.** `daemon.toml` and a systemd user service ([`docs/daemon.md`](docs/daemon.md)).

## 0.4.0 — 2026-11-11

- **Daemon mode.** `spot <config>` is a thin client of `spot daemon`, which owns one layer-shell
  window; moving between dialogs swaps the content in place, so the fade no longer restarts.
  `--chain`, `--last`, `--sub`, `--dismiss`, `--quit`, `--status`, `--oneshot`.
- **Back.** A header button, Backspace on an empty search or on tiles, Alt+Left; `SPOT_BACK=<command>`,
  `--back`, exit status 4.

## 0.3.1 — 2026-11-09

- Dialogs open with the pointer hidden and ignored, so a dialog opened from the keyboard does not flash the cursor or the fade.

## 0.3.0 — 2026-10-22

- **Tiles:** one keyboard cursor across all tile sections, a pick marker, and a badge on the live (`current`) value.

## 0.2.x — 2026-10-21

- **0.2.2:** `match = "smart"` for lists (abbreviation matching); reference docs in `docs/`.
- **0.2.1:** fix the app id for config names that start with a digit; `SPOT_DEFAULT_<ID>`; a demo.
- **0.2.0:** new widgets (`text`, `toggle`, `scale`, multi-select `list`), validation (`required`,
  `pattern`, `error`), `[submit] format = "json"`, `--version` / `--help`, configs looked up by name in
  `$XDG_CONFIG_HOME/spot`, documented exit codes, `on_error = "show" | "exit"`, unit tests.

## 0.1.0 — 2026-10-21

- First release: TOML-described layer-shell dialogs with a CSS theme; `field`, `password`, `select`,
  `list` and `tiles`; `[submit]` with `exec`, `stdout` and `{_active}`; the `[opacity]` fade; a click
  outside closes the dialog; examples, the AUR packages and the release pipeline.
