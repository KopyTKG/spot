# spot as a framework: menus and mod levels

> **Draft.** Menus are released (0.10); root-owned approvals are released (0.11); setups, the
> manager, built-in actions and root commands are released (0.12); **the rest is not built.** What was decided on 2026-11-28 is
> marked **decided**; the rest is open.
> It builds on [`modding.md`](modding.md) and covers [0.10, menus](https://github.com/KopyTKG/spot/issues/25).

## The goal

A repository holding a whole desktop setup (menus, dialogs, bar modules, mods) that someone else can
clone, read and make their own. As few shell scripts as is sensible.

**For now:** two users, both on Arch with Hyprland. The repositories are public, so the design assumes
strangers will run them, but nothing is built for other systems until somebody needs it.

## What has to be said first

1. **A config is a program.** `exec` in a dialog runs as you, with no sandbox and no approval. So will a
   menu entry. A cloned setup's configs can do anything a shell script can.
2. **An `install.sh` is a program** too. Whoever runs one from a repository has trusted it completely,
   before spot is involved.
3. So neither mod levels nor fingerprints make a cloned setup safe. What they can do is: keep one mod
   within what it says, and stop what **changed** after you looked at it.
4. **One unsandboxed mod ends every promise.** It runs as you. Even with approvals only root can write,
   it can replace the daemon that reads them, or imitate its dialogs.

Approval must never claim more than this.

## What a script needs

From the 66 scripts of `hypr-setup`, by their headers and the commands they call:

| Group | Scripts | Answer here |
|---|---|---|
| Interactive terminal tools (installers, pickers) | 18 | stay scripts |
| Hyprland actions | 17 | 15 [built-in actions](#hyprland-actions-decided), from menus and mods; clipboard and emoji stay scripts |
| Services, devices, indicators | 11 | built-in actions |
| Data for a dialog or bar | 12 | mods, as today |
| Menus and glue | 8 | [menus](#menus-010), in part |

## Menus (0.10)

`arch-menu` is 507 lines: about twenty menus, a `case` for each, and window handling between them. As
TOML:

```toml
include = ["menu/*.toml"]            # decided: includes; relative to this file, below its folder only

[page.main]
title = "Menu"

[[page.main.entry]]
label = "Capture"
page  = "capture"                    # goes there; Back returns

[[page.main.entry]]
label    = "Update"
terminal = "fish -c update"          # opens in your terminal

[page.capture]
title = "Capture"

[[page.capture.entry]]
label = "Region"
exec  = "hyprshot -m region"

[page.remote]
from = "ssh.hosts"                   # entries from a mod
call = "ssh.connect"                 # picked entry's key goes to the mod
```

- One window; Back and Esc behave as they do between chained dialogs now. **Decided:** Back lands on the
  entry you came through.
- An entry does exactly one of: `page`, `exec`, `terminal`, `open` (a URL or file), `call`.
- **Decided:** typing shows the matches on the page first, then those on pages below it, with the path
  ("Capture › Region").
- A page from a mod is fetched when it is opened, and is searched only once fetched.
- **Data never becomes a command:** a key from a mod goes to `call`, or to `exec` only as
  `$SPOT_VALUE_<ID>`, as in dialogs today. A page from a mod cannot supply `exec`.

**Decided:** pages from a mod can lead to further pages (the SSH groups, then their hosts).

**Released in 0.10.0.** The format is in [`toml.md`](toml.md#menus). One difference from above: the
search covers a fed page's rows only while you are on it. **Proof:** `arch-menu` replaced, feeling the same.

## Hyprland actions (decided)

**Decided: built-in actions** ([#62](https://github.com/KopyTKG/spot/issues/62)). The Hyprland toggles
of `hypr-setup` become actions spot does itself, with typed values, called from a menu entry or by a mod
that is approved for them. spot does **not** call functions of the Hyprland Lua config.

Why not the Lua config, though it works (tried on 0.57.2: `hyprctl eval` calls a global function the
config defines):

- `eval` runs any Lua as you, with `os`, `io`, `load` and `debug`. Offering it, even only to call a
  named function, is offering everything (F3).
- Anything that reaches the Hyprland socket can replace a function of the config. The name a menu calls
  says nothing about what runs.
- The config would have to export its functions as globals, and every user would write their own:
  nothing spot could check or show at approval.

So spot talks to Hyprland only with fixed requests it builds itself from checked values. In 0.57
`dispatch` and `keyword` take Lua too, so the rule covers them, not only `eval`: no string from a
config or mod is ever part of a request. Numbers are numbers in their range; a choice is one of a
fixed list; a monitor, window or device is named only as `hyprland.read` returned it, and must be
made of plain characters (`[A-Za-z0-9_.-]`, an address `0x` and hex). Dedicated commands
(`switchxkblayout`, `hyprsunset`) are used where Hyprland has them. Requests go to the socket
directly; spot runs no `hyprctl`.

| Script of `hypr-setup` | Action |
|---|---|
| toggle gaps | `hyprland.look`: `gaps` set, or toggle between two values; in 0–50, out 0–100 |
| toggle transparency | `hyprland.look`: `opacity` active and inactive, 0.1–1, set or toggle |
| toggle a window's transparency | `hyprland.window`: `opaque` on, off or toggle (#67) |
| toggle workspace layout | `hyprland.look`: `layout` of the active workspace, one of the layouts Hyprland has |
| nightlight | `hyprland.look`: `nightlight` 1000–20000 K or off (through `hyprsunset`); `process` for it |
| window pop | `hyprland.window`: `float`, `pin`, `size` and `move` in pixels within the monitor |
| close all windows, killactive | `hyprland.window`: `close`, the active one or by address from read; `hyprland.read.clients` lists every window (#67) |
| monitor scale cycle | `hyprland.monitor`: `scale` 0.5–4, or the next of a list in the config |
| internal monitor dpms | `hyprland.monitor`: `dpms` on, off or toggle |
| display layout | `hyprland.monitor`: `set` output, mode, position, scale, transform, vrr, mirror, disabled; saving it stays a script |
| toggle touchpad | `hyprland.input`: `touchpad` on, off or toggle, a device from read |
| keyboard layout (`keyboard.toml`) | `hyprland.input`: `layout` next, or an index below the number of layouts |
| reload | `service` restart, and `hyprland.reload` |
| launch app, webapp, passwords | not Hyprland: a menu entry's command, as today |
| clipboard, emoji | stay scripts: they paste by sending keys (`keys` is never a built-in) |

`hyprland.read` gives monitors (name, mode, scale, transform, position, enabled, dpms, focused, vrr,
modes), the active window (address, class, title, floating, pinned; the title is private data, said at
approval), workspaces (id, layout), devices (keyboards, their layouts, touchpads) and the current gaps
and opacity, so that a toggle knows where it is.

From a menu entry, an action is written as an action, not as a command line:

```toml
[[page.look.entry]]
label  = "Gaps"
action = { do = "hyprland.look.gaps", toggle = [[5, 10], [0, 0]] }
```

The daemon checks it as it checks a mod's request, with the same code; a config is yours and approved
with its setup, so it needs no permission of its own. A mod needs the kind in its permissions, and
its approval says which actions with which values.

**As built** (the actions, their parameters and the exact requests: [hyprland-actions.md](hyprland-actions.md)).
Where it differs from the above:

- **`eval` and `dispatch` are sent, from spot's own templates.** With a Lua config, 0.57 has no other
  request for gaps, opacity, a workspace's layout, a monitor or a device (`keyword` does not work),
  and `dispatch` is a Lua expression. Each hole of a template is a number spot wrote, a word of a fixed
  list, or a name Hyprland just said with no character that could end a Lua string; a last check
  refuses any other request before the socket. So "a value is never pasted into Lua" holds for
  strings a mod or config gives, not for numbers spot writes.
- `hyprland.read` is five actions (`.monitors`, `.window`, `.workspaces`, `.devices`, `.look`), all
  granted by `read`. `hyprland.reload` is granted by `look`.
- `nightlight` `0` is off. Names may also hold `@` and `:` (a mode `2560x1600@60.00`, a device
  `06cb0001:00-06cb:ce78-touchpad`), as `action.PlainName` allows.
- A touchpad toggle moves from what spot last did: Hyprland has no getter for a device's `enabled`.
- `monitor.set` and `monitor.scale` keep mode, position, scale, transform and mirror as read; `vrr` is sent only when given. Other monitor settings of your config (bit depth, HDR) may be dropped by the new rule: not checked on 0.57.

## Approvals only root can write

**Decided: yes.** Records move from your home to `/var/lib/spot/approvals/<uid>/`.

- A small root-owned helper, the *writer*, writes them and does nothing else. spot runs no `sudo`: the
  writer is started through [the escalator](#the-escalator), so **every approval asks the password**.
- Reading them needs no root.
- **It stops** a program running as you from quietly adding or changing an approval.
- **It does not stop** that program from replacing or imitating the daemon, running its own `spot`, or
  asking you for your password itself.
- Existing approvals stop counting once; each mod is approved again.
- The writer computes the fingerprint from the files itself ([approving](#approving-step-by-step)).

## The escalator

**Decided (2026-12-01).** One script, provided by the user, is the only way anything of spot's gets
root: writing approvals (0.11) and the root commands of mods ([#37](https://github.com/KopyTKG/spot/issues/37), 0.12).
So it is built in 0.11.

- It is the file `/etc/spot/escalate`, owned by root and writable by nobody else, as is every folder
  above it. spot refuses it otherwise. There is no setting for another path: nothing running as the
  user, and nothing in a repository, can point spot elsewhere.
- Called with separate arguments, never a shell line:
  `/etc/spot/escalate <requester> <reason> -- <program> <args…>`, the program as an absolute path.
- It shows who asks, why, and the full command, with a warning; asks the password every time; runs
  that command and nothing else; ends with its status, or non-zero when refused.
- spot ships an example. Installing it is the user's own act with `sudo`; no package and no `spot`
  command does it.
- Without it, approving fails and says how to set it up.

## Approving, step by step

**Decided (2026-12-01): approval is read and confirmed in a terminal**, from what the root writer itself
read. spot's own windows and output are help, never the proof.

1. `spot mods allow <name>` says in a line how much the mod asks for, and then runs
   `/etc/spot/escalate spot "approve the mod <name>" -- /usr/lib/spot/spot-approve mod <name>`.
2. The escalator warns and asks the password.
3. The **writer**, `/usr/lib/spot/spot-approve`, as root:
   - takes who it acts for from the kernel's login uid (`/proc/self/loginuid`), not from its arguments,
     its environment or the escalator; unset means refusal;
   - clears its environment, and finds the user's folders from the password database;
   - reads the files **with that user's rights**, so that a link cannot make it read for them what they
     could not; it runs and evaluates nothing it reads;
   - shows, itself, the permissions with their reasons, the scanner's flags and the fingerprint, with
     control and direction characters made visible;
   - asks for the name to be typed at `/dev/tty`; without a terminal it refuses;
   - writes the record from what it read, atomically, to `/var/lib/spot/approvals/<uid>/`, files and
     folders root's and writable by nobody else.
4. spot and the daemon believe a record only if it, and every folder above it, is root's and not
   writable by others.

For a changed mod the writer first shows the lines that differ. It draws its own full-screen view,
a page for the review and one for each file, with the words typed at the bottom; no pager or other
program is started, and nothing about the terminal is read from the environment or a file. Where the
terminal is too small for that, it prints, and every file when `show` is typed. A user's records are root's, `0600` in a folder `0700`, with a POSIX ACL giving that user alone read ([#66](https://github.com/KopyTKG/spot/issues/66)); without ACLs, the user's group, only when it is theirs alone. One others can read does not count. Revoking
asks for the password, not for the name.

The writer is a small static program of its own. What it shares with spot is the reading of manifests,
the scanner and the fingerprint. Revoking goes the same way. `--yes` does not exist.

**Limit, found in testing (2026-12-01):** the terminal belongs to the user, so a program already
running as them can write over the writer's output while it waits. The record is still what the
writer read, but the screen is not proof against such a program. No fix within one terminal is known.

The manager (0.11) shows mods and differences, and **opens a terminal** to approve.

## Editing mode

**Decided (2026-12-01). Built (#58)**: [toml.md, "Editing mode"](toml.md#editing-mode). Fingerprints
cover your own setup too, so editing it needs a way that is neither a password after every save nor
a hole.

- `spot configs edit <setup> [--for 30m]`: approved like anything else (terminal, escalator, typed
  name). The writer records the setup and the time it ends; at most 2 hours.
- Until then changed files of that setup load. Every dialog from it says that editing mode is on, and
  until when; mods, and other setups, are checked as always.
- At the end the changed files stop loading until `spot configs allow`, which shows everything that
  changed since the last approval, not since editing began.
- Honest limit, said when it is turned on: during that time, anything running as you can change those
  files unnoticed until the next approval, where it appears in the differences.
- As built: the writer (`spot-approve edit-setup <folder> <minutes>`, 1 to 120) takes the user from
  the login uid, refuses a setup with no approval, shows the setup, how long and the limit, and has
  the setup's word typed at `/dev/tty`. It writes `setups/<digest>.edit.json` beside the setup's
  record (folder, start, until), as records are written. spot believes it only as it believes
  records (F10), for the folder it names, while `until - start` is at most 2 hours and now is
  before `until`. It is read again whenever a file of the setup differs, so a dialog left open
  refuses changed files from its end on. `spot configs edit --stop` removes it through the writer;
  revoking the setup does too.

## Fingerprints for configs and scripts

**Decided:** configs get fingerprints too, **CSS included** (new styling should not load unannounced),
and so do **the scripts they call**. No folder is exempt, your own included.

`spot` cannot work out reliably which scripts a command runs: a script can call others however it
likes. So whole folders are covered, named by the setup (**decided:** named folders, not the whole
repository):

```toml
# setup.toml, at the root of the setup
covers = ["spot-config", "bin", "lib"]
```

- Every file in them has its SHA-256 recorded, and so does `setup.toml` itself.
- A change in any of them stops the configs from opening until approved again. A notification says so;
  `spot configs diff` shows what changed; `spot configs allow` approves.
- Approval shows the covered folders and every command the configs run. A covered folder that is
  **removed** from the list is said first, and loudest.
- A command in a config that points outside the covered folders is listed as **not covered**. System
  programs are the package manager's business.
- **It only guards what `spot` runs.** A keybinding, a bar or a shell that starts a script from `bin/`
  runs it whether it changed or not.

**Decided: check only what will run** (#56). The record keeps each file's SHA-256, so each is checked
on its own and nothing else of the setup is read again:

- **A file is in the setup** of the nearest `setup.toml` above it, or of a folder above it that was
  approved as a setup and has lost its `setup.toml` (taking it away does not turn the check off).
  A setup with no record, or a record that does not count (F10), opens and runs nothing; a stray
  `setup.toml` is named in the refusal, to approve or remove.
- **On open**, the config, its includes, its CSS and a `dialog =` config opened from it are each
  compared with their digest in the setup they lie in, on the bytes `spot` parsed, with that setup's
  `setup.toml`. A file inside a setup the record does not hold, or a config there that is no plain
  file: the config does not open, and a notification names the setup and `spot configs diff`.
- **Before a command**, every place `spot` starts one goes through one function (`internal/shell`;
  a test keeps it so). The command's first word, if it is a plain one, is resolved as `sh` would
  (path, `$SPOT_CONFIG_DIR`, `$HOME`, `~`, the `PATH` the command gets, links); so is a line it
  wraps (a menu entry's `terminal`, an app's `Exec` in a launch template). If it lands in a covered
  folder of **any** setup, whatever config names it, that file alone is hashed and compared with that
  setup's record (F13); a covered file with no digest is new and refused, and so is a link in a
  covered folder or a covered folder that became a link. A refused command does not run, a
  notification says so once for each reason, and the dialog stays open.
- **daemon.toml's `notify` command** runs only if daemon.toml and its program are as approved, where
  they lie in a setup; else `notify-send` says it.
- **Not covered:** a first word that is not plain (`VAR=x cmd`, `exec cmd`, `(cmd)`), a program
  outside the covered folders, a program behind a wrapper other than the few spot follows
  (`uwsm-app --`, `setsid`, `systemd-run --user`, `env`, `xdg-terminal-exec`; see toml.md), and the
  files of a config in no setup (its commands' programs are still checked where they lie in one).
- **Said at approval and here:** only the file a command names is checked, when it starts. What it
  runs or sources itself is not, nor is the moment between the check and the start, nor a keybinding
  or bar that starts a covered script.

## The manager

**Decided: build it. Built for 0.11** ([#60](https://github.com/KopyTKG/spot/issues/60), [#61](https://github.com/KopyTKG/spot/issues/61)): see [the manager](modding.md#the-manager). A window built into `spot` that shows every mod and setup, what is known about
each, and takes approvals. Since [#101](https://github.com/KopyTKG/spot/issues/101) it approves in the window. Opened with `spot manage`.

| It shows | |
|---|---|
| Each mod | what it is for, its level, every permission with its reason, scanner flags, whether it runs, recent errors and the audit log |
| Each setup | covered folders, every command its configs run, what is not covered, what changed |
| Actions | read the files, see the diff, approve, revoke |

- **First setup** is the same window, listing what waits for review after something was cloned. It
  approves nothing by itself.
- **The password is the gate.** Other programs on a desktop can fake clicks and typing, so a button
  alone means nothing. The root-owned approvals are what make approving here no weaker than at a
  terminal.
- **Built in,** not a TOML dialog, and **your CSS does not apply to it**: a setup must not be able to
  restyle it, hide a warning or ship a lookalike as a config.
- One thing at a time, no "approve all". Dangerous permissions are still typed by name.
- **It never asks for a password unprompted.** You are notified and open it yourself.
- Text from mods and configs is shown with control and direction characters made visible, as at the
  terminal today.
- The same checks as the terminal commands, which stay for use without a desktop.
- Needs a view for long text and diffs, which `spot` does not have.
- Something already running as you can still draw a window that looks like it.

## Mod levels

| Level | Declared as | The mod can | Promise |
|---|---|---|---|
| **Sandboxed** | today's permissions | its listed files and programs | enforced by the kernel |
| **Built-in actions** | new permission kinds | ask spot to do narrow things for it | each action is checked by spot |
| **Unsandboxed** | `level = "unsandboxed"` | anything you can | **none** |

Parsers are always sandboxed. **No level runs a mod as root.**

### Built-in actions

The mod stays in its sandbox and sends a request; **the daemon** checks it against the approval and does
it. This is a new direction on the channel (host asks daemon) and its most sensitive part.

```toml
[permissions.hyprland]
read   = "list windows and monitors"
window = "focus, close and pop windows"

[permissions.service]
"hypridle.service" = "turn the idle lock on and off"
```

| Kind | Actions | Trap, and the rule |
|---|---|---|
| `hyprland.read` | monitors, windows, workspaces, devices, key bindings, gaps and opacity | Window titles are private data: said at approval |
| `hyprland.window`, `.monitor`, `.look`, `.input` | the [fixed lists](#hyprland-actions-decided), with typed values | Raw `hyprctl`, `eval`, `dispatch` or `keyword` can start any program: **never offered**. spot builds the request; a value is never pasted into Lua |
| `service` | start, stop, restart, state of listed user units | A unit runs what its file says: only units a mod cannot write (its file, drop-ins, programs, nor where systemd reads user units) |
| `process` | is it running, signal it, by listed name | Any process of that name |
| `notify` | a notification | Always prefixed with the mod's name |
| `notify.mode` | mako's modes (do-not-disturb) | A mode can hide every notification, spot's own too: said at approval |
| `audio` | the outputs, and which is the default | Through PipeWire's own tools; an output named only as PipeWire said it |
| `brightness` | read backlights and LEDs; set a listed one | Through logind, as the session's user, never root nor a write to sysfs |
| `disk` | read the filesystems mounted and how full each is | `/proc/self/mountinfo` and `statfs`, each mount within half a second; no program, nothing on the disks read |
| `clipboard.write` | set it | Can plant a command you later paste |
| `clipboard.read` | read it | Passwords pass through it: **dangerous**, typed |
| `open` | a URL in the browser | A URL can carry data out: **dangerous**, listed hosts only |
| `terminal` | a listed command in your terminal | That program runs outside the sandbox: **dangerous**, typed in full |
| `app` | start a listed app by its desktop entry | Its `Exec` runs outside the sandbox: **dangerous**, listed by id; refused while a mod may write the entry, what it runs, or what chooses programs |
| `keys` | send a paste to the focused window | Pasting into a terminal runs commands: **not a built-in**, unsandboxed only |

### Root

```toml
[[permissions.root]]
name    = "delete"                   # what the mod asks for it by: spot.act("root.run", { name = "delete", ... })
command = ["/usr/bin/ufw", "delete", "allow", "{port}/{proto}"]
port    = "port"                     # typed: port, int, name, or one of a list
proto   = ["tcp", "udp"]
reason  = "delete a rule"
```

Built in 0.12 as the action `root.run` ([modding.md](modding.md#root-commands)). The program is a full
path, and root's alone, and no word names a file an approved mod may write; a hole's value is never
free text and never starts with `-` or `@`; a config cannot ask for one (a menu entry runs its own
command); one runs at a time, for at most 5 minutes; the action returns an id once it has started, and
when it ends the mod's request `root_ended` is called with that id and the status, which is also in
the audit log. The popup shows the command first and takes no style from the user (only from a stylesheet root alone can write, `/etc/spot/askpass.css`). An entry that
says `output = true` hands what the command prints to the mod (#67): text, at most 1 MiB, read once
with `root.output` and the id, kept 5 minutes; its error output never. The review says so.

**Decided: spot contains no `sudo`.** Escalating is the work of a separate script, the *escalator*,
which **the user provides**. Its whole job: warn, ask for the password, run one specific command.

- Only commands listed in this form, with typed holes. No shell, no free text.
- spot checks the command against the manifest and the approval, then hands it to the escalator as
  separate arguments, never as a shell line: `escalator <mod> <reason> -- ufw delete allow 22/tcp`
- The escalator shows which mod asks, why, and the **full command**, asks the password **every time**
  (`sudo -k`, or what its author uses instead) and runs only that. Its exit status is the result.
- **Decided: without a terminal, the password is asked in a popup** in the middle of the screen, not
  in a terminal opened for it (one that is easily lost behind other windows). The shipped example
  uses `sudo -k -A`: the popup shows the mod, the reason and the full command, with the password
  field, and its program is fixed in the script, never taken from `SUDO_ASKPASS` as the caller set
  it. Run from a terminal (approving a mod), it asks there as now. Any program running as you can
  imitate a popup; the line below already accepts that.
- **The script is `/etc/spot/escalate` itself** ([the escalator](#the-escalator)): root's, as is every
  folder above it, and writable by nobody else. spot refuses it otherwise. There is no setting for
  another path: a config, a mod or a cloned setup cannot point it elsewhere, and nothing running as
  you can swap it.
- Without one, a request that needs root fails and says how to set it up. spot ships an example
  script; it is not installed as the active one.
- The mod process never has root and never sees the password.
- A program that already runs as you can imitate any dialog. This does not protect against that.

### Unsandboxed (alpha)

**Decided: try it as an alpha.** It stays if using it earns it, and is deleted if not. It may be changed
or removed in any release, and says so at approval.

- Declared in the mod **and** enabled by name in your own `mods.toml`:
  `[mod.wallpaper] unsandboxed = true`. Either alone does nothing.
- Approval, at a terminal, says: **"This mod can do anything you can. It can change what you approved
  for other mods. spot cannot limit or record it."** Then you type the mod's name and `unsandboxed`,
  and your password.
- `spot mods` marks it every time, and while any is approved, says the others' approvals can no longer
  be relied on.
- It is not safer than a shell script. It gains one structure, dialogs wired to data, and the notice
  when it changes.
- **Decided:** it needs Landlock ABI 11 like every other mod, although it uses none of it. Otherwise it
  would become the way to run mods on an old kernel, with no protection at all. Both users have a new
  kernel, so this costs nothing now.

## A setup someone clones

- Cloning, linking or `spot` starting **never** approves anything. Approval is per machine, by hand.
- A repository's `mods.toml` can list mods, but the `unsandboxed` line is the one to look at, and spot
  names it at approval.
- After `git pull`, a changed mod does not run until approved again, and `spot mods diff` shows why.
- Its configs and covered scripts are stopped the same way until you approve them; `install.sh`, and
  whatever runs without `spot`, are not.

## Security rules

To hold before a level ships, each with a test.

| | Rule |
|---|---|
| F1 | The daemon performs a built-in action only for a mod whose approval lists it, checked at each request |
| F2 | Values of an action are typed and checked by the daemon, never by the mod alone, and never joined into a command string or Lua |
| F3 | There is no action that runs an arbitrary program, evaluates text, or sends keys |
| F4 | A new or widened action voids the approval |
| F5 | A root command runs only as listed, after showing it and asking the password that time |
| F6 | Unsandboxed needs both the mod's declaration and your own setting, plus typed approval; there is no flag to skip it |
| F7 | Parsers can neither use actions nor be unsandboxed |
| F8 | A page or entry from a mod cannot contain a command |
| F9 | Every action and root run is in the mod's audit log |
| F10 | An approval record that is not root's, or that others can write, counts for nothing |
| F11 | The helper writes only approval records of the user who ran it, and asks the password each time |
| F12 | Nothing inside a repository can switch a check off: not for a mod, not for a setup |
| F13 | A covered file that changed is not run by spot: checked when a config is opened and again before a command |
| F14 | The manager takes no style, text of its own interface or action from a config or mod |
| F15 | spot runs no `sudo`, `doas` or `pkexec`; only `/etc/spot/escalate`, and only if it and every folder above it are root's and not writable by others |
| F16 | The writer takes the user from the login uid, never from arguments or environment |
| F17 | The writer reads user files with the user's rights, and runs nothing it reads |
| F18 | What the writer records is what it read itself. At a terminal it prints that and the confirmation is typed; from `spot manage` it records only what has the fingerprints listed to it, after the password or security key |
| F19 | Editing mode is recorded by root, ends by itself, lasts at most 2 hours and covers one named setup |
| F20 | There is no flag, variable or file in a home folder or repository that skips approval |

## Order

1. **0.10 menus** ([#25](https://github.com/KopyTKG/spot/issues/25)). Safe, visible, removes the largest script.
2. **0.11:** **root-owned approvals** ([#33](https://github.com/KopyTKG/spot/issues/33)), then **fingerprints** ([#34](https://github.com/KopyTKG/spot/issues/34)), which rest on them, then **the manager** ([#35](https://github.com/KopyTKG/spot/issues/35)). A manager
   that only shows things can come earlier, to try its layout.
3. **0.12: built-in actions** ([#36](https://github.com/KopyTKG/spot/issues/36)), one kind at a time, each proven by replacing real scripts: `service` and
   `process` first (idle lock, waybar).
4. **Root commands** ([#37](https://github.com/KopyTKG/spot/issues/37)), proven by moving the firewall's changes into its mod.
5. **Unsandboxed, alpha** ([#38](https://github.com/KopyTKG/spot/issues/38)), only for what is left. It may be very little: wallpaper, key list, update
   check. A month after it is released, keep or delete it.

## Still to work out

- **Unsandboxed mods and the escalator:** a user-provided runner for named commands might do what
  unsandboxed mods (#38) were for, without a mod that can do anything. Decide before building #38.

None of these blocks menus.

- How a covered file is checked right before a command without making menus feel slow.
