//go:build gui

package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

// In a window lower than its sections of tiles the keyboard brings a section's
// title into view with its first row, and gets back to the very top (#109).
func TestTilesScrollToTitles(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	var toml strings.Builder
	toml.WriteString("title='Grid'\n")
	for s := range 3 {
		fmt.Fprintf(&toml, "[[items]]\ntype='tiles'\nid='s%d'\nlabel='Section %d'\ncolumns=3\n", s, s)
		for i := range 15 {
			fmt.Fprintf(&toml, "[[items.tiles]]\nlabel='%d.%d'\nvalue='%d.%d'\n", s, i, s, i)
		}
	}
	cfg, err := config.ParseConfig([]byte(toml.String()), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
	scroll := gtk.NewScrolledWindow()
	scroll.SetChild(d.root)
	win := gtk.NewWindow()
	win.SetDefaultSize(500, 250)
	win.SetChild(scroll)
	win.Present()
	t.Cleanup(win.Destroy)
	adj := scroll.VAdjustment()
	waitFor(t, "the window's size", func() bool { return adj.PageSize() > 0 && adj.Upper() > 2*adj.PageSize() })
	d.focusFirst()
	settle := func() { // a layout, and any scroll GTK animates after it
		end := time.Now().Add(300 * time.Millisecond)
		pump(func() bool { return time.Now().After(end) })
	}
	press := func(key uint, times int) {
		for range times {
			d.onKey(key, 0, win.Focus())
			settle()
			// Wherever the keyboard goes, it is seen.
			c, ok := win.Focus().(*gtk.FlowBoxChild)
			if !ok {
				t.Fatalf("the keyboard is on %T", win.Focus())
			}
			r, ok := c.ComputeBounds(d.root)
			if y := float64(r.Y()) - adj.Value(); !ok || y < -0.5 || y+float64(r.Height()) > adj.PageSize()+0.5 {
				t.Errorf("tile %d is at %v of %v after key %d", c.Index(), y, adj.PageSize(), key)
			}
		}
	}
	// where the title of section s begins, as it is scrolled now
	title := func(s int) float64 {
		var items []gtk.Widgetter
		for c := d.root.FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
			if gtk.BaseWidget(c).HasCSSClass("spot-item") {
				items = append(items, c)
			}
		}
		r, ok := gtk.BaseWidget(items[s]).ComputeBounds(d.root)
		if !ok {
			t.Fatal("no bounds")
		}
		return float64(r.Y()) - adj.Value() // from the top of what is in view
	}
	settle()
	press(gdk.KEY_Down, 12) // into the last section
	if adj.Value() == 0 {
		t.Fatal("did not scroll")
	}
	press(gdk.KEY_Up, 7) // row by row to the first of the middle section
	if y := title(1); y < -0.5 || y > adj.PageSize() {
		t.Errorf("the title of the second section is at %v (scrolled %v of %v, page %v, focus %T, window active %v)", y, adj.Value(), adj.Upper(), adj.PageSize(), win.Focus(), win.IsActive())
	}
	press(gdk.KEY_Up, 12)
	if adj.Value() != 0 {
		t.Errorf("up to the top: scrolled %v", adj.Value())
	}
	press(gdk.KEY_Down, 12)
	press(gdk.KEY_Home, 1)
	if adj.Value() != 0 {
		t.Errorf("Home: scrolled %v", adj.Value())
	}
}

// With more above the tiles than fits, Home shows the first tile and not only the
// top, and going up into a field there brings the title with it.
func TestTilesHomeAndFieldAbove(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	var tiles strings.Builder
	tiles.WriteString("[[items]]\ntype='tiles'\nid='t'\ncolumns=3\n")
	for i := range 30 {
		fmt.Fprintf(&tiles, "[[items.tiles]]\nlabel='%d'\nvalue='%d'\n", i, i)
	}
	open := func(above string) (*dialog, *gtk.Window, *gtk.Adjustment, func(uint, int)) {
		cfg, err := config.ParseConfig([]byte("title='Grid'\n"+above+tiles.String()), func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatal(err)
		}
		d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
		scroll := gtk.NewScrolledWindow()
		scroll.SetChild(d.root)
		win := gtk.NewWindow()
		win.SetDefaultSize(500, 250)
		win.SetChild(scroll)
		win.Present()
		t.Cleanup(win.Destroy)
		adj := scroll.VAdjustment()
		waitFor(t, "the window's size", func() bool { return adj.PageSize() > 0 && adj.Upper() > 2*adj.PageSize() })
		d.focusFirst()
		press := func(key uint, times int) {
			for range times {
				d.onKey(key, 0, win.Focus())
				end := time.Now().Add(300 * time.Millisecond)
				pump(func() bool { return time.Now().After(end) })
			}
		}
		return d, win, adj, press
	}

	var info strings.Builder
	for i := range 20 {
		fmt.Fprintf(&info, "[[items]]\ntype='info'\nlabel='line %d'\nvalue='x'\n", i)
	}
	d, win, adj, press := open(info.String())
	press(gdk.KEY_Down, 3)
	press(gdk.KEY_Home, 1)
	c, ok := win.Focus().(*gtk.FlowBoxChild)
	if !ok || c.Index() != 0 {
		t.Fatalf("Home: the keyboard is on %T", win.Focus())
	}
	r, ok := c.ComputeBounds(d.root)
	if y := float64(r.Y()) - adj.Value(); !ok || y < -0.5 || y+float64(r.Height()) > adj.PageSize()+0.5 {
		t.Errorf("Home: the first tile is at %v of %v", y, adj.PageSize())
	}

	_, _, adj, press = open("[[items]]\ntype='field'\nid='f'\nlabel='Name'\n")
	press(gdk.KEY_Down, 8)
	if adj.Value() == 0 {
		t.Fatal("did not scroll")
	}
	press(gdk.KEY_Up, 8)
	if adj.Value() != 0 {
		t.Errorf("up into the field: scrolled %v", adj.Value())
	}
}
