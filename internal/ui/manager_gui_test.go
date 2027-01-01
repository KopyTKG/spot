//go:build gui

package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/rootonly"
	"github.com/KopyTKG/spot/internal/theme"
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
	}, ManagerActions{})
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
	for _, want := range []string{"MODS", "ch | provider · CHANGED", "fresh | provider · not approved", "ok | provider · approved", "SETUPS", "~/dots | not approved"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	// What waits for review comes first: the changed mod, the one never
	// approved and the setup; not the approved one.
	if m.name.Text() != "Waiting for review" || !strings.Contains(bufferText(m.text), "Nothing is approved by opening this window") {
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

// fakeActions records what the window asks to have done. What asks for a
// password waits until finish is called.
type fakeActions struct {
	calls     []string
	finish    chan error
	cancelled int
}

func (f *fakeActions) actions() ManagerActions {
	run := func() (Run, error) {
		done := make(chan error, 1)
		f.finish = done
		return Run{Wait: func() error { return <-done }, Cancel: func() { f.cancelled++; done <- errors.New("cancelled") }}, nil
	}
	return ManagerActions{
		Approve: func(items []approval.Listed) (Run, error) {
			var said []string
			for _, i := range items {
				said = append(said, i.Kind+" "+filepath.Base(i.Name))
			}
			f.calls = append(f.calls, "approve "+strings.Join(said, ", "))
			return run()
		},
		Revoke: func(kind, name string) (Run, error) {
			f.calls = append(f.calls, "revoke "+kind+" "+name)
			return run()
		},
		Mod: func(name string, off bool) error {
			f.calls = append(f.calls, fmt.Sprintf("mod %s off=%v", name, off))
			return nil
		},
	}
}

// A approves what the row lists, all of it at once on the row of what waits,
// and one prompt is up at a time (#101).
func TestManagerApprovesWhatItLists(t *testing.T) {
	m := openManager(t)
	f := &fakeActions{}
	m.do = f.actions()
	m.focusItems()
	m.key(gdk.KEY_a, 0)
	// Held, or pressed again: no second prompt, and no other action.
	m.key(gdk.KEY_a, 0)
	m.key(gdk.KEY_r, 0)
	if want := []string{"approve mod ch, mod fresh, setup dots"}; !slices.Equal(f.calls, want) {
		t.Fatalf("%q", f.calls)
	}
	if m.name.Text() != "Waiting for your password or security key" || !m.cancel.Visible() {
		t.Errorf("%q, cancel %v", m.name.Text(), m.cancel.Visible())
	}
	m.key(gdk.KEY_Escape, 0)
	if !pump(func() bool { return m.running == nil }) || f.cancelled != 1 || !strings.Contains(m.keys.Text(), "cancelled") {
		t.Fatalf("cancelled %d, %q", f.cancelled, m.keys.Text())
	}
	// The row is chosen again as focus comes back to the list: what was said
	// stays.
	m.showItem(m.items.SelectedRow().Index())
	m.reload()
	if !strings.Contains(m.keys.Text(), "cancelled") {
		t.Errorf("%q", m.keys.Text())
	}
	m.items.SelectRow(m.items.RowAtIndex(3)) // ok
	m.key(gdk.KEY_a, 0)                      // approved: nothing to approve
	m.key(gdk.KEY_e, 0)
	m.key(gdk.KEY_r, 0)
	f.finish <- nil
	if !pump(func() bool { return m.running == nil }) {
		t.Fatal("still waiting")
	}
	want := []string{"approve mod ch, mod fresh, setup dots", "mod ok off=true", "revoke mod ok"}
	if !slices.Equal(f.calls, want) {
		t.Errorf("%q, want %q", f.calls, want)
	}
	// Typed into the text view's search, a is a letter.
	m.items.SelectRow(m.items.RowAtIndex(1))
	m.text.openSearch()
	pump(func() bool { return m.text.typing() })
	if m.key(gdk.KEY_a, 0) || len(f.calls) != 3 {
		t.Error("a in the search approved")
	}
	// Ctrl+A is not A.
	m.text.Focus()
	if m.key(gdk.KEY_a, gdk.ControlMask); len(f.calls) != 3 {
		t.Error("Ctrl+A approved")
	}
}

// A theme of the user's own waits for review and is approved as it was listed;
// one spot brings is switched to with U (#102).
func TestManagerListsThemes(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	was := theme.Folder
	theme.Folder = t.TempDir() + "/installed"
	t.Cleanup(func() { theme.Folder = was })
	m := openManager(t)
	s := m.seen.Store
	dir := filepath.Join(manage.ThemesDir(s), "mine")
	os.MkdirAll(dir, 0o700)
	colours := "[colors]\n"
	for _, n := range theme.Names {
		colours += n + " = \"#123456\"\n"
	}
	if err := os.WriteFile(filepath.Join(dir, theme.Colours), []byte(colours), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeActions{}
	m.do = f.actions()
	m.do.Theme = func(name string) error { f.calls = append(f.calls, "use "+name); return nil }
	m.load = func() Overview { return Overview{Store: s, Themes: manage.Themes(s), Theme: theme.Current()} }
	m.reload()
	got := strings.Join(labels(m.items), " | ")
	for _, want := range []string{"THEMES", "mine | not installed", "paper | comes with spot"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	// What waits shows the files that approving all would install.
	var titles []string
	for _, e := range m.rows {
		if e.waiting != nil {
			for _, p := range m.waitingPages(e.waiting) {
				titles = append(titles, p.Title)
			}
		}
	}
	if !slices.Contains(titles, "mine: "+theme.Colours) {
		t.Errorf("the theme's file is not shown with what waits: %q", titles)
	}
	m.Choose("theme", "paper")
	m.key(gdk.KEY_a, 0) // comes with spot: nothing to approve
	m.key(gdk.KEY_r, 0) // nor to remove
	m.key(gdk.KEY_u, 0)
	m.Choose("theme", "mine")
	m.key(gdk.KEY_u, 0) // not installed: not to be used
	m.key(gdk.KEY_a, 0)
	if want := []string{"use paper", "approve theme mine"}; !slices.Equal(f.calls, want) {
		t.Errorf("%q, want %q", f.calls, want)
	}
	f.finish <- nil
	pump(func() bool { return m.running == nil })
}
