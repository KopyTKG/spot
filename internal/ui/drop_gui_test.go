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

const moving = `
[[items]]
type = "tiles"
id = "space"
run = '''printf 'One\t1\nTwo\tit'"'"'s; touch $P\nThree\t-3\n' '''
accepts = ["window", "space"]
on_drop = '''[ {value} != bad ] || { echo no such window >&2; exit 1; }; printf '%s>%s|%s\n' {value} {key} "$SPOT_VALUE" >> LOG'''
[[items]]
type = "list"
id = "window"
run = "printf 'term\nbad\n-x\n'"
[[items]]
type = "list"
id = "other"
options = ["loose"]
[submit]
stdout = "{window}"
`

// centre is the middle of w in the dialog.
func centre(t *testing.T, d *dialog, w gtk.Widgetter) (x, y float64) {
	t.Helper()
	r, ok := gtk.BaseWidget(w).ComputeBounds(d.root)
	if !ok || r.Width() == 0 {
		t.Fatal("it has no place")
	}
	return float64(r.X() + r.Width()/2), float64(r.Y() + r.Height()/2)
}

func rowOf(t *testing.T, d *dialog, text string) gtk.Widgetter {
	t.Helper()
	for _, w := range allByClass(d.root, "spot-list-row") {
		if l, ok := w.(*gtk.Label); ok && l.Text() == text && gtk.BaseWidget(l).Mapped() {
			return l
		}
	}
	t.Fatalf("no row %q", text)
	return nil
}

func movingDialog(t *testing.T) (d *dialog, ended *[]result, moved func(want string)) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	d, ended = jobDialog(t, strings.NewReplacer("LOG", log, "$P", dir+"/pwned").Replace(moving), nil)
	present(t, d)
	return d, ended, func(want string) {
		t.Helper()
		want = strings.TrimSpace(strings.ReplaceAll(want, "$P", dir+"/pwned"))
		waitFor(t, "the move "+want, func() bool { return read(log) == want })
		if _, err := os.Stat(dir + "/pwned"); err == nil {
			t.Fatal("a tile's key was run by the shell")
		}
	}
}

func held(d *dialog) bool { return len(allByClass(d.root, "spot-takes")) > 0 }

// Ctrl+X takes the row up, Enter puts it on the tile the arrow keys went to.
func TestMovingWithTheKeyboard(t *testing.T) {
	d, ended, moved := movingDialog(t)
	search := allByClass(d.root, "spot-search")
	focus := func(i int) gtk.Widgetter {
		gtk.BaseWidget(search[i]).GrabFocus()
		settleLoop()
		return d.root.Root().Focus()
	}
	// A list nothing takes from, and text that is marked, are left alone.
	if d.onKey(gdk.KEY_x, gdk.ControlMask, focus(1)) || held(d) {
		t.Error("a row nothing takes was picked up")
	}
	entry := search[0].(*gtk.SearchEntry)
	entry.SetText("t")
	at := focus(0)
	entry.SelectRegion(0, -1)
	if d.onKey(gdk.KEY_x, gdk.ControlMask, at) || held(d) {
		t.Error("Ctrl+X did not leave marked text to be cut")
	}
	entry.SetText("")
	pick := func() {
		t.Helper()
		if !d.onKey(gdk.KEY_x, gdk.ControlMask, focus(0)) || !held(d) {
			t.Fatal("not picked up")
		}
	}
	pick()
	d.onKey(gdk.KEY_Escape, 0, nil)
	if held(d) || len(*ended) != 0 {
		t.Fatal("Esc did not only put it back")
	}
	pick()
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	moved("term>it's; touch $P|term\n")
	if held(d) || len(*ended) != 0 {
		t.Error("it is still held, or the dialog ended")
	}
	// Onto a tile whose key is like an option: refused, and said.
	pick()
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Right, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "why not", func() bool { return strings.Contains(errorShown(d), "allow_leading_dash") })
	moved("term>it's; touch $P|term\n")
}

// A drag from a row or a tile to a tile; nowhere and onto itself change nothing.
func TestMovingWithTheMouse(t *testing.T) {
	d, ended, moved := movingDialog(t)
	m := d.moves
	tiles := allByClass(d.root, "spot-tile")
	drag := func(from, to gtk.Widgetter) {
		t.Helper()
		x, y := centre(t, d, from)
		if !m.grab(x, y) {
			t.Fatal("nothing to drag there")
		}
		x, y = centre(t, d, to)
		m.drag(x, y)
		m.release(x, y)
		if held(d) || len(allByClass(d.root, "spot-drop")) != 0 {
			t.Error("it is still held")
		}
	}
	x, y := centre(t, d, rowOf(t, d, "loose"))
	if m.grab(x, y) {
		t.Error("a row nothing takes was dragged")
	}
	drag(rowOf(t, d, "term"), rowOf(t, d, "loose"))
	drag(tiles[0], tiles[0])
	drag(rowOf(t, d, "term"), tiles[0])
	moved("term>1|term\n")
	drag(tiles[0], tiles[1])
	moved("term>1|term\n1>it's; touch $P|1\n")
	drag(rowOf(t, d, "-x"), tiles[0])
	if !strings.Contains(errorShown(d), "allow_leading_dash") {
		t.Errorf("a row like an option: said %q", errorShown(d))
	}
	drag(rowOf(t, d, "bad"), tiles[0])
	waitFor(t, "why it failed", func() bool { return errorShown(d) == "no such window" })
	x, y = centre(t, d, rowOf(t, d, "term"))
	m.grab(x, y)
	x, y = centre(t, d, tiles[1])
	m.drag(x, y)
	if !gtk.BaseWidget(tiles[1]).HasCSSClass("spot-drop") {
		t.Error("the tile under the mouse is not marked")
	}
	d.release() // the dialog ends in the middle of it
	moved("term>1|term\n1>it's; touch $P|1\n")
	if len(*ended) != 0 {
		t.Error("the dialog was submitted")
	}
}
