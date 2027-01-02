# Styling with CSS

> Styling a launcher (the `.spot-app*` rows, equal row heights, a bigger selected row)? See [`launcher.md`](launcher.md#styling-the-rows).


spot is a GTK4 app, so styling is **GTK CSS**: a subset of web CSS with GTK's
own widget nodes. Layout comes from the TOML (widget order, `columns`, `width`...);
CSS only changes how things look: colours, borders, radii, fonts, padding.
There is no flexbox or grid.

Point a config at a stylesheet with `style` (path relative to the TOML, or
absolute):

```toml
style = "theme.css"
```

A [desktop widget](toml.md#desktop-widgets) starts from `spot.css` beside your configs, and its `style` adds to it.
The clock is `.spot-clock`, a file item `.spot-file`, the widget's window `.spot-widget`.

A complete theme to copy from: [`examples/theme.css`](../examples/theme.css).

## Contents

- [How the window is built](#how-the-window-is-built)
- [Class tree](#class-tree)
- [Class reference](#class-reference)
- [States and inner nodes](#states-and-inner-nodes)
- [Validation and errors](#validation-and-errors)
- [Opacity and transitions](#opacity-and-transitions)
- [Starter stylesheet](#starter-stylesheet)
- [Tips](#tips)

## How the window is built

The window is a layer-shell surface that **covers the whole output**, so that a
click outside the dialog can cancel it. The dialog is a box inside it, placed by
`anchor`:

- `.spot-window` is the full-screen surface. Keep it
  `background: transparent;` or the whole screen is tinted.
- `.spot-root` is the dialog itself: the card with the background, border,
  radius and padding.

The daemon keeps one window and swaps the dialog inside it, so consecutive
dialogs share the surface. Each dialog's `style` file is read when that dialog
opens (edits show on the next open), and replaces the previous dialog's
stylesheet.

```css
.spot-window { background: transparent; }

.spot-root {
  background: #1c1917;
  color: #fafaf9;
  border: 1px solid #44403c;
  border-radius: 12px;
  padding: 16px;
}
```

## Class tree

```
.spot-window
└── .spot-root
    ├── .spot-editing                    while its setup is in editing mode
    ├── .spot-title                      (or, when Back is offered:)
    ├── .spot-header                     .spot-back button + .spot-title
    ├── .spot-item                       one per [[items]]
    │   ├── .spot-label                  the item's label (not for toggle)
    │   ├── <the widget>                 see below
    │   └── .spot-item-error             if the item has an `error`
    ├── .spot-footer
    └── .spot-error                      shown when an exec fails
```

The widget inside an `.spot-item`, by `type`:

| `type` | Widget nodes |
|--------|--------------|
| `field` | `.spot-field` |
| `password` | `.spot-password` |
| `text` | `.spot-text-scroll` > `.spot-text` (+ `.spot-text-placeholder`) |
| `select` | `.spot-select` |
| `list`, `apps` | `.spot-search` + `.spot-list-scroll` > `.spot-list` > rows (`.spot-list-row` labels; a grouped list adds `.spot-group-header` / `.spot-group-row` to them) |
| `tiles` | `.spot-tiles` > `.spot-tile` > `.spot-tile-body` > `.spot-tile-icon` + `.spot-tile-label` |
| `toggle` | `.spot-toggle` |
| `scale` | `.spot-scale` |
| `stepper` | `.spot-stepper` > `.spot-stepper-down` + `.spot-stepper-value` + `.spot-stepper-up` |
| `switch` | `.spot-switch.spot-switch-<look>`: a box (label + `switch`), a toggle button, or a check button |
| `segmented` | `.spot-segmented.linked` > `.spot-segment` buttons |
| `button` | `.spot-button` |
| `separator` | `.spot-separator` |

## Class reference

| Class | Applies to |
|-------|-----------|
| `.spot-window` | Full-screen layer surface (keep transparent) |
| `.spot-windowed` | Added to `.spot-window` in a [normal window](toml.md#a-normal-window), which the dialog fills: `.spot-windowed .spot-root { border-radius: 0; }` |
| `.spot-root` | The dialog card |
| `.spot-title` | Heading from `title` |
| `.spot-header` | Row holding the Back button and the (centred) title; exists only when the caller offers [Back](toml.md#back). `.spot-title` keeps its class inside it |
| `.spot-back` | The Back button (`GtkButton`). It never takes keyboard focus. Style `:hover` and `:active` |
| `.spot-item` | Container of one item (label + widget + error) |
| `.spot-label` | An item's `label` |
| `.spot-field` | `field` entry (`GtkEntry`) |
| `.spot-password` | `password` entry (`GtkPasswordEntry`) |
| `.spot-select` | `select` dropdown (`GtkDropDown`) |
| `.spot-search` | `list` search entry |
| `.spot-list-scroll` | `list` scroller |
| `.spot-list` | `list` view (`GtkListView`) |
| `.spot-list-row` | A row's label inside the list (also the lines of an `apps` list) |
| `.spot-app` | One row of an `apps` list (with icons on): also carries `.spot-list-row`. Contains `.spot-app-icon` (the image; its size is `icon_size`) and `.spot-app-text` > `.spot-app-name` + `.spot-app-comment`; the comment label is hidden when the app has none or `show_comment = false` |
| `.spot-browser`, `.spot-browser-main`, `.spot-browser-fly`, `.spot-browser-category` | The [app browser](launcher.md#app-browser): the whole of it, the card of categories and that of applications (both `.spot-root` too), and one category's row |
| `.spot-group-header` | A group header of a grouped list (the `▸` / `▾` line with the count); also carries `.spot-list-row` |
| `.spot-group-row` | A row inside a group of a grouped list |
| `.spot-collapsible` | A [`collapsible`](toml.md#collapsible) container |
| `.spot-fold-header` | Its header button, and that of each block of grouped tiles; `.spot-open` while open |
| `.spot-fold-body`, `.spot-fold-scroll` | What a header opens; the scroller of grouped tiles in an overlay |
| `.spot-tiles` | `tiles` grid (`GtkFlowBox`) |
| `.spot-tile` | One tile (the flow-box child; carries `:selected`) |
| `.spot-picked` | Each tiles section's selected tile, kept even while the cursor is in another section, so every section shows its pending choice. Default: a light fill; the cursor outline is separate |
| `.spot-tile-pick` | A "●" marker inside every tile, visible only on the picked tile (so the pick shows even without CSS for `.spot-picked`) |
| `.spot-active` | The tile whose `value` equals the item's `current`; its body holds a `.spot-tile-badge` label |
| `.spot-cursor` | Added to the tile the keyboard cursor is on. The arrow keys move it across every tiles section without changing any section's pick; Enter picks the cursor tile and submits; a faint outline is the default, so override it in your CSS |
| `.spot-tile-body` | Box inside a tile holding icon and caption |
| `.spot-tile-icon` | A tile's `icon` |
| `.spot-tile-label` | A tile's `label` |
| `.spot-tile-picture`, `.spot-tile-lines` | The picture and the list in a [card](toml.md#cards) |
| `.spot-takes`, `.spot-drop` | On `.spot-tiles` while something is moved that its tiles [take](toml.md#moving-things-onto-tiles), and on the tile under the mouse |
| `.spot-moving` | The popover under the dialog that says what is being moved |
| `.spot-value-<value>` | The tile with that `value`; plus the tile's own `class` |
| `.spot-check`, `.spot-check-row`, `.spot-checked` | A tick box, its row, and the line listing what is ticked (`check`) |
| `.spot-tile-state` | "On" / "Off" on a tile that switches; the tile has `.spot-on`, `.spot-unknown`, `.spot-busy` |
| `.spot-meter-row`, `.spot-meter`, `.spot-meter-text` | A `meter`: its box, bar (`trough` and `progress` inside) and text |
| `.spot-meter-warn`, `.spot-meter-crit` | Added to `.spot-meter-row` while the number is past `warn_*` or `crit_*`; never both. The bar is amber or red unless your stylesheet says otherwise (`.spot-meter-crit .spot-meter progress`) |
| `.spot-graph-row`, `.spot-graph`, `.spot-graph-text` | A `graph`: its box, the area it is drawn in and the text |
| `.spot-graph-line`, `.spot-graph-fill` | The line and the space under it, each drawn in its `color`. The fill has `opacity: 0.2`; `0` leaves only the line |
| `.spot-graph-warn`, `.spot-graph-crit` | Added to `.spot-graph-row`, as for a `meter`: the line and fill are amber or red |
| `.spot-row`, `.spot-column`, `.spot-grid` | A container; the `grid` node inside holds its items |
| `.spot-tabs`, `.spot-tab-bar`, `.spot-tab`, `.spot-tab-page` | `tabs`: the container, the bar of tabs, each tab (a `button`, `.spot-active` on the one shown) and each page |
| `.spot-split`, `.spot-split-part` | `split`: the container and each of its two parts; the `paned` node between them holds the divider (`separator`) |
| `.spot-info-row`, `.spot-info-label`, `.spot-info-value` | An `info` row and its two texts; `.spot-unknown` while the value cannot be read, `.spot-copied` for a moment after it was copied. With `copy` the row is a `button` |
| `.spot-text-scroll` | `text` scroller |
| `.spot-text` | `text` view (`GtkTextView`) |
| `.spot-text-placeholder` | `text` placeholder label |
| `.spot-toggle` | `toggle` check button |
| `.spot-scale` | `scale` slider |
| `.spot-stepper`, `.spot-stepper-value`, `.spot-stepper-down`, `.spot-stepper-up` | `stepper`: the row, its number (an entry; `.spot-invalid` on a wrong one, `.spot-busy` while applied) and its − and + buttons |
| `.spot-switch` | A `switch` item (the sliding part is GTK's `switch` node with a `slider` inside; `switch:checked` when on); also `.spot-switch-switch`, `-button` or `-checkbox` for its `look` |
| `.spot-segmented`, `.spot-segment` | A `segmented` control and each of its buttons |
| `.spot-button` | A `button` item |
| `.spot-separator` | A `separator` line |
| `.spot-switch-row` | A row of a list with `switches`; its switch is `.spot-row-switch` |
| `.spot-control` | Every focusable switch, segment and button: style `:focus-visible` to see where the keyboard is |
| `.spot-on` | A switch, segment or switch row that is on |
| `.spot-busy` | A control, tile or row whose command is running (dimmed unless your CSS says otherwise) |
| `.spot-actions-popup` | The menu of [actions](toml.md#actions): style its `> contents` and `> arrow` |
| `.spot-action`, `.spot-action-key` | One action and its shortcut; the chosen one has `.spot-cursor` |
| `.spot-action-question` | The question of `confirm` |
| `.spot-image`, `.spot-image-note` | An `image` item and why its picture is not shown |
| `.spot-preview`, `.spot-preview-text`, `.spot-preview-row` | The preview beside a list |
| `.spot-heading` | A section heading of a menu, or of an application list ordered for a target |
| `.spot-app-default`, `.spot-app-recent` | The row of the target's default application, and of one that can open it |
| `.spot-menu-row`, `.spot-menu-switch` | A menu row, and the switch of one that has it (the row also has `.spot-on`, `.spot-unknown`, `.spot-busy`) |
| `.spot-menu-value` | The value after a menu row's label (`value_run`, `value_from`), `.spot-unknown` while it shows `…`; on a grid page also `.spot-tile-state` |
| `.spot-invalid` | Added to an item's input when `required` / `pattern` fails |
| `.spot-item-error` | An item's `error` message |
| `.spot-error` | Failed `exec` message (`on_error = "show"`) |
| `.spot-footer` | Footer text |
| `.spot-editing` | That the config's setup is in editing mode, and until when ([editing mode](toml.md#editing-mode)). Its look is spot's own: no stylesheet changes or hides it |

## States and inner nodes

GTK pseudo-classes work on these nodes:

| Selector | When |
|----------|------|
| `.spot-field:focus`, `.spot-password:focus`, `.spot-search:focus-within` | Entry has keyboard focus |
| `.spot-tile:hover`, `.spot-tile:selected` | Pointer over a tile / the selected tile |
| `.spot-tile:selected .spot-tile-label` | A tile's caption while selected |
| `.spot-list row:hover`, `.spot-list row:selected` | List rows (`row` is GTK's own node) |
| `.spot-list row:selected .spot-list-row` | The label of the selected row |
| `.spot-back:hover`, `.spot-back:active` | Pointer over / pressing the Back button |

Widgets with inner nodes need the GTK element names:

```css
/* scale */
.spot-scale trough    { background: #0c0a09; border-radius: 6px; min-height: 6px; }
.spot-scale highlight { background: #7aa2f7; border-radius: 6px; }
.spot-scale slider    { background: #fafaf9; border-radius: 50%; min-width: 16px; min-height: 16px; }

/* text view: style the inner `text` node for padding and colour */
.spot-text, .spot-text text { background: transparent; color: #fafaf9; padding: 6px 10px; }

/* toggle: the box itself is `check` */
.spot-toggle check { border-radius: 4px; }
```

The GTK inspector shows the real node tree of a running dialog:
`GTK_DEBUG=interactive spot config.toml`.

## Validation and errors

When a submit fails `required` / `pattern`, spot adds `.spot-invalid` to the
item's input and shows its `error` as `.spot-item-error`. Both clear when the
item is edited. Where `.spot-invalid` lands, by type:

| `type` | Node that gets `.spot-invalid` |
|--------|--------------------------------|
| `field`, `password` | the entry |
| `select` | the dropdown |
| `list` | the search entry (`.spot-search`) |
| `text` | the `.spot-text` view |

```css
.spot-invalid    { border-color: #f7768e; }
.spot-item-error { font-size: 9pt; color: #f7768e; margin-left: 2px; }
.spot-error      { font-size: 9pt; color: #f7768e; margin-top: 6px; }  /* failed exec */
```

## Opacity and transitions

The fade from the [`[opacity]`](toml.md#opacity) table is applied by spot to
`.spot-root` at a higher priority than your stylesheet. **Don't set `opacity` or
`transition: opacity` on `.spot-root`**: it will be ignored. Use `[opacity]` in
the TOML instead. Transitions on other nodes (hover colours, for example) are
yours to set:

```css
.spot-tile { transition: background 120ms ease; }
```

For a translucent *background* rather than a faded dialog, use an alpha colour:

```css
.spot-root { background: rgba(28, 25, 23, 0.85); }
```

## Starter stylesheet

A minimal theme that covers every widget. Save it next to your config and set
`style` to it.

```css
* { font-family: "Inter", sans-serif; }

.spot-window { background: transparent; }

.spot-root {
  background: #1c1917;
  color: #fafaf9;
  border: 1px solid #44403c;
  border-radius: 12px;
  padding: 16px;
}

.spot-title  { font-size: 13pt; font-weight: bold; margin-bottom: 8px; }
.spot-label  { font-size: 10pt; color: #a8a29e; }
.spot-footer { font-size: 9pt;  color: #78716c; margin-top: 6px; }

/* inputs */
.spot-field, .spot-password, .spot-search {
  background: #0c0a09;
  border: 1px solid #44403c;
  border-radius: 8px;
  padding: 8px 12px;
  caret-color: #7aa2f7;
}
.spot-field:focus, .spot-password:focus, .spot-search:focus-within {
  border-color: #7aa2f7;
}

/* lists */
.spot-list-scroll, .spot-list { background: transparent; }
.spot-list row:selected { background: #44403c; }
.spot-list-row { padding: 8px 12px; }

/* tiles */
.spot-tile {
  background: #0c0a09;
  border: 1px solid #44403c;
  border-radius: 10px;
  margin: 4px;
  min-width: 96px;
  min-height: 96px;
}
.spot-tile:selected { background: rgba(122, 162, 247, 0.16); border-color: #7aa2f7; }
.spot-tile-icon     { font-size: 24pt; }

/* back button (shown when the caller offers Back) */
.spot-header { margin-bottom: 10px; }
.spot-header .spot-title { margin: 0; }
.spot-back {
  background: rgba(245, 245, 244, 0.07);
  background-image: none;
  color: #e7e5e4;
  border: 1px solid rgba(245, 245, 244, 0.18);
  border-radius: 8px;
  box-shadow: none;
  padding: 4px 12px;
  min-height: 0;
}
.spot-back:hover  { background: rgba(122, 162, 247, 0.16); border-color: #7aa2f7; }
.spot-back:active { background: rgba(122, 162, 247, 0.26); }

/* validation */
.spot-invalid, .spot-item-error, .spot-error { color: #f7768e; border-color: #f7768e; }
```

## Tips

- **Fonts and icons.** Set the font once with `* { font-family: ... }`. Tile
  icons are plain text, so use a Nerd Font family if you use glyphs.
- **Sizing.** `width` / `height` in the TOML size the dialog; CSS `min-width`
  and `min-height` size individual nodes (tiles, for instance).
- **Spacing between items** comes from GTK defaults; add `margin` on
  `.spot-item` to loosen or tighten it.
- **Debugging.** If a rule does nothing, check the node name in the GTK
  inspector. Inner nodes (`trough`, `slider`, `check`, `text`, `row`) are
  selected by element name, not by a `.spot-*` class.
- **One stylesheet, many configs.** Several configs can share one `style` file.
