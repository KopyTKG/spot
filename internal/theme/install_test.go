package theme

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

const colours = `[colors]
bg="#000000"
surface="#111111"
raised="#222222"
line="#333333"
text="#eeeeee"
muted="#999999"
accent="#ff0000"
ok="#00ff00"
warn="#ffff00"
err="#ff0000"
`

func TestOwnThemeIsInstalledWhole(t *testing.T) {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	was, by := Folder, Trust
	Folder, Trust = d+"/installed", rootonly.Check{Owner: os.Getuid(), Top: d}
	t.Cleanup(func() { Folder, Trust = was, by })
	write := func(name, file, text string) {
		os.MkdirAll(filepath.Join(d, "own", name), 0o700)
		if err := os.WriteFile(filepath.Join(d, "own", name, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("mine", Colours, colours)
	write("mine", Style, ".spot-root { border-radius: 3px; }\n")
	src, err := Read(d+"/own", "mine")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load("mine"); err == nil {
		t.Fatal("usable before it is installed")
	}
	if err := Install(src); err != nil {
		t.Fatal(err)
	}
	write("mine", Style, "window { }\n") // editing the own copy does nothing
	th, err := Load("mine")
	if err != nil || th.Shipped || !strings.Contains(th.CSS(), "border-radius: 3px") {
		t.Fatal(err, th)
	}
	os.Chmod(Folder+"/mine/theme.css", 0o666)
	if _, err := Load("mine"); err == nil {
		t.Fatal("others can write it, and it was used")
	}
	if had, err := Remove("mine"); !had || err != nil {
		t.Fatal(had, err)
	}
	for name, css := range map[string]string{"a": "@import 'x.css';", "b": "* { background: URL(/tmp/x); }", "c": `@\69mport "x";`} {
		write(name, Colours, colours)
		write(name, Style, css)
		if _, err := Read(d+"/own", name); err == nil {
			t.Error(css, "was taken")
		}
	}
	write("linked", Colours, colours)
	if err := os.Symlink(d+"/own/extra-target", d+"/own/linked/"+Style); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(d+"/own/extra-target", []byte("window { }"), 0o600)
	if _, err := Read(d+"/own", "linked"); err == nil {
		t.Error("a link was taken")
	}
	write("bare", Style, "window { }")
	if _, err := Read(d+"/own", "bare"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Error("without its colours:", err) // it is there, and not whole
	}
	write("extra", Colours, colours)
	write("extra", "picture.png", "x")
	for _, bad := range []string{"extra", "paper", "none", "remove", "../mine", "Big"} {
		if _, err := Read(d+"/own", bad); err == nil {
			t.Error(bad, "was taken")
		}
	}
}
