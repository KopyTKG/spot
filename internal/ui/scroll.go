package ui

// A dialog taller than its window scrolls, and GTK brings what has the keyboard
// into view, no more: the title of a section of tiles, and that of the dialog,
// would stay out of reach above it (#109).

import (
	"slices"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// tileSeen brings tile i of g into view, and with one of the first row the title
// of its section too, or all that is above where the section is the first. GTK's
// own scrolling to the focus is not relied on: going up from one section into
// the one before it can leave the tile out of view.
func (b *builder) tileSeen(g *tileGroup, i int) {
	if g.stop >= len(b.stops) || i >= len(g.children) {
		return
	}
	row, at := b.stops[g.stop].row, g.stop
	view, ok := scrolledIn(row)
	if !ok {
		return
	}
	if at > 0 && b.stops[at-1].kind == "header" { // its title is the header
		at--
	}
	r, ok := b.stops[at].row.ComputeBounds(view.Child())
	tile, ok2 := g.children[i].ComputeBounds(view.Child())
	if !ok || !ok2 {
		return
	}
	head := float64(tile.Y())
	if i < g.cols {
		head = b.headOf(at, float64(r.Y()))
	}
	show(view, head, float64(tile.Y()), float64(tile.Y()+tile.Height()))
}

// rowSeen does the same for an item that is not tiles, its label included.
func (b *builder) rowSeen(row *gtk.Box) {
	i := slices.IndexFunc(b.stops, func(s stop) bool { return s.row == row })
	view, ok := scrolledIn(row)
	if i < 0 || !ok {
		return
	}
	if r, ok := row.ComputeBounds(view.Child()); ok {
		show(view, b.headOf(i, float64(r.Y())), float64(r.Y()), float64(r.Y()+r.Height()))
	}
}

// headOf is where what belongs to item i begins: at top, or at the beginning of
// the dialog where no item is above it.
func (b *builder) headOf(i int, top float64) float64 {
	if b.nothingAbove(i) {
		return 0
	}
	return top
}

// show scrolls so that what spans from..to is in view, and what begins at head
// too where both fit.
func show(view *gtk.Viewport, head, from, to float64) {
	adj := view.VAdjustment()
	// Set even where it does not change: that stops a scroll GTK is still
	// animating toward what the keyboard was on before.
	adj.SetValue(max(min(adj.Value(), head), min(from, to-adj.PageSize())))
}

// nothingAbove reports whether item i is the first the keyboard can be on.
func (b *builder) nothingAbove(i int) bool {
	for j := range i {
		if !b.hidden(j) {
			return false
		}
	}
	return true
}

// toTop scrolls to the beginning of the dialog.
func (b *builder) toTop() {
	if b.nav.active == nil || b.nav.active.stop >= len(b.stops) {
		return
	}
	if view, ok := scrolledIn(b.stops[b.nav.active.stop].row); ok {
		view.VAdjustment().SetValue(0)
	}
}

// firstTile puts the keyboard on the first tile of the dialog, with as much of
// what is above it in view as fits. It reports whether there is one.
func (b *builder) firstTile() bool {
	for _, g := range b.nav.groups {
		if len(g.children) == 0 || b.nav.away(g) {
			continue
		}
		g.children[0].GrabFocus()
		b.nav.active, b.nav.cur = g, 0
		b.nav.show(g)
		if view, ok := scrolledIn(b.stops[g.stop].row); ok {
			if r, ok := g.children[0].ComputeBounds(view.Child()); ok {
				show(view, 0, float64(r.Y()), float64(r.Y()+r.Height()))
			}
		}
		return true
	}
	return false
}

// scrolledIn is the viewport w is scrolled in, if it is in one.
func scrolledIn(w gtk.Widgetter) (*gtk.Viewport, bool) {
	for p := gtk.BaseWidget(w).Parent(); p != nil; p = gtk.BaseWidget(p).Parent() {
		if v, ok := p.(*gtk.Viewport); ok {
			return v, true
		}
	}
	return nil, false
}
