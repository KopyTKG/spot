# Roadmap

Where spot is going, and what it is not. Shipped work is in the [changelog](../CHANGELOG.md).
Version numbers in the plan show order, not dates; those up to 0.19 are released.

## Direction

spot is to become a **self-sufficient UI framework and runner for tools of any size**: whatever
someone wants to build for their desktop, spot can draw it and run it.

| Size | Examples | Today |
|------|----------|-------|
| Small | confirm, password, power menu, launcher | covered |
| Mid | settings, firewall, Wi-Fi picker, task list | worked around by chaining dialogs and shell |
| Big | a control centre, a file or service manager, a dashboard | not possible |

It started as a dialog runtime (ask, answer, done) and since 0.5 is also a framework for
launcher-shaped tools. Both stay; the rest builds on them.

## Principles

- **TOML describes, CSS styles, programs decide.** The interface is configuration, the look is a
  stylesheet, and logic lives in ordinary programs spot runs. TOML gets no conditions or loops.
- **Small stays small.** A confirm dialog needs no more lines than it does now, and existing
  configs keep working.
- **Any language.** A script is enough for a small tool; a bigger one is a program spot talks to.
- **Every step replaces something real.** A feature ships together with a tool that uses it.

## Foundations

What mid and big tools need, and widgets alone do not give:

1. **Dialogs that stay open:** actions run without closing.
2. **State and updates:** a control reads a value, changes it, and others refresh.
3. **Layout:** rows, columns, grids and split views, not only one vertical stack.
4. **Navigation:** pages, tabs and Back within one window.
5. **Live data:** lists and tables fed by commands that poll or stream.
6. **A window mode:** a normal window that can be moved, tiled and left open, beside the overlay.

## Plan

| Release | Adds | Proven by building |
|---------|------|--------------------|
| [0.9](https://github.com/KopyTKG/spot/milestone/1) | **Daemon mods** (experimental): parser and provider mods in embedded Lua, run in separate mod host processes; `spot get` / `watch` / `call` ([#16](https://github.com/KopyTKG/spot/issues/16), [draft](modding.md)) | a sockets mod feeding a table and a bar counter |
| [0.10](https://github.com/KopyTKG/spot/milestone/2) | Pages and menu trees, searchable across every level, fed by mods ([#25](https://github.com/KopyTKG/spot/issues/25)) | a whole system menu in one config |
| [0.10.x](https://github.com/KopyTKG/spot/milestone/7) | **Components:** menus get section headings, switch rows, search words and confirm ([#39](https://github.com/KopyTKG/spot/issues/39)); a meter, state on tiles, per-tile CSS classes ([#18](https://github.com/KopyTKG/spot/issues/18)) | the system menu regrouped, a quick-settings grid |
| [0.10.x](https://github.com/KopyTKG/spot/milestone/8) | **Fewer wrapper scripts:** list rows ([#46](https://github.com/KopyTKG/spot/issues/46)) and initial values ([#48](https://github.com/KopyTKG/spot/issues/48)) from commands, a config finding its folder ([#50](https://github.com/KopyTKG/spot/issues/50)), opening dialogs in one process ([#49](https://github.com/KopyTKG/spot/issues/49)), list previews ([#47](https://github.com/KopyTKG/spot/issues/47)), an image item ([#45](https://github.com/KopyTKG/spot/issues/45)) | wrapper scripts of a real setup removed |
| [0.11](https://github.com/KopyTKG/spot/milestone/5) | **Trust:** approvals only root can write, fingerprints for configs, CSS and scripts, a built-in manager ([draft](framework.md)) | a cloned setup reviewed and approved in one window |
| [0.12](https://github.com/KopyTKG/spot/milestone/6) | **Actions:** built-in actions for mods, root commands confirmed each time, unsandboxed mods as an alpha ([draft](framework.md)) | real shell scripts replaced |
| [0.17](https://github.com/KopyTKG/spot/milestone/3) | Live lists and tables; row actions | [firewall](../examples/mods/firewall) and ["Open With"](../examples/open-with.toml) tools |
| 0.18 | What was left of 0.17: controls, meters and tiles that follow their values, `info`, `graph`, cards, containers, moving things onto tiles; `replace` and `layer` | the firewall tool, a pretend [workspace overview](../examples/components/workspaces.toml) |
| [0.19](https://github.com/KopyTKG/spot/milestone/4) | Window mode; a long-running backend exchanging JSON lines with the window | a small [control centre](../examples/control-centre/) |
| [0.20](https://github.com/KopyTKG/spot/milestone/9) | **Settings windows:** tabs ([#82](https://github.com/KopyTKG/spot/issues/82)), split views ([#83](https://github.com/KopyTKG/spot/issues/83)), a number stepper ([#84](https://github.com/KopyTKG/spot/issues/84)), a current value beside a menu row ([#85](https://github.com/KopyTKG/spot/issues/85)) | the control centre as a small settings window |
| 0.20.x | Confirm and key shortcuts on tiles, icons on list rows, an apps grid ([#86](https://github.com/KopyTKG/spot/issues/86)) | a power menu that asks before Reboot |

**What removes shell scripts.** From a real setup of 63: [0.10.x](https://github.com/KopyTKG/spot/milestone/8)
takes away wrappers around dialogs, root commands ([#37](https://github.com/KopyTKG/spot/issues/37)) most of a firewall tool, built-in
actions ([#36](https://github.com/KopyTKG/spot/issues/36)) toggles that talk to the compositor or services. Large programs that happen to use
dialogs stay programs.

Daemon mods come first because they make real tools much easier to build, and need no new layout or
widget: today's lists and controls can show their data. Their API stays experimental until menu
trees have used it.

**UI mods** (behaviour inside one dialog) come later, with no release set.

Open design questions, to settle before the release that needs them:

- 0.11: what the root-owned helper reads and shows by itself; checking files without slowing menus.
- ~~0.17: how containers nest in TOML without becoming unreadable~~: they name their items by id, and the list of items
  stays flat (0.18).
- ~~0.19: how a mod host and a backend share one model; the backend protocol, its versioning, and what
  happens when the backend dies~~: [`[backend]`](toml.md#backend), one per dialog; the dialog stays open and says why.

## Where 0.9 stands

**Released as 0.9.0** on 2026-11-27, as experimental.

**Built and tested**

- Mod hosts in a kernel sandbox (Landlock ABI 11 and seccomp), each in a `systemd` scope with memory
  and task limits. Without that kernel, no mod runs.
- Parser and provider mods; a scanner that refuses code hiding what it does and flags what deserves a
  look.
- Approval at a terminal, typing every program and every new or dangerous permission. Any change to a
  mod voids it.
- The daemon runs listed and approved mods: `spot get`, `watch` (also for waybar) and `call`, timers,
  notifications when a mod breaks and recovers, an audit log. Configured in `mods.toml`.
- Dialogs use mods: `from` and `call` on controls and lists, `run` with `parse`, `submit.call` and
  `submit.copy`, so that a tool needs no shell. Also `spot parse`.
- Approval covers every file of a mod's folder, and names what in it would run without the sandbox.
- A log and an audit log per mod; the notification for a changed mod says what it newly asks for.
- Packaging of the mod host, and an [example](../examples/mods):
  an `ss` parser, a sockets provider and a searchable table, with no shell script. The table, copying,
  approval and re-approval after a change have been used by hand.

**What using it showed** (a sockets bar count, and a firewall tool with a parser and a provider)

- Verdict ([#24](https://github.com/KopyTKG/spot/issues/24)): a narrow pass. Mods pay off where several
  things need the same data, such as a bar and a dialog; the code is not smaller, and for a tool with
  one consumer a script stays simpler.
- It led to `spot get --fresh` and to icon-font characters passing `--waybar`.

**Still to find out**, with the API marked experimental until menu trees (0.10) have used it

- What a second person makes of it, above all of the approval screen.

**Known limits of 0.9**

- A script of your own can still be swapped between its check and its start.
- Without a `systemd` user session there are no memory or task limits.
- A name whose DNS answer needs TCP resolves only for a mod that also lists `53` in `net`.
- ~~A list does not update while it is open~~: it does from 0.17 (`refresh`, F5, and a list of a
  mod's value follows it).
- The sandbox needs Linux with Landlock ABI 11 on `x86_64`. It is tested on Arch, and in Debian and
  Fedora containers on the same kernel. The CI machine cannot test it, so `just test-mods` runs it
  before a release.

What else is left over is in [#32](https://github.com/KopyTKG/spot/issues/32).

## Also wanted

Not tied to a release above:

- **"Open With" by file type** ([#13](https://github.com/KopyTKG/spot/issues/13)); its extra keys
  should come from the general row actions.
- **Components with no release** ([#40](https://github.com/KopyTKG/spot/issues/40)): what is wanted and not planned yet.
- **A filesystem watcher for the app index**, so an edited `.desktop` file shows at once.
- **Desktop actions** ("New Window", "New Private Window") as secondary entries of an app.
- **`spot --check`** to validate a config.
- **More ready-made sources** in `examples/sources/`.

## Shipped

| Version | Launcher framework |
|---------|--------------------|
| 0.5 | `type = "apps"`: the `.desktop` index, field codes, launch templates, frecency, icons and a two-line row; collapsible lists; `toggle` for keybind dialogs |
| 0.6 | `[[sources]]`: a prefix hands the search to a command (calculator, files, web search, run) |
| 0.7 | Default sources and `hide_empty` (a bare run bar); per-dialog `margin_*` and `offset_*` placement |
| 0.7.1–0.7.3 | A hidden pointer no longer highlights; the daemon memory leak fixed; source split into `internal/` |
| 0.7.4 | `SPOT_TARGET`: open a file or URL with the picked app; `MimeType=` in the index |
| 0.8 | Controls that apply at once (`state` / `on_change`): `switch`, `segmented`, `button`, `separator`, live `scale`, switch rows in lists |
| 0.9 | Daemon mods (experimental): sandboxed parsers and providers, approval, `spot get` / `watch` / `call` / `parse`, `from` / `call` in dialogs, `submit.copy` |
| 0.10 | Menus: pages in one window with Back, search into the pages below, includes, `spot --page`, pages fed by mods |
| 0.10.1 | Tiles that switch, a meter, per-tile CSS classes, component demos; controls and lists work from the keyboard |
| 0.10.2 | Menu pages as a grid of tiles (`columns`) |
| 0.10.3 | Rows from a command's lines (`run`); tile hover; component demos readable on light themes |
| 0.10.4 | Tick boxes on lists and launcher sources (`check`), kept while searching |
| 0.10.5 | Actions on right click and keys, menu headings, switch rows, search words and confirm, dialog includes, editor schema, meter tooltip |
| 0.10.6 | Menu switches stay in sight beside long labels; a meter tooltip without a repeated number |
| 0.10.7 | Two-line list rows (`details`); long rows end in an ellipsis |
| 0.10.8 | `$SPOT_CONFIG_DIR` for commands of a config, `default_run` |
| 0.10.9 | `dialog` on menu entries and tiles: another config in the same window |
| 0.10.10 | Open with: `rank = "mime"` orders applications for `$SPOT_TARGET` |
| 0.10.11 | Menu `keywords` match words, not scattered letters |
| 0.10.12 | `image` items, a `preview` beside lists, collapsible lists open at their `default` |
| 0.10.13 | Tiles: `current = "default"` badges the starting tile |
| 0.11.0 | Approvals only root can write, through your own escalator; earlier approvals count for nothing |
| 0.11.1 | The writer shows an approval full screen, a page for the review and each file |
| 0.12.0 | Setups approved like mods, `spot manage`, built-in actions for mods and menus, root commands with a password popup |
| 0.12.1 | The night light actions work; the daemon starts through spot.service when it is installed |
| 0.13.0 | Built-in actions for audio outputs, brightness, the notification mode, a window's opacity and every window; a root command's output for its mod |
| 0.13.1 | The launcher's ready-made sources are installed in /usr/lib/spot/sources, with run-command.sh |
| 0.14.0 | Menu pages: the pick before, rows asked of a mod, ticked rows and live queries (#64) |
| 0.14.1 | `--dismiss` exit status (#71); window and workspace focus, key bindings and `app.launch` for mods (#69) |
| 0.14.2 | No stop/start storm after an upgrade, stdin kept, spawned daemons reaped, the daemon log appended to |
| 0.14.3 | `hyprland.monitor.set` stops a mirror (`mirror = "none"`) and turns a monitor that is off on; a monitor named `none` is not taken for a mirror |
| 0.14.4 | A menu page whose rows failed asks again when opened again; F5 / Ctrl+R fetch the page shown again ([#72](https://github.com/KopyTKG/spot/issues/72)) |
| 0.15.0 | Mods see the filesystems (`disk.read`), count a folder without reading it (`spot.size`, `[permissions.size]`) and remove inside a write grant (`spot.remove`) ([#70](https://github.com/KopyTKG/spot/issues/70)) |
| 0.15.1 | Root commands run with root's `PATH`, whatever sudoers says (defence in depth; Arch's default sudoers already sets `secure_path`) |
| 0.16.0 | `[menu] search = false`: a menu without a search box until you type |
| 0.16.1 | Restarting a service that is part of `graphical-session.target` (Waybar) is no longer refused as touching spot's own |
| 0.16.2 | A unit's program named without a folder (Waybar's `kill`) is checked where systemd may find it, not refused |
| 0.16.3 | The root password popup takes a theme from `/etc/spot/askpass.css`, root's alone; never from yours |
| 0.17.0 | Lists and menu pages that update while open (`refresh`, F5, a mod's value followed); tables with `headers` ([#26](https://github.com/KopyTKG/spot/issues/26)) |
| 0.18.0 | Controls, meters and tiles that follow their values; `info`, `graph`, cards; `row`, `column`, `grid`; moving things onto tiles; `replace`; `layer` ([#26](https://github.com/KopyTKG/spot/issues/26), [#73](https://github.com/KopyTKG/spot/issues/73) to [#81](https://github.com/KopyTKG/spot/issues/81)) |
| 0.19.1 | Dialogs as normal windows (`window`, `--window`); `[backend]`, a program behind a dialog; a small control centre ([#27](https://github.com/KopyTKG/spot/issues/27)) |
| 0.19.2 | A menu entry or tile that opens a dialog in a process of its own lets go of the screen at once ([#87](https://github.com/KopyTKG/spot/issues/87)); a window stays open when it opens one |
| 0.20.0 | Settings windows: `tabs`, `split`, `stepper`, a current value beside a menu row (`value_run`, `value_from`); commands run while a dialog is open get every item's value ([#82](https://github.com/KopyTKG/spot/issues/82) to [#85](https://github.com/KopyTKG/spot/issues/85)) |
| 0.21.0 | Desktop widgets (`layer = "bottom"` or `"background"`), `clock` and `file` items; an app center that hides applications from the launcher; `keyboard_release` on Hyprland; `show_if` ([#88](https://github.com/KopyTKG/spot/issues/88) to [#91](https://github.com/KopyTKG/spot/issues/91)) |
| 0.22.0 | `[animation]`: dialogs, menu pages and tabs slide or fade in; widgets stop reading while unseen and restart a dead per-monitor process ([#93](https://github.com/KopyTKG/spot/issues/93) to [#96](https://github.com/KopyTKG/spot/issues/96)) |
| 0.23.0 | Animations out as well as in, set apart with `[animation.in]` and `[animation.out]`; `slide-up`, `slide-down`, `zoom` and custom CSS styles ([#93](https://github.com/KopyTKG/spot/issues/93)) |
| 0.24.0 | Widgets under or above windows or reserving a shared strip, limited to chosen workspaces, reloading as their files change; cards resize and list rows move ([#93](https://github.com/KopyTKG/spot/issues/93), [#96](https://github.com/KopyTKG/spot/issues/96) to [#98](https://github.com/KopyTKG/spot/issues/98)) |
| 0.24.1 | A reserve strip takes what bars and panels leave, instead of squeezing a bar ([#99](https://github.com/KopyTKG/spot/issues/99)) |
| 0.25.0 | Widgets and mods managed in spot manage and with spot widgets, and approving inside the window ([#100](https://github.com/KopyTKG/spot/issues/100), [#101](https://github.com/KopyTKG/spot/issues/101)) |
| 0.26.0 | Themes switched live, your own installed from spot manage ([#102](https://github.com/KopyTKG/spot/issues/102)), and a launcher of only what you pick ([#104](https://github.com/KopyTKG/spot/issues/104)) |
| 0.26.1 | Widgets placed on workspaces and monitors without editing their config ([#105](https://github.com/KopyTKG/spot/issues/105)) |
| 0.26.2 | Apply and Discard for widget placement in spot manage ([#106](https://github.com/KopyTKG/spot/issues/106)) |
| 0.27.0 | An app browser: applications by category, opened from a corner, with pin, hide and move ([#107](https://github.com/KopyTKG/spot/issues/107)) |
| 0.27.1 | Fixed: scrolling back up to the titles of tile sections in a window ([#109](https://github.com/KopyTKG/spot/issues/109)) |
| 0.28.0 | Collapsible as a container: any items under a header, grouped lists and tiles, remembered ([#108](https://github.com/KopyTKG/spot/issues/108)). Breaking: `collapsible = true` on a list is gone |

## Not planned

- **Another UI core.** spot stays on GTK4; web-based and lighter toolkits were weighed in
  [#14](https://github.com/KopyTKG/spot/issues/14).
- **Bars, panels and a notification daemon.** Always-visible desktop furniture pulls the design a
  different way, and Waybar, [eww](https://github.com/elkowar/eww) and mako already do it well.
- **Its own keybindings.** The compositor binds keys and calls `spot`; `toggle` and `SPOT_QUERY`
  make that comfortable.
- **Native plugins.** Mods are Lua run by spot, with limits so that a broken one cannot stall or
  crash it; sources and backends are separate programs in any language. Nothing is loaded as
  machine code.
- **A scripting language in TOML.**
- **Fuzzy matching beyond the smart matcher.** `match = "smart"` (prefixes, word initials,
  substrings, letters in order) is deliberately predictable; a source can rank its own output.
- **Clipboard or emoji built in.** They are good first examples of a *script feeding a list*
  ([`launcher.md`](launcher.md#beyond-apps)); the history and the emoji data belong to other tools.
