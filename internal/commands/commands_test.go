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
	for _, line := range []string{"", "VAR=1 cmd", "[ -x a ] && b", "$CMD x", "(cd a; b)", "{exec}", "a;b", "`x`", "~user/x", "$SPOT_CONFIG_DIR/$X",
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
