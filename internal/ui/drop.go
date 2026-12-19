package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// Moving a list's row or a tile onto a tile: dragged with the mouse, or picked up
// with Ctrl+X, carried with the arrow keys and put down with Enter. It is not the
// desktop's drag and drop: nothing is offered to other programs, and nothing of
// theirs can be put on a tile.

// dragAfter is how far the mouse goes, in px, before a click is a drag.
const dragAfter = 8

// carrier is an item things are taken from: at is the thing at x, y of the dialog.
type carrier struct {
	id string
	at func(x, y float64) (target, bool)
}

// taker is a section of tiles things are put on.
type taker struct {
	item  config.Item
	group *tileGroup
}

type drops struct {
	b        *builder
	carriers []carrier
	takers   []taker

	held  *target       // what is being moved, nil for nothing
	back  gtk.Widgetter // where the keyboard was when it was picked up
	over  *gtk.FlowBoxChild
	said  *gtk.Label // in pop
	pop   *gtk.Popover
	mouse bool
}

// on reports whether x, y of the dialog is on w, as far as it is shown.
func (b *builder) on(w gtk.Widgetter, x, y float64) bool {
	if w == nil || !gtk.BaseWidget(w).Mapped() {
		return false
	}
	r, ok := gtk.BaseWidget(w).ComputeBounds(b.d.root)
	return ok && x >= float64(r.X()) && x < float64(r.X()+r.Width()) && y >= float64(r.Y()) && y < float64(r.Y()+r.Height())
}

// tileAt is the index of the group's tile at x, y, or -1.
func (b *builder) tileAt(g *tileGroup, x, y float64) int {
	return slices.IndexFunc(g.children, func(c *gtk.FlowBoxChild) bool { return b.on(c, x, y) })
}

// tilesMove lets the tiles of item be moved, and things be put on them, as the
// config says.
func (b *builder) tilesMove(item config.Item, g *tileGroup) {
	if b.cfg.Carries(item.ID) {
		b.drops.carriers = append(b.drops.carriers, carrier{item.ID, func(x, y float64) (target, bool) {
			if i := b.tileAt(g, x, y); i >= 0 {
				return g.targets[i]()
			}
			return target{}, false
		}})
	}
	if item.OnDrop != "" {
		b.drops.takers = append(b.drops.takers, taker{item, g})
	}
}

// takes is the section g as a taker of what is held.
func (m *drops) takes(g *tileGroup) (taker, bool) {
	i := slices.IndexFunc(m.takers, func(t taker) bool { return t.group == g })
	if m.held == nil || i < 0 || !slices.Contains(m.takers[i].item.Accepts, m.held.item) {
		return taker{}, false
	}
	return m.takers[i], true
}

// carries reports whether t is of an item that something accepts.
func (m *drops) carries(t target) bool {
	return t.item != "" && t.value != "" && slices.ContainsFunc(m.takers, func(k taker) bool { return slices.Contains(k.item.Accepts, t.item) })
}

// pick takes t up. The tiles that take it are marked.
func (m *drops) pick(t target, mouse bool) {
	m.held, m.mouse = &t, mouse
	for _, k := range m.takers {
		if _, ok := m.takes(k.group); ok {
			k.group.flow.AddCSSClass("spot-takes")
		}
	}
	how := ""
	if !mouse {
		how = "\nEnter puts it on a tile, Esc puts it back"
	}
	m.show(t.label + how)
}

// show says what is being moved, under the dialog: text in it would push the
// tiles away from under the mouse.
func (m *drops) show(text string) {
	if m.pop == nil {
		if !m.b.d.root.Mapped() { // GTK would crash
			return
		}
		m.said = gtk.NewLabel("")
		m.said.SetJustify(gtk.JustifyCenter)
		m.said.SetMaxWidthChars(60)
		m.said.SetWrap(true)
		m.pop = gtk.NewPopover()
		m.pop.AddCSSClass("spot-moving")
		m.pop.SetAutohide(false)
		m.pop.SetCanFocus(false)
		m.pop.SetCanTarget(false)
		m.pop.SetChild(m.said)
		m.pop.SetParent(m.b.d.root)
		m.pop.SetPosition(gtk.PosBottom)
		m.pop.Popup()
	}
	m.said.SetText(text)
}

// clear ends the move, done or not.
func (m *drops) clear() {
	m.held, m.mouse = nil, false
	m.point(nil)
	for _, k := range m.takers {
		k.group.flow.RemoveCSSClass("spot-takes")
	}
	if m.pop != nil {
		pop := m.pop
		m.pop, m.said = nil, nil
		pop.Popdown()
		pop.Unparent()
	}
	if back := m.back; back != nil {
		m.back = nil
		if !m.b.d.done && gtk.BaseWidget(back).Mapped() {
			gtk.BaseWidget(back).GrabFocus()
		}
	}
}

// point marks the tile under the mouse, or none.
func (m *drops) point(c *gtk.FlowBoxChild) {
	if m.over != nil {
		m.over.RemoveCSSClass("spot-drop")
	}
	if m.over = c; c != nil {
		c.AddCSSClass("spot-drop")
	}
}

// put puts what is held on tile i of k. It is a command's to do; what the dialog
// shows is read again after it.
func (m *drops) put(k taker, i int) {
	t := *m.held
	on, ok := k.group.targets[i]()
	m.clear()
	if !ok || on.item == t.item && on.value == t.value { // onto itself
		return
	}
	for _, v := range []target{t, on} {
		if v.outside && !v.allowDash && strings.HasPrefix(v.value, "-") {
			m.b.report(fmt.Sprintf("not moved: %q starts with a dash, which a command may take for an option (allow_leading_dash)", v.value), 1)
			return
		}
	}
	m.b.command(fill(k.item.OnDrop, k.item.ID, on.value, t.value), t.value, k.item.CommandTimeout(), func(_, stderr string, status int) {
		m.b.report(stderr, status)
		m.b.refreshAll()
	})
}

// key gets a key press after the actions menu, and reports whether it used it.
func (m *drops) key(keyval uint, state gdk.ModifierType, focus gtk.Widgetter) bool {
	if len(m.takers) == 0 {
		return false
	}
	if m.held == nil {
		if !pressed("ctrl+x", keyval, state) {
			return false
		}
		if text, ok := focus.(*gtk.Text); ok { // text that is marked is cut
			if _, _, marked := text.SelectionBounds(); marked {
				return false
			}
		}
		t, ok := m.b.current(focus)
		if !ok || !m.carries(t) {
			return false
		}
		m.pick(t, false)
		m.toTiles(focus)
		return true
	}
	switch {
	case keyval == gdk.KEY_Escape:
		m.clear()
	case m.mouse: // the other hand has it
		return true
	case keyval == gdk.KEY_Return, keyval == gdk.KEY_KP_Enter, pressed("ctrl+v", keyval, state):
		nav := m.b.nav
		if k, ok := m.takes(nav.active); ok && nav.cur >= 0 && nav.cur < len(nav.active.children) {
			m.put(k, nav.cur)
		}
	default:
		return false
	}
	return true
}

// toTiles moves the keyboard to the first tiles that take what was picked up,
// unless it is on such tiles.
func (m *drops) toTiles(focus gtk.Widgetter) {
	if _, ok := m.takes(m.b.nav.active); ok {
		return
	}
	for _, k := range m.takers {
		if _, ok := m.takes(k.group); !ok || len(k.group.children) == 0 {
			continue
		}
		m.back = focus
		to := max(k.group.selected(), 0)
		k.group.children[to].GrabFocus()
		m.b.nav.active, m.b.nav.cur = k.group, to
		m.b.nav.show(k.group)
		return
	}
}

// grab starts a drag at x, y, if there is something there to move.
func (m *drops) grab(x, y float64) bool {
	if m.held != nil || m.b.d.busy || m.b.d.done {
		return false
	}
	for _, c := range m.carriers {
		if t, ok := c.at(x, y); ok && m.carries(t) {
			m.pick(t, true)
			return true
		}
	}
	return false
}

// tile is the tile at x, y that takes what is held.
func (m *drops) tile(x, y float64) (taker, int) {
	for _, k := range m.takers {
		if _, ok := m.takes(k.group); ok {
			if i := m.b.tileAt(k.group, x, y); i >= 0 {
				return k, i
			}
		}
	}
	return taker{}, -1
}

// drag moves what is held to x, y.
func (m *drops) drag(x, y float64) {
	if m.held == nil {
		return
	}
	k, i := m.tile(x, y)
	if i < 0 {
		m.point(nil)
		m.show(m.held.label)
		return
	}
	m.point(k.group.children[i])
	if on, ok := k.group.targets[i](); ok {
		m.show(m.held.label + "  →  " + on.label)
	}
}

// release lets go of it at x, y.
func (m *drops) release(x, y float64) {
	if m.held == nil {
		return
	}
	if k, i := m.tile(x, y); i >= 0 {
		m.put(k, i)
		return
	}
	m.clear()
}

// follow lets the mouse drag things, once the dialog's items are built.
func (m *drops) follow(root *gtk.Box) {
	if len(m.takers) == 0 {
		return
	}
	d := m.b.d
	d.hooks = append(d.hooks, m.clear)
	var fromX, fromY float64
	g := gtk.NewGestureDrag()
	g.SetButton(gdk.BUTTON_PRIMARY)
	g.SetPropagationPhase(gtk.PhaseCapture)
	d.hook(g, g.ConnectDragBegin(func(x, y float64) { fromX, fromY = x, y }))
	d.hook(g, g.ConnectDragUpdate(func(dx, dy float64) {
		if m.held == nil || !m.mouse {
			if dx*dx+dy*dy < dragAfter*dragAfter {
				return // a click still
			}
			// A finger that moves scrolls the list.
			dev := g.Device()
			finger := dev != nil && gdk.BaseDevice(dev).Source() == gdk.SourceTouchscreen
			if finger || !m.grab(fromX, fromY) {
				g.SetState(gtk.EventSequenceDenied)
				return
			}
			g.SetState(gtk.EventSequenceClaimed) // the tile is not clicked
			root.SetCursorFromName("grabbing")
		}
		m.drag(fromX+dx, fromY+dy)
	}))
	let := func() { root.SetCursor(nil) }
	d.hook(g, g.ConnectDragEnd(func(dx, dy float64) {
		if m.mouse {
			m.release(fromX+dx, fromY+dy)
			let()
		}
	}))
	d.hook(g, g.ConnectCancel(func(*gdk.EventSequence) {
		if m.mouse {
			m.clear()
			let()
		}
	}))
	root.AddController(g)
}
