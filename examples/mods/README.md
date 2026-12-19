# Example mods

- [`ss`](ss/): a **parser**. Turns the output of `ss -H -tuna` into records.
- [`sockets`](sockets/): a **provider**. Keeps the machine's sockets for a table and a bar.
- [`ufw`](ufw/): a **parser**. The rules of ufw's files as records.
- [`firewall`](firewall/): a **provider**. ufw's state and rules, and changes to them as root after your
  password, with a dialog that follows them ([below](#the-firewall)).

Mods are in development. The design is in [docs/modding.md](../../docs/modding.md).

## Install and approve

From a checkout, or from `/usr/share/doc/spot/` with the package:

```sh
mkdir -p ~/.config/spot/mods
cp -r examples/mods/ss examples/mods/sockets ~/.config/spot/mods/
echo 'mods = ["sockets"]' >> ~/.config/spot/mods.toml

spot mods check sockets      # what the scanner points at
spot mods allow sockets      # read it, then type what you accept
```

The parser it uses is approved together with it.

## Use

```sh
spot get sockets.table                      # rows: label, key
spot watch sockets.count                    # now and on every change
spot mods                                   # approved, running, failing
spot mods audit sockets                     # what it ran
spot ~/.config/spot/mods/sockets/sockets.toml   # a searchable table; Enter copies the address
```

For waybar:

```jsonc
"custom/sockets": {
  "exec": "spot watch --waybar sockets.count",
  "return-type": "json",
  "on-click": "spot ~/.config/spot/mods/sockets/sockets.toml"
}
```

## The firewall

```sh
cp -r examples/mods/ufw examples/mods/firewall ~/.config/spot/mods/
# mods = ["sockets", "firewall"] in ~/.config/spot/mods.toml, then:
spot mods allow firewall
spot ~/.config/spot/mods/firewall/firewall.toml
```

It shows what dialogs can do with a mod: a switch, a value and a [table](../../docs/toml.md#tables) that
follow it while open, [items side by side](../../docs/toml.md#layout), and a key on a row. There is no
shell script, and the mod never has root: it names six commands, which you approve in full, and each
asks for your password ([root commands](../../docs/modding.md#root-commands), which need the escalator set up).

- The switch goes back until you have answered the password popup, and flips when ufw has done it.
- The mod must be able to read ufw's files. On Arch you can; where `/etc/ufw/user.rules` is for root only
  (Debian, Ubuntu), the rules cannot be shown this way, and the dialog says so.
- Rules for one interface, with a source port, without a port, for one address of this machine or for
  forwarding are shown, but deleted only with `ufw` itself.

## Trying a build from a checkout

`just build`, then use `just dev` where the commands above say `spot`:

```sh
just dev mods allow sockets
just dev get sockets.count
just dev ~/.config/spot/mods/sockets/sockets.toml
just dev --quit              # stop the second daemon
```

It has its own daemon and socket, beside your installed `spot`.

## Compared with a shell script

The sockets mod replaces a script of about 130 lines that did the same with `ss`, `awk` and `sort`.

| | Script | Mod |
|---|---|---|
| Parsing | `awk`, inside the script | a parser others can use, with a declared shape |
| The dialog | built by the script, which feeds it | `from = "sockets.table"`, no script |
| Bar | polled: a new process each time | `watch`: pushed when it changes |
| Rights | everything you can do | run `ss`, read the socket tables; nothing else |
| Failure | an empty menu or bar | you are told, and the last good value is kept |
| **Process names** (`ss -p`) | yes | **no**: a mod may not read other processes' files |
| **Root mode** | yes, through `sudo` | **no**: a mod cannot gain rights |
