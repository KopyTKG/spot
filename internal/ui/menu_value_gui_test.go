//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func valueMenu(t *testing.T, toml string, mods config.ModSource) *dialog {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d := newMenu(cfg, "/tmp/menu.toml", "", os.Environ(), t.TempDir(), nil, mods)
	d.finish = func(result) {}
	onScreen(t, d)
	return d
}

// rowValues is each row's label and value as shown, "label=value", with "?"
// after one marked unknown.
func rowValues(d *dialog) string {
	var boxes []*gtk.Box
	find[*gtk.Box](d.root, &boxes)
	var out []string
	for _, box := range boxes {
		if !box.Mapped() || box.FirstChild() == nil {
			continue
		}
		if _, ok := box.FirstChild().(*gtk.CheckButton); !ok {
			continue
		}
		s := config.WithoutIcon(rowLabel(box).Text())
		if v, ok := rowLabel(box).NextSibling().(*gtk.Label); ok && v.HasCSSClass("spot-menu-value") {
			s += "=" + v.Text()
			if v.HasCSSClass("spot-unknown") {
				s += "?"
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

func problemText(d *dialog) string {
	var labels []*gtk.Label
	find[*gtk.Label](d.root, &labels)
	for _, l := range labels {
		if l.HasCSSClass("spot-error") && l.Visible() {
			return l.Text()
		}
	}
	return ""
}

// A row's value_run is read when the menu opens, on F5 and when the menu comes
// back; one that cannot be read shows "…"; searching finds labels, not values.
func TestAMenuRowShowsItsValue(t *testing.T) {
	file := filepath.Join(t.TempDir(), "wifi")
	os.WriteFile(file, []byte("scanning\nhome\n"), 0o600)
	d := valueMenu(t, `
[[page.main.entry]]
label     = "Wi-Fi"
exec      = "true"
value_run = "cat '`+file+`'"
[[page.main.entry]]
label     = "Power"
exec      = "true"
value_run = "echo nope >&2; exit 3"
[[page.main.entry]]
label = "Plain"
exec  = "true"
`, nil)
	want := func(what, rows string) {
		t.Helper()
		if !pump(func() bool { return rowValues(d) == rows }) {
			t.Errorf("%s: %q, want %q", what, rowValues(d), rows)
		}
	}
	want("open", "Wi-Fi=home | Power=…? | Plain")
	if p := problemText(d); p != "Power: unknown: nope" {
		t.Errorf("said %q", p)
	}
	os.WriteFile(file, []byte("work\n"), 0o600)
	d.onKey(gdk.KEY_F5, 0, nil)
	want("F5", "Wi-Fi=work | Power=…? | Plain")
	os.WriteFile(file, []byte("cafe\n"), 0o600)
	d.resumed()
	want("back", "Wi-Fi=cafe | Power=…? | Plain")

	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](d.root, &s)
	s[0].SetText("cafe")
	if !pump(func() bool { return rowValues(d) == "" }) {
		t.Errorf("a search for the value found %q", rowValues(d))
	}
}

// A row's value_from follows the mod; an old value is shown as "…".
func TestAMenuRowFollowsAModValue(t *testing.T) {
	m := &watchMods{updates: make(chan config.ModUpdate, 1), stopped: make(chan struct{})}
	m.values = map[string]string{"net.wifi": `"home"`}
	d := valueMenu(t, `
[[page.main.entry]]
label      = "Wi-Fi"
exec       = "true"
value_from = "net.wifi"
`, m)
	want := func(what, rows string) {
		t.Helper()
		if !pump(func() bool { return rowValues(d) == rows }) {
			t.Errorf("%s: %q, want %q", what, rowValues(d), rows)
		}
	}
	want("open", "Wi-Fi=home")
	m.updates <- config.ModUpdate{Result: []byte(`"cafe"`)}
	want("a new value", "Wi-Fi=cafe")
	m.updates <- config.ModUpdate{Result: []byte(`"cafe"`), Warning: "net: the last value; it ended"}
	want("an old value", "Wi-Fi=…?")
	m.updates <- config.ModUpdate{Result: []byte(`7`)}
	want("a number", "Wi-Fi=7")
	d.cancel()
	d.release()
	if !pump(func() bool {
		select {
		case <-m.stopped:
			return true
		default:
			return false
		}
	}) {
		t.Error("closing did not stop following")
	}
}

// On a page shown as a grid, the value is under a tile's label.
func TestAMenuTileShowsItsValue(t *testing.T) {
	d := valueMenu(t, `
[page.main]
columns = 2
[[page.main.entry]]
label     = "Power"
exec      = "true"
value_run = "echo balanced"
[[page.main.entry]]
label = "Plain"
exec  = "true"
`, nil)
	tile := func() string {
		var labels []*gtk.Label
		find[*gtk.Label](d.root, &labels)
		var out []string
		for _, l := range labels {
			if l.HasCSSClass("spot-tile-state") {
				out = append(out, l.Text())
			}
		}
		return strings.Join(out, ",")
	}
	if !pump(func() bool { return tile() == "balanced" }) {
		t.Errorf("tiles show %q", tile())
	}
}

// The demo menu's row says the pretend profile.
func TestTheDemoMenuShowsAValue(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	dir, err := filepath.Abs("../../examples/components")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "demo.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseConfigAt(path, data, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "XDG_RUNTIME_DIR="+t.TempDir(), "SPOT_CONFIG_DIR="+dir)
	d := newMenu(cfg, path, "", env, dir, nil, nil)
	d.finish = func(result) {}
	onScreen(t, d)
	if !pump(func() bool { return strings.Contains(rowValues(d), "Controls that apply at once=balanced") }) {
		t.Errorf("%q", rowValues(d))
	}
}
