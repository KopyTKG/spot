# Hyprland actions

spot's built-in Hyprland actions ([#36](https://github.com/KopyTKG/spot/issues/36),
[#62](https://github.com/KopyTKG/spot/issues/62)); the design is
[framework.md, "Hyprland actions (decided)"](framework.md#hyprland-actions-decided). A menu entry names
one (`action = { do = "hyprland.look.gaps", toggle = [[5, 10], [0, 0]] }`); a mod asks for one over
its channel and needs the entry of `[permissions.hyprland]` in the Grant column:

```toml
[permissions.hyprland]
read  = "show the monitors in the bar"
look  = "toggle gaps"
```

Code: `internal/action/hyprland`. Built for Hyprland 0.57 with a Lua config.

## The actions

**set or toggle**: give exactly one. `set` is the value; `toggle` is a list of 2 to 8 values, and the
action reads what is in effect and moves to the one after it (the first when none is).
**state**: `on`, `off` or `toggle` (the other of what is read now). A *name* (window, monitor,
device, keyboard, mode, mirror) must be one `hyprland.read.*` returns now, made of plain characters
(letters, digits, `_ . - @ :`; a window is `0x` and hex). Anything else, and any parameter not in the
table, is refused before anything is sent.

| Action | Grant | Parameters | Returns |
|---|---|---|---|
| `hyprland.read.monitors` | read | | list of monitors: `name`, `mode`, `modes`, `scale`, `transform`, `position` [x, y], `enabled`, `dpms`, `focused`, `vrr`, `mirror` |
| `hyprland.read.window` | read | | the active window: `address`, `class`, `title`, `floating`, `pinned`; nothing when there is none. **The title is private** (what you are reading): said at approval |
| `hyprland.read.workspaces` | read | | list: `id`, `name`, `monitor`, `layout`, `active` |
| `hyprland.read.devices` | read | | `keyboards` (`name`, `layouts`, `index`, `keymap`, `main`), `touchpads` (`name`, `enabled` as far as spot knows) |
| `hyprland.read.look` | read | | `gaps` [in, out], `opacity` [active, inactive] |
| `hyprland.window.float` | window | `window`?, `state` | `on`/`off` |
| `hyprland.window.pin` | window | `window`?, `state` | `on`/`off` |
| `hyprland.window.size` | window | `window`?, `width`, `height`: 1–16384, at most the monitor's size | |
| `hyprland.window.move` | window | `window`?, `x`, `y`: 0–16384 from the monitor's top left corner, inside the monitor | |
| `hyprland.window.close` | window | `window`? | |
| `hyprland.monitor.scale` | monitor | `monitor`?, `set` or `toggle`: 0.5–4 | the scale |
| `hyprland.monitor.dpms` | monitor | `monitor`?, `state` | `on`/`off` |
| `hyprland.monitor.set` | monitor | `monitor`?, and any of: `mode` (one of its `modes`, or `preferred`), `position` [x, y] −16384–16384, `scale` 0.5–4, `transform` 0–7, `vrr` 0–2, `mirror` (another monitor that is on), `disabled` (`true` alone; never the last monitor on). Mode, position, scale, transform and mirror not given stay as read. `vrr` is sent only when given (Hyprland reports whether it is on, not its mode 0–2). Hyprland takes the request as the monitor's whole rule: what spot does not send, such as bit depth or an HDR colour mode set in your config, may fall back to its default until the config is reloaded (not checked on 0.57) | |
| `hyprland.look.gaps` | look | `set` or `toggle`: [in 0–50, out 0–100] | the gaps |
| `hyprland.look.opacity` | look | `set` or `toggle`: [active, inactive], 0.1–1 | the opacity |
| `hyprland.look.layout` | look | `set` or `toggle`: `dwindle`, `master`, `scrolling`, `monocle`; the active workspace (not a special one) | the layout |
| `hyprland.look.nightlight` | look | `set` or `toggle`: 1000–20000 K, or `0` for off. hyprsunset must be running (a `process` action can start it) | the temperature |
| `hyprland.input.touchpad` | input | `device`? (a touchpad; the first if not given), `state` | `on`/`off` |
| `hyprland.input.layout` | input | `keyboard`? (all if not given), and `step` (`next`, `prev`) or `index` (below the number of layouts) | |
| `hyprland.reload` | look | | |

`window`? is the active window when not given; `monitor`? the focused monitor.

`hyprland.reload` is granted by `look`: it puts back what your own config says (and so undoes what
`look`, `monitor` and `input` changed), and takes no value at all.

## What is sent

To `$XDG_RUNTIME_DIR/hypr/$HYPRLAND_INSTANCE_SIGNATURE/.socket.sock`, the socket `hyprctl` uses (a
socket of your own, else nothing is sent); hyprsunset's is `.hyprsunset.sock` beside it. spot runs no
`hyprctl`. One request per connection, as `hyprctl` writes it (`j/` asks for JSON, `/` for none):

| Action | Request (Hyprland 0.57.2) |
|---|---|
| reads | `j/monitors all`, `j/activewindow`, `j/clients` (to find a window by address), `j/workspaces`, `j/activeworkspace`, `j/devices`, `j/getoption general:gaps_in` (and `gaps_out`, `decoration:active_opacity`, `decoration:inactive_opacity`) |
| float, pin | `/dispatch hl.dsp.window.float({ window = "address:0x…", action = "enable" })` (`"disable"`; nothing when it already is) |
| size | `/dispatch hl.dsp.window.resize({ window = "address:0x…", x = W, y = H })` |
| move | `/dispatch hl.dsp.window.move({ window = "address:0x…", x = X, y = Y })`, X and Y in layout coordinates (the monitor's position added) |
| close | `/dispatch hl.dsp.window.close({ window = "address:0x…" })` |
| dpms | `/dispatch hl.dsp.dpms({ monitor = "eDP-1", action = "disable" })` |
| scale, set | `/eval hl.monitor({ output = "eDP-1", mode = "2560x1600@60.00", position = "0x0", scale = 1.25, transform = 0[, vrr = 1][, mirror = "DP-1"] })`; `/eval hl.monitor({ output = "DP-1", disabled = true })` |
| gaps | `/eval hl.config({ general = { gaps_in = 5, gaps_out = 10 } })` |
| opacity | `/eval hl.config({ decoration = { active_opacity = 1, inactive_opacity = 0.85 } })` |
| layout | `/eval hl.workspace_rule({ workspace = "1", layout = "scrolling" })` |
| touchpad | `/eval hl.device({ name = "…-touchpad", enabled = false })` |
| keyboard layout | `/switchxkblayout all next` (`prev`, an index, or one keyboard's name for `all`) |
| nightlight | to hyprsunset: `temperature 4000`, `identity` (off); a toggle first reads `identity get` and `temperature` |
| reload | `/reload` |

With a Lua config, Hyprland 0.57 has no request but `eval` for gaps, opacity, a workspace's layout,
a monitor or a device (`keyword` does not work with a Lua config), and `dispatch` takes a Lua
expression. So spot sends `eval` and `dispatch`, but only its own templates above: each hole is a
number spot wrote, a word from a fixed list, or a name Hyprland just said and that has no character
that could end a Lua string. A last check before the socket refuses any request that does not start
like one of these, or that has a `;`, `\`, `` ` ``, `[`, `]`, a newline or anything but plain ASCII.

Hyprland has no getter for a device's `enabled`: a touchpad toggle moves from what spot last did
(since the daemon started), and a fresh session starts with it on.
