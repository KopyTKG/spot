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
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"io"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/theme"
	"github.com/KopyTKG/spot/internal/visible"
	"github.com/KopyTKG/spot/internal/widgetrun"
)

// managerCSS is the whole look of the window, the text view's apart.
const managerCSS = `
window.spot-manager { all: initial; color: #e6e8ee; background-color: #15161a; font-family: sans-serif; font-size: 10pt; font-weight: normal; font-style: normal; }
.spot-manager * { all: unset; }
.spot-manager headerbar { background-color: #1b1d23; border-bottom: 1px solid #2b2e37; padding: 6px 10px; min-height: 32px; }
.spot-manager headerbar button { padding: 5px; border-radius: 6px; color: #9aa0ad; }
.spot-manager headerbar button:hover, .spot-manager headerbar button:focus-visible { color: #ffffff; background-color: #2c303b; }
.spot-manager .spot-manager-title { font-weight: bold; }
.spot-manager .spot-manager-column { background-color: #1b1d23; border-right: 1px solid #2b2e37; }
.spot-manager .spot-manager-pages { background-color: #181a1f; }
.spot-manager list { padding: 6px 0; }
.spot-manager list row { margin: 1px 8px; padding: 6px 10px; border-radius: 8px; }
.spot-manager list row:hover { background-color: #242731; }
.spot-manager list row:selected { color: #ffffff; background-color: #303a57; }
.spot-manager list row:focus-visible { outline: 2px solid #8aadf4; outline-offset: -2px; }
.spot-manager .spot-manager-heading { padding: 14px 18px 4px 18px; color: #7d8494; font-weight: bold; font-size: 8pt; letter-spacing: 1px; }
.spot-manager .spot-manager-dot { min-width: 8px; min-height: 8px; margin: 5px 10px 0 0; border-radius: 4px; background-color: #4b505d; }
.spot-manager .spot-manager-dot.ok { background-color: #8bd5a0; }
.spot-manager .spot-manager-dot.warn { background-color: #f2a0a8; }
.spot-manager .spot-manager-sub { color: #8d94a3; font-size: 9pt; }
.spot-manager .spot-manager-warn { color: #f2a0a8; }
.spot-manager .spot-manager-header { padding: 16px 20px 14px 20px; }
.spot-manager .spot-manager-name { font-weight: bold; font-size: 15pt; }
.spot-manager .spot-manager-state { color: #c3c8d4; }
.spot-manager .spot-manager-actions { padding-top: 12px; }
.spot-manager button.spot-manager-action { padding: 6px 16px; margin: 0 8px 4px 0; border-radius: 8px; background-color: #262a34; border: 1px solid #3a3f4d; }
.spot-manager button.spot-manager-action:hover { background-color: #323746; }
.spot-manager button.spot-manager-action:focus-visible { outline: 2px solid #8aadf4; outline-offset: 2px; }
.spot-manager button.spot-manager-primary { color: #12141a; background-color: #8aadf4; border-color: #8aadf4; font-weight: bold; }
.spot-manager button.spot-manager-primary:hover { background-color: #a6c1f8; }
.spot-manager button.spot-manager-danger { color: #f2a0a8; }
.spot-manager .spot-manager-place { padding-top: 6px; }
.spot-manager flowboxchild { padding: 0; }
.spot-manager button.spot-manager-choice { padding: 3px 10px; margin: 0 4px 4px 0; border-radius: 6px; background-color: #22252e; border: 1px solid #3a3f4d; color: #9aa0ad; }
.spot-manager button.spot-manager-choice:hover { background-color: #323746; }
.spot-manager button.spot-manager-choice:focus-visible { outline: 2px solid #8aadf4; outline-offset: 1px; }
.spot-manager button.spot-manager-choice.spot-manager-on { color: #ffffff; background-color: #303a57; border-color: #8aadf4; }
.spot-manager button.spot-manager-choice.spot-manager-primary { color: #12141a; background-color: #8aadf4; border-color: #8aadf4; font-weight: bold; }
.spot-manager button.spot-manager-choice:disabled { opacity: 0.4; }
.spot-manager .spot-manager-body { margin: 0 20px; border: 1px solid #2b2e37; border-radius: 10px; }
.spot-manager .spot-manager-keys { color: #7d8494; font-size: 9pt; padding: 8px 20px 10px 20px; }
.spot-manager .spot-manager-keys.spot-manager-warn { color: #f2a0a8; font-size: 10pt; }
.spot-manager scrollbar slider { background-color: #4b505d; border-radius: 4px; margin: 2px; }
.spot-manager scrollbar.vertical slider { min-width: 6px; min-height: 24px; }
.spot-manager scrollbar.horizontal slider { min-height: 6px; min-width: 24px; }
`

// Overview is what the window shows, gathered anew on F5.
type Overview struct {
	Store   approval.Store
	Mods    []manage.Mod
	ModsErr error
	Setups  []manage.Setup
	Widgets []manage.Widget
	ModOff  map[string]bool // the mods switched off
	Themes  []manage.Theme
	Theme   string // the one in use
}

// managed is one row of the list of mods and setups.
type managed struct {
	widget  *manage.Widget
	mod     *manage.Mod
	setup   *manage.Setup
	theme   *manage.Theme
	note    string    // a row that is neither, with this to say
	waiting []managed // the row of what waits for review: these
}

func (e managed) heading() string {
	switch {
	case e.waiting != nil:
		return "WAITING FOR REVIEW"
	case e.widget != nil:
		return "WIDGETS"
	case e.setup != nil:
		return "SETUPS"
	case e.theme != nil:
		return "THEMES"
	}
	return "MODS"
}

// waits reports whether e is to be read and approved: changed, or never
// approved. A parser approved as part of a mod does not wait.
func (e managed) waits() bool {
	switch {
	case e.note != "" || e.widget != nil:
		return false
	case e.theme != nil:
		return e.theme.Own != nil && e.theme.State != approval.Approved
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
	place   *placing
	staged  map[string]staged // of widgets, by path: switched and not applied
	running *Run
	keys    *gtk.Label
	// What was last said of the row noteOn, shown in place of its keys.
	note, noteOn string
	seen         Overview
	items        *gtk.ListBox
	pages        *gtk.ListBox
	name         *gtk.Label
	state        *gtk.Label
	about        *gtk.Label
	text         *TextView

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
	m := &Manager{load: load, do: do, staged: map[string]staged{}}
	m.win = gtk.NewWindow()
	m.win.AddCSSClass("spot-manager")
	m.win.SetTitle("spot manage")
	m.win.SetDefaultSize(1200, 760)
	bar := gtk.NewHeaderBar()
	title := gtk.NewLabel("spot manage")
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
		h.SetEllipsize(pango.EllipsizeEnd)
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
	// Nothing to say takes no line.
	m.about.SetVisible(false)
	m.about.NotifyProperty("label", func() { m.about.SetVisible(m.about.Text() != "") })
	m.state.AddCSSClass("spot-manager-state")
	header := gtk.NewBox(gtk.OrientationVertical, 4)
	header.AddCSSClass("spot-manager-header")
	m.keys = gtk.NewLabel("")
	m.keys.AddCSSClass("spot-manager-keys")
	for _, l := range []*gtk.Label{m.name, m.state, m.about} {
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
		b.SetHAlign(gtk.AlignStart)
		b.ConnectClicked(clicked)
		buttons.Append(b)
		return b
	}
	m.actions = m.actionList()
	for _, a := range m.actions {
		b := button(func() { m.press(a.key) })
		switch a.key {
		case "A":
			b.AddCSSClass("spot-manager-primary")
		case "R":
			b.AddCSSClass("spot-manager-danger")
		}
		m.buttons = append(m.buttons, b)
	}
	m.cancel = button(func() { m.stop() })
	m.cancel.SetLabel("Cancel (Esc)")
	header.Append(buttons)
	m.place = newPlacing()
	header.Append(m.place.box)
	m.text = NewTextView()
	right := gtk.NewBox(gtk.OrientationVertical, 0)
	right.SetHExpand(true)
	right.Append(header)
	frame := gtk.NewBox(gtk.OrientationVertical, 0)
	frame.AddCSSClass("spot-manager-body")
	frame.SetOverflow(gtk.OverflowHidden)
	frame.SetVExpand(true)
	frame.Append(m.text.Widget())
	right.Append(frame)
	m.keys.SetXAlign(0)
	m.keys.SetWrap(true)
	m.keys.SetWrapMode(pango.WrapWordChar)
	right.Append(m.keys)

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
	pages := column(m.pages, 210)
	gtk.BaseWidget(pages).AddCSSClass("spot-manager-pages")
	list := column(m.items, 270)
	body.Append(list)
	body.Append(pages)
	body.Append(right)
	// Laid out by the width there is: a tiled window may be given little.
	measure := gtk.NewDrawingArea()
	measure.SetHExpand(true)
	narrow := func(width int) {
		items, between, stack := 270, 210, gtk.OrientationHorizontal
		switch {
		case width < 700:
			items, between, stack = 150, 110, gtk.OrientationVertical
		case width < 900:
			items, between, stack = 190, 140, gtk.OrientationVertical
		}
		gtk.BaseWidget(list).SetSizeRequest(items, -1)
		gtk.BaseWidget(pages).SetSizeRequest(between, -1)
		buttons.SetOrientation(stack)
	}
	measure.ConnectResize(func(width, _ int) { coreglib.IdleAdd(func() { narrow(width) }) })
	outer := gtk.NewBox(gtk.OrientationVertical, 0)
	outer.Append(measure)
	// What is laid out may be wider than the window for a moment, and the window
	// narrower than that: else it would never be, nor be measured as such.
	held := gtk.NewScrolledWindow()
	held.SetPolicy(gtk.PolicyExternal, gtk.PolicyNever)
	held.SetVExpand(true)
	held.SetChild(body)
	outer.Append(held)
	m.win.SetChild(outer)

	keys := gtk.NewEventControllerKey()
	keys.ConnectKeyPressed(func(keyval, _ uint, state gdk.ModifierType) bool { return m.key(keyval, state) })
	m.win.AddController(keys)
	// Closed while a password is asked for, the asking ends with it.
	m.win.ConnectCloseRequest(func() bool {
		if m.running == nil && m.keepOpen() {
			return true
		}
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
	for i := range m.seen.Themes {
		m.rows = append(m.rows, managed{theme: &m.seen.Themes[i]})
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
		m.items.Append(itemRow(m.tone(e), title, sub, warn))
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
	case e.theme != nil:
		return "theme " + e.theme.Name
	}
	return "setup " + e.setup.Folder
}

// inUse reports whether the theme of that name is the one in use: a folder of
// the user's own named "none" is not, when none is.
func (m *Manager) inUse(name string) bool { return name == m.seen.Theme && name != theme.None }

// describeTheme is describe for a theme.
func (m *Manager) describeTheme(x manage.Theme) (title, sub string, warn bool) {
	sub = manage.ThemeSaid(x)
	if m.inUse(x.Name) {
		sub = "in use · " + sub
	}
	return visible.Line(x.Name), sub, x.Err != nil || x.Broken != nil || x.Own != nil && x.State != approval.Approved
}

// describe is a row's name and what it is in a few words, and whether those
// words are a warning. A warning says so in words too, not only in colour.
func (m *Manager) describe(e managed) (title, sub string, warn bool) {
	switch {
	case e.waiting != nil:
		return fmt.Sprintf("%d to read", len(e.waiting)), "changed, or never approved", true
	case e.note != "":
		return visible.Line(e.note), "", false
	case e.theme != nil:
		return m.describeTheme(*e.theme)
	case e.widget != nil:
		said, warn := e.widget.Said()
		if m.unsaved(*e.widget) {
			said, warn = said+" · unsaved", true
		}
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

// tone is the colour of a row's dot: what is to be looked at, what is well, or
// neither. The row says it in words too.
func (m *Manager) tone(e managed) string {
	if _, _, warn := m.describe(e); warn {
		return "warn"
	}
	switch {
	case e.widget != nil && e.widget.State == widgetrun.Up,
		e.mod != nil && e.mod.State == approval.Approved && !m.seen.ModOff[e.mod.Name],
		e.setup != nil && e.note == "",
		e.theme != nil && m.inUse(e.theme.Name):
		return "ok"
	}
	return "off"
}

// itemRow is a row of the first column: a dot, and the two lines.
func itemRow(tone, title, sub string, warn bool) gtk.Widgetter {
	dot := gtk.NewBox(gtk.OrientationHorizontal, 0)
	dot.AddCSSClass("spot-manager-dot")
	dot.AddCSSClass(tone)
	dot.SetVAlign(gtk.AlignStart)
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.Append(dot)
	row.Append(twoLines(title, sub, warn))
	return row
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
	m.showKeys(e)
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
		// Its line stays: a switch that hides the widget moves none below.
		m.about.SetVisible(true)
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
	case e.theme != nil:
		x := e.theme
		m.name.SetText("Theme " + visible.Line(x.Name))
		_, said, _ := m.describeTheme(*x)
		m.state.SetText(said)
		if t, err := theme.Load(x.Name); err == nil {
			m.about.SetText(shortLine(t.Description))
		}
		m.shown = manage.ThemePages(*x)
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
	// A, R, E, S and U act on the chosen row, from anywhere but the text view's search.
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
	case letter && (keyval == gdk.KEY_u || keyval == gdk.KEY_U):
		m.press("U")
	case keyval == gdk.KEY_Escape && m.running != nil:
		m.stop()
	case ctrl && (keyval == gdk.KEY_q || keyval == gdk.KEY_w):
		m.win.Close()
	case keyval == gdk.KEY_F5 || ctrl && (keyval == gdk.KEY_r || keyval == gdk.KEY_R):
		m.note = ""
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
	case e.waiting != nil && len(e.waiting) > approval.MostListed:
		return fmt.Sprintf("Read the pages of what changed, then press A. One password or touch approves %d at most: press A again for the rest. F5: read again", approval.MostListed)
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
		switch {
		case e.setup != nil:
			kind = "setup"
		case e.theme != nil:
			kind = "theme"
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
		case e.theme != nil:
			pages, name = manage.ThemePages(*e.theme), e.theme.Name
		default:
			pages, name = manage.SetupPages(*e.setup), manage.SetupName(m.seen.Store.Home, *e.setup)
		}
		// What changed, or for what was never approved, the review.
		changes := slices.DeleteFunc(slices.Clone(pages), func(p manage.Page) bool { return !p.Diff })
		if len(changes) == 0 {
			changes = pages[:1]
			// A theme is its files, and they are all read here: its review
			// says nothing of what is in them.
			if e.theme != nil {
				changes = pages
			}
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
