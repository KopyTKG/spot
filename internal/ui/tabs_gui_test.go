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

// tabsDialog is a dialog with three tabs; a meter on the second counts its
// readings in reads.
func tabsDialog(t *testing.T) (d *dialog, win *gtk.Window, ended *[]result, reads func() int) {
	t.Helper()
	gtk.Init()
	dir := t.TempDir()
	count := filepath.Join(dir, "reads")
	toml := `
[[items]]
type  = "tabs"
id    = "t"
items = ["sound", "display", "power"]

[[items]]
type  = "column"
id    = "sound"
label = "Sound"
items = ["name", "loud"]

[[items]]
type     = "field"
id       = "name"
required = true

[[items]]
type   = "switch"
id     = "loud"
label  = "Loud"
state  = "echo on"

[[items]]
type  = "column"
id    = "display"
label = "Display"
items = ["level", "where"]

[[items]]
type    = "meter"
id      = "level"
label   = "Level"
state   = "echo x >> '` + count + `'; echo 50"
refresh = 500

[[items]]
type    = "field"
id      = "where"
default = "left"

[[items]]
type  = "button"
id    = "power"
label = "Power"
exec  = "true"

[submit]
stdout = "{name} {where}"
`
	cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d = newDialog(cfg, os.Environ(), dir, nil, nil)
	ended = &[]result{}
	d.finish = func(r result) { *ended = append(*ended, r) }
	win = onScreen(t, d)
	reads = func() int { b, _ := os.ReadFile(count); return strings.Count(string(b), "x") }
	return d, win, ended, reads
}

func tabState(d *dialog) (labels []string, active []string, pages []*gtk.Box) {
	var buttons []*gtk.Button
	find[*gtk.Button](d.root, &buttons)
	for _, b := range buttons {
		if b.HasCSSClass("spot-tab") {
			labels = append(labels, b.Label())
			if b.HasCSSClass("spot-active") {
				active = append(active, b.Label())
			}
		}
	}
	var boxes []*gtk.Box
	find[*gtk.Box](d.root, &boxes)
	for _, b := range boxes {
		if b.HasCSSClass("spot-tab-page") {
			pages = append(pages, b)
		}
	}
	return labels, active, pages
}

// The tabs are named by their pages' labels, one page shows at a time, and the
// keys go between them, round; the keyboard goes to the first item of the page.
func TestTabsShowOnePageAtATime(t *testing.T) {
	d, win, _, _ := tabsDialog(t)
	labels, active, pages := tabState(d)
	if strings.Join(labels, ",") != "Sound,Display,Power" || strings.Join(active, ",") != "Sound" || len(pages) != 3 {
		t.Fatalf("tabs %q, active %q, %d pages", labels, active, len(pages))
	}
	for _, l := range labelsIn(pages[0]) {
		if l == "Sound" {
			t.Error("the page says its name again under the tab")
		}
	}
	press := func(key uint, state gdk.ModifierType) {
		t.Helper()
		if !d.onKey(key, state, win.Focus()) {
			t.Errorf("key %d %d not taken", key, state)
		}
		settleLoop()
	}
	on := func(want int) {
		t.Helper()
		_, active, _ := tabState(d)
		if !pages[want].Mapped() || pages[(want+1)%3].Mapped() || len(active) != 1 || active[0] != labels[want] {
			t.Errorf("on %q, want %q", active, labels[want])
		}
		if f := win.Focus(); want < 2 && (f == nil || !gtk.BaseWidget(f).IsAncestor(pages[want])) {
			t.Errorf("the keyboard is not on page %q", labels[want])
		}
	}
	on(0)
	press(gdk.KEY_Tab, gdk.ControlMask)
	on(1)
	press(gdk.KEY_Page_Down, gdk.ControlMask)
	on(2)
	press(gdk.KEY_Tab, gdk.ControlMask) // round
	on(0)
	press(gdk.KEY_ISO_Left_Tab, gdk.ControlMask|gdk.ShiftMask)
	on(2)
	press(gdk.KEY_2, gdk.ControlMask)
	on(1)
	press(gdk.KEY_9, gdk.ControlMask) // no such tab
	on(1)
	press(gdk.KEY_1, gdk.ControlMask)
	on(0)

	// Down stays on the page: past its last item there is nothing.
	win.Focus()
	for range 4 {
		d.onKey(gdk.KEY_Down, 0, win.Focus())
		settleLoop()
	}
	if f := win.Focus(); f == nil || !gtk.BaseWidget(f).IsAncestor(pages[0]) {
		t.Error("Down left the page")
	}

	// Nor does Tab, which goes round what can be on: never onto a hidden page.
	for range 8 {
		win.ChildFocus(gtk.DirTabForward)
		if f := win.Focus(); f != nil && (gtk.BaseWidget(f).IsAncestor(pages[1]) || gtk.BaseWidget(f).IsAncestor(pages[2])) {
			t.Fatal("Tab went onto a hidden page")
		}
	}

	// A click on a tab shows its page.
	var buttons []*gtk.Button
	find[*gtk.Button](d.root, &buttons)
	for _, b := range buttons {
		if b.Label() == "Display" {
			b.Activate()
		}
	}
	settleLoop()
	on(1)
}

// What is on a hidden page is read once as the dialog opens, then not while
// hidden; it is when its tab is shown, and from then on as often as it says.
func TestAHiddenTabIsNotRead(t *testing.T) {
	d, win, _, reads := tabsDialog(t)
	settle(300 * time.Millisecond)
	before := reads()
	if before != 1 {
		t.Errorf("read %d times as the dialog opened, not once", before)
	}
	settle(1300 * time.Millisecond)
	if got := reads(); got != before {
		t.Fatalf("read %d times while hidden", got-before)
	}
	d.onKey(gdk.KEY_Tab, gdk.ControlMask, win.Focus())
	if !pump(func() bool { return reads() > before }) {
		t.Fatal("not read when shown")
	}
	shown := reads()
	settle(1300 * time.Millisecond)
	if reads() < shown+2 {
		t.Errorf("read %d times in 1.3 s while shown", reads()-shown)
	}
}

// The submit has every item's value, those of hidden pages too; one that is
// missing brings its page forward.
func TestTabsSubmitEveryPage(t *testing.T) {
	d, win, ended, _ := tabsDialog(t)
	d.onKey(gdk.KEY_3, gdk.ControlMask, win.Focus())
	settleLoop()
	d.onKey(gdk.KEY_Return, gdk.ControlMask, nil)
	settleLoop()
	_, active, pages := tabState(d)
	if len(*ended) != 0 || len(active) != 1 || active[0] != "Sound" {
		t.Fatalf("ended %v, on %q", *ended, active)
	}
	if f := win.Focus(); f == nil || !gtk.BaseWidget(f).IsAncestor(pages[0]) {
		t.Error("the keyboard is not on the missing field")
	}
	var fields []*gtk.Entry
	find[*gtk.Entry](d.root, &fields)
	fields[0].SetText("me")
	d.onKey(gdk.KEY_2, gdk.ControlMask, win.Focus())
	settleLoop()
	d.onKey(gdk.KEY_Return, 0, win.Focus())
	if !pump(func() bool { return len(*ended) == 1 }) || d.out.String() != "me left\n" {
		t.Errorf("ended %v with %q", *ended, d.out.String())
	}
}

func labelsIn(w gtk.Widgetter) []string {
	var ls []*gtk.Label
	find[*gtk.Label](w, &ls)
	var s []string
	for _, l := range ls {
		s = append(s, l.Label())
	}
	return s
}

// The control centre is a window of three tabs.
func TestTheControlCentreHasTabs(t *testing.T) {
	gtk.Init()
	data, err := os.ReadFile("../../examples/control-centre/control-centre.toml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseConfig(data, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
	d.finish = func(result) {}
	onScreen(t, d)
	if labels, active, pages := tabState(d); strings.Join(labels, ",") != "Sound,Display,Power" || len(active) != 1 || len(pages) != 3 {
		t.Errorf("tabs %q, active %q, %d pages", labels, active, len(pages))
	}
}
