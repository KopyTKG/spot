//go:build gui

package ui

import (
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

const sideBySide = `
[[items]]
type='row'
items=['left','right']
[[items]]
type='column'
id='left'
items=['a','b']
[[items]]
type='column'
id='right'
items=['t','c']
[[items]]
type='toggle'
id='b'
label='b'
[[items]]
type='toggle'
id='a'
label='a'
[[items]]
type='toggle'
id='c'
label='c'
[[items]]
type='tiles'
id='t'
columns=2
tiles=[{label='t1',value='1'},{label='t2',value='2'}]
[[items]]
type='toggle'
id='last'
label='last'
[submit]
stdout='{a}{b}{c}{t}{last}'
`

// The arrows go by where items are: Down stays in its column, Left and Right
// cross to the other, and every item keeps its value for the submit.
func TestKeysGoByPlace(t *testing.T) {
	k := inWindow(t, sideBySide, t.TempDir())
	on := func() string {
		if at := k.at(); at == "tile 1" || at == "tile 2" {
			return at
		}
		if c, ok := k.win.Focus().(*gtk.CheckButton); ok {
			return c.Label()
		}
		return k.at()
	}
	go1 := func(key uint, want string) {
		t.Helper()
		k.d.onKey(key, 0, k.win.Focus())
		if got := on(); got != want {
			t.Errorf("on %q, want %q", got, want)
		}
	}
	var checks []*gtk.CheckButton
	find[*gtk.CheckButton](k.d.root, &checks)
	checks[0].GrabFocus() // a
	if on() != "a" {
		t.Fatalf("starts on %q: the column does not decide the order", on())
	}
	go1(gdk.KEY_Down, "b")
	go1(gdk.KEY_Down, "last")
	go1(gdk.KEY_Up, "c") // under both columns: the nearest, the right one reaches further down
	go1(gdk.KEY_Up, "tile 1")
	go1(gdk.KEY_Left, "a")
	go1(gdk.KEY_Down, "b")
	go1(gdk.KEY_Up, "a")
	go1(gdk.KEY_Right, "tile 1")
	go1(gdk.KEY_Right, "tile 2")
	go1(gdk.KEY_Right, "tile 2") // nothing further
	go1(gdk.KEY_Down, "c")
	go1(gdk.KEY_Down, "last")
	checks[0].GrabFocus()
	go1(gdk.KEY_Right, "tile 1")
	go1(gdk.KEY_Left, "a")
	checks[0].SetActive(true)
	k.d.onKey(gdk.KEY_Return, 0, k.win.Focus())
	if got := k.d.out.String(); got != "truefalsefalse1false\n" {
		t.Errorf("submitted %q", got)
	}
}
