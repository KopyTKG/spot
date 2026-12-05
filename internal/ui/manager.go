package ui

// The window of `spot manage`: every mod and setup, what is known of each, and
// its files and what changed in them, read in the text view. It only shows;
// approving is at a terminal, where the root writer shows what it read itself.
//
// It is built in: nothing in it comes from a config, and its look is its own
// stylesheet's (builtin.go). Its own words are written here; what comes from
// mods and setups is shown with what a terminal would obey or hide written out.

import (
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/manage"
	"gitlab.com/KopyTKG/spot/internal/visible"
)

// managerCSS is the whole look of the window, the text view's apart.
const managerCSS = `
window.spot-manager { all: initial; color: #e8e8e8; background-color: #1c1c1c; font-family: sans-serif; font-size: 10pt; font-weight: normal; font-style: normal; }
.spot-manager * { all: unset; }
.spot-manager headerbar { background-color: #262626; border-bottom: 1px solid #555555; padding: 4px 8px; min-height: 30px; }
.spot-manager headerbar button { padding: 4px; border-radius: 4px; }
.spot-manager headerbar button:hover, .spot-manager headerbar button:focus-visible { background-color: #3b5b8f; }
.spot-manager .spot-manager-title { font-weight: bold; }
.spot-manager .spot-manager-column { background-color: #222222; border-right: 1px solid #444444; }
.spot-manager list row { padding: 4px 10px; }
.spot-manager list row:selected { color: #ffffff; background-color: #2f4a75; }
.spot-manager list row:focus { outline: 2px solid #8fb4ff; outline-offset: -2px; }
.spot-manager .spot-manager-heading { padding: 8px 10px 2px 10px; color: #a0a0a0; font-weight: bold; font-size: 9pt; }
.spot-manager .spot-manager-sub { color: #a0a0a0; font-size: 9pt; }
.spot-manager .spot-manager-warn { color: #ffb0b0; font-weight: bold; }
.spot-manager .spot-manager-header { padding: 8px 12px; border-bottom: 1px solid #444444; }
.spot-manager .spot-manager-name { font-weight: bold; font-size: 12pt; }
.spot-manager scrollbar { background-color: #262626; }
.spot-manager scrollbar slider { background-color: #808080; border-radius: 4px; margin: 2px; }
.spot-manager scrollbar.vertical slider { min-width: 8px; min-height: 24px; }
.spot-manager scrollbar.horizontal slider { min-height: 8px; min-width: 24px; }
`

// Overview is what the window shows, gathered anew on F5.
type Overview struct {
	Store   approval.Store
	Mods    []manage.Mod
	ModsErr error
	Setups  []manage.Setup
}

// managed is one row of the list of mods and setups.
type managed struct {
	mod   *manage.Mod
	setup *manage.Setup
	note  string // a row that is neither, with this to say
}

func (e managed) heading() string {
	if e.setup != nil {
		return "Setups"
	}
	return "Mods"
}

// Manager is the window.
type Manager struct {
	win   *gtk.Window
	load  func() Overview
	seen  Overview
	items *gtk.ListBox
	pages *gtk.ListBox
	name  *gtk.Label
	state *gtk.Label
	about *gtk.Label
	text  *TextView

	rows  []managed
	shown []manage.Page
}

// RunManager opens the window and returns when it is closed.
func RunManager(load func() Overview) int {
	if !gtk.InitCheck() {
		return 1
	}
	app := gtk.NewApplication("dev.kopy.spot.manage", gio.ApplicationNonUnique)
	app.ConnectActivate(func() {
		m := newManager(load)
		m.win.SetApplication(app)
		m.win.Present()
	})
	return app.Run([]string{"spot"})
}

func newManager(load func() Overview) *Manager {
	guardBuiltIn()
	m := &Manager{load: load}
	m.win = gtk.NewWindow()
	m.win.AddCSSClass("spot-manager")
	m.win.SetTitle("spot manage")
	m.win.SetDefaultSize(1200, 760)
	bar := gtk.NewHeaderBar()
	title := gtk.NewLabel("spot manage: mods and setups, read only")
	title.AddCSSClass("spot-manager-title")
	bar.SetTitleWidget(title)
	m.win.SetTitlebar(bar)

	m.items = gtk.NewListBox()
	m.items.SetSelectionMode(gtk.SelectionBrowse)
	m.items.SetHeaderFunc(func(row, before *gtk.ListBoxRow) {
		i := row.Index()
		if i < 0 || i >= len(m.rows) || before != nil && m.rows[before.Index()].heading() == m.rows[i].heading() {
			row.SetHeader(nil)
			return
		}
		h := gtk.NewLabel(m.rows[i].heading())
		h.SetXAlign(0)
		h.AddCSSClass("spot-manager-heading")
		row.SetHeader(h)
	})
	m.items.ConnectRowSelected(func(row *gtk.ListBoxRow) {
		if row != nil {
			m.showItem(row.Index())
		}
	})
	m.items.ConnectRowActivated(func(*gtk.ListBoxRow) { m.focusPages() })

	m.pages = gtk.NewListBox()
	m.pages.SetSelectionMode(gtk.SelectionBrowse)
	m.pages.ConnectRowSelected(func(row *gtk.ListBoxRow) {
		if row != nil {
			m.showPage(row.Index())
		}
	})
	m.pages.ConnectRowActivated(func(*gtk.ListBoxRow) { m.text.Focus() })

	m.name, m.state, m.about = gtk.NewLabel(""), gtk.NewLabel(""), gtk.NewLabel("")
	m.name.AddCSSClass("spot-manager-name")
	m.about.AddCSSClass("spot-manager-sub")
	header := gtk.NewBox(gtk.OrientationVertical, 2)
	header.AddCSSClass("spot-manager-header")
	for _, l := range []*gtk.Label{m.name, m.state, m.about} {
		l.SetXAlign(0)
		l.SetWrap(true)
		l.SetWrapMode(pango.WrapWordChar)
		header.Append(l)
	}
	m.text = NewTextView()
	right := gtk.NewBox(gtk.OrientationVertical, 0)
	right.SetHExpand(true)
	right.Append(header)
	right.Append(m.text.Widget())

	column := func(list *gtk.ListBox, width int) gtk.Widgetter {
		s := gtk.NewScrolledWindow()
		s.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
		s.SetOverlayScrolling(false)
		s.SetSizeRequest(width, -1)
		s.AddCSSClass("spot-manager-column")
		s.SetChild(list)
		return s
	}
	body := gtk.NewBox(gtk.OrientationHorizontal, 0)
	body.Append(column(m.items, 260))
	body.Append(column(m.pages, 260))
	body.Append(right)
	m.win.SetChild(body)

	keys := gtk.NewEventControllerKey()
	keys.ConnectKeyPressed(func(keyval, _ uint, state gdk.ModifierType) bool { return m.key(keyval, state) })
	m.win.AddController(keys)

	m.reload()
	return m
}

// reload gathers everything anew and shows it, the same row chosen if it is
// still there.
func (m *Manager) reload() {
	was := ""
	if row := m.items.SelectedRow(); row != nil && row.Index() < len(m.rows) {
		was = m.rowName(m.rows[row.Index()])
	}
	m.seen = m.load()
	m.rows = nil
	for i := range m.seen.Mods {
		m.rows = append(m.rows, managed{mod: &m.seen.Mods[i]})
	}
	switch {
	case m.seen.ModsErr != nil:
		m.rows = append(m.rows, managed{note: "The mods folder cannot be read: " + m.seen.ModsErr.Error()})
	case len(m.seen.Mods) == 0:
		m.rows = append(m.rows, managed{note: "No mods in " + m.seen.Store.Mods})
	}
	for i := range m.seen.Setups {
		m.rows = append(m.rows, managed{setup: &m.seen.Setups[i]})
	}
	if len(m.seen.Setups) == 0 {
		m.rows = append(m.rows, managed{setup: &manage.Setup{}, note: "No setup holds a file of " + m.seen.Store.Config})
	}
	m.items.RemoveAll()
	pick := 0
	for i, e := range m.rows {
		if m.rowName(e) == was {
			pick = i
		}
		title, sub, warn := m.describe(e)
		m.items.Append(twoLines(title, sub, warn))
	}
	m.items.SelectRow(m.items.RowAtIndex(pick))
}

func (m *Manager) rowName(e managed) string {
	switch {
	case e.note != "":
		return e.note
	case e.mod != nil:
		return "mod " + e.mod.Name
	}
	return "setup " + e.setup.Folder
}

// describe is a row's name and what it is in a few words, and whether those
// words are a warning. A warning says so in words too, not only in colour.
func (m *Manager) describe(e managed) (title, sub string, warn bool) {
	switch {
	case e.note != "":
		return visible.Line(e.note), "", false
	case e.mod != nil:
		x := e.mod
		switch {
		case x.Invalid:
			return visible.Line(x.Name), "cannot be a mod", true
		case x.Err != nil:
			return visible.Line(x.Name), "broken", true
		}
		sub = visible.Line(x.Type) + " · " + map[approval.State]string{approval.Approved: "approved", approval.Changed: "CHANGED", approval.NotApproved: "not approved"}[x.State]
		if strings.HasPrefix(x.Now, ", FAILING") {
			sub += " · FAILING"
		} else if strings.HasPrefix(x.Now, ", running") {
			sub += " · running"
		}
		return visible.Line(x.Name), sub, x.State != approval.Approved || strings.Contains(sub, "FAILING")
	}
	said := manage.SetupSaid(*e.setup)
	return manage.SetupName(m.seen.Store.Home, *e.setup), said, e.setup.State != approval.Approved
}

// twoLines is a row: a name, and below it what it is.
func twoLines(title, sub string, warn bool) gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationVertical, 1)
	t := gtk.NewLabel(title)
	t.SetXAlign(0)
	t.SetEllipsize(pango.EllipsizeMiddle)
	box.Append(t)
	if sub != "" {
		s := gtk.NewLabel(sub)
		s.SetXAlign(0)
		s.SetEllipsize(pango.EllipsizeEnd)
		s.AddCSSClass("spot-manager-sub")
		if warn {
			s.AddCSSClass("spot-manager-warn")
		}
		box.Append(s)
	}
	return box
}

// showItem shows row i: its header and its pages, the first one open.
func (m *Manager) showItem(i int) {
	if i < 0 || i >= len(m.rows) {
		return
	}
	e := m.rows[i]
	m.about.SetText("")
	switch {
	case e.note != "":
		m.name.SetText(visible.Line(e.note))
		m.state.SetText("")
		m.shown = nil
	case e.mod != nil:
		x := e.mod
		m.name.SetText(visible.Line(x.Name))
		switch {
		case x.Invalid:
			m.state.SetText("cannot be a mod")
		case x.Err != nil:
			m.state.SetText("broken: " + visible.Line(x.Err.Error()))
		default:
			m.state.SetText(visible.Line(x.Type) + ": " + visible.Line(x.Said+x.Now))
			man := x.Mod.Provider.Manifest
			about := man.Description
			if man.Version != "" {
				about = "version " + man.Version + ". " + about
			}
			m.about.SetText(shortLine(about))
		}
		m.shown = manage.ModPages(m.seen.Store, *x)
	default:
		x := e.setup
		m.name.SetText("Setup " + manage.SetupName(m.seen.Store.Home, *x))
		m.state.SetText(manage.SetupSaid(*x))
		if x.Setup != nil {
			m.about.SetText("covers " + visible.Line(strings.Join(x.Setup.Covers, ", ")))
		}
		m.shown = manage.SetupPages(*x)
	}
	m.pages.RemoveAll()
	for _, p := range m.shown {
		m.pages.Append(twoLines(visible.Line(p.Title), "", false))
	}
	if len(m.shown) > 0 {
		m.pages.SelectRow(m.pages.RowAtIndex(0))
	} else {
		m.text.SetText("")
	}
}

// shortLine is text from a mod for one label: on one line, visible, and not
// so long that it pushes the rest away.
func shortLine(s string) string {
	s = visible.Line(s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "..."
	}
	return s
}

func (m *Manager) showPage(i int) {
	if i < 0 || i >= len(m.shown) {
		return
	}
	p := m.shown[i]
	if p.Diff {
		m.text.SetDiff(p.Old, p.Text)
	} else {
		m.text.SetText(p.Text)
	}
}

// ---- keys -------------------------------------------------------------------

// in reports whether the keyboard is inside w.
func (m *Manager) in(w gtk.Widgetter) bool {
	f := m.win.Focus()
	return f != nil && (gtk.BaseWidget(f) == gtk.BaseWidget(w) || gtk.BaseWidget(f).IsAncestor(w))
}

func (m *Manager) focusItems() {
	if row := m.items.SelectedRow(); row != nil {
		row.GrabFocus()
	}
}

func (m *Manager) focusPages() {
	if row := m.pages.SelectedRow(); row != nil {
		row.GrabFocus()
	}
}

// key is what the window does with a key its lists and the text view left:
// Right and Enter go a column on, Left and Esc a column back, Esc in the first
// column closes, as Ctrl+Q and Ctrl+W do. F5 reads everything anew.
func (m *Manager) key(keyval uint, state gdk.ModifierType) bool {
	ctrl := state&gdk.ControlMask != 0
	if state&(gdk.AltMask|gdk.SuperMask) != 0 {
		return false
	}
	switch {
	case ctrl && (keyval == gdk.KEY_q || keyval == gdk.KEY_w):
		m.win.Close()
	case keyval == gdk.KEY_F5 || ctrl && keyval == gdk.KEY_r:
		m.reload()
	case keyval == gdk.KEY_Right && m.in(m.items):
		m.focusPages()
	case keyval == gdk.KEY_Right && m.in(m.pages):
		m.text.Focus()
	case (keyval == gdk.KEY_Left || keyval == gdk.KEY_Escape) && m.in(m.pages):
		m.focusItems()
	case keyval == gdk.KEY_Escape && m.in(m.text.Widget()):
		m.focusPages()
	case keyval == gdk.KEY_Escape:
		m.win.Close()
	default:
		return false
	}
	return true
}
