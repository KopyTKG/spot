//go:build gui

package ui

import (
	"os"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	_ "github.com/KopyTKG/spot/internal/action/themes" // theme.set
	"github.com/KopyTKG/spot/internal/theme"
)

// A button of the shipped picker switches the theme, and the dialog that stays
// up is painted with it at once (#102).
func TestAButtonSwitchesTheThemeWhileTheDialogStaysUp(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	src, err := os.ReadFile("../../examples/themes.toml")
	if err != nil {
		t.Fatal(err)
	}
	d, ended := modDialog(t, string(src), &fakeMods{})
	realize(t, d)
	followTheme()
	defer func() {
		// Take the theme off the display again, for the tests that follow.
		_ = theme.Use(theme.None)
		pump(func() bool { return false })
		theme.Used = nil
	}()
	btn := widgetByClass(d.root, "spot-button").(*gtk.Button) // Graphite
	before := btn.StyleContext().Color().String()
	btn.Activate()
	waitFor(t, "the theme chosen", func() bool { return theme.Current() == "graphite" })
	waitFor(t, "the dialog repainted", func() bool { return btn.StyleContext().Color().String() != before })
	if len(*ended) != 0 {
		t.Errorf("the dialog ended: %+v", *ended)
	}
}
