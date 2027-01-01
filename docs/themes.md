# Themes

A theme is the look of everything spot shows: dialogs, menus, the launcher, desktop widgets and bar popups.

```sh
spot theme              # the themes, and which is in use
spot theme ember        # switch: what is up changes at once
spot theme none         # no theme: each config looks as its own style says
```

In `spot manage`, **U** on a theme switches to it.

## From your own dialogs

A button or a menu entry switches with the [built-in action](toml.md#built-in-actions) `theme.set`, no command
involved, and what is up changes at once:

```toml
action = { do = "theme.set", name = "ember" }   # or "none"
action = { do = "theme.set", step = "next" }    # or "prev"
```

A [button](toml.md#button) keeps its dialog up, so you see each one as you pick it:
[`examples/themes.toml`](../examples/themes.toml). For a menu page listing all there are, your own installed ones
too, `spot theme --rows` prints a `LABEL<TAB>KEY` line for each:

```toml
[page.themes]
run  = "spot theme --rows"
exec = 'spot theme "$SPOT_VALUE"'
```

spot brings seven: `graphite`, `ember`, `redline`, `paper`, `phosphor`, `glacier` and `block`.

The password popup takes its look only from `/etc/spot/askpass.css`, and `spot manage` has a look of its own.

## What wins

The theme lies over GTK's look and under your stylesheets: `spot.css` and a config's `style` win. A stylesheet
that writes its colours out keeps them; one written with the colour names follows the theme:

```css
.spot-root { background: @surface; color: @text; border-color: @line; }
.spot-tile:selected { border-color: @accent; }
```

| Name | What it is |
|------|------------|
| `bg` | behind inputs and tiles |
| `surface` | the card |
| `raised` | buttons, and what is pointed at |
| `line` | borders |
| `text` | text |
| `muted` | labels and what is said in passing |
| `accent` | what is chosen or focused |
| `ok` `warn` `err` | state |

The names exist while a theme is in use. A stylesheet that uses them under `spot theme none` should define them
itself with `@define-color`.

## Your own

A folder in `~/.config/spot/themes`, named in small letters, digits and `-`, with these files and no others.
They are files of their own: a link to one elsewhere is refused (the folder itself may be a link).

```
~/.config/spot/themes/mine/
├── theme.toml      # the colours
└── theme.css       # optional: shape, and anything else
```

```toml
description = "my purple one"

[colors]          # all ten, each #rrggbb
bg      = "#1a1020"
surface = "#22162a"
raised  = "#33203f"
line    = "#4a2f5a"
text    = "#f5e9ff"
muted   = "#a48bb5"
accent  = "#ff79c6"
ok      = "#50fa7b"
warn    = "#f1fa8c"
err     = "#ff5555"
```

`theme.css` comes after what all themes share, so it only says what differs. It may not use `url()`, `@import`
or a backslash: what is approved must be all there is.

It cannot be switched to until it is installed. `spot manage` shows both files; **A** asks for your password or
security key and copies exactly the bytes shown to `/etc/spot/themes/mine`, which only root can write. Every user
of the machine can then switch to it, with no password.

Editing your copy changes nothing until you approve it again; `spot manage` shows what differs. Remove an
installed theme with **R** in `spot manage`, or `spot theme remove mine`. Your own copy stays.

## Following from outside

`spot theme --json` prints the theme in use and the colours of all:

```json
{ "current": "ember", "themes": [ { "name": "ember", "colors": { "accent": "#f2a24a" }, "shipped": true } ] }
```

`theme_hook` in [daemon.toml](daemon.md) runs at each switch, with `SPOT_THEME` and `SPOT_THEME_BG`,
`SPOT_THEME_SURFACE` and so on for each colour. With `spot theme none` the colours are empty.

```toml
theme_hook = 'hyprctl keyword general:col.active_border "rgb(${SPOT_THEME_ACCENT#?})"'
```

Where `daemon.toml` is part of a [setup](toml.md#setups-approving-what-your-configs-run), the hook runs only as
approved.

`spot theme <name>` waits for the hook, at most 30 seconds. A switch from a button, an entry or `spot manage`
does not wait, so a slow hook may still be running at the next switch.
