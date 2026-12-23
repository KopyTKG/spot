//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// splitDialog is devices on the left and the chosen one on the right; reads
// counts how often the right is read.
func splitDialog(t *testing.T, extra string) (d *dialog, win *gtk.Window, reads func() int) {
	t.Helper()
	gtk.Init()
	dir := t.TempDir()
	count := filepath.Join(dir, "reads")
	toml := `
width = 600
[[items]]
type     = "split"
id       = "s"
position = 40
items    = ["devices", "device"]
` + extra + `
[[items]]
type    = "list"
id      = "devices"
options = ["alpha", "beta", "gamma"]

[[items]]
type  = "column"
id    = "device"
items = ["name", "note"]

[[items]]
type  = "info"
id    = "name"
label = "Name"
state = "echo x >> '` + count + `'; echo \"device $SPOT_VALUE_DEVICES\""

[[items]]
type = "field"
id   = "note"
`
	cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d = newDialog(cfg, append(os.Environ(), "SPOT_VALUE_DEVICES=from the caller"), dir, nil, nil)
	d.finish = func(result) {}
	win = onScreen(t, d)
	reads = func() int { b, _ := os.ReadFile(count); return strings.Count(string(b), "x") }
	return d, win, reads
}

func infoText(d *dialog) string {
	if l, ok := widgetByClass(d.root, "spot-info-value").(*gtk.Label); ok {
		return l.Label()
	}
	return ""
}

// The second part follows the row chosen in the first: it is read again, once,
// a moment after the choice stays, and its commands have the row as
// $SPOT_VALUE_<ID>, never the caller's variable of that name.
func TestASplitFollowsThePick(t *testing.T) {
	d, win, reads := splitDialog(t, "")
	if !pump(func() bool { return infoText(d) == "device alpha" }) {
		t.Fatalf("it shows %q", infoText(d))
	}
	before := reads()
	var lists []*gtk.ListView
	find[*gtk.ListView](d.root, &lists)
	lists[0].GrabFocus()
	d.onKey(gdk.KEY_Down, 0, win.Focus())
	d.onKey(gdk.KEY_Down, 0, win.Focus())
	if !pump(func() bool { return infoText(d) == "device gamma" }) {
		t.Fatalf("it shows %q", infoText(d))
	}
	settle(400 * time.Millisecond)
	if n := reads() - before; n != 1 {
		t.Errorf("read %d times for two steps", n)
	}
}

// The divider starts where position says, and F6 goes between the parts.
func TestASplitHasADivider(t *testing.T) {
	d, win, _ := splitDialog(t, "")
	var paneds []*gtk.Paned
	find[*gtk.Paned](d.root, &paneds)
	if len(paneds) != 1 || paneds[0].Orientation() != gtk.OrientationHorizontal {
		t.Fatal(paneds)
	}
	p := paneds[0]
	if !pump(func() bool { return p.Position() > 0 }) {
		t.Fatal("the divider was not placed")
	}
	if share := float64(p.Position()) / float64(p.Width()); share < 0.35 || share > 0.45 {
		t.Errorf("the first part has %.0f%%", share*100)
	}
	inPart := func(i int) bool {
		f := win.Focus()
		var parts []*gtk.Box
		find[*gtk.Box](d.root, &parts)
		n := 0
		for _, b := range parts {
			if b.HasCSSClass("spot-split-part") {
				if n == i {
					return f != nil && gtk.BaseWidget(f).IsAncestor(b)
				}
				n++
			}
		}
		return false
	}
	var lists []*gtk.ListView
	find[*gtk.ListView](d.root, &lists)
	lists[0].GrabFocus()
	for _, want := range []int{1, 0, 1} {
		if !d.onKey(gdk.KEY_F6, 0, win.Focus()) {
			t.Fatal("F6 was not taken")
		}
		settleLoop()
		if !inPart(want) {
			t.Errorf("F6: not in part %d", want)
		}
	}

	d, _, _ = splitDialog(t, "vertical = true\n")
	paneds = nil
	find[*gtk.Paned](d.root, &paneds)
	if paneds[0].Orientation() != gtk.OrientationVertical {
		t.Error("vertical is not one above the other")
	}
}

// The demo of a split: the right says the device chosen on the left.
func TestTheSplitDemoFollows(t *testing.T) {
	k := demo(t, "split.toml")
	if !pump(func() bool { return infoText(k.d) == "speakers" }) {
		t.Fatalf("it shows %q", infoText(k.d))
	}
	var lists []*gtk.ListView
	find[*gtk.ListView](k.d.root, &lists)
	lists[0].GrabFocus()
	k.d.onKey(gdk.KEY_Down, 0, k.win.Focus())
	if !pump(func() bool { return infoText(k.d) == "headphones" }) {
		t.Errorf("it shows %q", infoText(k.d))
	}
}
