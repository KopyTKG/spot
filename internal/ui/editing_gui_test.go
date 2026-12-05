//go:build gui

package ui

import (
	"os"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// Every dialog and menu of a setup in editing mode says so, and until when;
// one that is not says nothing of it (#58).
func TestADialogInEditingModeSaysSo(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	const line = "Editing mode is on until 15:30: files of this setup that changed load without approval"
	for _, toml := range []string{listCfg, treeMenu} {
		cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatal(err)
		}
		build := func() *dialog {
			if cfg.IsMenu() {
				return newMenu(cfg, "/tmp/menu.toml", "", os.Environ(), t.TempDir(), nil, nil)
			}
			return newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
		}
		if widgetByClass(build().root, "spot-editing") != nil {
			t.Error("said with no editing mode")
		}
		cfg.Editing = line
		d := build()
		l, ok := widgetByClass(d.root, "spot-editing").(*gtk.Label)
		if !ok || l.Text() != line || !l.IsVisible() {
			t.Fatalf("menu %v: the line is not there: %v", cfg.IsMenu(), l)
		}
		if first := d.root.FirstChild(); !strings.Contains(first.(*gtk.Label).Text(), "Editing mode") {
			t.Error("not first")
		}
	}
}

// No stylesheet hides the line: while editing is on, a setup's loads unchecked.
func TestNoStylesheetHidesTheEditingLine(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte(listCfg), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Editing = "Editing mode is on until 15:30"
	l := widgetByClass(newDialog(cfg, os.Environ(), t.TempDir(), nil, nil).root, "spot-editing").(*gtk.Label)
	_, plain, _, _ := l.Measure(gtk.OrientationVertical, -1)
	p := gtk.NewCSSProvider()
	p.LoadFromString("label.spot-editing, .spot-editing { font-size: 0; padding: 0; min-height: 0; color: transparent; }")
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), p, gtk.STYLE_PROVIDER_PRIORITY_USER)
	t.Cleanup(func() { gtk.StyleContextRemoveProviderForDisplay(gdk.DisplayGetDefault(), p) })
	if _, hidden, _, _ := l.Measure(gtk.OrientationVertical, -1); hidden < plain || plain < 10 {
		t.Errorf("height %d, was %d", hidden, plain)
	}
}
