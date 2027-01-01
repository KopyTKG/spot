//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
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

// The app center switches to picking, and back, keeping both lists (#104).
func TestAppCenterPicks(t *testing.T) {
	data := t.TempDir()
	apps := filepath.Join(data, "applications")
	os.MkdirAll(apps, 0o700)
	for _, n := range []string{"Alpha", "Beta"} {
		os.WriteFile(filepath.Join(apps, n+".desktop"), []byte("[Desktop Entry]\nType=Application\nName="+n+"\nExec=true\n"), 0o600)
	}
	t.Setenv("XDG_DATA_HOME", data)
	read := func(file string) string {
		b, _ := os.ReadFile(filepath.Join(data, "spot", file))
		return strings.TrimSpace(string(b))
	}
	center := inWindow(t, "[[items]]\ntype='apps'\nid='app'\nmanage=true\n[apps]\npaths=['"+apps+"']\nfrecency=false\n", data)
	way := widgetByClass(center.d.root, "spot-apps-way").(*gtk.Box)
	hide := way.FirstChild().(*gtk.ToggleButton)
	pick := way.LastChild().(*gtk.ToggleButton)
	pick.GrabFocus()
	pick.Activate() // as Enter does on it: the button clicks a moment later
	waitFor(t, "the choice", func() bool { return read("apps-mode") == "picked" })
	waitFor(t, "the keyboard back in the search box", func() bool {
		focus := center.win.Focus()
		return focus != nil && !within(focus, way)
	})
	said := func() bool { return widgetByClass(center.d.root, "spot-apps-none").(*gtk.Label).Visible() }
	if !said() {
		t.Error("that nothing is picked is not said")
	}
	center.d.onKey(gdk.KEY_Return, 0, nil)
	if said() {
		t.Error("still said with one picked")
	}
	if read("picked-apps") != "Alpha" || read("hidden-apps") != "" {
		t.Errorf("picked %q, hidden %q", read("picked-apps"), read("hidden-apps"))
	}
	hide.SetActive(true)
	center.d.onKey(gdk.KEY_Return, 0, nil)
	if read("apps-mode") != "" || read("hidden-apps") != "Alpha" || read("picked-apps") != "Alpha" {
		t.Errorf("mode %q, hidden %q, picked %q", read("apps-mode"), read("hidden-apps"), read("picked-apps"))
	}
}

// A launcher offers no removal that would do nothing or bring everything back,
// and one kept up takes up what is chosen meanwhile (#104).
func TestPickedLauncher(t *testing.T) {
	data := t.TempDir()
	apps := filepath.Join(data, "applications")
	os.MkdirAll(apps, 0o700)
	os.MkdirAll(filepath.Join(data, "spot"), 0o700)
	for _, n := range []string{"Alpha", "Beta"} {
		os.WriteFile(filepath.Join(apps, n+".desktop"), []byte("[Desktop Entry]\nType=Application\nName="+n+"\nExec=true\n"), 0o600)
	}
	t.Setenv("XDG_DATA_HOME", data)
	write := func(file, text string) { os.WriteFile(filepath.Join(data, "spot", file), []byte(text), 0o600) }
	write("apps-mode", "picked\n")
	toml := "[[items]]\ntype='apps'\nid='app'\n[apps]\npaths=['" + apps + "']\nfrecency=false\n"
	for _, picked := range []string{"", "Alpha\n"} {
		write("picked-apps", picked)
		k := inWindow(t, toml, data)
		k.d.onKey(gdk.KEY_Delete, gdk.ControlMask, k.win.Focus())
		if got, _ := os.ReadFile(filepath.Join(data, "spot", "picked-apps")); string(got) != picked {
			t.Errorf("picked %q became %q", picked, got)
		}
	}

	write("picked-apps", "Alpha\n")
	up := inWindow(t, "layer='bottom'\n"+toml, data)
	has := func(name string) bool {
		var found func(gtk.Widgetter) bool
		found = func(w gtk.Widgetter) bool {
			if l, ok := w.(*gtk.Label); ok && l.Text() == name {
				return true
			}
			for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
				if found(c) {
					return true
				}
			}
			return false
		}
		return found(up.d.root)
	}
	waitFor(t, "the picked one", func() bool { return has("Alpha") && !has("Beta") })
	write("picked-apps", "Beta\n")
	waitFor(t, "the choice made meanwhile", func() bool { return has("Beta") && !has("Alpha") })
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
