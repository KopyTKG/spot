//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

// The app browser by keyboard alone: categories, into one, search, the menu of
// an application, and Enter that launches (#107).
func TestAppBrowser(t *testing.T) {
	data := t.TempDir()
	apps := filepath.Join(data, "applications")
	os.MkdirAll(apps, 0o700)
	ran := filepath.Join(data, "ran")
	for name, cats := range map[string]string{"Alpha": "Network;", "Beta": "Game;", "Gamma": "Game;"} {
		os.WriteFile(filepath.Join(apps, name+".desktop"),
			[]byte("[Desktop Entry]\nType=Application\nName="+name+"\nExec=touch "+ran+name+"\nCategories="+cats+"\n"), 0o600)
	}
	t.Setenv("XDG_DATA_HOME", data)
	toml := "[[items]]\ntype='apps'\nid='app'\nbrowse=true\n[apps]\npaths=['" + apps + "']\nfrecency=false\n"
	list := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(data, "spot", name))
		return strings.TrimSpace(string(b))
	}

	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d := newDialog(cfg, os.Environ(), data, nil, nil)
	ended := 0
	d.finish = func(result) { ended++ }
	win := gtk.NewWindow()
	win.SetChild(d.root)
	win.Present()
	t.Cleanup(win.Destroy)
	press := func(state gdk.ModifierType, keys ...uint) {
		for _, k := range keys {
			d.onKey(k, state, nil)
		}
	}
	b := d.browser
	at := func(what string, cat, app int) {
		t.Helper()
		if b.cat != cat || b.app != app {
			t.Errorf("%s: category %d, application %d; want %d, %d", what, b.cat, b.app, cat, app)
		}
	}
	at("opened", -1, -1)
	if b.fly.Opacity() != 0 {
		t.Error("the applications show before a category is taken")
	}
	press(0, gdk.KEY_Down)
	at("first category", 0, -1)
	press(0, gdk.KEY_Down)
	at("second", 1, -1)
	press(0, gdk.KEY_Down, gdk.KEY_Right, gdk.KEY_Down)
	at("into the first", 0, 1)
	press(0, gdk.KEY_Left)
	at("back", 0, -1)

	press(0, gdk.KEY_Return, gdk.KEY_Menu, gdk.KEY_Return) // Beta: pin
	if list("pinned-apps") != "Beta" {
		t.Errorf("pinned: %q", list("pinned-apps"))
	}
	at("after pinning", 0, 0)
	press(gdk.ControlMask, gdk.KEY_Delete)
	if list("hidden-apps") != "Beta" || list("pinned-apps") != "" {
		t.Errorf("hidden %q, pinned %q", list("hidden-apps"), list("pinned-apps"))
	}

	// Moving the only application of a category away takes the category with it.
	press(0, gdk.KEY_Menu, gdk.KEY_Down, gdk.KEY_Down, gdk.KEY_Return, gdk.KEY_Return) // Gamma: Move to, Internet
	if list("app-categories") != "Gamma\tInternet" {
		t.Errorf("moved: %q", list("app-categories"))
	}
	if len(b.groups) != 1 || b.cat != 0 || b.app != -1 {
		t.Errorf("%d categories, shown %d", len(b.groups), b.cat)
	}

	b.search.SetText("nothing at all")
	at("found nothing", 0, -1)
	if b.stack.VisibleChild() == nil || b.current() == nil || len(b.current()) != 0 {
		t.Error("a search that finds nothing")
	}
	b.search.SetText("alp")
	at("found", 0, 0)
	press(0, gdk.KEY_Return)
	waitFor(t, "the launch", func() bool { _, err := os.Stat(ran + "Alpha"); return err == nil })
	if ended != 1 {
		t.Errorf("ended %d times", ended)
	}
}
