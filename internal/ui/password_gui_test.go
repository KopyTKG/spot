//go:build gui

package ui

import (
	"os"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// A password item shows its placeholder, as docs/toml.md says it takes one.
func TestPasswordPlaceholder(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte("[[items]]\ntype='password'\nid='p'\nplaceholder='passphrase'\n"), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
	var entries []*gtk.PasswordEntry
	find[*gtk.PasswordEntry](d.root, &entries)
	if len(entries) != 1 {
		t.Fatalf("%d password entries", len(entries))
	}
	if got := entries[0].ObjectProperty("placeholder-text"); got != "passphrase" {
		t.Errorf("placeholder %v", got)
	}
}
