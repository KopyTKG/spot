package ui

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/launcher"
)

// browserMenu is what a right click on an application offers (#107): pin, hide,
// move to another category. It changes lists of the user's own, no .desktop
// file and no config.
type browserMenu struct {
	b    *browser
	pop  *gtk.Popover
	box  *gtk.Box
	rows []*gtk.Button
	do   []func()
	at   int
}

func (m *browserMenu) open(l *appList, i int, x float64) {
	m.close()
	res := m.b.res
	if !res.Hideable() || i < 0 || i >= len(l.apps) {
		return
	}
	e, row := l.apps[i], l.rowBox(i)
	if row == nil {
		return
	}
	r, ok := gtk.BaseWidget(row).ComputeBounds(m.b.root)
	if !ok {
		return
	}
	at := float64(r.X() + r.Width()/2)
	if x >= 0 {
		at = float64(r.X()) + x
	}
	m.box = gtk.NewBox(gtk.OrientationVertical, 2)
	m.pop = gtk.NewPopover()
	m.pop.AddCSSClass("spot-actions-popup")
	m.pop.SetAutohide(false) // it would take the keyboard from the dialog
	m.pop.SetCanFocus(false)
	m.pop.SetChild(m.box)
	m.pop.SetParent(m.b.root)
	rect := gdk.NewRectangle(int(at), int(r.Y()+r.Height()), 1, 1)
	m.pop.SetPointingTo(&rect)
	m.actions(e)
	m.pop.Popup()
}

// actions fills the menu with what can be done with e.
func (m *browserMenu) actions(e *launcher.AppEntry) {
	res := m.b.res
	pin, pinned := "Pin to the launcher", res.Pinned(e.ID)
	if pinned {
		pin = "Unpin from the launcher"
	}
	m.fill()
	m.add(pin, func() { m.done(res.SetPinned(e.ID, !pinned)) })
	m.add("Hide", func() { m.done(res.Hide(e.ID)) })
	m.add("Move to…", func() { m.categories(e) })
	m.choose(0)
}

// categories fills it with where e can be moved.
func (m *browserMenu) categories(e *launcher.AppEntry) {
	res := m.b.res
	now := res.CategoryOf(e)
	m.fill()
	m.add("‹ Back", func() { m.actions(e) })
	for _, c := range launcher.Categories {
		if c != now {
			m.add(c, func() { m.done(res.MoveTo(e, c)) })
		}
	}
	m.choose(1)
}

func (m *browserMenu) fill() {
	for _, r := range m.rows {
		m.box.Remove(r)
	}
	m.rows, m.do = nil, nil
}

func (m *browserMenu) add(label string, do func()) {
	text := gtk.NewLabel(label)
	text.SetXAlign(0)
	btn := gtk.NewButton()
	btn.SetChild(text)
	btn.AddCSSClass("spot-action")
	btn.AddCSSClass("flat")
	btn.SetFocusable(false)
	i := len(m.rows)
	m.b.d.hook(btn, btn.ConnectClicked(func() { m.pick(i) }))
	m.box.Append(btn)
	m.rows, m.do = append(m.rows, btn), append(m.do, do)
}

func (m *browserMenu) choose(i int) {
	if len(m.rows) == 0 {
		return
	}
	m.at = (i + len(m.rows)) % len(m.rows)
	for n, r := range m.rows {
		classOn(r, "spot-cursor", n == m.at)
	}
}

func (m *browserMenu) pick(i int) {
	if i >= 0 && i < len(m.do) {
		m.do[i]()
	}
}

func (m *browserMenu) done(err error) {
	m.close()
	m.b.changed(err)
}

func (m *browserMenu) close() {
	if m.pop == nil {
		return
	}
	pop := m.pop
	m.pop, m.rows, m.do = nil, nil, nil
	pop.Popdown()
	pop.Unparent()
}

// key has every press while the menu is up.
func (m *browserMenu) key(keyval uint) bool {
	switch keyval {
	case gdk.KEY_Escape, gdk.KEY_Left, gdk.KEY_KP_Left, gdk.KEY_Menu:
		m.close()
	case gdk.KEY_Up, gdk.KEY_KP_Up:
		m.choose(m.at - 1)
	case gdk.KEY_Down, gdk.KEY_KP_Down, gdk.KEY_Tab:
		m.choose(m.at + 1)
	case gdk.KEY_Return, gdk.KEY_KP_Enter, gdk.KEY_Right, gdk.KEY_KP_Right, gdk.KEY_space:
		m.pick(m.at)
	}
	return true
}
