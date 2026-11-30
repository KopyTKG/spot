//go:build gui

package ui

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// collect runs the garbage collector and the main loop until finalizers are done:
// freeing a widget tree takes a round of each per level.
func collect() {
	for i := 0; i < 30; i++ {
		runtime.GC()
		time.Sleep(2 * time.Millisecond)
		for glib.MainContextDefault().Iteration(false) {
		}
	}
}

func residentKB(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Skip(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "VmRSS:") {
			n, _ := strconv.Atoi(strings.Fields(l)[1])
			return n
		}
	}
	t.Skip("no VmRSS")
	return 0
}

// The daemon builds a dialog per request and lives for days: a closed one must
// leave nothing behind, neither its widgets nor its list rows.
func TestClosedDialogsAreFreed(t *testing.T) {
	const cfg = `
[actions]
x = [{ label = "x", exec = "true" }]
[[items]]
type    = "list"
id      = "c"
stdin   = true
actions = "x"
[[items]]
type = "tiles"
id   = "t"
[[items.tiles]]
label = "a"
value = "a"
actions = "x"
[[items]]
type     = "field"
id       = "f"
required = true
actions  = "x"
[[items]]
type  = "switch"
id    = "s"
label = "s"
[[items]]
type    = "segmented"
id      = "g"
options = ["a", "b"]
[[items]]
type  = "button"
id    = "b"
label = "b"
exec  = "true"
[[items]]
type      = "scale"
id        = "v"
on_change = "true"
[[items]]
type     = "list"
id       = "w"
switches = true
options  = ["a\ta\ton"]
[[items]]
type = "image"
id   = "im"
file = "/nonexistent.png"
[[items]]
type    = "list"
id      = "pv"
options = ["a"]
preview = "true"
[submit]
stdout = "{c}"
`
	gtk.Init()
	rows := make([]string, 500)
	for i := range rows {
		rows[i] = "row " + strconv.Itoa(i)
	}
	build := func() *coreglib.WeakRef[*gtk.Box] {
		c, err := config.ParseConfig([]byte(cfg), func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatal(err)
		}
		c.Items[0].Options = rows
		d := newDialog(c, nil, t.TempDir(), &config.BackSpec{Label: "Back"}, nil)
		ref := coreglib.NewWeakRef(d.root)
		d.release()
		return ref
	}
	round := func(n int) (alive int) {
		var refs []*coreglib.WeakRef[*gtk.Box]
		for i := 0; i < n; i++ {
			refs = append(refs, build())
			if i%10 == 9 {
				collect()
			}
		}
		collect()
		for _, r := range refs {
			if r.Get() != nil {
				alive++
			}
		}
		return alive
	}
	round(100) // warm up: allocator arenas, type registrations, caches
	before := residentKB(t)
	if alive := round(200); alive != 0 {
		t.Errorf("%d of 200 closed dialogs are still alive", alive)
	}
	// Leaking only the rows cost about 800 KB a dialog, 200 MB and more here;
	// without a leak the figure wanders by some 50 MB with what ran before.
	if grown := residentKB(t) - before; grown > 100*1024 {
		t.Errorf("memory grew %d KB over 200 dialogs", grown)
	}
}

// The same with the rows on screen and the menu of actions left open.
func TestDialogsWithOpenActionsAreFreed(t *testing.T) {
	gtk.Init()
	const cfg = "[actions]\nx=[{label='x',exec='true'}]\n[[items]]\ntype='list'\nid='c'\nstdin=true\nactions='x'\n"
	var refs []*coreglib.WeakRef[*gtk.Box]
	win := gtk.NewWindow()
	defer win.Destroy()
	win.Present()
	for range 20 {
		func() {
			c, err := config.ParseConfig([]byte(cfg), func(string) (string, bool) { return "", false })
			if err != nil {
				t.Fatal(err)
			}
			c.Items[0].Options = []string{"a", "b", "c"}
			d := newDialog(c, nil, t.TempDir(), nil, nil)
			win.SetChild(d.root)
			if !pump(func() bool { return d.root.Mapped() }) {
				t.Skip("no window")
			}
			settle(30 * time.Millisecond)
			d.onKey(gdk.KEY_Menu, 0, nil)
			if !menuOpen(d) {
				t.Fatal("no menu")
			}
			refs = append(refs, coreglib.NewWeakRef(d.root))
			win.SetChild(nil)
			d.release()
		}()
		collect()
	}
	collect()
	alive := 0
	for _, r := range refs {
		if r.Get() != nil {
			alive++
		}
	}
	// The window may still hold what it showed last.
	if alive > 1 {
		t.Errorf("%d of %d are still alive", alive, len(refs))
	}
}
