# Editor support

spot ships a [JSON Schema](https://json-schema.org) for each of its files. With it an editor
completes keys and values, explains them on hover, and underlines a misspelled key or a wrong
kind of value before the dialog is ever opened.

| File | Schema in `/usr/share/spot/schema/` |
|---|---|
| A dialog or a menu | `dialog.json` |
| A file a menu includes, with more pages | `menu-pages.json` |
| A file a dialog includes, with items | `items.json` |
| `daemon.toml` | `daemon.json` |
| `mods.toml` | `mods.json` |
| A mod's `mod.toml` | `mod.json` |

You need a TOML language server that reads schemas, such as [taplo](https://taplo.tamasfe.dev):
`taplo lsp stdio` in Neovim (`vim.lsp.enable("taplo")` with nvim-lspconfig), or the
*Even Better TOML* extension in VS Code.

## One file

A comment on the first line names its schema:

```toml
#:schema file:///usr/share/spot/schema/dialog.json
title = "Hello"
```

## A whole folder

A `.taplo.toml` in the folder holding your configs (`~/.config/spot`, or your dotfiles):

```toml
[[rule]]
include = ["**/*.toml"]
exclude = ["**/daemon.toml", "**/mods.toml"]

[rule.schema]
path = "file:///usr/share/spot/schema/dialog.json"
```

A schema says which keys exist and what kind of value each takes. Rules that join several keys
(such as "`check` not with `multi`") are checked by spot when it reads the file.
