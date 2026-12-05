//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/manage"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// managedHome is a home with an approved mod, a changed one, one never
// approved and a setup.
func managedHome(t *testing.T) approval.Store {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	s := approval.Store{Mods: d + "/mods", Records: d + "/approvals", Home: d, Config: d + "/config", Dir: d + "/state",
		Trust: rootonly.Check{Owner: os.Getuid(), Top: d}}
	write := func(rel, text string) {
		path := filepath.Join(d, rel)
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"ok", "ch", "fresh"} {
		write("mods/"+name+"/mod.toml", "description = 'the "+name+" mod \u202Eevil'\n")
		write("mods/"+name+"/init.lua", "local x = 1\n")
	}
	for _, name := range []string{"ok", "ch"} {
		m, err := s.Read(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Approve(m); err != nil {
			t.Fatal(err)
		}
	}
	write("mods/ch/init.lua", "local x = 2 -- \u202Ehidden\n")
	write("dots/setup.toml", "covers = ['spot']\n")
	write("dots/spot/menu.toml", "title = 'Menu'\n")
	os.MkdirAll(d+"/config", 0o700)
	os.Symlink(d+"/dots/spot/menu.toml", d+"/config/menu.toml")
	return s
}

func openManager(t *testing.T) *Manager {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	s := managedHome(t)
	m := newManager(func() Overview {
		mods, err := manage.Mods(s, nil)
		return Overview{Store: s, Mods: mods, ModsErr: err, Setups: manage.Setups(s)}
	}, nil)
	m.win.Present()
	t.Cleanup(m.win.Destroy)
	if !pump(func() bool { return m.text.scroll.VAdjustment().PageSize() > 0 }) {
		t.Fatal("not laid out")
	}
	return m
}

func labels(w gtk.Widgetter) []string {
	var ls []*gtk.Label
	find[*gtk.Label](w, &ls)
	var out []string
	for _, l := range ls {
		out = append(out, l.Text())
	}
	return out
}

func bufferText(tv *TextView) string {
	start, end := tv.buf.Bounds()
	return tv.buf.Text(start, end, true)
}

func TestManagerListsModsAndSetups(t *testing.T) {
	m := openManager(t)
	got := strings.Join(labels(m.items), " | ")
	for _, want := range []string{"Mods", "ch | provider · CHANGED", "fresh | provider · not approved", "ok | provider · approved", "Setups", "~/dots | not approved"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	// What waits for review comes first: the changed mod, the one never
	// approved and the setup; not the approved one.
	if m.name.Text() != "Waiting for review" || !strings.Contains(bufferText(m.text), "no way to approve them all at once") {
		t.Errorf("%q %q", m.name.Text(), bufferText(m.text))
	}
	w := bufferText(m.text)
	for want, in := range map[string]bool{"mod    ch": true, "mod    fresh": true, "setup  ~/dots": true, "mod    ok": false} {
		if strings.Contains(w, want) != in {
			t.Errorf("waiting: %q in it %v:\n%s", want, !in, w)
		}
	}
	m.items.SelectRow(m.items.RowAtIndex(1))
	if m.name.Text() != "ch" || !strings.Contains(m.state.Text(), "CHANGED") {
		t.Errorf("%q %q", m.name.Text(), m.state.Text())
	}
	if a := m.about.Text(); strings.Contains(a, "\u202E") || !strings.Contains(a, `\u{202e}`) {
		t.Errorf("about %q", a)
	}
	if !strings.Contains(bufferText(m.text), "CHANGED since you approved it") {
		t.Errorf("review %q", bufferText(m.text))
	}
	pages := strings.Join(labels(m.pages), " | ")
	if want := "Review | changed ch/init.lua | ch/init.lua | ch/mod.toml | Log | Audit log"; pages != want {
		t.Errorf("pages %q, want %q", pages, want)
	}

	// The diff, in the text view, the override written out.
	m.pages.SelectRow(m.pages.RowAtIndex(1))
	if got := bufferText(m.text); got != "- 1    local x = 1\n+   1  local x = 2 -- \\u{202e}hidden" {
		t.Errorf("diff %q", got)
	}
	// The setup, with the place for its commands.
	m.items.SelectRow(m.items.RowAtIndex(4))
	if !strings.HasPrefix(m.name.Text(), "Setup ~/dots") || !strings.Contains(strings.Join(labels(m.pages), " | "), "Commands, and what is not covered") {
		t.Errorf("%q %q", m.name.Text(), labels(m.pages))
	}
	// Read anew, the same row stays chosen.
	m.key(gdk.KEY_F5, 0)
	if row := m.items.SelectedRow(); row == nil || row.Index() != 4 {
		t.Error("F5 lost the row")
	}
}

// A row says what the header and spot mods say: a parser approved as part
// of a mod is approved, and not a warning.
func TestManagerRowAgreesWithTheHeader(t *testing.T) {
	m := openManager(t)
	for _, c := range []struct {
		mod  manage.Mod
		sub  string
		warn bool
	}{
		{manage.Mod{Name: "up", Type: "parser", State: approval.NotApproved, Said: "approved as part of m", PartOf: []string{"m"}}, "parser · approved as part of m", false},
		{manage.Mod{Name: "x", Type: "provider", State: approval.NotApproved, Said: "not approved: will not run"}, "provider · not approved", true},
		{manage.Mod{Name: "y", Type: "provider", State: approval.Approved, Said: "approved", Now: ", FAILING since 1, 2 times, fault of a: b"}, "provider · approved · FAILING", true},
	} {
		_, sub, warn := m.describe(managed{mod: &c.mod})
		if sub != c.sub || warn != c.warn {
			t.Errorf("%s: %q %v, want %q %v", c.mod.Name, sub, warn, c.sub, c.warn)
		}
	}
}

func TestManagerKeys(t *testing.T) {
	m := openManager(t)
	m.focusItems()
	if !pump(func() bool { return m.in(m.items) }) {
		t.Fatal("the list did not get the keyboard")
	}
	steps := []struct {
		key  uint
		into gtk.Widgetter
	}{
		{gdk.KEY_Right, m.pages}, {gdk.KEY_Right, m.text.Widget()},
		{gdk.KEY_Escape, m.pages}, {gdk.KEY_Left, m.items},
	}
	for i, s := range steps {
		if !m.key(s.key, 0) {
			t.Fatalf("step %d: key not used", i)
		}
		if !pump(func() bool { return m.in(s.into) }) {
			t.Fatalf("step %d: the keyboard is elsewhere", i)
		}
	}
	if m.key(gdk.KEY_Down, gdk.AltMask) {
		t.Error("used Alt+Down")
	}
}

// TestManagerTakesNoStyleFromCSS: no stylesheet of a config or of the user's
// changes the window, the view in it or its frame (F14).
func TestManagerTakesNoStyleFromCSS(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	hostile := `* { color: rgba(255,0,0,0); font-size: 1px; opacity: 0; background-color: red; }
window, window.spot-manager, .spot-manager, .spot-manager *, headerbar, list, row, row:selected, label, scrolledwindow, box,
.spot-manager-name, .spot-manager-sub, .spot-manager-heading, .spot-manager-title, .spot-textview, textview text {
  color: rgba(255,0,0,0); background-color: red; font-size: 2px; font-family: serif; min-height: 900px; padding: 300px; }`
	for _, prio := range []int{gtk.STYLE_PROVIDER_PRIORITY_APPLICATION, gtk.STYLE_PROVIDER_PRIORITY_USER} {
		p := gtk.NewCSSProvider()
		p.LoadFromString(hostile)
		gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), p, uint(prio))
		t.Cleanup(func() { gtk.StyleContextRemoveProviderForDisplay(gdk.DisplayGetDefault(), p) })
	}
	outside := gtk.NewLabel("outside")
	other := gtk.NewWindow()
	other.SetChild(outside)
	other.Present()
	t.Cleanup(other.Destroy)
	m := openManager(t)
	if !pump(func() bool { return outside.Color().Alpha() == 0 }) {
		t.Fatalf("the hostile CSS did not apply at all: %s", outside.Color())
	}
	var ls []*gtk.Label
	find[*gtk.Label](m.win, &ls)
	if len(ls) < 10 {
		t.Fatalf("%d labels", len(ls))
	}
	for _, l := range append(ls, &gtk.Label{Widget: m.win.Widget}) {
		c := l.Color()
		font := l.PangoContext().FontDescription()
		if c.Alpha() < 0.99 || c.Red() > 0.99 && c.Green() < 0.1 || font.Size() < 8*pango.SCALE || font.Family() == "serif" {
			t.Errorf("%q: colour %s, font %s %d", l.Text(), c, font.Family(), font.Size())
		}
	}
	if h := m.name.Height(); h >= 300 {
		t.Errorf("the name is %d high", h)
	}
	if h := m.win.Height(); h > 1000 {
		t.Errorf("the window is %d high", h)
	}
}

// A and R open a terminal for the one row chosen, and for nothing else: there
// is no way to approve more than one thing at once, and nothing is approved in
// the window (#61).
func TestManagerApprovesOneThingAtATerminal(t *testing.T) {
	m := openManager(t)
	var calls [][]string
	m.open = func(args ...string) error {
		calls = append(calls, args)
		return nil
	}
	m.focusItems()
	// The row of what waits approves nothing, not even all of it.
	m.key(gdk.KEY_a, 0)
	if len(calls) != 0 {
		t.Fatalf("the waiting row opened %v", calls)
	}
	m.items.SelectRow(m.items.RowAtIndex(1)) // ch
	m.key(gdk.KEY_a, 0)
	// Held, or pressed again before coming back: no second terminal.
	m.key(gdk.KEY_a, 0)
	m.key(gdk.KEY_a, 0)
	if len(calls) != 1 || !strings.Contains(m.keys.Text(), "already open") {
		t.Fatalf("repeated: %v %q", calls, m.keys.Text())
	}
	m.away = false                           // back in the window
	m.items.SelectRow(m.items.RowAtIndex(4)) // the setup
	m.key(gdk.KEY_A, 0)
	m.away = false
	m.items.SelectRow(m.items.RowAtIndex(3)) // ok
	m.key(gdk.KEY_r, 0)
	want := "approve mod ch | approve setup " + m.seen.Store.Home + "/dots | revoke mod ok"
	var got []string
	for _, c := range calls {
		got = append(got, strings.Join(c, " "))
	}
	if strings.Join(got, " | ") != want {
		t.Errorf("opened %q, want %q", strings.Join(got, " | "), want)
	}
	if !m.away || !strings.Contains(m.keys.Text(), "A terminal is open") {
		t.Errorf("away %v, %q", m.away, m.keys.Text())
	}
	m.away = false
	// Typed into the text view's search, a is a letter.
	m.text.openSearch()
	pump(func() bool { return m.text.typing() })
	if m.key(gdk.KEY_a, 0) || len(calls) != 3 {
		t.Error("a in the search opened a terminal")
	}
	// Ctrl+A is not A.
	m.text.Focus()
	if m.key(gdk.KEY_a, gdk.ControlMask); len(calls) != 3 {
		t.Error("Ctrl+A opened a terminal")
	}
}

// What the window can do is one row at a time: its list chooses one row, and
// nothing in it acts on more.
func TestManagerHasNoApproveAll(t *testing.T) {
	m := openManager(t)
	if m.items.SelectionMode() != gtk.SelectionBrowse {
		t.Error("the list can choose more than one row")
	}
	for _, l := range labels(m.win) {
		if strings.Contains(strings.ToLower(l), "approve all") {
			t.Errorf("label %q", l)
		}
	}
}
