//go:build gui

package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func infoShown(d *dialog) string {
	return widgetByClass(d.root, "spot-info-value").(*gtk.Label).Text()
}

// An info row shows its value, read again while open; what cannot be read is
// no value, and an empty one is.
func TestAnInfoRowShowsItsValue(t *testing.T) {
	d, _ := jobDialog(t, "[[items]]\ntype='info'\nlabel='K'\nvalue='fixed'\n", nil)
	if infoShown(d) != "fixed" {
		t.Errorf("%q", infoShown(d))
	}
	file := filepath.Join(t.TempDir(), "v")
	put(t, file, "one\n")
	d, _ = jobDialog(t, "[[items]]\ntype='info'\nlabel='K'\nstate='cat "+file+"'\nrefresh=500\n", nil)
	waitFor(t, "one", func() bool { return infoShown(d) == "one" })
	put(t, file, "two\n")
	waitFor(t, "two", func() bool { return infoShown(d) == "two" })
	put(t, file, "")
	waitFor(t, "an empty value", func() bool { return infoShown(d) == "–" })
	os.Remove(file)
	waitFor(t, "no value", func() bool { return infoShown(d) == "…" && errorShown(d) != "" })

	m := &watchMods{updates: make(chan config.ModUpdate, 1), stopped: make(chan struct{})}
	m.values = map[string]string{"net.ip": `"10.0.0.1"`}
	d, _ = jobDialog(t, "[[items]]\ntype='info'\nlabel='IP'\nfrom='net.ip'\n", m)
	waitFor(t, "the mod's value", func() bool { return infoShown(d) == "10.0.0.1" })
	m.updates <- config.ModUpdate{Result: json.RawMessage(`"10.0.0.2"`)}
	waitFor(t, "its new value", func() bool { return infoShown(d) == "10.0.0.2" })
}

// With copy, Enter on the row copies the value as it is, says so, and neither
// submits nor closes; it is where the keyboard starts only if nothing else is.
func TestAnInfoRowIsCopied(t *testing.T) {
	copied := fakeCopy(t)
	nasty := "-n $(touch pwned) 'q'"
	toml := "[[items]]\ntype='info'\nlabel='K'\ncopy=true\nvalue=\"" + nasty + "\"\n"
	d, ended := jobDialog(t, toml, nil)
	realize(t, d)
	row := widgetByClass(d.root, "spot-info-row")
	if d.firstFocus == nil || !gtk.BaseWidget(d.firstFocus).HasCSSClass("spot-info-row") {
		t.Error("the keyboard does not start on the only row there is")
	}
	if !d.onKey(gdk.KEY_Return, 0, row) {
		t.Error("Enter was not taken")
	}
	waitFor(t, "it to be said", func() bool { return infoShown(d) == "copied" })
	if got := read(copied); got != nasty+"|0" {
		t.Errorf("copied %q", got)
	}
	waitFor(t, "the value back", func() bool { return infoShown(d) == nasty })
	if len(*ended) != 0 {
		t.Errorf("ended %v", *ended)
	}
	d, _ = jobDialog(t, toml+"[[items]]\ntype='field'\nid='f'\n", nil)
	if gtk.BaseWidget(d.firstFocus).HasCSSClass("spot-control") {
		t.Error("the keyboard starts on the row, not in the field")
	}
}
