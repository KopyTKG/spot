# Component demos

One menu that opens a demo of every component. The settings are pretend ones
(files under `$XDG_RUNTIME_DIR/spot-demo`): nothing on your system changes, except
that *A form* sends a notification and *A command in a terminal* opens one.

```sh
cd examples/components          # or /usr/share/doc/spot/examples/components
spot demo.toml
```

Run it from this folder: the commands in the demos are relative to it. Copy the
folder to start your own.

| File | Shows |
|------|-------|
| `layout.toml` | items side by side: a row with a column in it, and a grid of meters |
| `split.toml` | a split: pretend sound devices on the left, the chosen one's volume and mute on the right, read again as the choice changes |
| `widget.toml` | a desktop widget: clock, date and load under the windows; run it again to turn it off |
| `workspaces.toml` | tiles from a command, read again while open: pretend workspaces as cards with a picture and their windows, the active one lit; drag a window onto another space |
| `toggles.toml` | tiles that switch, a plain tile, an unreadable state, per-tile classes, meters, a button |
| `graphs.toml` | graphs of the processor, the memory and the network: real readings of your machine |
| `monitor.toml` | a normal window to leave open: graphs side by side and the busiest programs of your machine |
| `controls.toml` | `switch` in its three looks, `segmented`, live `scale`, a `stepper` (0.20), `separator` |
| `lists.toml` | switch rows in a list, groups that fold, rows from a command with tick boxes and actions on a right click |
| `form.toml` | `field` with validation, `select`, multi `list`, `toggle`, `scale`, `text` |
| `preview.toml` | a picture in a dialog, a preview beside a list (0.10.12) |
| `demo.toml`, `menu/` | menu pages, a page as a grid, Back, search into deeper pages, `include`; headings, switch rows, search words and confirm (0.10.5); a row's current value, `value_run` (0.20) |

Needs spot 0.10.1 or newer; the grid page 0.10.2, the list from a command 0.10.3, its tick boxes 0.10.4, its actions 0.10.5; `layout.toml`, `workspaces.toml` and `graphs.toml` 0.18.0; `monitor.toml` 0.19.1; `split.toml` 0.20, `widget.toml` 0.21. Not shown here: the app launcher
([`../launcher.toml`](../launcher.toml)), passwords ([`../password.toml`](../password.toml)) and
[mods](../mods/).
