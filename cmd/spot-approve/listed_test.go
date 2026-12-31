package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// What spot manage listed is recorded only if it is still that, and all of it or
// none (#101).
func TestOnlyWhatWasListedIsApproved(t *testing.T) {
	d := t.TempDir()
	os.Chmod(filepath.Dir(d), 0o755) // records must be reachable
	os.Chmod(d, 0o755)
	s := approval.Store{Mods: d + "/mods", Records: d + "/approvals", Home: d, Config: d + "/config", Dir: d + "/state",
		Trust: rootonly.Check{Owner: os.Getuid(), Top: d}}
	write := func(rel, text string) {
		path := filepath.Join(d, rel)
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("mods/a/mod.toml", "description = 'a'\n")
	write("mods/a/init.lua", "local x = 1\n")
	write("dots/setup.toml", "covers = ['spot']\n")
	write("dots/spot/menu.toml", "title = 'Menu'\n")
	listed := func() []approval.Listed {
		m, err := s.Read("a")
		if err != nil {
			t.Fatal(err)
		}
		x, err := s.ReadSetup(d + "/dots")
		if err != nil {
			t.Fatal(err)
		}
		return []approval.Listed{{Kind: "mod", Name: "a", Hash: m.Hash}, {Kind: "setup", Name: x.Folder, Hash: x.Hash}}
	}
	self := func(f func() error) error { return f() }
	recorded := func() (bool, bool) { return s.Recorded("a"), s.SetupRecorded(d + "/dots") }

	was := listed()
	write("dots/spot/menu.toml", "title = 'Changed after it was listed'\n")
	if err := approveListed(io.Discard, self, s, was); err == nil || !strings.Contains(err.Error(), "Nothing was approved") {
		t.Fatal(err)
	}
	if mod, setup := recorded(); mod || setup {
		t.Fatal("recorded though one had changed:", mod, setup)
	}
	if err := approveListed(io.Discard, self, s, listed()); err != nil {
		t.Fatal(err)
	}
	if mod, setup := recorded(); !mod || !setup {
		t.Fatal("not recorded:", mod, setup)
	}
}
