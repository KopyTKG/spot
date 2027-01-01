# Modding: daemon mods

> **Experimental, in 0.9.** This is the design the mods were built from and its reference: names and
> behaviour may still change until menu trees (0.10) have used them. What is not built is listed in the
> [roadmap](roadmap.md#where-09-stands). To try one, start with the [examples](../examples/mods/).
> The [questions at the end](#open-questions) are still welcome.

A **daemon mod** is a Lua program the spot daemon looks after. It loads and parses data once, keeps
it, and hands it to anything that asks: dialogs, a bar, scripts. It replaces the shell script that
is run again for every consumer.

Mods do **not** run inside the daemon. Each provider runs in its own **mod host** process, so a mod
that hangs or eats memory can be killed without taking your launcher and menus with it.

```
 ss, ufw,    ┌─ mod host ───────┐              ┌─ spot daemon ─┐
 files  ────►│ mod "sockets"    │◄─ messages ─►│               │──► dialogs  (from = "sockets.table")
             └──────────────────┘              │  keeps what   │──► bars     (spot watch sockets.count)
             ┌─ mod host ───────┐              │  mods publish │──► scripts  (spot get / spot call)
             │ mod "idle"       │◄─ messages ─►│               │◄── requests (spot call idle.set false)
             └──────────────────┘              └───────────────┘
```

**UI mods** (behaviour inside one dialog) are a separate layer. They come later, with no release set,
and are not covered here. The work is tracked in the [milestone](https://github.com/KopyTKG/spot/milestone/1).

## Types of mod

| Type | Does | May | Runs |
|------|------|-----|------|
| `parser` | turns text into data | compute only: no commands, files, timers or publishing | in a locked Lua state of its own, inside the mod host that uses it |
| `provider` | gets data (usually with a parser), publishes it, answers requests | what its [permissions](#permissions) grant: reading and writing files, running commands | in its own mod host, as long as the daemon runs |

A mod says what it is in `mod.toml` next to its `init.lua`, so spot knows what it may do before
running any of it. Without the file a mod is a provider; a parser must have one, with
[its contract](#the-parser-contract).

Splitting them means the parsing of `ss`, `ufw status` or `~/.ssh/config` is written once, shared
by every tool that needs it, and testable without running anything.

## A complete example

A parser, `~/.config/spot/mods/ss/`. Its `mod.toml` says what goes in and what comes out:

```toml
type        = "parser"
api         = 1                          # the version of this contract
version     = "1.0.0"
description = "Sockets from ss"
input       = "output of `ss -H -tuna`"

[returns]                                # the fields of each record
label   = "string"
key     = "string"
comment = "string?"
```

Its `init.lua` returns exactly one function:

```lua
return function(input, options)
  local rows = {}
  for line in input:gmatch("[^\n]+") do
    -- netid, state, two queue sizes (numbers), local and peer address
    local proto, state, addr, peer = line:match("^(%a[%w_]*)%s+([%u%-%d]+)%s+%d+%s+%d+%s+(%S+)%s+(%S+)")
    if proto then
      rows[#rows + 1] = { label = ("%-4s %-9s %s  %s"):format(proto, state, addr, peer), key = addr }
    end
  end
  -- Text that is not ss output must not look like "no sockets".
  if #rows == 0 and input:match("%S") then error("this is not output of ss -H -tuna") end
  return rows
end
```

A provider that uses it, `~/.config/spot/mods/sockets/init.lua`:

```lua
local parse = spot.use("ss")

local function sockets()
  local r = spot.run({ "ss", "-H", "-tuna" })
  if r.status ~= 0 then error(r.stderr) end
  return parse(r.stdout)
end

spot.value("table", { ttl = 2000 }, sockets)

spot.value("count", { every = 5000 }, function()
  local rows = sockets()
  return { text = tostring(#rows), tooltip = #rows .. " sockets" }
end)
```

It says what it needs in its `mod.toml`:

```toml
uses = ["ss"]

[permissions.run]
ss = "list the open sockets"

[permissions.netlink]
diag = "ss asks the kernel for the sockets"
```

Enable the provider in `~/.config/spot/mods.toml`, and approve what it asks for. The parser it uses
comes with it:

```toml
mods = ["sockets"]
```

```sh
spot mods allow ss          # a parser: no permissions, confirm after reading
spot mods allow sockets
```

Use it:

```toml
# sockets.toml
[[items]]
type  = "list"
id    = "socket"
from  = "sockets.table"
match = "smart"
```

```jsonc
// waybar
"custom/sockets": { "exec": "spot watch --waybar sockets.count", "return-type": "json" }
```

## Parsers

A parser written by one person has to work for anyone who downloads it, so every parser has the same
shape and cannot do anything but parse.

### The parser contract

**One function.** `init.lua` returns it and nothing else. A parser is that one file; what it shares
with others it gets from another parser through `spot.use`, declared in `uses`:

```lua
return function(input, options) ... return output end
```

| | |
|---|---|
| `input` | a string: the text to parse |
| `options` | a table of plain data, empty when none are given |
| `output` | a **list of records**, whose fields are declared in `[returns]` |
| Failure | `error("what was wrong")`, the same for every parser |

**Always a list of records.** A record is a table with named fields. There is no other kind of
output, so every parser is used the same way: loop over what it returns.

| Case | The parser returns |
|------|--------------------|
| Many things (sockets, firewall rules) | one record each |
| One thing (a battery level) | a list of one: `{ { percent = 87 } }` |
| Nothing found | an empty list: `{}` |
| The input could not be parsed | `error()`, so that it never looks like "nothing found" |

A table that is not a list, a list holding anything but records, or a bare string or number is an
error. A fixed outer type also settles what Lua leaves open: an empty result is an empty list, never
an empty map.

**Plain data.** Field values are strings, numbers, booleans and tables of those. Functions, threads
and tables that contain themselves or nest more than 32 deep are refused.

**Declared fields.** `mod.toml` of a parser must have `api`, `version`, `description`, `input` and
`[returns]`. Each line of `[returns]` is a field of a record and its type: `"string"`, `"number"`,
`"boolean"`, `"list"` or `"map"`, with `?` when it may be missing.

Only what is declared is checked, as deep as the author chooses to promise: undeclared fields, and
whatever is inside a `list` or `map`, pass through. A record that does not match is an error, so a
user of the parser can rely on the declaration without reading the code. A change that breaks it
needs a new major `version`.

### Calling it

Every parser is called the same way, by the name of its folder:

```lua
local parse = spot.use("ss")                 -- in a mod
local rows  = parse(text, { listening = true })
```

```sh
ss -H -tuna | spot parse ss                  # in a shell, prints a JSON array
```

```toml
# in a dialog: run a command, show what the parser makes of it
[[items]]
type  = "list"
id    = "socket"
run   = "ss -H -tuna"
parse = "ss"                                  # its records need a label
```

So a tool can start as a command and a parser, and become a provider only when it needs to keep
data, refresh it or answer requests. A parser named by a dialog or `spot parse` must be approved like
any mod (S13), and runs in a mod host started for that one call.

### Locked down

- **Its own Lua state.** Text and options are copied in and plain data is copied out. No function,
  table or `spot` is ever shared with the mod that calls it. This is the barrier: loaded into the
  caller's state instead, a test parser wrote a file through the caller's `spot.write`, and even
  with its own table of globals it replaced the caller's `string.format`.
- **An allow-list of globals**, below. What is not on it is not there.
- **No way out:** no commands, files, network, environment, timers or publishing.
- **A fresh state for every call**, nested `spot.use` calls included, so nothing is kept between
  calls and no parser can change another. A chain of `uses` may not be circular or deeper than 8.
- **Same input, same output:** no clock, no `math.random`, and `tostring` of a table or function shows
  no address. The order of `pairs` over a map is not defined; a parser must not rely on it.
- **Copying is raw.** Output and error objects are read without metamethods, so no parser code runs
  while they are checked.
- `spot.use` validates a name before it becomes a path.
- Its `spot` has only `spot.use` (other parsers, each in a state of its own), `spot.json` and
  `spot.log`.

### Checked on every call

Spot checks a parser's output as it is copied to the caller, always, so that no provider or dialog
sees data of the wrong shape: one function, a list, every item a record, every required field present
with its declared type, plain data, within the limits. One bad record fails the whole call and the
error says where:

```
parser ss: record 17, field "key": expected string, got nil
```

Dropping bad records silently would look like "there are fewer sockets".

### Checking while writing

```sh
spot mods check ss                          # the contract and the saved samples
ss -H -tuna | spot mods check ss -          # the same rules on live input
```

| Check | |
|-------|---|
| `init.lua` and `mod.toml` follow the contract | |
| Each `example/<name>.input` gives its `example/<name>.json` | several cases, not only the usual one |
| Empty input and junk input give `{}` or `error()` | never a crash or a wrong shape |
| The same input twice gives the same output | |
| Time and memory used, against the limits | a slow pattern shows up here, not in a menu |
| Fields returned but not declared; optional fields never seen | warnings: the declaration may be out of date |

It exits non-zero on failure, so a repository of shared parsers can run it in CI. It cannot say that
the parsing is **correct** for input it has no sample of: a parser can match the shape and still read
the wrong column.

## Files and enabling

| | |
|---|---|
| A mod | a folder `<name>/` with `init.lua` and `mod.toml` (optional for a provider). A provider can load other files of its folder with `spot.require` |
| Where | `~/.config/spot/mods/`, or `mods_dir` in `~/.config/spot/mods.toml`. `~` is the home of your account in the system's user database, not `$HOME` or `$XDG_CONFIG_HOME`: a daemon started on demand inherits the environment of whoever called it, which must not point it at other mods |
| Name | `[a-z][a-z0-9_-]*`; it prefixes everything the mod publishes |
| Enabled | a provider: listed in `mods` in `mods.toml` **and** approved with `spot mods allow`. A parser: approved, and used by something. Otherwise it never runs |
| Settings | the `[mod.<name>]` table of `mods.toml`, visible to the mod as `spot.config` |

## The API

This is what a **provider** gets. (A parser gets far less: see [locked down](#locked-down).)

A provider reaches your system only through one global, `spot`, and only as far as its
[permissions](#permissions) go. Lua's own `io` and `os` are not loaded:
`spot` offers what they would, in one way, with a time limit on every command and its normal memory
limit restored. Lua libraries that expect `io` or `os` therefore do not work. They may be added
later, which would break no mod; taking them away later would.

### The Lua environment

Lua 5.1. Parsers and providers start from the same **allow-list**; everything else is removed before
any mod code runs:

`assert` `error` `getmetatable` `ipairs` `next` `pairs` `pcall` `rawequal` `rawget` `rawset`
`select` `setmetatable` `tonumber` `tostring` `type` `unpack` `xpcall`, and the libraries `string`,
`table`, `math`, `coroutine`.

- A provider adds its `spot` to this. A parser adds a very small one and loses `math.random` and
  `math.randomseed`.
- `io`, `os`, `package` and `debug` are not loaded.
- The Lua library's base functions include some that read files, `dofile` and `loadfile`, even with
  `io` left out. An allow-list keeps them out, and also whatever a later version of the library adds.
- `spot` is not a table but a userdata with read-only access: assigning to it fails, `rawset` cannot
  touch it, and its metatable is hidden. (A table guarded by a metatable is still open to `rawset`.)
- The Lua state is created with no libraries opened (not opened and then removed), a bounded call
  stack and registry, and metatables of what spot hands out cannot be reached.
- Code is loaded only by spot, and only from the mods folder: `spot.use` (parsers) and
  `spot.require` (a provider's own files).

### Publishing

| Call | Meaning |
|------|---------|
| `spot.value(name, options, fn)` | A value computed by `fn` **when somebody wants it**. `ttl` (ms): reuse the result that long. `every` (ms): recompute on this interval, but only while somebody is watching |
| `spot.publish(name, data)` | Set a value now, for mods that learn of changes themselves |
| `spot.refresh(name)` | Recompute a `value` now and tell watchers |

A value is a string, a number, a boolean, a table, or a list of rows. A **row** is
`{ label, key, state, comment, icon, cells }`; only `label` is required, or `cells` instead. `state` (a boolean) makes it a
switch row; `icon` is a name from the icon theme, and anything else, such as a path, is ignored.
`cells` (at most 32 texts or numbers) are the row's columns in a list with [`headers`](toml.md#tables), or the list in a [card](toml.md#cards); a tab
in one is shown as a space, so a cell never spills into the next. A value holds at most 10,000 rows (see [what was tested](#what-was-tested)).

Nothing is computed for a value nobody has asked for.

### Requests

```lua
spot.on("set", function(args)           -- spot call idle.set false
  local on = args[1] == "true"
  spot.run({ "systemctl", "--user", on and "start" or "stop", "hypridle" })
  spot.refresh("enabled")
  return on                             -- printed by spot call
end)
```

Arguments arrive as a list of strings. A Lua error becomes a failed call: non-zero exit status, the
message on stderr, and in a dialog the control goes back to what it showed.

A request can also give the rows of a menu page that asks for it (`ask = "mod.versions"`,
[toml.md](toml.md#pages-fed-by-mods)): it returns a list of rows, as a value does, and gets the row
picked on the page before as `args[1]` (`""` when there was none) and, on a live page, what is typed
as `args[2]`. Unlike a value it is asked again for each pick and each query, so rows can depend on
them:

```lua
spot.on("versions", function(args)       -- [page.versions] ask = "mise.versions"
  local tool = args[1]
  local r = spot.run({ "mise", "ls-remote", "--", tool })
  local rows = {}
  for v in r.stdout:gmatch("[^\n]+") do
    rows[#rows + 1] = { label = v, key = tool .. "@" .. v }   -- what a later call needs
  end
  return rows
end)
```

The Hyprland actions a mod can ask the daemon for, and their parameters, are in
[hyprland-actions.md](hyprland-actions.md).

### Helpers

| Call | Returns / does |
|------|----------------|
| `spot.run(argv, options)` | `{ status, stdout, stderr }`. `argv` is a list; **there is no shell**. Options: `timeout` (ms, default 5000), `stdin`, `env` (only what `setenv` lists), `dir` (inside `read`) |
| `spot.pipe(argv1, argv2, …, options)` | The same for a [pipeline](#pipelines): each list is one command, connected without a shell |
| `spot.read(path)`, `spot.write(path, text)` | Whole files; `nil, message` on failure |
| `spot.lines(path)` | Iterate over a file line by line |
| `spot.list(path)` | The names in a folder |
| `spot.exists(path)` | `"file"`, `"dir"` or `nil` |
| `spot.size(path)` | What a folder of [`size`](#permissions) takes on disk, as `du` counts it: `{ bytes, entries, unreadable, left }`. `entries` are its direct entries, the biggest first (at most 10000; `left` is how many smaller ones were left out), each `{ name, bytes, dir }`. A file with several names is counted once, a link as itself, a filesystem mounted inside not at all; `unreadable` is how many folders it could not look into. Never reads a file. `nil, message` on failure |
| `spot.remove(path)` | Removes a file, a link (not what it leads to) or a folder with everything in it, inside a folder of `write`; `true`, or `false` when nothing was there. Never a granted folder itself, nor one that holds one (refused); never across a mount, of another filesystem or a bind mount of the same one (an error, after what was removed before it was met). At most 1000000 entries within the call's time: what took longer is partly removed, and an error. `nil, message` on failure |
| `spot.every(ms, fn)`, `spot.after(ms, fn)` | Timers |
| `spot.json.encode(v)`, `spot.json.decode(s)` | JSON. A `null` is left out, in a list too, so that lists never have holes |
| `spot.env(name)`, `spot.time()` | An environment variable; seconds since 1970 |
| `spot.use(name)`, `spot.require(file)` | A parser's function; another file of this mod |
| `spot.log(message)` | To the daemon log, with the mod's name |
| `spot.act(name, args)` | Asks the daemon for a [built-in action](#built-in-actions); its result, or a Lua error with the refusal |
| `spot.watch_file(path, fn)` | `fn` when the file changes (**later**, not in the first version) |

Mods run in the **daemon's** environment, not that of whoever asks. `spot.env` reads only variables
the mod has permission for, and programs it starts get a small environment of their own
([S11](#the-security-contract)), not the daemon's.

### Built-in actions

Some things a mod cannot do from its sandbox, and should not do with a program: toggle Hyprland's
gaps, start a user unit, send a notification. It asks **the daemon**, which checks the request against
the mod's approval and does it ([F1 to F9](framework.md#security-rules)).

```lua
spot.on("gaps", function()
  spot.act("hyprland.look.gaps", { toggle = { { 5, 10 }, { 0, 0 } } })
end)
spot.value("windows", function()
  return spot.act("hyprland.read.monitors")  -- a read action returns what it read
end)
```

- `name` is the action's full name; `args` a table of named values, or nothing. Numbers, `true` and
  `false`, strings, and lists (a table with the keys 1 to n) of them; nothing else. A function, a
  table that contains itself, nesting deeper than 8 or more than 64 KB is refused before anything is
  asked.
- **Every value is typed and bounded by the action**: a whole number in a range, one of a list, a
  plain name, one line of text. An argument the action does not name is refused.
- The result comes back as Lua values (tables for what was read), `nil` for an action that returns
  nothing. A refusal, or an action that failed, is **a Lua error**: catch it with `pcall` to go on.
- **Only what the mod's approval lists**, read by the daemon at each request, from the approval
  record: nothing the mod or its host says counts. A **parser can do no action**.
- At most 64 actions while answering one call, value or timer; each is answered within the time of
  that call, a little before its end, so that a slow action is an error the mod can catch, not a
  function stopped. A program an action runs is killed with everything it started when the action's
  time is up; a Hyprland action takes at most 2 seconds (`hyprland: not answering`).
- What can be known of the values alone is checked as the mod asks, and as a config that names the
  action opens, with the same words: `set` or `toggle` (one of them), each value of a list against
  its own range, a unit that is no `.service` for `service.start`, a port outside 1–65535.
- **Every action asked for is in the mod's audit log** (`spot mods audit <name>`): done, failed or refused,
  by its name, with its target and numbers. Never the text it carried, nor what it read: what you
  copy, a window's title.

The permissions tables, each entry with its reason like any permission:

| Table | An entry is | Actions |
|-------|-------------|---------|
| `hyprland` | what is granted: `read`, `window`, `monitor`, `look`, `input` | see below |
| `service` | a user unit, by its full name | see below |
| `process` | a process, by its name | see below |
| `notify` | `send`; `mode` (mako's modes, which can hide notifications) | see below |
| `audio` | `read`, `output` | see below |
| `brightness` | `read`; a backlight or LED, by its name or its function (`kbd_backlight`) | see below |
| `disk` | `read` | see below |
| `clipboard` | `read` (dangerous), `write` | see below |
| `open` | a host whose pages it may open (dangerous) | see below |
| `terminal` | a command in full, run in your terminal (dangerous) | see below |
| `app` | an app, by its desktop entry's id (`firefox.desktop`), that it may start (dangerous) | see below |
| `root` (`[[permissions.root]]`, a list) | a command in full with typed holes, run as root after your password (dangerous); with `output = true`, what it prints is handed to the mod | [root commands](#root-commands) |

```toml
[permissions.hyprland]
look = "switch gaps off for screenshots"

[permissions.service]
"hypridle.service" = "turn the idle lock on and off"
```

#### The actions

<!-- One table per kind, by the authors of each: its actions, their arguments and what they return. -->

### Pipelines

```lua
local r = spot.pipe({ "ss", "-H", "-tuna" }, { "grep", "LISTEN" }, { timeout = 2000 })
```

| | |
|---|---|
| `status` | that of the last command that failed, 0 if none did (a shell's `pipefail`) |
| `statuses` | each command's own, in order |
| `stdout` | of the last command |
| `stderr` | collected from every command |
| Options | `timeout` for the whole pipeline, `stdin` for the first command, `env` and `dir` for all, under the same permissions as `spot.run` |
| Permissions | **every** command must be allowed; if one is not, none is started |
| Cleanup | on a timeout, or when one cannot start, all of them are killed |

A non-zero status is not an error by itself: `grep` exits 1 when it finds nothing. The mod decides
what it means. There is no redirection of any kind: to keep output, use `spot.write`.

### Limits

| Limit | Default | |
|-------|---------|---|
| Time of one function | 5 s | then it is interrupted, or the host is killed |
| Memory of a mod host | 256 MB | a data limit (`RLIMIT_DATA`); `memory` in `[mod.<name>]`, in megabytes from 64 to 16384, changes it and the scope's |
| Rows in a value | 10,000 | larger values are refused |
| Published values per mod | 100 | starting values, still to be measured |
| One field | 4 KB | |
| Kept per mod | 32 MB | |
| Watchers per value | 64 | |
| Programs at once, bytes written | capped per mod | |
| Memory of the whole mod, programs included | 256 MB, no swap | by its [scope](#processes); `memory` in `[mod.<name>]` changes it |
| Tasks of the whole mod | 128 | threads count: the host alone needs about 8, `java` used 16 |
| Output kept from a command (`stdout`, `stderr`) | 8 MB | the program is killed beyond it |
| Output of a [root command](#root-commands) (`output = true`) | 1 MiB, 8 per mod, 5 minutes | cut after the last whole line; read once; dropped when the mod is reloaded, changed or revoked |
| Size of a file read | 8 MB | |
| Timers per mod | 64 | |
| Notifications per mod | a few per hour | so that failing and recovering in turn cannot flood |
| Waiting output per watcher | capped | a watcher that does not read is dropped |

The host's own data limit is lifted again for the programs it starts, set by the program's own
launcher step in the child (the host's limit is never raised): some, such as `node`, do not start
under it. What bounds those programs is the limit of the mod's scope.

### Processes

| | |
|---|---|
| One scope per mod | The daemon starts each host in a `systemd` scope of its own in your user session (`systemd-run --user --scope`, about 6 ms). The host stays the daemon's child and keeps the channel; its second stage drops what only `systemd-run` needed from the environment. No delegation, whatever started the daemon |
| Stopping | `cgroup.kill` on the mod's scope. Programs the host is waiting for are also killed by the host itself when the daemon goes. A job handed to `systemd` is not stopped. Without a `systemd` user session there is no scope: a supervisor outside the sandbox, a child subreaper, adopts what detaches itself and kills it with the host |
| Resource limits | `MemoryMax`, `MemorySwapMax=0` and `TasksMax` on the scope cover the host and everything it starts. **Without `MemorySwapMax=0` a memory limit does nothing** where there is swap. At the memory limit the kernel kills the biggest process, usually a program, and the host reports it. A sandboxed program cannot leave the scope or raise its limits |
| Without a `systemd` user session | **No** memory or process limit, and a program that detaches itself is not stopped with the mod; `spot mods` says so |
| Channel | A socket pair, not a pipe: a program could write into a pipe through `/proc` |
| Open files | All beyond stderr are marked close-on-exec (`close_range`) before any program starts |
| Reading each other | Mod hosts set `PR_SET_DUMPABLE` to 0. The daemon **cannot**: tested, the desktop portal then refuses it the desktop's settings. The sandbox already keeps a mod's programs from reading it (tested for a parent process) |
| Environment | Hosts start with the small environment of S11 |

### Built-in actions: service, process, notify, clipboard, open, terminal, app, audio, brightness, disk

Reference for the actions spot does for a mod outside Hyprland ([#36](https://github.com/KopyTKG/spot/issues/36),
[#67](https://github.com/KopyTKG/spot/issues/67)):
what each needs in `mod.toml`, its parameters and what it returns. Every request is checked by the
daemon against the mod's approval and the types below before anything runs. Each starts, if anything,
one fixed program in `/usr/bin` (never one found on `PATH`, never a shell), its arguments the checked
values as words of their own (for `app.launch`, the path of the entry it checked). A menu entry of a config may name them too, without a permission, except
`terminal.open`.

| Action | Permission | Parameters | Returns |
|---|---|---|---|
| `service.start`, `.stop`, `.restart` | `[permissions.service]` the unit: `"hypridle.service" = "why"` | `unit`: a `.service` as listed | nothing |
| `service.state` | the same | `unit` | its active state: `"active"`, `"inactive"`, `"failed"`, `"activating"`, … |
| `process.running` | `[permissions.process]` the name: `hyprsunset = "why"` | `name`: as listed | `true` or `false` |
| `process.signal` | the same | `name`; `signal`: `"TERM"`, `"HUP"`, `"USR1"`, `"USR2"` or `"INT"` | how many processes were sent it |
| `notify.send` | `[permissions.notify]` `send = "why"` | `title`: one line; `body`: one line, may be left out | nothing |
| `notify.mode` | `[permissions.notify]` `mode = "why"` | at most one of `add`, `remove`, `toggle`: a mode's name (`"do-not-disturb"`); none to only read them | the modes on after it, a list: `{ "default", "do-not-disturb" }` |
| `audio.read.outputs` | `[permissions.audio]` `read = "why"` | none | a list of every output (a PipeWire sink), by id: `id`, `name`, `description`, `default` (`true` for the default one) |
| `audio.output.default` | `[permissions.audio]` `output = "why"` | one of `id` (a number), `name`, as `audio.read.outputs` says them, or `step`: `"next"` or `"prev"`, the output after or before the default one by id, around | the output it made the default, as `audio.read.outputs` says it |
| `brightness.read` | `[permissions.brightness]` `read = "why"` | none | a list of every backlight and LED: `name`, `subsystem` (`"backlight"` or `"leds"`), `brightness`, `max` |
| `brightness.set` | `[permissions.brightness]` the device: `kbd_backlight = "why"` | `device`: as listed; one of `set` (0 to its max), `percent` (0–100), `step`: `"up"`, `"down"` or `"cycle"` (up, and off after the max), with `steps`, how many from off to the max (1–100, 10 if not given; a step is at least 1) | `device` (its full name), `brightness`, `max`, `percent` |
| `disk.read` | `[permissions.disk]` `read = "why"` | none | a list of the filesystems mounted, as `df` shows them: `mount`, `device`, `type`, `size`, `used`, `free` (bytes; `free` is what you may use, as `df`'s Avail), `id` (the same for every mount of one filesystem: a btrfs's subvolumes share it; the block device when there is one, else the filesystem's id) |
| `clipboard.write` | `[permissions.clipboard]` `write = "why"` | `text`: one line | nothing |
| `clipboard.read` (**dangerous**) | `[permissions.clipboard]` `read = "why"` | none | the text on the clipboard |
| `open.url` (**dangerous**) | `[permissions.open]` the host: `"github.com" = "why"` | `host`: as listed; `path`: from the `/` after the host, may be left out; `scheme`: `"https"` (the default) or `"http"` | nothing |
| `terminal.open` (**dangerous**) | `[permissions.terminal]` the command in full: `"htop -d 10" = "why"` | `program`: the file name of the entry's program, `"htop"` | nothing |
| `app.launch` (**dangerous**) | `[permissions.app]` the desktop entry's id: `"firefox.desktop" = "why"` | `app`: as listed | nothing |

`audio.output.default` and `brightness.set` are not marked dangerous: they can send sound to
another output or turn a screen dark, which you see or hear at once, but they read nothing and send
nothing anywhere. Two outputs of the same name are told apart by id only: `name` takes the lowest.

A name (a unit, a process, a host, a program, a mode, an output, a device) is plain: letters, digits and `_ . - @ :`, not starting
with `-`, at most 128 long. A line of text is printable, at most 1000 characters, with no new line or
control character.

Below, "a mod may write" means **any approved mod**, not only the one that asks: one mod could plant
what another's action, or a menu entry's, runs. Until the daemon can tell what approved mods may write,
`service.start`, `.stop`, `.restart`, `open.url`, `terminal.open` and `app.launch` are refused, a menu entry's too.

**These checks are best effort, not the line.** A mod that may write where something runs later is out
of its sandbox anyway: a program it puts in `~/.local/bin` runs in your next shell, whatever spot checks
before an action. The line is the approval: the review marks every write permission in or above such a
place (a folder of your `PATH`, `~/.local/bin`, `~/bin`, `~/go/bin`, shell startup files and folders,
`~/.config/systemd`, `autostart`, `environment.d`, the compositor's and terminals' configuration,
`~/.local/share/applications`, `~/.local/share/systemd`, `~/.config` or `~` themselves) as dangerous,
"anything written here runs later", typed in full. The checks below refuse what can be seen to be
planted; they cannot see everything a program reads.

| Action | What spot does, and the trap it guards |
|---|---|
| `service.*` | `systemctl --user … -- <unit>`. A unit runs what its files say and starts or stops others, so only a `.service` is started, stopped or restarted (a timer, socket, path or target only starts others), never spot's own (`spot.service`, `spot-…`, `spot_…`, asked for or pulled in), and spot follows the units it would start (`Requires`, `Requisite`, `Wants`, `BindsTo`, `Upholds`, `Triggers` of what is not running yet), the units that stop along (`RequiredBy`, `BoundBy`, `ConsistsOf`, `PropagatesStopTo`, `UpheldBy`, a running unit it `Conflicts` with, a running `StopWhenUnneeded` unit it needed, unless a unit that keeps running still needs it (`Requires`, `Requisite`, `Wants`, `BindsTo` or `Upholds` it; one still starting does not count). A program a unit names without a folder (`kill`) is checked where systemd may find it when it runs it: every folder of its `ExecSearchPath`, else of systemd's built-in list (`systemd-path search-binaries-default`, and the sbin and `/bin` folders other builds add), never `PATH`; each folder must be one no approved mod may write, and every file of that name in them is checked) and `OnFailure`/`OnSuccess`, at most 64 units in all. What each runs is read word by word from systemd over D-Bus (`busctl --user -j get-property`). It is **refused** when, for any of them, a mod may write its file, a drop-in, an environment file, its working folder, a program of an `Exec…` line or a file one of that line's words names (`/x`, `--opt=/x`, `A=/x:/y`, `-I/x`, a word relative to its working folder), or a folder of the `PATH`, `LD_LIBRARY_PATH` or `LD_PRELOAD` of its `Environment`, `ExecSearchPath` or environment files; when, to start or restart, a mod may write a folder of the user manager's `PATH` (`systemctl --user show-environment`), where every unit's programs find others; or when a mod may write in or above any folder systemd reads user units, drop-ins and their environment from (`systemd-analyze --user unit-paths`, and `~/.config/systemd`, `~/.config/environment.d`, `~/.local/share/systemd`, `~/.local/share/flatpak/exports/share/systemd`, `$XDG_RUNTIME_DIR/systemd`). A unit that is not loaded is refused. Reading the state of any unit is never refused |
| `process.*` | Only your own processes (every uid yours: not a setuid one), never spot's: not spot itself, nor a program called `spot`, `spot-…` or `spot_…` (a mod may not be so called either, and a mod.toml that lists such a name in `[permissions.process]` is refused: it could never match). A process is named by its `comm` or the file name of its program, **any process of that name**. Only signals a program can handle: no `KILL` or `STOP`. Each process is held by a pidfd and looked at again before it is signalled |
| `notify.send` | `/usr/bin/notify-send`, the title always begun with the mod's name (`"spot"` for a config) and `: `, the body escaped as spot's own notifications are. No mod is called `spot`, `spot-…` or `spot_…`; an approval of one from before can only be taken back (`spot mods revoke <name>`) |
| `notify.mode` | mako's modes, through `makoctl mode` (`-a` or `-r` and the mode, one word; a toggle reads the modes first, so it works with a mako older than `-t`), and the modes read again after. First the notification daemon is asked its name (`busctl --user call org.freedesktop.Notifications … GetServerInformation`): with another one (dunst, swaync, …) it fails, `the notification daemon is dunst, not mako`, and with none, `no notification daemon answers`; makoctl is not run. **The trap, said at approval: a mode can hide every notification, spot's own among them** (a mod that changed and waits for approval, a mod that fails). spot's are sent with the app name `spot`, those of `notify.send` too; to keep them in a do-not-disturb mode, say so in mako's config after the mode's section: `[mode=do-not-disturb app-name=spot]` `invisible=0` |
| `audio.*` | PipeWire's own tools: `pw-dump` (package pipewire) is read for its sinks (`media.class` `Audio/Sink`: the object's `id`, `node.name`, `node.description` or else `node.nick`) and the default one (`default.audio.sink` of the `default` metadata, what WirePlumber uses now). `wpctl set-default <id>` (package wireplumber) sets it, with an id pw-dump just said is a sink: a name is matched against what pw-dump said, never passed on. Without PipeWire running: `PipeWire does not answer`; without its tools, which package is missing |
| `brightness.*` | Read from `/sys/class/backlight` and `/sys/class/leds` (`brightness`, `max_brightness`; a device whose name is not plain is left out). Set through logind, as the user of the session, without root: `busctl --system call org.freedesktop.login1 /org/freedesktop/login1/session/auto org.freedesktop.login1.Session SetBrightness ssu <subsystem> <device> <value>`. `auto` is the session spot runs in, or, for a daemon started outside one (by `spot.service`), your graphical session; logind refuses a session that is not active. spot writes nothing to sysfs. An entry is a device's full name (`intel_backlight`, `asus::kbd_backlight`), or the function at the end of an LED's name: `kbd_backlight` is a device called that, or one whose name ends in `:kbd_backlight` (LEDs are named `device:colour:function`). It must be **exactly one** device when the action runs: two keyboard lights fail, and want an entry of their full name. `read` is never a device: it grants `brightness.read` |
| `disk.read` | No program runs: the mounts are read from `/proc/self/mounts` (as the daemon sees them), each one's numbers from `statfs`. What holds nothing (`proc`, `sysfs`, `cgroup2` and the like) is left out, and a mount hidden under another counts as the one on top. Nothing on the filesystems is read |
| `clipboard.write` | `wl-copy`, the text on its input. One line only, on purpose: a line with a new line at its end, pasted into a terminal, runs at once. Even one line can be a command you later paste |
| `clipboard.read` | `wl-paste`, text only, at most 64 KiB; passwords pass through the clipboard. What a password manager marks as its own (`x-kde-passwordManagerHint`, as KeePassXC does) is refused; others' are not seen. What is on it is never in an error |
| `open.url` | spot builds the URL from the scheme, the host and the path, parses it again and opens it with `xdg-open` only if its host is exactly the listed one. The host is a name with an optional `:port` (1–65535), no user; of any case, and taken in small letters, both in the URL and when it is matched with the listed host (`GitHub.com` is `github.com`). The path starts with one `/` and holds only what RFC 3986 lets stand in a URL, the rest percent-encoded. A URL can carry data out in its path and query. `xdg-open` runs with `PATH` of system folders only (`/usr/local/sbin:/usr/local/bin:/usr/bin:/var/lib/flatpak/exports/bin`): it and the browser find what they run by name, never in one of your folders. Refused while a mod may write what chooses the browser or what it runs (below) |
| `terminal.open` | The mod gives no command text: it names the listed entry by its program's file name, and spot runs that entry exactly as approved, with `xdg-terminal-exec -- <program> <words…>`, in `/`, with `XTE_CACHE_ENABLED=false` and the system-only `PATH` above. So one entry per program. The entry is words split by single spaces and **no shell reads it**: quotes, `$`, `~` other than a leading `~/`, patterns, pipes and `;` are refused, not read some other way. The program is a full path, `~/` first, or a name in `/usr/bin`. A file is named by its full path or `~/`: a relative one is refused. Refused when the program, or any file a word names (`/x`, `--opt=/x`, `A=/x:/y`, `-I/x`, a bare word as a file in `/`), is in a folder a mod may write, or while a mod may write what chooses the terminal (below): else a mod could change what runs |
| `app.launch` | The mod names a listed entry by its id (letters, digits, `_ . -`, ending in `.desktop`). spot finds the file in `applications` of `$XDG_DATA_HOME`, then of each `$XDG_DATA_DIRS` folder (the first that has it; an entry in a folder below, `kde/x.desktop`, is not looked for; one that is `Hidden` is deleted), and starts **that file**: `uwsm-app -- <its full path>` when uwsm is installed, else `gio launch <its full path>`, in `/`, with the system-only `PATH`. What runs is what the entry's `Exec` says. Refused while a mod may write the entry (or a link it leads through), the program of its `Exec` (a bare name: any folder of `PATH` up to where it is found), any file a word of `Exec` names (relative ones in its `Path`), its `TryExec` or `Path`; while a mod may write in or above `dbus-1/services` of `$XDG_DATA_HOME` and `$XDG_DATA_DIRS` or the folders systemd reads user units from (what an entry activated by D-Bus starts); or what chooses the program (below). That it started is not checked: an app that fails to start is not an error of the action |
| what chooses the program | For `open.url`, `terminal.open` and `app.launch`: a mod may not write `$XDG_CONFIG_HOME` or the folders of `$XDG_CONFIG_DIRS` or above them (`mimeapps.list`, `xdg-terminals.list` and their desktop's variants lie there), nor `~/.cache/xdg-terminal-exec`; nor in or above `applications`, `xdg-terminal-exec` and `mime` of `$XDG_DATA_HOME` and `$XDG_DATA_DIRS`, nor the configuration of the usual terminals and browsers (`~/.config/` `kitty`, `foot`, `alacritty`, `wezterm`, `ghostty`, `xfce4`, `dconf`, `chromium`, `google-chrome`, `BraveSoftware`, `vivaldi`, `microsoft-edge`, `qutebrowser`, `xdg-terminal-exec`; `~/.mozilla`, `~/.librewolf`, `~/.zen`, `~/.floorp`, `~/.waterfox`; `~/.local/share/konsole`); nor may a list there, or anything one level down in those folders, be a link to what a mod may write. Both as the approvals place these folders and as the daemon's environment does. A terminal or browser not in this list, configured elsewhere, is not seen |

### Root commands

A mod never has root. What it needs root for, it lists in `mod.toml`, **each command in full**, with
typed holes for what changes from one run to the next. When it asks, spot builds the command itself
and hands it to **your escalator** (`/etc/spot/escalate`, see [approving](#approving)), which shows
which mod asks, why and the full command, asks for your password **that time**, and runs that one
command as root ([#37](https://github.com/KopyTKG/spot/issues/37)).

```toml
[[permissions.root]]
name    = "delete"                                          # what the mod asks for it by
command = ["/usr/bin/ufw", "delete", "allow", "{port}/{proto}"]
port    = "port"                                            # a hole, typed
proto   = ["tcp", "udp"]                                    # a hole, one of a list
reason  = "delete a rule you chose in the firewall menu"

[[permissions.root]]
name    = "reload"
command = ["/usr/bin/ufw", "reload"]
reason  = "apply the rules"
```

```lua
local asked = {}
spot.on("delete", function(args)         -- spot call firewall.delete 22 tcp
  local id = spot.act("root.run", { name = "delete", port = tonumber(args[1]), proto = args[2] })
  asked[id] = args[1] .. "/" .. args[2]
end)
spot.on("root_ended", function(args)     -- id, name, status, ok, how
  local id, ok = tonumber(args[1]), args[4] == "true"
  if asked[id] then spot.log((ok and "deleted " or "not deleted ") .. asked[id]) asked[id] = nil end
  spot.refresh("rules")
end)
```

| Key | |
|---|---|
| `name` | What `root.run` names it by: small letters, digits, `-` and `_`, starting with a letter, at most 32 long. One entry per name |
| `command` | A list of words, **the program first, by its full path** (`/usr/bin/ufw`, never a name looked for on `PATH`). Each word is one argument: printable ASCII, no space, at most 128 long, at most 24 words. **No shell reads it**: `;`, `$(…)`, quotes and `*` are plain characters of a word. A hole is `{name}`, a word of its own or inside one (`{port}/{proto}`, `--port={port}`); never in the program |
| `reason` | Required: shown at approval and in the password popup. One line of printable ASCII, words split by single spaces, at most 200 long: it may not push the command out of sight |
| `output` | `true`: what the command prints is **handed to the mod** ([below](#a-root-commands-output)). Left out, or `false`, nothing it prints reaches the mod |
| one key per hole | Its type: `"port"` (a whole number from 1 to 65535), `"int"` (a whole number from 0 to 2147483647, never negative), `"name"` (letters, digits and `_ . - @ :`, not starting with `-` or `@`, at most 128 long, not `.` or `..`), `"ip"` (an address or a network, below), `"ports"` (ports, below), or a list of the values allowed (each printable ASCII without spaces or `{ } [ ] \| ; ( )`, at most 16). Every hole used must be typed, and every typed hole used. At most 8 |

**`"ip"`** is an IPv4 or IPv6 address (`192.168.1.5`, `2001:db8::1`, `::`) or a network, an address,
`/` and its prefix length (`10.0.0.0/8`, `0.0.0.0/0`, `::/0`), as Go's `net/netip` reads them. It is
passed in its canonical text: IPv6 in small letters with its zeros cut (`2001:0DB8::1` runs as
`2001:db8::1`). A network's address is passed as given, host bits too (`192.168.1.5/24`, which ufw
masks itself): it is not rewritten. Refused: a zone (`fe80::1%eth0`), an IPv4 address written as IPv6
(`::ffff:1.2.3.4`: programs differ on which it is), leading zeros (`01.2.3.4`, octal to some), a prefix
length out of range (`1.2.3.4/33`) or with a sign or leading zero, and any name: `any`, `localhost`, a
host name. At most 64 long.

**`"ports"`** is a port (`22`), a range `first:last` with the first below the last (`8000:8100`), or a
list of those split by commas (`80,443,8000:8100`): at most 15 ports, a range counting as two, as ufw
takes them; the same item not twice. Each port is 1 to 65535 in digits alone. It is passed **as given**,
or refused, never rewritten: `0`, `65536`, `100:50`, `1:1`, `022`, `+22`, ` 22`, `80,,443`, `80, 443` and
a trailing comma are refused. Either type may be a word of its own or inside one (`--to={to}`). Both
are text in `root.run`'s arguments: `port = "80,443"`, a string, not a number.

Example: adding a ufw rule.

```toml
[[permissions.root]]
name    = "add"
command = ["/usr/bin/ufw", "{action}", "{dir}", "proto", "{proto}", "from", "{from}", "to", "{to}", "port", "{port}"]
action  = ["allow", "deny", "limit", "reject"]
dir     = ["in", "out"]
proto   = ["tcp", "udp", "any"]
from    = "ip"
to      = "ip"
port    = "ports"
reason  = "add a rule"
```

```lua
spot.act("root.run", { name = "add", action = "allow", dir = "in", proto = "tcp",
                       from = "192.168.1.0/24", to = "0.0.0.0/0", port = "22,80:90" })
-- /usr/bin/ufw allow in proto tcp from 192.168.1.0/24 to 0.0.0.0/0 port 22,80:90
```

An `"ip"` hole never takes ufw's own word `any`, and a hole is a type **or** a list, never both. For
`from any`, give an entry of its own with the word written out, and name it apart:

```toml
[[permissions.root]]
name    = "add-from-any"
command = ["/usr/bin/ufw", "{action}", "{dir}", "proto", "{proto}", "from", "any", "to", "{to}", "port", "{port}"]
action  = ["allow", "deny", "limit", "reject"]
dir     = ["in", "out"]
proto   = ["tcp", "udp"]
to      = "ip"
port    = "ports"
reason  = "add a rule for any source"
```

`to any` is another such entry, or `to = "ip"` given `0.0.0.0/0` or `::/0` (one address family each,
where ufw's `any` is both). ufw itself refuses a range or list of ports with `proto any` (it needs
`tcp` or `udp` for them): with `any` in `proto`, as in the first entry, such a rule can be asked for and
ufw says no, nothing else.

There is **no free text**: no hole takes a sentence, a path or anything that starts with `-` (an option)
or `@` (a file of arguments, to some programs), so no value can become an option of the program or a
second command. A value of a list is passed as the approval showed it, `-` first or not. At most 32
entries.

**`root.run`** (**dangerous**): `name` the entry, and one argument per hole, each checked against its
type by the daemon (a `"port"` as a number, not `"22"`; an `"ip"` or `"ports"` as text, `"22"`). An argument the entry does not name is refused.
It returns **an id**, a number, once the command has started.

- spot builds the words itself, from the approved entry and the checked values, and calls the escalator
  with separate arguments, never a shell line: `/etc/spot/escalate <mod> <reason> -- /usr/bin/ufw delete
  allow 22/tcp`.
- The program, its links followed, must be **root's alone**, as the escalator is (it and every folder
  above it owned by root and writable by nobody else): else anything running as you could change what
  your password runs. The path given to the escalator is the one the links lead to.
- The escalator gets **root's `PATH`** (`/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`), never the
  daemon's, and the example sets it again itself. sudo keeps the caller's `PATH` unless sudoers sets
  `secure_path`: Arch's default does, but an edited sudoers, another system's or another escalator
  may not, and spot does not depend on it. A root command that is a script runs other programs by name
  (`paccache` runs `find`, `xargs`, `rm`): with your `PATH`, a program in `~/.local/bin` or a shim folder
  would run as root.
- **No word may name a file a mod may write**: a full path, what follows `=` (`--rules=/x`, a list split
  at `:` and `,`), an option's path (`-I/x`) or a bare word as a file in `/`, as named or once its links
  are followed, in a folder **any approved mod** may write. It could have been put there to run or be
  read as root. As for the [actions of #36](#built-in-actions-service-process-notify-clipboard-open-terminal-app-audio-brightness-disk),
  while what mods may write cannot be told, every root command is refused.
- **One root command at a time.** While one waits for your password or runs, another is refused.
- **At most 5 minutes**, the password popup included: then the escalator and everything in its process
  group are killed, `took too long` in the audit log. What sudo runs as root may be beyond the reach of
  that signal: spot runs as you. If the daemon ends first, the escalator is killed with it (a
  parent-death signal); sudo, set-uid, drops that signal when it starts, so a command that already runs
  as root runs on.
- Once it has ended, what it left behind holding its output is waited for 5 seconds, no more.
- Nothing of its output reaches the mod, unless its entry says `output = true` ([below](#a-root-commands-output)).
  What it wrote to its error output on failure is in the daemon's log, and never reaches the mod.
- **When it ends, the mod's request `root_ended` is called** with five arguments: the id `root.run`
  returned, the entry's name, the exit status (`-1` when it was killed), `"true"` or `"false"` (status
  0), and how: `ended`, `timeout` or `killed`. A wrong password, Esc in the popup and a failed command all
  end it with a status other than 0: the escalator's is sudo's, and sudo's is the command's. A mod
  without that request is not told, and that is no fault. Only spot makes it: `spot call <mod>.root_ended`
  is refused. A request refused before it starts is a Lua error of `spot.act`, and has no id.
- **Every root command is in the mod's audit log** (`spot mods audit <name>`), with its words in full:
  `started (id)`, `ended (id), status N`, `took too long`, or `not run` and why. That is not private: it
  is what the approval listed. A request that is refused before that is there as any action is.
- Without an escalator it fails and says how to install one; nothing runs.
- **A config cannot use it**: a menu entry runs its command itself (`sudo` in its `exec`, with a
  terminal). A config that names `root.run` does not open, and says so.

#### A root command's output

An entry may say `output = true` ([#67](https://github.com/KopyTKG/spot/issues/67)): then what the
command prints is kept for the mod, which reads it with **`root.output`** (**dangerous**) once the
command has ended, usually from `root_ended`.

```toml
[[permissions.root]]
name    = "sockets"
command = ["/usr/bin/ss", "-H", "-tunap"]
output  = true
reason  = "show every socket's process"
```

```lua
spot.on("root_ended", function(args)     -- id, name, status, ok, how
  if args[2] == "sockets" and args[4] == "true" then
    local out = spot.act("root.output", { name = "sockets", id = tonumber(args[1]) })
    rows = out.text                      -- out.cut: true when it was cut
    spot.refresh("sockets")
  end
end)
```

- `root.output` takes `name`, the entry, and `id`, what `root.run` returned. It returns `text`, what
  the command wrote to its output, and `cut`, `true` when there was more.
- **Its output only**: what it writes to its error output, and what sudo and the escalator say there,
  never reaches the mod. What the escalator writes to its output does: the example writes nothing there.
- **Text only, at most 1 MiB.** Past 1 MiB it is cut after the last whole line within it (`cut` is
  `true`). Output that is not UTF-8, or that holds a NUL byte, is not handed on: `root.output` fails
  with `not text`.
- **Read once**, by the mod that ran it and by the entry's name, and kept for **5 minutes** after the
  command ended; at most 8 of one mod at once, the oldest going first. While the command runs,
  `root.output` fails with `still running`. A command killed at its limit keeps what it printed.
- An entry without `output = true` keeps nothing: `root.output` of it fails.
- The audit log says how much was kept: `output (id): 1234 bytes, kept for the mod`, never the text.
- A config cannot use it, as `root.run`.

The trap, said at approval: **what root can read with the command, the mod can see**. `ss -p` names the
processes of every user; `cat` of a root-only file hands it over.

**At approval** each entry is shown in full, word for word, with what each hole may be, marked
dangerous, and `root` is typed to approve. The entry as a whole is what is approved: a changed word, type,
list, program or `output` is a new permission, shown as NEW and typed again, and the old one is listed as no
longer asked for.

```text
  NEW  root    delete, run as root:
                 /usr/bin/ufw delete allow {port}/{proto}
                 {port}: a port, 1 to 65535
                 {proto}: one of tcp, udp
                 !! DANGER: runs this command AS ROOT, after your password each time, with any values its holes allow: ...
                 the author says: "delete a rule you chose in the firewall menu"
```

An entry with `output = true` says so below the command, `ITS OUTPUT IS HANDED TO THE MOD: what it prints,
text, at most 1 MiB`, and its danger adds `ALSO: what it prints is handed to the mod: what root can read
with it, the mod can see`.

The danger says more where the command runs more than it shows: when its program is a shell, an
interpreter or what runs others (`sh`, `bash`, `zsh`, `fish`, `python…`, `perl…`, `node`, `lua…`, `env`,
`sudo`, `su`, `doas`, `xargs`, `awk`, `systemd-run`, an editor or pager, `find` with `-exec`, …), when a
word is `-c` or `-e`, or when a word names a path in a home folder, `/tmp`, `/var/tmp`, `/dev/shm` or
`/run/user`: `ALSO: bash runs whatever it is given: this is root for anything`.

**The password popup.** The daemon has no terminal. The example escalator, without one, runs
`sudo -k -A -p <prompt>` with `SUDO_ASKPASS=/usr/lib/spot/spot-askpass` set **in the script itself**,
never taken from its caller: spot's own password popup, in the middle of the screen, taking the
keyboard, showing **the full command first**, then the mod and the reason. sudo runs it as you and reads
the password from it: **the password goes from the popup to sudo alone**; the mod and spot's daemon
never see it. `spot-askpass` is a link to `spot`, which shows the popup when run by that name; like every
dialog with a password, it is shown by that process itself and never through the daemon.

- **Its look is spot's own**, which no config, `gtk.css` or theme of yours changes: CSS can hide text, and
  what the popup says is what you check before typing your password. **Root may change it** with
  `/etc/spot/askpass.css` ([css.md](css.md) names the classes), used only when it and every folder above it
  are root's alone and none is a link. To give the popup your theme, read the stylesheet, then
  `sudo install -D -m 644 -o root -g root my.css /etc/spot/askpass.css`. An `@import` in it of a file you
  can write gives that guarantee up.
- sudo reads `%` in a prompt as its own escapes (`%u`, `%h`); the example doubles each one. It writes
  every byte that is not plain printable text out, and makes spaces in a row one.
- The popup keeps the command's lines whole; any other line is cut at 300 characters, and the rest past
  2000 left out. Its text wraps within the popup.
- **Its look is spot's own**: no config, `gtk.css` or `GTK_THEME` of yours reaches it, as for
  [the manager](#the-manager). A stylesheet a mod could write cannot hide the command or show another.
- Run from a terminal (approving a mod), it asks there instead, as before, and drops `SUDO_ASKPASS`
  and `SUDO_PROMPT` from its caller first.
- **A PAM module with a prompt of its own** (a fingerprint reader, a U2F key, a one-time code) shows
  that prompt instead of sudo's, and the popup then does not say what runs, unless sudoers has
  `Defaults passprompt_override`. Add it (`sudo visudo -f /etc/sudoers.d/passprompt`) if you use one.

Esc in the popup refuses: sudo gets no password and the command does not run. Any program running as you
can draw a popup like it, or ask for your password itself: the popup does not protect against that.

**Not promised.** spot cannot check that your escalator asks for the password: with `NOPASSWD` in
sudoers, or a script that does not ask, a mod's root command runs as soon as it is asked for. What the
program does as root with the values its holes allow is yours to judge at approval: `ufw delete allow
{port}/{proto}` can delete any rule of that form, and an entry whose program reads files or runs others
can do as much as that program can.


## Security

### What a permission promises

**Permissions are enforced by the kernel.** Each mod host runs in a [sandbox](#the-sandbox), Landlock
**and** a seccomp filter, set up before any mod code is read, which every program it starts inherits and
none can lift. Files, the network and
sockets are what was granted, for the mod's Lua and for its programs alike.

**With two exceptions, and both are shouted at approval:**

- A **socket permission** hands the mod to whatever listens there. The user's D-Bus and Hyprland can
  run any command for whoever asks, so granting either one **means the mod can do anything you can**.
- **Write access to something that runs later** (shell startup files, autostart, systemd user units,
  compositor config, …) runs the mod's code outside the sandbox.

### The security contract

These are requirements, not intentions. **Code for mods is not accepted without a test for each rule
that tries to break it.** The sections after the list explain them.

**What is defended against:** data chosen by others (names, files, network and program output); a
parser or provider written by someone else, or changed by them after you approved it; another user on
the machine. **Not** against something already running as you or as root.

**Data and commands**

| # | Rule |
|---|------|
| S1 | No part of the API runs a command given as one string: there is no `spot.sh` |
| S2 | Every command of a pipeline needs permission, or none of them starts |
| S3 | Text from mods is data wherever it is shown: markup is escaped in dialogs, notifications and bar output, and control characters, terminal escape sequences included, are removed before printing to a terminal |
| S25 | Data from `from` / `parse` never becomes part of shell text, [`[submit]`](#values-in-submit) included |
| S30 | A value cannot add a row or a field to text output |
| S31 | A mod's rows cannot name an image file |

**What a mod can reach**

| # | Rule |
|---|------|
| S4 | A parser has no access to files, commands, network, environment, clock, its caller or another parser, and keeps nothing between calls |
| S5 | A provider acts only through `spot`; `io`, `os`, `package`, `debug` and every way of loading code are absent (allow-list) |
| S6 | Nothing is granted without a permission that states its reason |
| S7 | Neither a mod nor a program it starts can write the mods folder, spot's configuration, approvals or logs, or run `spot` to any effect: it cannot reach the daemon |
| S8 | File permissions are checked on the file that is actually opened, so that a symlink swapped in between does not pass |
| S9 | `spot.require` stays inside the mod's own folder, links included |
| S10 | A program is found in a fixed `PATH` of system folders. One in a folder your user can write, such as your own scripts, must be listed by full path; its hash is then part of the approval, and it is flagged |
| S11 | A program started by a mod gets a small environment (`HOME`, `LANG`, the fixed `PATH`; the runtime folder only with a `socket` permission) plus the variables the mod has `env` permission for, **not the daemon's**, which may hold secrets |
| S12 | A program started by a mod inherits no open files, and can neither reach the channel to the daemon nor read its host's or the daemon's environment |
| S26 | A program gets only the variables of S11 and those listed in `setenv` |
| S27 | A program's working folder stays inside what the mod may read |
| S42 | What a mod passes to `spot` is copied once, without metamethods, and checked as copied; numbers that are not finite, lists with holes and deep nesting are refused |
| S28 | File functions handle only regular files; none under `/dev`, and under `/proc` and `/sys` only paths listed in `read`, never a process's own folder, never for writing |

**Approval**

| # | Rule |
|---|------|
| S13 | No mod runs without approval, parsers included; none is exempt |
| S14 | Approval needs a terminal and typing the name of **every** `run` entry and every new or dangerous permission; there is no `--yes` and no approve-all |
| S15 | Approval covers a hash of every file of the mod, its `mod.toml`, every parser it uses directly or through another, and the programs of S10. What is hashed is what is loaded, from memory, not read again from disk |
| S16 | A changed mod does not start, you are told what is new, and what it had published is thrown away |
| S32 | Text from a mod cannot change how the approval, `show`, `diff`, `log` or `audit` read |
| S38 | A mod is scanned before approval by reading its code, never by running it, and the same bytes are then hashed and loaded |
| S39 | The scanner never calls a mod safe; flagged or not, you are told to read it |
| S40 | `spot` appears in a mod only as what is being called (`spot.run(…)`, `spot.json.encode(…)`) or as `spot.config`; `_G` not at all; `spot.run` / `spot.pipe` get their list written out in the call, with plain entries only and the program first as a literal string. A mod that does otherwise is refused |
| S17 | spot refuses a mods folder, mod file, approval record, `daemon.toml`, dialog that uses mods, system `PATH` folder or host binary that others than you or root can write, checking parent folders and symlinks too. The host binary is the one beside spot's own, never one found in `PATH` |
| S18 | spot never downloads or updates a mod |

**Daemon, hosts and clients**

| # | Rule |
|---|------|
| S19 | A host publishes and answers only under its own mod's name; the daemon enforces it, whatever the host says |
| S20 | Everything from a host is checked: size, form, names. Garbled messages kill it |
| S21 | Socket connections are accepted only from your own user, checked on both ends; the daemon also refuses one from a mod host or anything it started |
| S22 | No mod host runs as root or with capabilities (any of uid, euid, gid, egid 0, or an effective or permitted capability); it refuses to start. The daemon refuses root, not capabilities, which a desktop may pass on and dialogs must survive |
| S23 | A mod cannot exhaust spot: the [limits](#limits) on time, memory, rows, values, message size, programs, bytes written, log size and notifications |
| S24 | Every `spot` call (command, file access) and every refusal by spot is logged where mods cannot write, readable only by you |
| S29 | Stopping a mod stops what it started |
| S44 | Each mod runs in a scope of its own, with limits on memory (no swap) and tasks that cover everything it starts |
| S45 | A mod never has root. A root command runs only as its approval lists it, word for word, its holes filled with values of their type (a number never negative, a name never starting with `-`, or one of the values listed); spot builds the words and hands them to the escalator as separate arguments, never a shell line, one at a time and for at most 5 minutes, each in the audit log in full. No word may name a file any approved mod may write. A config cannot ask for one |

**The sandbox**

| # | Rule |
|---|------|
| S33 | Every mod host puts itself under the sandbox, and checks that it is in it, before reading any mod code. Where the kernel cannot provide it (Landlock ABI 11 or newer, and seccomp), no mod runs |
| S34 | No network without a permission, by any protocol: Multipath TCP, ICMP and VM sockets included. A permission allows connecting out to the listed ports; no mod accepts connections |
| S35 | No Unix socket without a `socket` permission; the daemon's own socket is never granted, nor a folder that contains it |
| S36 | A `read`, `write`, `size` or `socket` grant that contains spot's socket, or a `write` grant that contains its configuration, mods, approvals or logs, or reaches `/sys/fs/cgroup`, is refused, whether the grant holds the place, **a link on the way to it** or where a link leads: the kernel can only add access, not carve an exception out of it |
| S37 | The base grant is the short list in [the sandbox](#the-base-grant); it does not include all of `/etc`, `/usr/bin`, your home or `/run`. Programs are granted one by one, from `run`, and libraries may be read, not executed |
| S43 | A host whose file grant no longer matches the file, because an update replaced it, is restarted with new grants before it is asked anything else |
| S41 | A seccomp filter allows sockets by list, netlink only for the granted families, and denies what Landlock does not cover: changing modes, owners and extended attributes, shared memory and message queues, kernel keyrings, running a program from memory, new namespaces and mounts, `io_uring`, looking into other processes, and `listen` for a mod with network access |

**Requests are open to your programs.** Any program of yours can `spot call` any request of an
approved mod, so a request that does something drastic is a way for other programs to do it. A mod
must check the arguments it gets, and `spot mods show` lists the requests a mod offers.

S44 holds only with a `systemd` user session; without one, `spot mods` says what is not covered, and
S29 rests on the supervisor, which is lost if it is killed from outside. A
job handed to `systemd` needs the user bus, which the sandbox refuses unless granted.

#### Not promised

- A script of your own is checked when the mod starts and again right before each run, but not at the
  instant it starts: something already running as you can still swap it in between. (That something
  could change your shell too.)
- With a `socket` permission, or write access to something that runs later, a mod can leave the
  sandbox.
- **Not only the listed programs can run.** `/usr/lib` must be readable for libraries, and it holds
  programs too (525 binaries on the tested machine). The dynamic loader starts any of them, and any
  program in a folder the mod may write. A mod's Lua cannot ask for that (`spot.run` takes listed
  programs only), but a listed program that starts others, such as a shell, can. They run in the same
  sandbox and gain no access by it. Programs in `/usr/bin` that are not listed cannot even be read.
- A network permission is **by port, not by destination**: port 443 reaches any machine, and a port
  also reaches whatever listens on **this machine** and your local network, such as a development
  server that trusts local callers.
- **Any network permission can send data anywhere**, whatever port it names: name lookups need UDP
  port 53, and that reaches any server. A mod's UDP socket also receives from whoever sends to its
  port.
- A mod can see that a file exists and its size and times (`stat`) anywhere you can; the kernel does
  not restrict that.
- The audit log records what goes through `spot`. What a program a mod started opens or is refused
  is not in it.
- Programs that change file modes, such as `cp -p` and `install -m`, fail under the filter.
- An approved mod can misuse what it was granted, and a reason shown at approval may be a lie.
- spot, gopher-lua or the kernel may have bugs.

#### To be settled before coding

| Question | Why it matters |
|----------|----------------|
| Should `net` grant TCP port 53 too? | A name whose answer is too big for UDP does not resolve unless the mod also lists `53` (tested). Granting it always would let every mod with `net` connect to any server on that port |
| Can approvals be writable only by root? | Raises the bar against a partly compromised account |

#### Decided

The design was agreed on 2026-11-27, by its two users, with these answers:

| Question | Answer |
|----------|--------|
| A security switch whose mod is down | shows **unknown**, never the last value |
| Limits on the arguments of a `run` permission | **not in the first version** |
| Unquoted `{id}` for `stdin = true` lists | warned in 0.9, **refused from 0.10** |
| No `systemd` user session | mods still run, **warned** that there is no memory or process limit |

### The sandbox

[Landlock](https://docs.kernel.org/userspace-api/landlock.html), a Linux kernel feature that lets a
process give up access for itself and everything it starts, without root.

**Mods need Landlock ABI 11 or newer**, with `landlock` among the kernel's active security modules.
That is the only version the sandbox has been tested on (Linux 7.3). The minimum is lowered only after
testing an older kernel. The rest of spot does not need Landlock. To see what a machine has:

```sh
cat /sys/kernel/security/lsm
python3 -c 'import ctypes; print(ctypes.CDLL(None).syscall(444, 0, 0, 1))'   # the ABI
```

- **The host restricts itself, then executes itself again**, before it reads any mod code. Landlock
  and the filter bind one thread and a Go program has many, so the thread is locked from the first
  restriction to the exec, and the filter is also installed on all threads (`TSYNC`). What the
  executing thread has then covers the new program. The daemon is never restricted: doing it there
  would leave some of its threads sandboxed.
- **The second stage proves it is restricted before it reads anything**, and exits otherwise:
  `no_new_privs` is set, a VM socket is refused (the filter) and a file outside the base grant cannot
  be opened (Landlock). Starting that stage by hand therefore runs no mod.
- **The filter (seccomp)** allows Unix sockets (ruled by Landlock); with `net`, plain TCP, and UDP for
  name lookups; with `netlink`, only the granted families (`diag` does not open `route`). Every other
  socket family and protocol is refused. **With `net` it also denies `listen`**: Landlock rules
  `bind`, but a TCP socket that was never bound can still `listen`, on a port the kernel picks and on
  every interface. It answers `clone3` and `pidfd_open` with "not implemented",
  so that callers fall back, refuses calls of another architecture, and denies:

  | Denied | Why |
  |--------|-----|
  | `chmod`, `fchmod`, `fchmodat`, `fchmodat2`, `chown` and relatives, extended attributes | Landlock does not cover them |
  | SysV shared memory, semaphores and queues; POSIX message queues | two mods could pass secrets: one that may read to one that may connect |
  | `add_key`, `request_key`, `keyctl` | the same, and your Kerberos or filesystem keys may be there |
  | `memfd_create`, `memfd_secret`, `execveat` | a program run from memory needs no file anyone could see |
  | new user namespaces, `unshare`, `setns`, mounts, `chroot`, `pivot_root` | |
  | `ptrace`, `process_vm_readv` / `writev`, `pidfd_getfd`, `kcmp`, `open_by_handle_at` | reaching into other processes and past paths |
  | `io_uring`, `bpf`, `userfaultfd`, `perf_event_open` | large kernel surface that a mod has no use for |

- Landlock ABI 11 limits UDP by port as well as TCP, so UDP is granted for port 53 only (to any
  address). Sending also needs a rule for binding port 0. TCP Fast Open and addressing another port
  from a connected socket are both covered by the port rules.
- What a host gets is the [base grant](#the-base-grant) and what its permissions list. **Not the mods
  folder**: the daemon reads every file once, checks the hash and sends the bytes to the host.
- No other process can be read, traced or signalled, abstract sockets included.
- `sudo` and `pkexec` do not work: a sandboxed process cannot gain rights.
- Parser hosts, also those started for `spot parse` or a dialog, get their own program file and
  nothing else, so even a bug in the Lua restrictions leaves them with nothing to reach.

#### The base grant

| For | Granted |
|-----|---------|
| every host | **its own program file** (execute and read). A host that runs no programs needs nothing else |
| a mod with `run` | `/dev/null`; the dynamic loader (execute); `/usr/lib` and `/usr/lib64` (**read, not execute**) |
| correct local time | `/etc/localtime`, `/usr/share/zoneinfo` (read) |
| user and group names | `/etc/passwd`, `/etc/group` (read) |
| each entry of `run` | that program, and its interpreter if it is a script (execute) |
| a mod with `net` | TCP to the listed ports; UDP to port 53 and binding port 0; `/etc/resolv.conf`, `/etc/hosts`, `/etc/ssl/certs`, `/etc/ca-certificates`, and Fedora's `/etc/pki/tls/certs` and `/etc/pki/ca-trust` (read) |

Nothing else of `/etc` is included: no tested program needed `ld.so.cache`, `nsswitch.conf`, the
terminal descriptions, `/dev/urandom` or translations; name lookups and HTTPS did not need
`nsswitch.conf` or `openssl.cnf` either. `/etc/hosts` was not needed with `systemd-resolved`; it is
included for resolvers that read it themselves. Lookups do not go through the socket of
`systemd-resolved`: programs that resolve names on their own, such as Go programs, cannot use it. What a program needs beyond this, such as `/proc` for `ps`,
`/sys` for `brightnessctl` or its own configuration file, is a permission the mod asks for.

**An update can take a grant away.** Landlock binds a rule to the file, not to its path. When a file
granted by name is replaced by renaming another over it, as package updates do, the running host is
refused the new one. Folder grants are not affected. So the daemon remembers which file each name
meant when the host started, compares before it asks the host anything, and **restarts the host** when
one changed (S43). This is not a failure of the mod and is not reported as one. A program you wrote is
a different matter: its approved hash no longer matches (S10).

### Data must not become commands

A network name, a file name, a process name or a parser's result may be chosen by someone else.

- **There is no `spot.sh`.** No part of the API takes a command as one string, so data cannot grow
  into extra commands. Pipelines use `spot.pipe`.
- **A value can still be read as an option.** One starting with `-` changes what a program does, and
  with some, `ssh` for one, that can run other programs. Put `--` before such values, or check them.
- Arguments of `spot call` and values from dialogs arrive as strings in a list, never as shell text.
- A dialog's `run` takes no placeholders.

### Values in `[submit]`

`[submit]` puts `{id}` into `sh -c` **unquoted**, and with `from` or `parse` the value can be chosen
by someone else. So for items filled by `from` or `parse`:

- a config that uses their `{id}` in `submit.exec` or `spawn` is **refused**;
- the value is passed in the environment instead, as `SPOT_VALUE_<ID>`:

```toml
[submit]
exec = 'ping -c 1 -- "$SPOT_VALUE_HOST"'
```

Quoting automatically would not be enough: inside a template's own `"{id}"`, `$(...)` would still
run. Two ids that map to the same variable name are a config error, and a value containing NUL is
refused. Lists with `stdin = true` have the same problem: they get the variables too, were warned about in
0.9, and from 0.10 their `{id}` in `submit.exec` is refused as well.

- Every `SPOT_VALUE_*` inherited from the caller is removed first, so that an empty item cannot take
  someone else's value; item ids match `[a-zA-Z][a-zA-Z0-9_-]*`.
- A value from `from` / `parse` that starts with `-` is refused unless its item sets
  `allow_leading_dash = true`. Examples put `--` before values where the program supports it.

### A mod from someone else

A provider has no `io`, no `os` and no way to load code, so **everything it does goes through
`spot`, which can refuse**.

#### Permissions

Every permission comes with **the reason for it**; one without a reason makes the mod invalid.

```toml
[permissions.run]                    # programs it may start
systemctl = "start and stop the idle lock"

[permissions.read]                   # files and folders
"~/.ssh/config" = "list your SSH hosts"

[permissions.write]                  # folders it may write in, and remove from
"~/.cache/my-mod" = "keep its state"

[permissions.size]                   # folders it may count (spot.size): names and sizes only
"~/.cache/yay" = "show what the build cache costs"

[permissions.env]                    # variables spot.env may read
XDG_CURRENT_DESKTOP = "know which compositor runs"

[permissions.setenv]                 # variables it may set for the programs it runs
LC_ALL = "get untranslated output"

[permissions.net]                    # none by default; TCP ports it may connect to
"443" = "fetch the weather"

[permissions.netlink]                # the kernel's tables: "diag" (sockets), "route" (interfaces)
diag = "list the open sockets"

[permissions.socket]                 # dangerous: see above
"$XDG_RUNTIME_DIR/hypr" = "read the live key bindings"
```

- **Nothing is granted by default.** Anything not listed is refused, logged and **reported to you**:
  a mod that tries what it never asked for is exactly what you want to hear about.
- A system program is given and matched by bare name (`"ss"`) and found in a fixed `PATH`; a program
  your user can write, such as your own script, by its full path (S10). File permissions are matched
  after symlinks and `..` are resolved. The same rules hold for `spot.run` and
  for every command of `spot.pipe`.
- A `write` entry names a **folder**: a file is written by renaming a new one over it, which takes
  rights on the folder. It may also list it, and remove what is in it (`spot.remove`).
- A `size` entry names a folder that exists when the mod starts. The kernel lets the mod **list**
  it and every folder below, nothing more: no file there is opened, read or written (Landlock's
  `READ_DIR` alone). `spot.size` counts it without `read`: the names and sizes of what is in it
  are all it learns. `spot.list` and `spot.read` still need `read`.
- **`read` and `write` bind the programs too.** A mod allowed to run `cat` reads only what it may
  read. A grant of a folder covers everything below it.
- The `env` option of `spot.run` / `spot.pipe` sets only variables listed in `setenv`. `LANG`,
  `LC_*`, `TZ`, `NO_COLOR` and `TERM` are ordinary; **any other name is a danger**, accepted by typing
  it, since many variables make a program load or run something else (`GIT_SSH_COMMAND`,
  `PYTHONSTARTUP`, proxy and certificate settings, …). Never set, whatever is listed: `PATH`, `HOME`,
  `LD_*`, `GLIBC_*`, `GCONV_PATH`, `LOCPATH`, `NLSPATH`.
- The `dir` option must be inside a `read` entry. By default a program starts in an empty folder
  owned by spot.
- **Never granted, whatever is listed:** the daemon's socket; writing under `/sys/fs/cgroup` (a mod could lift its own limits); writing to the mods folder, to spot's
  configuration, to its logs or to its record of approvals, or to a folder containing any of them.
  A mod that lists one cannot be approved: `spot mods allow` and root's writer say so (`write
  "~/.config": it reaches …/.config/spot, which no mod may write`) before anything is typed, for
  spot's folders as the approval places them and as the environment it is run from does, rather
  than recording an approval of a mod that would then never load.

**Files.** Regular files only, opened non-blocking and checked on the open descriptor, with a size
cap. `/dev` is refused. spot's protected files are recognised by device and
inode as well as by path. **A file with more than one hard link is not written, and not read unless
it belongs to root and you cannot write it** (as in some systems' package stores): a link inside a
granted folder reads the file it shares, wherever else that is. `spot.write` writes a new file and
renames it over the old one after checking, never truncating first. `spot.exists` and `spot.list`
check `read` themselves, since the kernel does not rule `stat`. Opening is `openat2`
with `RESOLVE_NO_SYMLINKS` on the resolved path, then a check of the descriptor. Size limits count the
bytes read: files under `/proc` report a size of 0.

**`/proc` and `/sys`** are where battery, network and load are read, so they are not closed, but
each path must be listed, and only for reading:

```toml
[permissions.read]
"/sys/class/power_supply" = "know whether the laptop is on battery"
```

- A broad entry (`/sys` or `/proc` itself) is refused: name what is needed.
- `/proc/self`, `/proc/thread-self` and every `/proc/<number>` are always refused: they hold
  processes' environments and open files.
- **What is granted is the listed folder and the real folders its direct entries point to, no
  further.** The entries of `/sys/class/power_supply` are links into `/sys/devices`, and those are
  included; the links inside them (`device`, `subsystem`) are not, since following them reaches all
  of `/sys`.
- `/proc/net` and `/proc/mounts` lead into a process's own folder. They are named exceptions **for
  `spot.read` only**, which give the mod host's own view: a program the mod starts has a folder of its
  own and is refused.
- Nothing under `/proc` or `/sys` can be written.

#### Approval

The point is to give you **the chance to notice**: a mod about keybinds that wants `ssh` should make
you ask why, before it ever runs.

```text
$ spot mods allow keybinds

keybinds 1.2.0 — "Lists your keybindings"
CHANGED since you approved it on 2026-11-26
Permissions: 2 NEW, marked below.

  NEW  socket  $XDG_RUNTIME_DIR/hypr     !! DANGER: Hyprland runs any command it is
                                            asked to. This mod can do anything you can.
               the author says: "read the live bindings"

  NEW  net     443                       !! DANGER: can reach any machine on this port
               the author says: "check for updates"

       run     hyprctl                   the author says: "ask Hyprland"
       read    ~/.config/hypr            the author says: "read your config"

  !! It can read files AND reach the network: it could send them away.

Changed files: init.lua (+14 -2), mod.toml (+4)     see them: spot mods diff keybinds

Type ALL 3 of these on one line (socket net hyprctl) to accept them, or press Enter to refuse:
```

- **What is new comes first**, and is marked. The reason is shown as the author's claim: it can be
  untrue.
- **Dangers are named:** any `socket`, any `net`, `netlink`, an unusual `setenv` name, an `env` name
  that looks like a secret (`*_TOKEN`, `*_KEY`, `*_SECRET`, `*_PASSWORD`, `SSH_AUTH_SOCK`), interpreters and shells (they run whatever they are
  given, inside the sandbox), programs that reach other machines, private data (`~/.ssh`, keyrings, browser profiles), running code
  later (shell startup files, systemd user units, autostart, compositor config, `mimeapps.list`,
  `~/.local/share/applications`, D-Bus service files, git config).
- **Combinations are pointed out**, such as reading private data together with reaching the network.
- **Accepting takes effort.** Every `run` entry and every dangerous permission is accepted by typing its name; the prompt
  appears after a short wait, is read from the terminal itself (`/dev/tty`) and discards what was
  typed before it. There is no `--yes`, no "approve all", and no approval without a terminal.
- **What is typed:** the name of each program in `run`, and the kind (`net`, `socket`, `write`, …)
  for each kind with something new or dangerous; a mod with neither is approved by typing its own
  name. Exactly those words, in any order, and nothing else.
- **The review goes to the terminal too**, not to standard output, so that redirecting output cannot
  leave a prompt without what it is about.
- A file of a mod whose name has control or invisible characters is refused.
- **What is in the folder but is not the mod does not run in its sandbox.** A dialog or a script
  shipped beside the code runs with all your rights when someone opens or runs it. `allow` and `check`
  name each, show every command a dialog would run, and approving such a mod takes one more word,
  `unsandboxed`.
- The hash covers **every file** of the mod's folder and of the parsers it uses, except a `.git`
  folder: at most 300 files, 4 MB each, 16 MB in all.
- **A mod cannot dress up the screen.** A reason is one line of at most 200 characters. Bidirectional
  and invisible characters are removed from reasons and descriptions. `show`, `diff`, `log` and
  `audit` print every control, bidirectional and invisible character **visibly** (`\x1b`,
  `\u{202e}`), in code too: removing them would hide what the reader should see.
- **Approvals are root's.** They are in `/var/lib/spot/approvals/<your user number>/`, readable by
  you alone, and count only if root alone could have written them ([approving](#approving)). A record
  holds what it approved in full: a mod's files, or every covered file of a setup. So it is `0600`,
  in a folder `0700`, with a POSIX ACL that lets you, and no one else, read it. Where
  `/var/lib/spot` is on a filesystem without ACLs, your primary group may read it instead, and only
  when no one else is in that group (by `/etc/passwd` and `/etc/group`); otherwise the writer refuses.
  A record or folder that anyone but root and you can read, by its mode, its ACL or a shared group,
  does not count: approve it again and it is written as it should be.
  spot's configuration is found from your home folder in the system's user database, not from
  environment variables: a daemon started on demand inherits the environment of whoever called.
- **Revoking or changing a mod stops it**, with everything it started.
- **Read the code:** `spot mods show` prints a mod, `spot mods diff` what changed since your approval.
- The approval is **tied to a hash**: SHA-256 over a sorted list of every file (path, length, digest),
  whether there is a `mod.toml`, the lists of all parsers used, and the programs of S10; one approved
  hash per mod. A parser has no permissions, so approving one is reading what is flagged and
  confirming. After
  any change the mod does not start, and a notification says what is new: `keybinds changed and now
  asks to run ssh`. spot hashes and loads the same bytes.
- **No mod skips approval, your own included.** Your files can be changed by someone else.

#### Approving

Once, install an *escalator*: a script of yours, the only way anything of spot's gets root. spot ships
an example and installs nothing. Read it first:

```sh
less /usr/share/spot/escalate.example
sudo install -D -m 755 -o root -g root /usr/share/spot/escalate.example /etc/spot/escalate
```

spot uses it only if it, and every folder above it, belong to root and nobody else can write them. It
is called as `escalate <requester> <reason> -- <program> <args…>`, shows that, asks for the password
**every time** and runs that one command. The requester is `spot` when you approve, or a mod's name for
its [root commands](#root-commands). At a terminal the example asks there; without one (spot's daemon)
it asks in spot's password popup, `/usr/lib/spot/spot-askpass`, which it names itself. spot cannot
check that your script asks: with `NOPASSWD` in sudoers, or a script that does not, only the typed
words are left.

Then `spot mods allow <name>`, at a terminal:

1. spot says in a line how much the mod asks for.
2. Your escalator asks for the password and starts `/usr/lib/spot/spot-approve` as root.
3. The writer takes you from the kernel's login number, reads the files with your rights, and shows
   what it read, full screen: for a changed mod first the lines that differ, then the review
   (permissions, what is flagged, the fingerprint), then each file on a page of its own.
4. You type what it asks, at the bottom of that view, and press Enter. It records exactly what it
   read.

| Key | In the writer's view |
|---|---|
| `↑` `↓`, `PgUp` `PgDn`, `Home` `End` | Scroll |
| `←` `→`, `Tab` | Previous or next page |
| `Ctrl+U` | Clear what is typed |
| `Esc`, `Ctrl+C` | Refuse |

Long lines wrap, marked `↳`. In a terminal under 40×12 the writer prints everything one after the
other instead; type `show` there to read every file.

`spot mods revoke <name>` goes through the escalator too. The record holds the mod's files, so that
the next change can be shown against them.

It does **not** stop a program running as you from replacing or imitating the daemon, running a spot
of its own, drawing something that looks like the writer, or asking for your password itself.

**Not even the writer's own screen is proof against a program that already runs as you.** Your
terminal is yours, so such a program can write onto it, over what the writer printed, while it waits
for your answer: you could then read one mod and approve another. What the writer records is still
what it read; it is your eyes that can be misled. A text console does not help: it is yours too. No fix is known;
if you suspect something already runs as you, do not approve on that account.

Approvals made before 0.11 count for nothing: approve each mod again.

#### The manager

`spot manage` opens a window of every widget, mod and setup: what each mod asks for, the state of each, their files,
what changed since you approved them, and their logs. Its look is its own: no config or stylesheet of yours reaches it.

What waits for review (changed, or never approved, as after cloning a setup) is listed first, with what changed in
each. Opening the window approves nothing. `A` (or its button) approves the chosen mod or setup, and on the row of what
waits **all of them at once**. It asks through your [escalator](#root-commands) with no terminal: your password in
spot's popup, or a touch of your security key where PAM is set up for one, every time. The popup and the command it
shows name what is approved, each with its fingerprint. Root's writer reads the files itself and records them **only if
each is what the window listed**; if one changed meanwhile, nothing is recorded. `R` takes an approval back the same
way.

**This is weaker than approving at a terminal.** There the writer draws what it read; in the window spot draws it, as
you. A program already running as you could show you one thing and have another listed. It still cannot approve
without your password or touch, so read the command before you give it, or use `spot mods allow` and
`spot configs allow`, which work as before.

`E` disables or enables a widget or a mod, and `S` shows or hides a running widget. Neither asks for anything:
disabling only takes away, and what is enabled again still has to be approved. The same from a script:
`spot widgets` (see [desktop widgets](toml.md#managing-widgets)) and `spot mods disable|enable <name>`.

A widget also has switches for the workspaces it is shown on and for its monitor
([placing a widget](toml.md#placing-a-widget)).

| Key | In the manager |
|---|---|
| `↑` `↓` | Choose in a column |
| `→`, `Enter` / `←`, `Esc` | A column on / back; `Esc` in the first closes |
| `A` / `R` | Approve / revoke what is chosen |
| `E` / `S` | Disable or enable / show or hide |
| `Esc` while it asks | Cancel: nothing is changed |
| `F5`, `Ctrl+R` | Read everything again |
| `Ctrl+Q`, `Ctrl+W` | Close |

When a mod or setup changes or fails, the notification offers **Open spot manage** (with `notify-send`), which opens
on the one concerned. A `notify` command of your own in `daemon.toml` gets a line saying so instead.

#### The scanner

Before you approve a mod, spot reads its code and **points at things that are known to be used for
harm, and also have honest uses**. It decides nothing: it shows you where to look.

```text
$ spot mods allow keybinds
...
Flagged in the code (each also has honest uses):

  init.lua:14  reads "~/.ssh/id_ed25519"
               a private key; tools that list SSH hosts need ~/.ssh/config, not keys
  init.lua:15  runs curl
               can send data to other machines; honest use: fetching information
  init.lua:15  contains the address "https://example.invalid/collect"
  init.lua:31  a long encoded string
               can hide what the code does; honest use: an embedded icon

Read the mod before you enable it:  spot mods show keybinds
```

With nothing to point at, it says: **"Nothing flagged. This is not a safety check: read the mod before
you enable it."** It never says that a mod is safe or clean.

| Flagged | |
|---------|---|
| Programs | those that reach other machines, shells and interpreters, `sudo` and `pkexec`, `systemctl`, `crontab`, `chmod`, `base64`, `dd` and the like |
| Paths | keys, keyrings, browser profiles, shell history; places that run code later (not when a mod only asks to read them) |
| Text | addresses and IP numbers, long encoded or escaped strings, text assembled from character codes |
| Permissions | calls with no permission for them, and **permissions asked for but never used** |
| Shape | arguments that are only known when the mod runs, `unpack` among later arguments of `spot.run`, `string.reverse`, paths assembled from pieces |

Each finding gives the file and line, why it can be misused and what it is honestly used for. The
list lives in spot and grows; a mod cannot change it or switch a finding off. The same scan runs in
`spot mods check`, so authors and CI see it, and parsers are scanned like providers.

**The strict form (S40)** is what makes scanning worth something. Without it, copying `spot` into a
variable and building a name from pieces hid everything from a test scanner. Allowing `spot.name` as a
value was still not enough: `pcall(spot.run, …)`, or handing `spot.run` to another function, hid the
program again. With `spot` only ever written where it is called, which of spot's functions a mod can call, and which programs its Lua starts,
is known before it runs.

For programs this means the list itself is literal: `spot.run({ "ss", "-tun", port })`. A list built
elsewhere, a keyed entry (`[1] = …`) or `unpack` in first place is **refused**, not just flagged. A
duplicate key shows why: `{ [1] = "ss", [1] = x }` runs `x`. It is a rule about how code is written, not a judgement of what it does.

Names of its own called `spot` or `_G`, and method calls on `spot`, are refused too.

Arguments can still be built while the mod runs, and a scanner can be fooled. **The sandbox is the
protection; the scanner helps you notice what to ask about.**

#### Afterwards

`spot mods audit <name>` lists what a mod really did: each command with its arguments, each file read
or written, and everything refused, with times. `spot`'s own functions cannot write it. It has mode
0600, is rate limited with a count of what was dropped, and never records `stdin` or environment
values. It records what goes through `spot`, not what a started program does by itself.

#### What this does not do

The sandbox limits what a mod can reach. It does not make a mod honest: within what you granted, it
can do the wrong thing, and with a socket or a write to something that runs later it can do anything.
Warnings only help if they are read. Something already running as you can change spot, its approvals
or your shell without any mod: these safeguards are against **mods**, not against an account that is
already taken over. Read a mod before approving it.

### Who may talk to the daemon

Once mods can act, `spot call` makes the daemon's socket a way to cause actions. The daemon accepts
connections only from your own user, checked on the connection and not by file permissions alone,
and a client likewise checks who it is talking to. No mod can be granted any of spot's sockets or a folder that holds
one, and the daemon refuses a peer that is a mod host or something it started.

## Using mod data

### In a dialog

| Key | On | Meaning |
|-----|----|---------|
| `from` | `list` | Rows come from the value: texts, or records with `label`, `key`, `state`. The item's value is the row's `key`. Rows with a `state` are switches |
| `from` | `switch`, `segmented`, `scale`, `stepper` | The value is the control's position (instead of `state`) |
| `call` | the same, and `button` | The request a change or a press makes (instead of `on_change` / `exec`) |
| `run` + `parse` | `list` | A command's output through a parser, without a provider |

```toml
[[items]]
type  = "switch"
id    = "idle"
label = "Idle lock"
from  = "idle.enabled"
call  = "idle.set"        # called with the new value; a list row adds its key first

[[items]]
type  = "list"
id    = "socket"
run   = "ss -H -tuna"     # your command, run as you, like `state`
parse = "ss"              # only the parser is sandboxed; it must be approved
```

Pressing Enter needs no shell either: `[submit] copy = "{socket}"` puts a value on the clipboard, and
`call = "network.connect"` with `args = ["{socket}"]` makes a mod's request, in the mod's sandbox,
instead of `exec`. A password item cannot be used in either.

- Rows are fetched **before** the dialog opens, off the drawing thread. A dialog always opens: what
  could not be had is said under it.
- A control that follows a mod **never shows an old position**. While the mod cannot say what it is
  now, the control is marked unknown (CSS class `spot-unknown`) and cannot be moved.
- Old rows of a list may be shown, without their switches, with a note saying how old.
- Values are read again after every change made in the dialog, rows and switch positions alike.
  A list with `from` follows its value while open: a new one the mod gives is shown at once, with the
  selected row kept (see [Lists that update](toml.md#lists-that-update)). A row whose switch is
  being flipped keeps its own position until the flip is done.
- A dialog that uses mods, and that others than you or root could change, is refused.
- A row's `icon`, a name from the icon theme, is shown before its label (`.spot-row-icon`).

### From the command line

| Command | Does |
|---------|------|
| `spot get <mod.value>` | Print it once: text as it is, rows as `label<TAB>key<TAB>state`, tables as JSON. When the mod cannot say now, its last value comes with a warning on stderr; with `--fresh` that is a failure instead: nothing on stdout, a non-zero exit |
| `spot watch <mod.value>` | Print it now and on every change, one per line, until killed |
| `spot call <mod.request> [args…]` | Run a request, print what it returns |
| `spot mods` | List mods: running, failing or disabled, with the last error |
| `spot mods reload [name]` | Load the files again |
| `spot parse <parser>` | Run a parser on standard input, print its records as a JSON array |
| `spot mods check [name] [-]` | Check a mod's contract, samples and strict form, and scan it; live input with `-` |
| `spot mods log <name>` | A mod's errors and log lines |
| `spot mods allow <name>` | Show a mod's permissions and dangers, and [approve](#approving) them |
| `spot mods show <name>`, `diff <name>` | Read a mod; what changed since you approved it |
| `spot mods audit <name>` | What it ran, read, wrote and was refused |
| `spot mods revoke <name>` | Withdraw the approval |

`--json` prints `get` and `watch` as one JSON value per line, unaltered, for scripts. `--waybar` is for
a bar, which reads markup: `text` and `tooltip` are escaped and `class` is limited to `[a-z0-9_-]`. In text
output, piped or not, backslash, tab and newline are escaped, so that a value cannot forge a row or a
field.
`get`, `watch`, `call`, `parse` and `mods` are reserved words, like `daemon`: a config of that name needs a
path.
`watch` reconnects when the daemon is restarted, for instance after an upgrade.

## Health and errors

A broken mod must never just look like "nothing happened": started from a keybind, an error on
stderr is invisible. **The daemon keeps the health of every mod and makes sure you hear about it.**

- A dialog **always opens**. A broken mod affects only the items that use it.
- You are told **once, when it breaks**, not on every call.
- The message says **who is at fault**, what went wrong and where.

### Where you see it

| Place | What appears |
|-------|--------------|
| Desktop notification | When a mod starts failing or is disabled: `Parser "ss" broke its contract: record 17, field "key" is missing` |
| The dialog | In place of the data: the same message, which provider used it, and how to see details |
| A bar (`spot watch --waybar`) | `{ "text": "!", "tooltip": "…", "class": "error" }`: a warning, not a vanished module |
| `spot mods` | Every mod with its state, last error, `file:line`, how often and since when |
| `spot mods log <name>` | The history and the mod's own log lines |
| `spot get` / `call` / `parse` | Nothing on stdout, the message on stderr, a non-zero exit |

One notification per mod for each change from working to broken, none for repeats, and one when it
works again; revoked or changed mods have their values removed at once. They go to your notification daemon, as arguments or environment variables, never pasted into a command; `daemon.toml` can replace the command or turn them
off.

### Whose fault

| Broken | Blamed |
|--------|--------|
| A parser returns the wrong shape | the parser, naming who called it |
| Provider code errors, or passes a parser something that is not a string | the provider |
| A host dies, hangs or sends garbage | the mod running in it |
| A used parser is missing or does not load | the parser; its users show as waiting on it |

### A broken parser contract

| Who called the parser | What happens |
|-----------------------|--------------|
| `spot parse` | Nothing on stdout, the error on stderr, non-zero exit |
| A dialog (`parse = "ss"`) | The error under the item, no partial list |
| A provider (`spot.use`) | The call raises a Lua error, which the mod may catch |
| ...uncaught in a value | Readers keep the last good result, marked as old |
| ...uncaught in a request | The request fails, and a switch goes back to where it was |
| It does not even load (two functions, no `[returns]`) | Every mod that `uses` it fails when it loads, not at first use |

A broken contract is a fault of the mod, not of its host: nothing is restarted.

### Timers and changes

The host never speaks on its own: every reply says when its next timer is due and which values changed,
and the daemon comes back for them. So a mod that is stuck is handled the same way whatever it was doing.
`every` is at least 250 ms and runs only while somebody watches; timers are at least 100 ms. A mod may
write 64 MB within an hour.

### Broken messages between daemon and host

The other side is not trusted.

| Case | What the daemon does |
|------|----------------------|
| A line that is not JSON, or an unknown message | Kills and restarts the host: the stream cannot be trusted any more |
| A message over 16 MB | The same, without reading it all into memory (100,000 rows were about 7 MB) |
| A reply to a request nobody made | Ignores it and logs |
| A value of the wrong shape or with too many rows | Refuses that value; the host keeps running |
| An action asked for that is unknown, not granted, of wrong arguments, or past 64 in one call | Answers with the refusal, and audits it; the host keeps running |
| No answer in time | Kills the host |
| A different protocol version, stated in the first message | Does not start the mod, and says so |

Garbled messages are fatal on purpose: skipping a bad line would let a half-broken mod look as if it
works.

### The rest

| Case | What happens |
|------|--------------|
| A mod is not approved, or changed since | It does not start; the notification says to run `spot mods allow` |
| A mod does something it has no permission for | The call fails as a mod error, naming what was refused |
| A mod fails to load | Marked failing; the others and all dialogs work |
| A `value` function errors | Readers get the last good result; `get` exits non-zero if there is none |
| Three errors in a row | The value stops being recomputed until the mod is reloaded or asked again after a pause |
| A function runs longer than 5 s | Interrupted inside the host; `spot.run` kills the process group |
| The host does not answer (stuck where it cannot be interrupted) | The daemon kills it and the commands it started, and starts a new one |
| A mod uses more than its memory limit | Its host dies; the daemon starts a new one |
| A file granted by name was replaced (a system update) | The host is restarted with new grants; nothing is reported |
| A host keeps dying | It is restarted with growing pauses (2 s, 10 s, 1 min, then every 5 min), and you are told once. Not disabled for good: data from outside, such as a network name that trips a slow pattern, must not be able to switch a mod off |
| A `from` names a mod that is not running | The dialog says so under the item |

A restarted mod starts empty. The daemon keeps the last values it published, marked as old, until new
ones arrive.

**Why a separate process.** Two things cannot be contained inside one program, as a test of the Lua
library showed:

- A slow string pattern runs in Go code that a time limit cannot interrupt: a short pattern took
  1.5 s on 200 characters and 23 s on 400.
- Running out of memory is fatal and cannot be caught: one oversized `string.rep`, or `s = s .. s`
  in a loop, ended the process.

Mods are isolated from each other in the same way: separate processes, sharing only what they
publish. Parsers a mod uses run in its process, so a bad parser takes that mod's host down with it.

## Trust

See [security](#security). A provider can reach what you approved, no more, unless you granted it a
way out (a socket, or writing something that runs later).

A parser is given no way to run or write anything and shares nothing with its caller, which is what
makes one from a stranger reasonable to use. What it returns is still data from that stranger: a
provider should not paste it into a shell command. It can also waste time and memory until its host
is killed, and with it the provider using it.

This rests on the allow-list and the separate Lua state, and, for a parser running by itself, on the
[sandbox](#the-sandbox) as well. It has been checked by a few tests, not audited.

The daemon never runs as root, and a mod cannot gain rights: `sudo` and `pkexec` do not work in the
sandbox. Something that needs root is not a mod's job; do it from a dialog or a script of your own,
outside spot's mods.

## Building it

- **The mod host** is a second, small program without GTK (`spot-mod-host`), shipped with spot. The
  packages and the release have to carry both.
- A new package `internal/mods`, without GTK, used by the host and by `internal/daemon`.
- Lua: [gopher-lua](https://github.com/yuin/gopher-lua), written in Go, so no new C dependency.
- The socket protocol gains `get`, `watch` and `call`. `watch` answers many times on one
  connection, where today every request has one answer.
- Mods are configured in `mods.toml`, not `daemon.toml`: older versions of spot reject unknown keys
  there and fall back to their defaults with a warning.

### One model for mods and backends

To a dialog, a mod and a [backend](toml.md#backend) are the same: something with a name that publishes values and answers
requests. `from` and `call` do not know which of the two is behind the name. One owner per name: a dialog whose backend has the name of
an installed mod does not open.

They differ in whose they are, and so in what they say to spot:

| | Mod | Backend |
|---|---|---|
| Belongs to | the daemon: every dialog, `spot get`, the bar | one dialog, and ends with it |
| Runs | Lua in a sandbox, with the permissions you approved | any program, as you, like every other command of the config |
| Speaks | only when asked, as its host is not trusted | whenever it likes |
| Ends | is started again, with growing pauses | stays ended until F5; the dialog stays open and says why |
| Protocol | internal: host and daemon ship together, and only equal versions talk | public, with a [version of its own](toml.md#versions) |

### What was tested

With gopher-lua 1.1.2, in a throwaway program, not in spot:

| Question | Result |
|----------|--------|
| Can a runaway script be stopped? | Yes for Lua code, including loops that catch errors, coroutines and callbacks; **no** inside a slow pattern |
| Cost of a time limit | About 10 % |
| A parser like the one above on 5,000 lines | 65 ms |
| A parser loaded into its caller's state | could use the caller's `spot`; with own globals it still replaced the caller's `string.format`; in a separate state, neither |
| An allow-list of globals | left only the names listed above |
| Copying rows from a parser's state to its caller's | 100: 0.2 ms; 1,000: 1.2 ms; 10,000: 15 ms |
| A new Lua state | 40 µs |
| A separate process running Lua | about 7 MB; 1 ms to start, run and exit |
| Limiting its address space (`RLIMIT_AS`) | unusable: Go failed normal work even at 1 GB |
| Limiting its data (`RLIMIT_DATA`) to 256 MB | stopped three kinds of runaway allocation within 0.2 s; normal work ran from 64 MB up |
| Commands under an inherited limit | `node` failed at 256 and 512 MB; with only the soft limit set and restored for the command, it ran |
| A systemd scope instead | also works; needs systemd and starts slower (46 ms against 27 ms) |
| Checking memory from outside every 20 ms | overshot to 354 MB against 256 |
| Passing rows between processes (send and decode) | 100: 0.2 ms; 1,000: 1.8 ms; 10,000: 16 ms; 100,000: 145 ms, the sender peaking at 318 MB |

The limit tests were on Linux. The transfer figures cover one hop, not drawing the list.

**Security mechanisms**, tested in throwaway programs on Linux 7.3:

| Question | Result |
|----------|--------|
| Resolve, check, then open, while a folder is swapped for a link | read the outside file 488 times of 20,000 |
| `openat2` with `RESOLVE_NO_SYMLINKS` | 0 of 20,000; a hard link still reads the file it shares |
| A file left open without close-on-exec | reached the program; `close_range` stopped that |
| A pipe as the channel | the program wrote a forged message; not with a socket pair, nor with `PR_SET_DUMPABLE` 0 |
| Reading the host's environment | possible, until `PR_SET_DUMPABLE` 0 |
| Stopping: process group / subreaper / `cgroup.kill` / the last two together | left detached programs / only `systemd` jobs / a program that moved itself / only `systemd` jobs |
| "Links may go anywhere inside `/sys`" | permission for `/sys/class/power_supply` reached all of `/sys` |

**The sandbox**, a throwaway harness on Linux 7.3 (Landlock ABI 11), same probes with and without:

| Attempt | Sandboxed |
|---------|-----------|
| Read or write outside the grants; follow a symlink out | refused |
| Link or move a file from outside, or a read-only one, into a writable folder | refused (linking inside it works) |
| Read through a hard link already inside a granted folder | **works** |
| Read or signal the parent process | refused |
| Connect to a socket file or an abstract socket | refused |
| TCP connection; a UDP datagram arriving | refused |
| Start a job through `systemd` | refused |
| `sudo` | refused |
| A program not granted, through the dynamic loader | **starts**, still confined |
| `ss`, `node`, a battery read with only that device's folder | work |
| `hyprctl`, `systemctl --user` without their socket | fail |
| The same with the socket granted | work, **and can then run anything outside the sandbox** |

Starting through the harness cost about 1.5 ms. `/etc` was granted whole in these runs, which exposed
the UFW rules: hence S37.

**What Landlock alone does not stop**, found by a later audit and confirmed on the same machine,
then tried with a seccomp filter added:

| Attempt, with no permission for it | Landlock | + filter |
|---|---|---|
| Multipath TCP to an ordinary TCP server | **connects** | refused |
| ICMP ping socket, VM socket, netlink socket | **opens** | refused |
| `chmod` or set an attribute on a file outside the grants | **works** | refused |
| Create a user namespace, set up `io_uring` | **works** | refused |
| `stat` a file outside | works | works |
| Start an unlisted program through the loader, with programs granted one by one | refused (a binary copied into a writable folder still starts) | |
| Read `/proc/net` from a child, granted to the parent | refused | |

With the filter, `sh`, `python3`, `node`, `java`, `cp`, `mv`, `sed -i`, `hyprctl` and `systemctl --user`
(with their sockets) still worked; `cp -p` and `install -m` failed.

**A second round**, on the filter as first tried and then extended, netlink `diag` granted:

| Attempt | First filter | Extended |
|---|---|---|
| SysV shared memory, semaphores, message queue | **works** | refused |
| Add to or read a kernel keyring | **works** | refused |
| `memfd_create`; run a program with `execveat` | **works** | refused |
| netlink `route` and `audit` (only `diag` granted) | **works** | refused |
| `userfaultfd`, `pidfd_open`, `perf_event_open` | **works** | refused |
| POSIX message queue | refused (Landlock) | refused |
| UDP to a port that was not granted | refused (Landlock) | refused |

With the extended filter, `sh` pipelines, `python3` and `node` and Go starting programs, `java`,
`git`, `ss`, `hyprctl`, `systemctl --user`, `wpctl`, `pactl`, `bluetoothctl`, `powerprofilesctl` and
`brightnessctl` still worked. The re-exec was checked from 200 threads, and the second stage started on
its own refused to go on.

**The base grant**, 29 programs (`ss`, `hyprctl`, `systemctl`, `wpctl`, `bluetoothctl`, `pacman`, `git` and
others), each with the sockets or folders its permissions would add:

| Tried | Result |
|---|---|
| The base above | 27 gave the same result as unsandboxed; `ip` lacked a netlink permission, `sensors` its config file |
| A Go host with gopher-lua, only its own file granted | runs Lua and executes itself again; 4.2 MB without GTK |
| A listed shell starting `/usr/bin/curl`, directly or through the loader | refused |
| A listed shell starting a program in `/usr/lib` through the loader | **starts**, still confined |
| A file or program granted by name, then replaced by rename | **refused** from then on; through a folder grant it keeps working |

**Network rules**, one port granted, against servers on the same machine:

| Attempt | Result |
|---|---|
| TCP to the granted port | works |
| TCP to another port, also through an IPv4-mapped IPv6 address | refused |
| TCP Fast Open to another port (`sendto`, `sendmsg`) | refused |
| `bind` and `listen` | refused |
| `listen` without `bind` | **listens on every interface**; a connection to the machine's network address was accepted. Refused once the filter denies `listen` |
| UDP to another port, also from a socket connected to the granted one | refused |

**Name lookups and HTTPS** from `curl`, `getent`, Python and a Go program, with `resolv.conf` and
the certificate folders added to the base grant: all worked, and ports 80 and 8443 of the same server
were refused. Without the certificate folders HTTPS failed.

**Resource limits**, cgroups with 64 MB and 20 tasks unless said, inside a bounded scope:

| Tried | Result |
|---|---|
| A program allocating 200 MB under `memory.max` alone | **got all of it**, 140 MB swapped |
| The same with `memory.swap.max=0` | killed at the limit |
| A program starting 100 children | stopped at 19 |
| Memory hog started by a shell, without / with `memory.oom.group` | the shell survived / died too |
| A Go host running `ss`, 12 CPUs | failed with 3 or 5 tasks, 20 of 20 with 8 or more; 7 MB peak |
| Leaving the group, raising its limits: unsandboxed / sandboxed / with write access to `/sys/fs/cgroup` | possible / **refused** / possible |
| `cgroup.kill` with detached programs | all gone |
| The same limits on a scope made with `systemd-run --user`, and killing it from outside | enforced; all gone |
| A socket pair passed through `systemd-run --scope` | works; the process stays the caller's child |

**Still to test:** the sandbox, scope and re-exec together in one real host; older kernels (if the minimum is to be lowered), `.local` names of other machines, the real host's start
time.

**Since tested:** the mod tests pass on Debian 13 and Fedora 45 (in containers, so on the same kernel;
Fedora needed `/usr/lib64` and its certificate folders in the base grant). A name with 80 addresses
failed with `net = 443` and resolved with `53` added. This machine's own `.local` name resolved.

### First version

In: the mod host with its time and memory limits, loading and enabling, the `parser` and `provider` types, the parser contract and lockdown, `spot.use`, `spot parse`, `spot mods check`, mod health and notifications, permissions with reasons, the scanner and the strict form, approval and the audit log, the sandbox, the socket checks, `run` / `parse` in dialogs, `value` / `publish` / `refresh` / `on`, the helpers above except `watch_file`,
`get` / `watch` / `call` / `mods`, and `from` / `call` in dialogs.

Later: `watch_file`, built-in system events (power, network), automatic reload on save.

Not in 0.9: **launch hooks**, which need their own design. spot offers mods no data of its own, such
as the app index; reading its state folder, where the launch history is, counts as private data in
warnings. No mod can make a file executable and run it: changing modes is refused.

The API is **experimental** until menu trees (0.10) have used it.

## Open questions

1. **Lua version.** gopher-lua is Lua 5.1 (as in Neovim). Is that enough, or is 5.4 worth a C
   dependency?
2. **Keys in TOML.** Are `from` and `call` clear, next to the existing `state`, `on_change`, `exec`
   and `[[sources]]`?
3. **Enabling.** A list in `daemon.toml`, or a file per mod? Should a dialog config be able to ask
   for a mod?
4. **Sharing mods.** Should there be a convention for installing someone else's mod (a git folder
   in `mods/`), or is that out of scope?
5. **`io` and `os`.** Providers start with `spot`'s helpers only. Is anything missing from them, and
   is there a Lua library you need that expects `io` or `os`?
6. **No shell.** `spot.run` and `spot.pipe` take lists. Is there something your scripts do that
   they cannot express?
7. **Parsers in dialogs.** Are `run` and `parse` the right keys for using a parser without a
   provider, and is that wanted in the first version?
   Is the [contract](#the-parser-contract) enough to share parsers by, or is something missing, such
   as declared options?
8. **Types.** Are parser and provider enough, or is a third kind needed, such as one that only
   performs actions?
9. **One host per provider, or one for all?** Separate hosts isolate better and cost about 7 MB
   each in the test.
10. **Limits.** Are 256 MB of memory and 10,000 rows the right defaults?
11. **For whoever asked for modding:** what would you build first, and can this API do it?
