package ui

// The window of `spot manage`: every widget, mod and setup, what is known of
// each, and its files and what changed in them, read in the text view. It
// approves what it lists, one or all at once: root's writer records it only if
// what it reads has the fingerprint shown here, after your password or security
// key (#101). The window asks for neither itself.
//
// It is built in: nothing in it comes from a config, and its look is its own
// stylesheet's (builtin.go). Its own words are written here; what comes from
// mods and setups is shown with what a terminal would obey or hide written out.

import (
	"cmp"
	"fmt"
	"io"
	"slices"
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
.spot-manager .spot-manager-actions { padding-top: 6px; }
.spot-manager button.spot-manager-action { padding: 4px 12px; margin-right: 8px; border-radius: 4px; background-color: #333333; border: 1px solid #666666; }
.spot-manager button.spot-manager-action:hover, .spot-manager button.spot-manager-action:focus-visible { background-color: #3b5b8f; }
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
.spot-manager .spot-manager-keys { color: #a0a0a0; font-size: 9pt; padding-top: 4px; }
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
	Widgets []manage.Widget
	ModOff  map[string]bool // the mods switched off
}

// managed is one row of the list of mods and setups.
type managed struct {
	widget  *manage.Widget
	mod     *manage.Mod
	setup   *manage.Setup
	note    string    // a row that is neither, with this to say
	waiting []managed // the row of what waits for review: these
}

func (e managed) heading() string {
	switch {
	case e.waiting != nil:
		return "Waiting for review"
	case e.widget != nil:
		return "Widgets"
	case e.setup != nil:
		return "Setups"
	}
	return "Mods"
}

// waits reports whether e is to be read and approved: changed, or never
// approved. A parser approved as part of a mod does not wait.
func (e managed) waits() bool {
	switch {
	case e.note != "" || e.widget != nil:
		return false
	case e.mod != nil:
		return !e.mod.Invalid && e.mod.Err == nil && len(e.mod.PartOf) == 0 && e.mod.State != approval.Approved
	}
	return e.setup.Err == nil && e.setup.State != approval.Approved
}

// Manager is the window.
type Manager struct {
	win  *gtk.Window
	load func() Overview
	do   ManagerActions
	// The buttons of what can be done, and what waits for a password.
	actions []managerAction
	buttons []*gtk.Button
	cancel  *gtk.Button
	running *Run
	keys    *gtk.Label
	seen    Overview
	items   *gtk.ListBox
	pages   *gtk.ListBox
	name    *gtk.Label
	state   *gtk.Label
	about   *gtk.Label
	text    *TextView

	rows  []managed
	shown []manage.Page
}

// RunManager opens the window and returns when it is closed. choose is the
// kind and name of the row to show, or none.
func RunManager(load func() Overview, do ManagerActions, choose []string) int {
	if !gtk.InitCheck() {
		return 1
	}
	// One window: spot manage again, or a click on another notification,
	// brings up the one there is, on what that was about.
	app := gtk.NewApplication("dev.kopy.spot.manage", gio.ApplicationHandlesCommandLine)
	var m *Manager
	app.ConnectCommandLine(func(line *gio.ApplicationCommandLine) int {
		if m == nil {
			m = newManager(load, do)
			m.win.SetApplication(app)
		} else if m.running == nil {
			m.reload()
		}
		if args := line.Arguments(); len(args) == 3 && m.running == nil {
			m.Choose(args[1], args[2])
		}
		m.win.Present()
		// The spot manage that asked waits until this is said: the binding
		// would say it only once it collects the line.
		line.Done()
		return 0
	})
	return app.Run(append([]string{"spot"}, choose...))
}

func newManager(load func() Overview, do ManagerActions) *Manager {
	guardBuiltIn()
	m := &Manager{load: load, do: do}
	m.win = gtk.NewWindow()
	m.win.AddCSSClass("spot-manager")
	m.win.SetTitle("spot manage")
	m.win.SetDefaultSize(1200, 760)
	bar := gtk.NewHeaderBar()
	title := gtk.NewLabel("spot manage: widgets, mods and setups")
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
	m.keys = gtk.NewLabel("")
	m.keys.AddCSSClass("spot-manager-keys")
	for _, l := range []*gtk.Label{m.name, m.state, m.about, m.keys} {
		l.SetXAlign(0)
		l.SetWrap(true)
		l.SetWrapMode(pango.WrapWordChar)
		header.Append(l)
	}
	buttons := gtk.NewBox(gtk.OrientationHorizontal, 0)
	buttons.AddCSSClass("spot-manager-actions")
	button := func(clicked func()) *gtk.Button {
		b := gtk.NewButton()
		b.AddCSSClass("spot-manager-action")
		b.SetVisible(false)
		b.ConnectClicked(clicked)
		buttons.Append(b)
		return b
	}
	m.actions = m.actionList()
	for _, a := range m.actions {
		m.buttons = append(m.buttons, button(func() { m.press(a.key) }))
	}
	m.cancel = button(func() { m.stop() })
	m.cancel.SetLabel("Cancel (Esc)")
	header.Append(buttons)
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
	// Closed while a password is asked for, the asking ends with it.
	m.win.ConnectCloseRequest(func() bool {
		m.stop()
		return false
	})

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
	for i := range m.seen.Widgets {
		m.rows = append(m.rows, managed{widget: &m.seen.Widgets[i]})
	}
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
	var waiting []managed
	for _, e := range m.rows {
		if e.waits() {
			waiting = append(waiting, e)
		}
	}
	if len(waiting) > 0 {
		m.rows = append([]managed{{waiting: waiting}}, m.rows...)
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
	case e.waiting != nil:
		return "waiting"
	case e.note != "":
		return e.note
	case e.widget != nil:
		return "widget " + e.widget.Path
	case e.mod != nil:
		return "mod " + e.mod.Name
	}
	return "setup " + e.setup.Folder
}

// describe is a row's name and what it is in a few words, and whether those
// words are a warning. A warning says so in words too, not only in colour.
func (m *Manager) describe(e managed) (title, sub string, warn bool) {
	switch {
	case e.waiting != nil:
		return fmt.Sprintf("%d to read", len(e.waiting)), "changed, or never approved", true
	case e.note != "":
		return visible.Line(e.note), "", false
	case e.widget != nil:
		said, warn := e.widget.Said()
		return visible.Line(e.widget.Name), visible.Line(cmp.Or(e.widget.Placement, "?") + " · " + said), warn
	case e.mod != nil:
		x := e.mod
		short, warn := x.Short()
		if x.Invalid || x.Err != nil {
			return visible.Line(x.Name), short, true
		}
		sub = visible.Line(x.Type) + " · " + visible.Line(short)
		if strings.HasPrefix(x.Now, ", FAILING") {
			sub, warn = sub+" · FAILING", true
		} else if strings.HasPrefix(x.Now, ", running") {
			sub += " · running"
		}
		if m.seen.ModOff[x.Name] {
			sub += " · disabled"
		}
		return visible.Line(x.Name), sub, warn
	}
	said := manage.SetupSaid(*e.setup)
	return manage.SetupName(m.seen.Store.Home, *e.setup), said, e.setup.State != approval.Approved || !e.setup.Editing.IsZero()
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
	if m.running != nil { // what is being approved stays said
		return
	}
	m.about.SetText("")
	m.keys.SetText(keysFor(e))
	m.showButtons(e)
	switch {
	case e.waiting != nil:
		m.name.SetText("Waiting for review")
		m.state.SetText(fmt.Sprintf("%d changed, or never approved: none of them runs until approved", len(e.waiting)))
		m.shown = m.waitingPages(e.waiting)
	case e.note != "":
		m.name.SetText(visible.Line(e.note))
		m.state.SetText("")
		m.shown = nil
	case e.widget != nil:
		w := e.widget
		said, _ := w.Said()
		m.name.SetText("Widget " + visible.Line(w.Name))
		m.state.SetText(visible.Line(said))
		m.about.SetText(shortLine(w.Reason))
		m.shown = widgetPages(*w)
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
	// A, R, E and S act on the chosen row, from anywhere but the text view's search.
	letter := !ctrl && !m.text.typing()
	switch {
	case letter && (keyval == gdk.KEY_a || keyval == gdk.KEY_A):
		m.press("A")
	case letter && (keyval == gdk.KEY_r || keyval == gdk.KEY_R):
		m.press("R")
	case letter && (keyval == gdk.KEY_e || keyval == gdk.KEY_E):
		m.press("E")
	case letter && (keyval == gdk.KEY_s || keyval == gdk.KEY_S):
		m.press("S")
	case keyval == gdk.KEY_Escape && m.running != nil:
		m.stop()
	case ctrl && (keyval == gdk.KEY_q || keyval == gdk.KEY_w):
		m.win.Close()
	case keyval == gdk.KEY_F5 || ctrl && (keyval == gdk.KEY_r || keyval == gdk.KEY_R):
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

// keysFor is what can be done with row e, said under its header.
func keysFor(e managed) string {
	switch {
	case e.waiting != nil:
		return "Read the pages of what changed, then press A to approve all of them with one password or touch. F5: read again"
	case e.note != "":
		return ""
	}
	return "F5: read again"
}

// waitingText lists what waits for review: the first setup after a clone,
// and anything changed since. Opening this window approves none of it.
func (m *Manager) waitingText(rows []managed) string {
	var b strings.Builder
	b.WriteString("These do not run until approved. Nothing is approved by opening this window.\n")
	b.WriteString("Read what each would run, here and in the pages beside: approving records it\n")
	b.WriteString("exactly as listed, after your password or a touch of your security key.\n\n")
	for _, e := range rows {
		title, sub, _ := m.describe(e)
		kind := "mod  "
		if e.setup != nil {
			kind = "setup"
		}
		fmt.Fprintf(&b, "  %s  %s  (%s)\n", kind, title, sub)
		if items := listed(e); len(items) > 0 {
			fmt.Fprintf(&b, "         fingerprint %s\n", items[0].Hash)
		} else {
			b.WriteString("         cannot be approved: read its own row\n")
		}
		if e.mod != nil && e.mod.Mod != nil {
			for _, i := range approval.Review(io.Discard, e.mod.Mod, e.mod.Record) {
				if i.Danger != "" {
					fmt.Fprintf(&b, "         !! dangerous: %s %s\n", i.Kind, approval.Oneline(i.What))
				}
			}
		}
	}
	return b.String()
}

// waitingPages are the list of what waits, and what changed in each.
func (m *Manager) waitingPages(rows []managed) []manage.Page {
	out := []manage.Page{{Title: "What waits", Text: m.waitingText(rows)}}
	for _, e := range rows {
		var pages []manage.Page
		var name string
		switch {
		case e.mod != nil:
			pages, name = manage.ModPages(m.seen.Store, *e.mod), e.mod.Name
		default:
			pages, name = manage.SetupPages(*e.setup), manage.SetupName(m.seen.Store.Home, *e.setup)
		}
		// What changed, or for what was never approved, the review.
		changes := slices.DeleteFunc(slices.Clone(pages), func(p manage.Page) bool { return !p.Diff })
		if len(changes) == 0 {
			changes = pages[:1]
		}
		for _, p := range changes {
			p.Title = visible.Line(name) + ": " + p.Title
			out = append(out, p)
		}
	}
	return out
}

// stop ends what waits for a password.
func (m *Manager) stop() {
	if m.running != nil && m.running.Cancel != nil {
		m.running.Cancel()
	}
}
