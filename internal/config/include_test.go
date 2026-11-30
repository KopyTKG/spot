package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIncludedItems(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write := func(name, data string) {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	item := func(id string) string { return "[[items]]\ntype='field'\nid='" + id + "'\n" }
	inc := func(f string) string { return "[[items]]\ninclude='" + f + "'\n" }
	load := func(data string) (*Config, error) {
		write("d.toml", data)
		return ParseConfigAt(root+"/d.toml", []byte(data), noEnv)
	}
	ids := func(c *Config) string {
		var s []string
		for _, it := range c.Items {
			s = append(s, it.ID)
		}
		return strings.Join(s, " ")
	}

	// In place, nested files relative to the one naming them, wildcards sorted.
	write("parts/two.toml", item("two")+inc("deeper/three.toml"))
	write("parts/deeper/three.toml", item("three"))
	write("many/b.toml", item("b"))
	write("many/a.toml", item("a"))
	c, err := load(item("one") + inc("parts/two.toml") + inc("many/*.toml") + inc("none/*.toml") + item("end"))
	if err != nil || ids(c) != "one two three a b end" {
		t.Fatalf("%v %v", c, err)
	}
	if len(c.Files) != 4 { // what must be the user's own, when mods are used
		t.Errorf("files: %q", c.Files)
	}
	// The same part twice is not a cycle.
	if c, err := load(inc("many/a.toml") + inc("many/a.toml")); err != nil || ids(c) != "a a" {
		t.Errorf("%v", err)
	}
	// What is included is checked like what is written here.
	write("bad.toml", "[[items]]\ntype='list'\nid='x'\nswitches=true\nmulti=true\n")
	write("title.toml", "title='x'\n"+item("x"))
	write("self.toml", inc("self.toml"))
	write("loop/a.toml", inc("b.toml"))
	write("loop/b.toml", inc("a.toml"))
	write("back.toml", inc("d.toml"))
	for i := range 8 {
		write(fmt.Sprintf("chain/%d.toml", i), inc(fmt.Sprintf("%d.toml", i+1)))
	}
	os.WriteFile(outside+"/o.toml", []byte(item("o")), 0o600)
	os.Symlink(outside+"/o.toml", root+"/link.toml")
	os.Symlink(outside, root+"/linkdir")
	for data, want := range map[string]string{
		inc("bad.toml"):       "switches only applies",
		inc("title.toml"):     "only [[items]] belong",
		inc("self.toml"):      "includes itself",
		inc("loop/a.toml"):    "includes itself",
		inc("back.toml"):      "includes itself",
		inc("chain/0.toml"):   "files deep",
		inc("gone.toml"):      "no such file",
		inc("../d.toml"):      "below the config's folder",
		inc("/etc/hostname"):  "below the config's folder",
		inc("link.toml"):      "leads outside",
		inc("linkdir/o.toml"): "leads outside",
		inc("many"):           "not a regular file",
		"[[items]]\ninclude='many/a.toml'\nid='z'":        "no other keys",
		strings.Repeat(inc("many/a.toml"), maxIncludes+1): "more than",
	} {
		if _, err := load(data); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40q: %v, want %q", data, err, want)
		}
	}
	if _, err := ParseConfig([]byte(inc("a.toml")), noEnv); err == nil || !strings.Contains(err.Error(), "only a config file") {
		t.Error(err)
	}
}
