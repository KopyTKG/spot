# spot documentation

| Page | What's in it |
|------|--------------|
| [`toml.md`](toml.md) | **Reference** for every TOML setting: window and placement, `[opacity]`, `[back]`, each widget type, collapsible sections, `apps`, `[apps]`, `[[sources]]`, validation, `[submit]`, environment overrides |
| [`themes.md`](themes.md) | Themes: switching, writing your own, and having the rest of the desktop follow |
| [`launcher.md`](launcher.md) | **Guide** to building a launcher, a run bar or any search-and-run picker: apps, sources, recipes, keybinds, placement, styling, troubleshooting |
| [`os-integration.md`](os-integration.md) | **Guide** to tying spot to the system: the shape of a script, patterns (lists, tiles, tables, folding groups, askpass), compositor keybinds, Back, testing without a screen |
| [`css.md`](css.md) | **Styling**: the class tree, every `.spot-*` class, states, per-widget notes, a starter stylesheet |
| [`daemon.md`](daemon.md) | **The daemon**: on demand, systemd user service, autostart, `daemon.toml`, control flags, troubleshooting |
| [`modding.md`](modding.md) | **Draft, not built:** the proposed daemon mod API for 0.9 |
| [`roadmap.md`](roadmap.md) | Where spot is going, and what it is not |

Also in the repository:

- [`../CHANGELOG.md`](../CHANGELOG.md): what changed in each release
- [`../examples/`](../examples/): runnable configs, indexed by what they show ([`README`](../examples/README.md)); [`config-reference.toml`](../examples/config-reference.toml) lists **every key** in one file, [`theme.css`](../examples/theme.css) is a complete theme, [`sources/`](../examples/sources/) are the launcher's source scripts
- [`../packaging/systemd/spot.service`](../packaging/systemd/spot.service): the systemd user unit
