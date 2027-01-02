//go:build gui

package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

const actionSet = `
[actions]
do = [
  { label = "Say", exec = 'printf "say %s/%s;" "$SPOT_VALUE" "$SPOT_LABEL" >> LOG', stay = true },
  { label = "Forget", exec = 'printf "forget %s;" "$SPOT_VALUE" >> LOG', key = "ctrl+d", stay = true },
  { label = "Go", exec = 'printf "go %s;" "$SPOT_VALUE" >> LOG' },
]
`

func logged(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func waitLog(t *testing.T, path, want string) {
	t.Helper()
	if !pump(func() bool { return logged(path) == want }) {
		t.Fatalf("log %q, want %q", logged(path), want)
	}
}

func actionDialog(t *testing.T, items string, rows ...string) (*openMenu, string) {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	log := t.TempDir() + "/log"
	cfg, err := config.ParseConfig([]byte(strings.ReplaceAll(actionSet+items, "LOG", log)), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Items {
		if cfg.Items[i].Stdin {
			cfg.Items[i].Options = rows
		}
	}
	d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
	m := &openMenu{t: t, d: d}
	d.finish = func(r result) { m.ended = append(m.ended, r) }
	onScreen(t, d)
	return m, log
}

// onScreen puts a dialog in a window, as the popover of its actions needs.
func onScreen(t *testing.T, d *dialog) *gtk.Window {
	t.Helper()
	win := gtk.NewWindow()
	win.SetChild(d.root)
	win.Present()
	t.Cleanup(func() { win.SetChild(nil); win.Destroy() })
	if !pump(func() bool { return d.root.Mapped() }) {
		t.Fatal("the window did not appear")
	}
	settle(200 * time.Millisecond)
	return win
}

// open reports whether the menu of actions is on screen.
func menuOpen(d *dialog) bool {
	var pops []*gtk.Popover
	find[*gtk.Popover](d.root, &pops)
	for _, p := range pops {
		if p.HasCSSClass("spot-actions-popup") && p.Visible() {
			return true
		}
	}
	return false
}

func (m *openMenu) key(k uint, state gdk.ModifierType) bool { return m.d.onKey(k, state, nil) }

func TestActionsOfListRows(t *testing.T) {
	const list = "[[items]]\ntype='list'\nid='l'\nstdin=true\nactions='do'\n"
	m, log := actionDialog(t, list, "alpha", "$(touch PWNED) 'x'", "--force")
	m.key(gdk.KEY_d, gdk.ControlMask) // the shortcut, no menu
	waitLog(t, log, "forget alpha;")
	m.key(gdk.KEY_Menu, 0)
	if !menuOpen(m.d) {
		t.Fatal("no menu")
	}
	m.key(gdk.KEY_Down, 0)
	m.key(gdk.KEY_Up, 0)
	m.key(gdk.KEY_Return, 0) // "Say", of the row, and the dialog stays
	waitLog(t, log, "forget alpha;say alpha/alpha;")
	if len(m.ended) != 0 {
		t.Fatal("ended", m.ended)
	}
	// While the menu is open, Esc closes it and not the dialog.
	m.key(gdk.KEY_F10, gdk.ShiftMask)
	m.key(gdk.KEY_Escape, 0)
	if menuOpen(m.d) || len(m.ended) != 0 {
		t.Fatal("Esc went through")
	}
	// What the row holds is only ever text, never part of the command.
	m.key(gdk.KEY_Down, 0)
	m.key(gdk.KEY_d, gdk.ControlMask)
	waitLog(t, log, "forget alpha;say alpha/alpha;forget $(touch PWNED) 'x';")
	// A row from outside that looks like an option is refused.
	m.key(gdk.KEY_Down, 0)
	m.key(gdk.KEY_d, gdk.ControlMask)
	settle(300 * time.Millisecond)
	if strings.Contains(logged(log), "--force") {
		t.Error("a leading dash went to the command")
	}
	// An action that does not stay ends the dialog without submitting.
	m.key(gdk.KEY_Up, 0)
	m.key(gdk.KEY_Menu, 0)
	m.key(gdk.KEY_Down, 0)
	m.key(gdk.KEY_Down, 0)
	m.key(gdk.KEY_Return, 0)
	if len(m.ended) != 1 || m.ended[0].submitted || m.d.out.Len() != 0 {
		t.Errorf("%v %q", m.ended, m.d.out.String())
	}
	if !pump(func() bool { return strings.HasSuffix(logged(log), "go $(touch PWNED) 'x';") }) {
		t.Errorf("%q", logged(log))
	}
}

// Tiles, a control and a menu: what is acted on is what the keyboard is on.
func TestActionsElsewhere(t *testing.T) {
	m, log := actionDialog(t, "[[items]]\ntype='tiles'\nid='t'\nactions='do'\ntiles=[{label='A',value='a'},{label='B',value='b'}]\n[[items]]\ntype='field'\nid='f'\nlabel='Name'\ndefault='bob'\nactions='do'\n")
	var flows []*gtk.FlowBox
	find[*gtk.FlowBox](m.d.root, &flows)
	var kids []*gtk.FlowBoxChild
	find[*gtk.FlowBoxChild](flows[0], &kids)
	win := m.d.root.Root()
	kids[0].GrabFocus()
	settle(200 * time.Millisecond)
	m.d.onKey(gdk.KEY_Right, 0, kids[0])
	m.d.onKey(gdk.KEY_d, gdk.ControlMask, kids[1])
	waitLog(t, log, "forget b;")
	var entries []*gtk.Entry
	find[*gtk.Entry](m.d.root, &entries)
	entries[0].GrabFocus()
	settle(200 * time.Millisecond)
	m.d.onKey(gdk.KEY_d, gdk.ControlMask, win.Focus())
	waitLog(t, log, "forget b;forget bob;")
}

func TestActionsInAMenu(t *testing.T) {
	log := t.TempDir() + "/log"
	for _, columns := range []string{"1", "2"} {
		os.Remove(log)
		menu := strings.ReplaceAll(actionSet+"[menu]\ncolumns="+columns+"\n[page.main]\nactions='do'\n[[page.main.entry]]\nlabel='  First'\nexec='true'\n[[page.main.entry]]\nlabel='Second'\nexec='true'\n", "LOG", log)
		m := newOpenMenu(t, menu, "", nil)
		onScreen(t, m.d)
		if columns == "1" {
			m.press(gdk.KEY_Down)
		} else {
			m.press(gdk.KEY_Right)
		}
		m.key(gdk.KEY_Menu, 0)
		m.press(gdk.KEY_Return)
		waitLog(t, log, "say Second/Second;")
		m.key(gdk.KEY_d, gdk.ControlMask)
		waitLog(t, log, "say Second/Second;forget Second;")
		if len(m.ended) != 0 {
			t.Fatal("ended", m.ended)
		}
	}
}

// Mashing keys: nothing to act on, headers, a search that matches nothing.
func TestActionsClumsy(t *testing.T) {
	m, log := actionDialog(t, "[[items]]\ntype='list'\nid='e'\nstdin=true\nactions='do'\n")
	m.key(gdk.KEY_d, gdk.ControlMask)
	m.key(gdk.KEY_Menu, 0)
	if menuOpen(m.d) {
		t.Error("a menu for nothing")
	}
	m, log = actionDialog(t, "[[items]]\ntype='collapsible'\ngrouped=true\nitems=['g']\n[[items]]\ntype='list'\nid='g'\nstdin=true\nactions='do'\n", "G\tone", "G\ttwo")
	m.key(gdk.KEY_d, gdk.ControlMask) // on the header
	settle(200 * time.Millisecond)
	if logged(log) != "" {
		t.Errorf("a header was acted on: %q", logged(log))
	}
	m, log = actionDialog(t, "[[items]]\ntype='list'\nid='c'\nstdin=true\ncheck=true\nactions='do'\n[[items]]\ntype='switch'\nid='s'\nlabel='s'\nactions='do'\n", "a", "b")
	var searches []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &searches)
	searches[0].SetText("zzz")
	settle(300 * time.Millisecond)
	m.key(gdk.KEY_d, gdk.ControlMask)
	searches[0].SetText("")
	settle(300 * time.Millisecond)
	if logged(log) != "" {
		t.Errorf("nothing was on screen: %q", logged(log))
	}
	m.key(gdk.KEY_Tab, 0) // tick a: an action is still for the one row
	m.key(gdk.KEY_d, gdk.ControlMask)
	waitLog(t, log, "forget b;")
	keys := []uint{gdk.KEY_Menu, gdk.KEY_Down, gdk.KEY_Up, gdk.KEY_Escape, gdk.KEY_Tab, gdk.KEY_space, gdk.KEY_Left, gdk.KEY_d, gdk.KEY_F10}
	seed := uint32(7)
	for i := 0; i < 3000 && len(m.ended) == 0; i++ {
		seed = seed*1103515245 + 12345
		k := keys[seed>>8%uint32(len(keys))]
		if k == gdk.KEY_Escape && !menuOpen(m.d) {
			continue
		}
		m.key(k, []gdk.ModifierType{0, 0, gdk.ShiftMask, gdk.ControlMask}[seed>>20%4])
		if i%100 == 0 {
			pump(func() bool { return true })
		}
	}
	settle(500 * time.Millisecond)
}
