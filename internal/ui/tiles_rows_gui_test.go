//go:build gui

package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// grid is what a section of tiles shows: "label", "label+" on, "label-" off,
// "label?" unknown; and the tile picked and the one with the cursor.
func grid(d *dialog) (tiles []string, picked, cursor string) {
	for _, w := range allByClass(widgetByClass(d.root, "spot-tiles"), "spot-tile") {
		tile := gtk.BaseWidget(w)
		s := widgetByClass(w, "spot-tile-label").(*gtk.Label).Text()
		if tile.HasCSSClass("spot-picked") {
			picked = s
		}
		if tile.HasCSSClass("spot-cursor") {
			cursor = s
		}
		if state := widgetByClass(w, "spot-tile-state").(*gtk.Label); state.Visible() {
			s += map[string]string{"On": "+", "Off": "-", "…": "?"}[state.Text()]
			if tile.HasCSSClass("spot-on") != (state.Text() == "On") {
				s += "!"
			}
		}
		tiles = append(tiles, s)
	}
	return tiles, picked, cursor
}

func shows(d *dialog, want ...string) func() bool {
	return func() bool { tiles, _, _ := grid(d); return slices.Equal(tiles, want) }
}

// Tiles of a command's lines are read again: the cursor and the pick stay on
// their tile, by key, wherever it goes, and Enter submits that key.
func TestTilesOfACommandAreReadAgain(t *testing.T) {
	rows := filepath.Join(t.TempDir(), "rows")
	put(t, rows, "one\t1\ntwo\t2\nthree\t3\n")
	d, ended := jobDialog(t, "[[items]]\ntype='tiles'\nid='w'\nrefresh=500\nrun='cat "+rows+"'\n[submit]\nstdout='{w}'\n", nil)
	present(t, d)
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Right, 0, nil)
	if tiles, _, cursor := grid(d); len(tiles) != 3 || cursor != "three" {
		t.Fatalf("%q, cursor %q", tiles, cursor)
	}
	put(t, rows, "new\t0\nTHREE\t3\none\t1\nlast\t9\n")
	waitFor(t, "the new tiles", shows(d, "new", "THREE", "one", "last"))
	if _, picked, cursor := grid(d); picked != "one" || cursor != "THREE" {
		t.Errorf("picked %q, cursor %q", picked, cursor)
	}
	put(t, rows, "one\t1\nTHREE\t3\n")
	waitFor(t, "fewer", shows(d, "one", "THREE"))
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 1 || d.out.String() != "3\n" {
		t.Errorf("%v %q", *ended, d.out.String())
	}
}

// No tiles: Enter submits nothing. When some come the keyboard is on them.
func TestTilesThatComeLater(t *testing.T) {
	rows := filepath.Join(t.TempDir(), "rows")
	put(t, rows, "")
	d, ended := jobDialog(t, "[[items]]\ntype='tiles'\nid='w'\nrun='cat "+rows+"'\n[submit]\nstdout='{w}'\n", nil)
	present(t, d)
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 0 {
		t.Fatalf("ended with %q", d.out.String())
	}
	put(t, rows, "a\nb\n")
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "tiles", shows(d, "a", "b"))
	if _, picked, cursor := grid(d); picked != "a" || cursor != "a" {
		t.Errorf("picked %q, cursor %q", picked, cursor)
	}
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 1 || d.out.String() != "b\n" {
		t.Errorf("%v %q", *ended, d.out.String())
	}
}

// Picking a tile with a state switches it and the dialog stays; the states are
// read again, so the one that was active goes out. A reading that fails leaves
// the tiles but no state, and picking one then changes nothing.
func TestTilesOfACommandSwitch(t *testing.T) {
	dir := t.TempDir()
	now, log := filepath.Join(dir, "now"), filepath.Join(dir, "log")
	put(t, now, "1")
	toml := `[[items]]
type='tiles'
id='w'
run='''n=$(cat ` + now + `) || exit 1; for i in 1 2 -3; do [ $i = $n ] && s=on || s=off; printf 'W%s\t%s\t%s\n' $i $i $s; done'''
on_change='''echo {key} {value} >> ` + log + `; echo {key} > ` + now + `'''
`
	d, ended := jobDialog(t, toml, nil)
	present(t, d)
	if !shows(d, "W1+", "W2-", "W-3-")() {
		tiles, _, _ := grid(d)
		t.Fatalf("%q", tiles)
	}
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the other to light", shows(d, "W1-", "W2+", "W-3-"))
	if got := read(log); strings.TrimSpace(got) != "2 on" {
		t.Errorf("ran with %q", got)
	}
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	if !strings.Contains(errorShown(d), "allow_leading_dash") {
		t.Errorf("a key like an option: said %q", errorShown(d))
	}
	if err := renameAway(now); err != nil {
		t.Fatal(err)
	}
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "no states", shows(d, "W1?", "W2?", "W-3?"))
	d.onKey(gdk.KEY_Left, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	settleLoop()
	if got := read(log); strings.TrimSpace(got) != "2 on" {
		t.Errorf("an unknown one was switched: %q", got)
	}
	put(t, now, "1")
	waitFor(t, "the states back", func() bool {
		d.onKey(gdk.KEY_F5, 0, nil)
		return shows(d, "W1+", "W2-", "W-3-")() && errorShown(d) == ""
	})
	if len(*ended) != 0 {
		t.Errorf("ended %v", *ended)
	}
}

// Tiles of a mod's value follow it, and a pick makes its request.
func TestTilesOfAModFollowIt(t *testing.T) {
	m := &watchMods{updates: make(chan config.ModUpdate, 1), stopped: make(chan struct{})}
	rows := func(on string) string {
		return `[{"label":"web","key":"1","icon":"firefox","state":` + map[bool]string{true: "true", false: "false"}[on == "1"] +
			`},{"label":"code","key":"2","state":` + map[bool]string{true: "true", false: "false"}[on == "2"] + `}]`
	}
	m.values = map[string]string{"hypr.spaces": rows("1")}
	m.onCall = func(f *fakeMods, args []string) { f.values["hypr.spaces"] = rows(args[0]) }
	d, _ := jobDialog(t, "[[items]]\ntype='tiles'\nid='w'\nfrom='hypr.spaces'\ncall='hypr.go'\n", m)
	present(t, d)
	if !shows(d, "web+", "code-")() {
		t.Fatal("not the mod's tiles")
	}
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the request to show", shows(d, "web-", "code+"))
	if m.made() != "hypr.go(2,on)" {
		t.Errorf("made %q", m.made())
	}
	m.updates <- config.ModUpdate{Result: json.RawMessage(rows("1"))}
	waitFor(t, "the new value", shows(d, "web+", "code-"))
	m.updates <- config.ModUpdate{Result: json.RawMessage(rows("1")), Warning: "an old value"}
	waitFor(t, "no old state", shows(d, "web?", "code?"))
}

func renameAway(path string) error { return os.Rename(path, path+".gone") }

// present shows the dialog in a window, so that its widgets can have the keyboard.
func present(t *testing.T, d *dialog) {
	t.Helper()
	if os.Getenv("GDK_BACKEND") != "broadway" {
		t.Skip("needs a window: just test-keys")
	}
	win := gtk.NewWindow()
	win.SetChild(d.root)
	win.Present()
	t.Cleanup(win.Destroy)
	pump(func() bool { return false })
	d.focusFirst()
	settleLoop()
}
