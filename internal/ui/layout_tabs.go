package ui

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

// tabGroup is one tabs container: a bar of tabs and the pages they show, one
// at a time. Every page is built when the dialog is, so what is in a hidden one
// keeps its value for the submit.
type tabGroup struct {
	b     *builder
	stack *gtk.Stack
	paint *gtk.WidgetPaintable // draws the stack, for a page to leave with
	pages []*tabPage
}

// tabPage is one page of a tabGroup.
type tabPage struct {
	box    *gtk.Box
	button *gtk.Button
	shown  bool
	// Its part of the builder's stops and refreshers, which it adds to while it
	// is built: b.stops[stops[0]:stops[1]].
	stops, refreshers [2]int
}

// tabs builds a tabs container. Each item it names is a page, and the page's
// label is its tab; a container's label is then said by the tab only.
func (b *builder) tabs(item config.Item) *gtk.Box {
	outer := gtk.NewBox(gtk.OrientationVertical, 4)
	outer.AddCSSClass("spot-tabs")
	if item.Label != "" {
		l := gtk.NewLabel(item.Label)
		l.AddCSSClass("spot-label")
		l.SetXAlign(0)
		outer.Append(l)
	}
	bar := gtk.NewBox(gtk.OrientationHorizontal, 4)
	bar.AddCSSClass("spot-tab-bar")
	g := &tabGroup{b: b, stack: gtk.NewStack()}
	g.stack.SetTransitionType(gtk.StackTransitionTypeNone)
	if b.cfg.Moves.Out.On() {
		g.paint = gtk.NewWidgetPaintable(g.stack) // the page to leave with
	}
	for _, it := range b.cfg.Inside(item) {
		title := it.Label
		if title == "" {
			title = it.ID
		}
		if it.Container() && (it.Type != "collapsible" || it.Grouped) {
			it.Label = ""
		}
		p := &tabPage{}
		p.stops[0], p.refreshers[0] = len(b.stops), len(b.refreshers)
		was := b.building
		b.building = p
		row := b.item(it)
		b.building = was
		p.stops[1], p.refreshers[1] = len(b.stops), len(b.refreshers)
		if row == nil { // an unknown type, skipped as elsewhere
			continue
		}
		p.box = gtk.NewBox(gtk.OrientationVertical, 0)
		p.box.AddCSSClass("spot-tab-page")
		p.box.Append(row)
		g.stack.AddChild(p.box)
		// The tabs are for the pointer; the keys go by Ctrl+Tab and Ctrl+1 to 9,
		// so Tab and Up and Down stay among the items.
		p.button = gtk.NewButtonWithLabel(title)
		p.button.AddCSSClass("spot-tab")
		p.button.SetCanFocus(false)
		p.button.SetFocusOnClick(false)
		n := len(g.pages)
		b.d.hook(p.button, p.button.ConnectClicked(func() { g.show(n, true) }))
		bar.Append(p.button)
		g.pages = append(g.pages, p)
	}
	outer.Append(bar)
	outer.Append(g.stack)
	b.tabGroups = append(b.tabGroups, g)
	g.show(0, false)
	return outer
}

// show brings page n forward. Asked for by the user (picked), its states are
// read again, as they were not while it was hidden, and the keyboard goes to
// its first item.
func (g *tabGroup) show(n int, picked bool) {
	if n < 0 || n >= len(g.pages) {
		return
	}
	// Pages lie side by side: to one further left is going back.
	was, way := g.at(), enterForward
	if n < was {
		way = enterBack
	}
	moves := picked && n != was
	if moves && g.paint != nil && g.b.d.depart != nil {
		g.b.d.depart(g.paint, g.stack, way)
	}
	for i, p := range g.pages {
		p.shown = i == n
		if p.shown {
			p.button.AddCSSClass("spot-active")
		} else {
			p.button.RemoveCSSClass("spot-active")
		}
	}
	p := g.pages[n]
	g.stack.SetVisibleChild(p.box)
	if moves && g.b.cfg.Moves.In.On() {
		enter(p.box, way)
	}
	if !picked {
		return
	}
	b := g.b
	b.nav.active = nil
	b.nav.hide()
	g.read(n)
	for _, s := range b.stops[p.stops[0]:p.stops[1]] {
		if b.enter(s, 1, 0) {
			return
		}
	}
}

// read reads the states of page n again.
func (g *tabGroup) read(n int) {
	b, p := g.b, g.pages[n]
	if b.d.busy || b.d.done {
		return
	}
	for _, f := range b.refreshers[p.refreshers[0]:p.refreshers[1]] {
		f()
	}
}

// at is the page shown.
func (g *tabGroup) at() int {
	for i, p := range g.pages {
		if p.shown {
			return i
		}
	}
	return 0
}

// key goes to another page: Ctrl+Tab and Ctrl+Page Down to the next,
// Ctrl+Shift+Tab and Ctrl+Page Up to the one before, round, and Ctrl+1 to
// Ctrl+9 to that one.
func (g *tabGroup) key(keyval uint, state gdk.ModifierType) bool {
	mods := state & (gdk.ControlMask | gdk.AltMask | gdk.ShiftMask)
	n, by := -1, 0
	switch {
	case mods == gdk.ControlMask && (keyval == gdk.KEY_Tab || keyval == gdk.KEY_Page_Down || keyval == gdk.KEY_KP_Page_Down):
		by = 1
	case mods == gdk.ControlMask|gdk.ShiftMask && (keyval == gdk.KEY_ISO_Left_Tab || keyval == gdk.KEY_Tab),
		mods == gdk.ControlMask && (keyval == gdk.KEY_Page_Up || keyval == gdk.KEY_KP_Page_Up):
		by = -1
	case mods == gdk.ControlMask && keyval >= gdk.KEY_1 && keyval <= gdk.KEY_9:
		n = int(keyval - gdk.KEY_1)
	case mods == gdk.ControlMask && keyval >= gdk.KEY_KP_1 && keyval <= gdk.KEY_KP_9:
		n = int(keyval - gdk.KEY_KP_1)
	default:
		return false
	}
	if len(g.pages) == 0 {
		return false
	}
	if by != 0 {
		n = (g.at() + by + len(g.pages)) % len(g.pages)
	}
	if n >= len(g.pages) {
		return true // there is no such tab: the key does nothing else either
	}
	g.show(n, true)
	return true
}

// tabsFor is the tabs the keys go to: those the keyboard is in, else the first.
func (b *builder) tabsFor(focus gtk.Widgetter) *tabGroup {
	if len(b.tabGroups) == 0 {
		return nil
	}
	if focus != nil {
		for _, g := range b.tabGroups {
			if gtk.BaseWidget(focus).IsAncestor(g.stack) {
				return g
			}
		}
	}
	return b.tabGroups[0]
}

// hidden reports whether stop i is on a page that is not shown.
func (b *builder) hidden(i int) bool {
	for _, f := range b.folds {
		if !f.open && i >= f.stops[0] && i < f.stops[1] {
			return true
		}
	}
	for _, g := range b.tabGroups {
		for _, p := range g.pages {
			if !p.shown && i >= p.stops[0] && i < p.stops[1] {
				return true
			}
		}
	}
	return false
}

// refreshes reports whether refresher i is to be run now: not while its page is hidden.
func (b *builder) refreshes(i int) bool {
	for _, g := range b.tabGroups {
		for _, p := range g.pages {
			if !p.shown && i >= p.refreshers[0] && i < p.refreshers[1] {
				return false
			}
		}
	}
	return true
}

// reveal brings forward the pages w is on, so the keyboard can go to it.
func (b *builder) reveal(w gtk.Widgetter) {
	for _, f := range b.folds {
		if !f.open && gtk.BaseWidget(w).IsAncestor(f.body) {
			f.set(true)
		}
	}
	for _, g := range b.tabGroups {
		for i, p := range g.pages {
			if !p.shown && gtk.BaseWidget(w).IsAncestor(p.box) {
				g.show(i, false)
				g.read(i)
			}
		}
	}
}
