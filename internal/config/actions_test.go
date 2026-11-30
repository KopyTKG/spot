package config

import (
	"os"
	"strings"
	"testing"
)

func TestActions(t *testing.T) {
	ok := `
[actions]
net = [
  { label = "Settings", exec = "nmtui" },
  { label = "Forget", exec = 'forget "$SPOT_VALUE"', key = "ctrl+d", stay = true },
]
[[items]]
type = "list"
id = "l"
run = "ls"
actions = "net"
[[items]]
type = "tiles"
id = "t"
tiles = [{ label = "a", value = "a", actions = "net" }]
`
	c, err := ParseConfig([]byte(ok), noEnv)
	if err != nil || len(c.Actions["net"]) != 2 || len(UnknownKeys([]byte(ok))) != 0 {
		t.Fatal(c, err)
	}
	item := func(extra string) string { return "[[items]]\ntype='list'\nid='l'\n" + extra + "\n" }
	set := func(a string) string { return "[actions]\nx=[" + a + "]\n" + item("") }
	for data, want := range map[string]string{
		item("actions='gone'"): "no [actions]",
		"[[page.main.entry]]\nlabel='a'\nexec='x'\nactions='gone'": "no [actions]",
		set(""):                                                            "empty",
		set("{label='a'}"):                                                 "exactly one",
		set("{label='a',exec='x',open='y'}"):                               "exactly one",
		set("{exec='x'}"):                                                  "label",
		set("{label='a',open='-x'}"):                                       "not an option",
		set("{label='a',exec='x',hold=true}"):                              "hold goes",
		set("{label='a',open='x',stay=true}"):                              "stay goes",
		set("{label='a',exec='x',key='d'}"):                                "needs ctrl or alt",
		set("{label='a',exec='x',key='shift+d'}"):                          "needs ctrl or alt",
		set("{label='a',exec='x',key='super+d'}"):                          "unknown",
		set("{label='a',exec='x',key='ctrl+Escape'}"):                      "want a letter",
		set("{label='a',exec='x',key='shift+F10'}"):                        "opens the actions",
		set("{label='a',exec='x',key='F5'},{label='b',exec='x',key='f5'}"): "used twice",
		"[actions]\nx=[{label='a',exec='x'}]\n[[items]]\ntype='password'\nid='p'\nactions='x'":         "password",
		"[actions]\nx=[{label='a',exec='x'}]\n[[items]]\ntype='list'\nid='p'\nmulti=true\nactions='x'": "one row at a time",
	} {
		if _, err := ParseConfig([]byte(data), noEnv); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", data, err, want)
		}
	}
	// Shared by an include, and not defined twice.
	dir := t.TempDir()
	os.WriteFile(dir+"/a.toml", []byte("[actions]\nx=[{label='a',exec='x'}]\n"), 0o600)
	main := "include=['a.toml']\n" + item("actions='x'")
	if c, err := ParseConfigAt(dir+"/d.toml", []byte(main), noEnv); err != nil || len(c.Files) != 1 {
		t.Error(err)
	}
	twice := "include=['a.toml']\n[actions]\nx=[{label='b',exec='y'}]\n" + item("")
	if _, err := ParseConfigAt(dir+"/d.toml", []byte(twice), noEnv); err == nil || !strings.Contains(err.Error(), "defined twice") {
		t.Error(err)
	}
}
