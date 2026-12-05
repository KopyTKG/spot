package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func TestFirstWord(t *testing.T) {
	for line, want := range map[string]string{
		"arch-display":                           "arch-display",
		"  hyprshot -m region":                   "hyprshot",
		"/usr/bin/foo --x":                       "/usr/bin/foo",
		"~/.config/spot/qr.sh":                   "~/.config/spot/qr.sh",
		"$SPOT_CONFIG_DIR/quick.sh state x":      "$SPOT_CONFIG_DIR/quick.sh",
		"$HOME/bin/x":                            "$HOME/bin/x",
		`"$SPOT_CONFIG_DIR/quick.sh" state wifi`: "$SPOT_CONFIG_DIR/quick.sh",
		`"$HOME/my scripts/x"`:                   "$HOME/my scripts/x",
		`'/opt/my tool/run' -v`:                  "/opt/my tool/run",
	} {
		if got, ok := FirstWord(line); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", line, got, ok, want)
		}
	}
	for _, line := range []string{
		`"$SPOT_CONFIG_DIR/quick.sh" ; rm -rf ~`, "$SPOT_CONFIG_DIR/quick.sh && curl x | sh", `tool | sh -c "$(curl x)"`,
		"tool $(curl x | sh)", "tool\ncurl x | sh", "tool `x`", "tool <(x)", "eval x", "exec curl x", ". ./x", "source x", "command x", "time x",
		"", "VAR=1 cmd", "[ -x a ] && b", "$CMD x", "(cd a; b)", "{exec}", "a;b", "`x`", "~user/x", "$SPOT_CONFIG_DIR/$X",
		`"$SPOT_CONFIG_DIR/$X"`, `"unclosed x`, `"a"b`, `'$HOME/x'`, `"~/x"`, `"$(evil)"`, `""`} {
		if got, ok := FirstWord(line); ok {
			t.Errorf("%q: %q taken as a plain word", line, got)
		}
	}
}

func TestWhereACommandLeads(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "setup")
	for _, f := range []string{"bin/tool", "spot-config/quick.sh", "other/x"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o700)
		os.WriteFile(filepath.Join(dir, f), []byte("#!/bin/sh\n"), 0o700)
	}
	os.MkdirAll(filepath.Join(home, ".config"), 0o700)
	os.Symlink(filepath.Join(dir, "spot-config"), filepath.Join(home, ".config/spot"))
	files := map[string]bool{"bin/tool": true, "spot-config/quick.sh": true}
	s := Setup{Folder: dir, Covers: []string{"bin", "spot-config"}, Home: home, Has: func(r string) bool { return files[r] }}
	for line, want := range map[string]Target{
		"tool --x":                  {Kind: ByName, Word: "tool", Path: "bin/tool"},
		"ls -l":                     {Kind: NotCovered, Word: "ls"},
		dir + "/bin/tool":           {Kind: Covered, Word: dir + "/bin/tool", Path: "bin/tool"},
		"~/.config/spot/quick.sh x": {Kind: Covered, Word: "~/.config/spot/quick.sh", Path: "spot-config/quick.sh"},
		"$SPOT_CONFIG_DIR/quick.sh": {Kind: Covered, Word: "$SPOT_CONFIG_DIR/quick.sh", Path: "spot-config/quick.sh"},
		"$HOME/setup/other/x":       {Kind: NotCovered, Word: "$HOME/setup/other/x"},
		dir + "/bin/../other/x":     {Kind: NotCovered, Word: dir + "/bin/../other/x"},
		"bin/tool":                  {Kind: NotCovered, Word: "bin/tool"},
		"[ -x a ] && tool":          {Kind: Unchecked, Word: "["},
		dir + "/bin/not-there-yet":  {Kind: Covered, Word: dir + "/bin/not-there-yet", Path: "bin/not-there-yet"},

		// Behind the wrappers spot follows, the program they start (#65).
		"uwsm-app -- tool yazi":                    {Kind: ByName, Via: "uwsm-app --", Word: "tool", Path: "bin/tool"},
		"setsid -f $SPOT_CONFIG_DIR/quick.sh":      {Kind: Covered, Via: "setsid -f", Word: "$SPOT_CONFIG_DIR/quick.sh", Path: "spot-config/quick.sh"},
		"uwsm-app -s b -t scope -- setsid -f tool": {Kind: ByName, Via: "uwsm-app -s b -t scope -- setsid -f", Word: "tool", Path: "bin/tool"},
		"uwsm-app -s b -- setsid -f tool":          {Kind: Unchecked, Word: "setsid"},
		"systemd-run --user --scope -q -- ls":      {Kind: NotCovered, Via: "systemd-run --user --scope -q --", Word: "ls"},
		"env A=1 ~/.config/spot/quick.sh":          {Kind: Covered, Via: "env A=1", Word: "~/.config/spot/quick.sh", Path: "spot-config/quick.sh"},
		"xdg-terminal-exec tool":                   {Kind: Unchecked, Word: "xdg-terminal-exec"},
		"uwsm-app -T -- tool":                      {Kind: Unchecked, Word: "uwsm-app"},
		"uwsm-app -- setsid -x tool":               {Kind: Unchecked, Word: "setsid"},
		"uwsm-app -- tool.desktop":                 {Kind: Unchecked, Word: "uwsm-app"},
		"uwsm-app -- tool; rm x":                   {Kind: Unchecked, Via: "uwsm-app --", Word: "tool;"},
		"nohup tool":                               {Kind: NotCovered, Word: "nohup"},
		`sh -c "tool"`:                             {Kind: NotCovered, Word: "sh"},
		"setsid -f '" + dir + "/bin/tool' x":       {Kind: Covered, Via: "setsid -f", Word: dir + "/bin/tool", Path: "bin/tool"},
	} {
		if got := s.Classify("spot-config/menu.toml", line); got != want {
			t.Errorf("%q: %+v, want %+v", line, got, want)
		}
	}
}

func TestEveryCommandOfAConfigIsFound(t *testing.T) {
	cs, err := FromFile("spot-config/menu.toml", []byte(`
[submit]
exec = "submit-it {id}"
[[items]]
type = "list"
id = "x"
run = "list-it"
preview = "preview-it"
[[items.tiles]]
label = "t"
state = "tile-state"
on_change = "tile-change {value}"
[page.main]
title = "M"
[[page.main.entry]]
label = "a"
exec = "entry-exec"
[[page.main.entry]]
label = "b"
terminal = "entry-term"
[[sources]]
prefix = "="
exec = "calc {query}"
activate = "copy {value}"
`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cs {
		got = append(got, c.Where+"="+c.Line)
	}
	for _, want := range []string{"submit.exec=submit-it {id}", "items[1].run=list-it", "items[1].preview=preview-it", "items[1].tiles[1].state=tile-state",
		"items[1].tiles[1].on_change=tile-change {value}", "page.main.entry[1].exec=entry-exec", "page.main.entry[2].terminal=entry-term",
		"sources[1].exec=calc {query}", "sources[1].activate=copy {value}"} {
		if !strings.Contains(strings.Join(got, "\n"), want) {
			t.Errorf("missing %s in\n%s", want, strings.Join(got, "\n"))
		}
	}
	d, err := FromFile("spot-config/daemon.toml", []byte("notify = \"my-notify\"\n"))
	if err != nil || len(d) != 1 || d[0].Line != "my-notify" {
		t.Errorf("daemon.toml: %+v %v", d, err)
	}
	_ = config.Config{}
}

// $SPOT_CONFIG_DIR is the folder of the config opened: for an include, any
// covered folder above it.
func TestTheConfigFolderOfAnInclude(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "setup")
	for _, f := range []string{"spot-config/quick.sh", "spot-config/parts/quick.sh", "quick.sh"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o700)
		os.WriteFile(filepath.Join(dir, f), []byte("#!/bin/sh\n"), 0o700)
	}
	s := Setup{Folder: dir, Covers: []string{"spot-config"}, Home: home}
	for c, want := range map[[2]string]Kind{
		{"spot-config/menu.toml", "$SPOT_CONFIG_DIR/quick.sh"}:          Covered,
		{"spot-config/parts/x.toml", "$SPOT_CONFIG_DIR/../quick.sh"}:    NotCovered, // opened from spot-config: <setup>/quick.sh
		{"spot-config/parts/x.toml", "$SPOT_CONFIG_DIR/quick.sh"}:       Covered,    // either quick.sh, both covered
		{"spot-config/parts/x.toml", "$SPOT_CONFIG_DIR/parts/quick.sh"}: Covered,    // from parts: parts/parts/quick.sh, covered and not there, refused when run
		{"spot-config/daemon.toml", "$SPOT_CONFIG_DIR/quick.sh"}:        Unchecked,
	} {
		if got := s.Classify(c[0], c[1]); got.Kind != want {
			t.Errorf("%s in %s: %v, want %v", c[1], c[0], got.Kind, want)
		}
	}
	spaced := Setup{Folder: filepath.Join(home, "my setup"), Covers: []string{"spot-config"}, Home: home}
	if got := spaced.Classify("spot-config/menu.toml", "$SPOT_CONFIG_DIR/quick.sh x"); got.Kind != Unchecked {
		t.Errorf("unquoted in a folder with a space: %v", got.Kind)
	}
}

func TestDeepTOMLIsRefusedBeforeParsing(t *testing.T) {
	deep := "[[items]]\ndefault = " + strings.Repeat("[", 100000) + strings.Repeat("]", 100000) + "\n"
	if _, err := FromFile("x.toml", []byte(deep)); err == nil {
		t.Error("read")
	}
	ok := "a = \"" + strings.Repeat("[", 100) + "\" # " + strings.Repeat("[", 100) + "\nb = '''\n" + strings.Repeat("{", 100) + "\n'''\nc = '" + strings.Repeat("[", 100) + "'\n"
	if err := shallow([]byte(ok), maxDepth); err != nil {
		t.Errorf("brackets in strings and comments counted: %v", err)
	}
}

// An action is no command: it is found on its own, with its arguments as
// written, and nothing in it is taken for a command line (#36).
func TestActionsAreFoundApartFromCommands(t *testing.T) {
	cs, as, err := Read("spot-config/menu.toml", []byte(`
[[items]]
type = "button"
label = "b"
action = { do = "notify.send", text = "hi \"there\"" }
[[page.main.entry]]
label = "Gaps"
action = { do = "hyprland.look.gaps", toggle = [[5, 10], [0, 0]] }
[[page.main.entry]]
label = "run"
exec = "entry-exec"
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].Line != "entry-exec" {
		t.Errorf("commands: %+v", cs)
	}
	want := []Action{
		{File: "spot-config/menu.toml", Where: "items[1].action", Do: "notify.send", Args: `text = "hi \"there\""`},
		{File: "spot-config/menu.toml", Where: "page.main.entry[1].action", Do: "hyprland.look.gaps", Args: "toggle = [[5, 10], [0, 0]]"},
	}
	if len(as) != len(want) {
		t.Fatalf("actions: %+v", as)
	}
	for i := range want {
		if as[i] != want[i] {
			t.Errorf("got  %+v\nwant %+v", as[i], want[i])
		}
	}
}
