//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
)

// Enter in the app center switches the application off and stays; ctrl+Delete
// in a launcher removes the selected one.
func TestAppCenter(t *testing.T) {
	data := t.TempDir()
	apps := filepath.Join(data, "applications")
	os.MkdirAll(apps, 0o700)
	for _, n := range []string{"Alpha", "Beta"} {
		os.WriteFile(filepath.Join(apps, n+".desktop"), []byte("[Desktop Entry]\nType=Application\nName="+n+"\nExec=true\n"), 0o600)
	}
	t.Setenv("XDG_DATA_HOME", data)
	toml := "[[items]]\ntype='apps'\nid='app'\n%s[apps]\npaths=['" + apps + "']\nfrecency=false\n"
	list := func() string {
		b, _ := os.ReadFile(filepath.Join(data, "spot", "hidden-apps"))
		return strings.TrimSpace(string(b))
	}

	center := inWindow(t, strings.Replace(toml, "%s", "manage=true\n", 1), data)
	center.d.onKey(gdk.KEY_Return, 0, center.win.Focus())
	if list() != "Alpha" || center.ended != 0 {
		t.Errorf("switched off: %q, ended %d", list(), center.ended)
	}
	center.d.onKey(gdk.KEY_Return, 0, center.win.Focus())
	if list() != "" {
		t.Errorf("switched on again: %q", list())
	}

	launcher := inWindow(t, strings.Replace(toml, "%s", "", 1), data)
	launcher.d.onKey(gdk.KEY_Delete, gdk.ControlMask, launcher.win.Focus())
	if list() != "Alpha" || launcher.ended != 0 {
		t.Errorf("removed: %q, ended %d", list(), launcher.ended)
	}
}

// A widget is not closed by Esc.
func TestWidgetStays(t *testing.T) {
	k := inWindow(t, "layer='bottom'\n[[items]]\ntype='clock'\n", t.TempDir())
	k.d.onKey(gdk.KEY_Escape, 0, k.win.Focus())
	k.d.cancel()
	if k.ended != 0 {
		t.Error("the widget was closed")
	}
}
