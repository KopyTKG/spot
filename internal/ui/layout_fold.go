package ui

import (
	"fmt"
	"slices"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/config"
)

// A collapsible is a header that shows and hides what is under it. A grouped one
// has a header for each group of its item's rows: a list draws those itself
// (item_list.go), tiles are a block per group here.

// fold is one header and what it opens.
type fold struct {
	b     *builder
	name  string // what the header says, and is remembered by
	count func() int
	head  *gtk.Button
	title *gtk.Label
	body  *gtk.Box
	open  bool
	stops [2]int // the items under the header, among those the keyboard walks
	row   *gtk.Box
}

func (f *fold) say() {
	mark := "▸ "
	if f.open {
		mark = "▾ "
	}
	text := mark + f.name
	if f.count != nil {
		text += fmt.Sprintf("  (%d)", f.count())
	}
	f.title.SetText(text)
}

func (f *fold) set(open bool) {
	f.open = open
	f.body.SetVisible(open)
	classOn(f.head, "spot-open", open)
	f.say()
}

// toggle is the user's doing: it is remembered.
func (f *fold) toggle(open bool) {
	if open == f.open {
		return
	}
	f.set(open)
	f.b.remember(f.name, open)
}

// newFold makes the header, puts it in box with an empty body under it, and
// makes the header a stop of the keyboard.
func (b *builder) newFold(box *gtk.Box, name string, openFirst bool, count func() int) *fold {
	f := &fold{b: b, name: name, count: count, head: gtk.NewButton(), title: gtk.NewLabel(""),
		body: gtk.NewBox(gtk.OrientationVertical, 8)}
	f.title.SetXAlign(0)
	f.title.SetEllipsize(pango.EllipsizeEnd) // a group's name is not the config's to choose
	f.title.SetMaxWidthChars(40)
	f.head.SetChild(f.title)
	f.head.AddCSSClass("spot-fold-header")
	f.head.AddCSSClass("flat")
	f.body.AddCSSClass("spot-fold-body")
	row := gtk.NewBox(gtk.OrientationVertical, 0)
	row.Append(f.head)
	box.Append(row)
	f.row = row
	box.Append(f.body)
	f.set(b.opened(name, openFirst))
	b.d.hook(f.head, f.head.ConnectClicked(func() { f.toggle(!f.open) }))
	b.stops = append(b.stops, stop{row: row, kind: "header"})
	f.stops = [2]int{len(b.stops), len(b.stops)}
	b.folds = append(b.folds, f)
	if b.fallbackFocus == nil {
		b.fallbackFocus = f.head
	}
	return f
}

// fill builds what is under the header. A closed one is not where the dialog
// starts.
func (f *fold) fill(build func()) {
	first := f.b.firstFocus
	build()
	f.stops[1] = len(f.b.stops)
	if !f.open {
		f.b.firstFocus = first
	}
}

// collapsible is the container of that name.
func (b *builder) collapsible(item config.Item) *gtk.Box {
	outer := gtk.NewBox(gtk.OrientationVertical, 4)
	outer.AddCSSClass("spot-collapsible")
	inside := b.cfg.Inside(item)
	if item.Grouped {
		if item.Label != "" {
			l := gtk.NewLabel(item.Label)
			l.AddCSSClass("spot-label")
			l.SetXAlign(0)
			outer.Append(l)
		}
		for _, it := range inside { // one, or none where show_if left it out
			if it.Type == "tiles" {
				b.groupedTiles(outer, it)
			} else if row := b.item(it); row != nil {
				outer.Append(row)
			}
		}
		return outer
	}
	f := b.newFold(outer, item.Label, item.Open != nil && *item.Open, nil)
	f.fill(func() {
		for _, it := range inside {
			if row := b.item(it); row != nil {
				f.body.Append(row)
			}
		}
	})
	return outer
}

// rowsOf are the rows of group.
func rowsOf(rows []config.Row, group string) []config.Row {
	var got []config.Row
	for _, r := range rows {
		if r.Group == group {
			got = append(got, r)
		}
	}
	return got
}

// tileBlock is the tiles of one group.
type tileBlock struct {
	group string
	tiles *rowTiles
	fold  *fold // nil for the lines without a group
	value func() string
}

// groupedTiles is a block of tiles under a header for each group. One command
// feeds them all, a group that is new in a reading gets its block then, and one
// tile of all of them is the picked one.
func (b *builder) groupedTiles(outer *gtk.Box, item config.Item) {
	all := gtk.NewBox(gtk.OrientationVertical, 8)
	var blocks []*tileBlock
	var chosen *tileBlock
	// The stops of the blocks are b.stops[from:to].
	from := len(b.stops)
	to := from
	first := b.firstFocus

	choose := func(at *tileBlock) {
		chosen = at
		for _, k := range blocks {
			if k != at {
				k.tiles.filling = true
				k.tiles.group.flow.UnselectAll()
				k.tiles.filling = false
				k.tiles.group.mark()
			}
		}
	}
	add := func(group string, rows []config.Row) {
		block := item
		block.Rows, block.Label, block.Note = rows, "", ""
		block.Required, block.Pattern = false, "" // asked of the one picked, below
		k := &tileBlock{group: group}
		stops, groups, folds := len(b.stops), len(b.nav.groups), len(b.folds)
		build := func(into *gtk.Box) {
			all := b.values[item.ID] // of all the blocks: the block sets its own
			defer func() {
				if all != nil {
					b.values[item.ID] = all
				}
			}()
			if row := b.item(block); row != nil {
				into.Append(row)
				k.tiles, k.value = b.lastFed, b.values[item.ID]
			}
		}
		box := gtk.NewBox(gtk.OrientationVertical, 4)
		if group == "" { // lines without a group are always shown
			build(box)
		} else {
			k.fold = b.newFold(box, group, item.FoldOpen, func() int {
				if k.tiles == nil {
					return len(rows)
				}
				return len(k.tiles.rows)
			})
			k.fold.fill(func() { build(k.fold.body) })
			k.fold.say()
		}
		pos := to
		if group == "" { // they stay on top
			pos = from
			all.Prepend(box)
		} else {
			all.Append(box)
		}
		added := len(b.stops) - stops
		b.moveStops(outer, stops, pos, to, groups, folds)
		to += added
		blocks = append(blocks, k)
		k.tiles.group.fed = false // one empty block is not a dialog without tiles (empties)
		flow := k.tiles.group.flow
		b.d.hook(flow, flow.ConnectSelectedChildrenChanged(func() {
			if !k.tiles.filling && len(flow.SelectedChildren()) > 0 {
				choose(k)
			}
		}))
	}
	// take gives every group of rows its block: those there are get their rows
	// (with redraw), and new ones are made.
	take := func(rows []config.Row, unsure, redraw bool) {
		var groups []string
		of := map[string][]config.Row{}
		for _, r := range rows {
			if of[r.Group] == nil {
				groups = append(groups, r.Group)
			}
			of[r.Group] = append(of[r.Group], r)
		}
		if redraw {
			for _, k := range blocks {
				k.tiles.fill(of[k.group], unsure)
				if k.fold != nil {
					k.fold.say()
				}
			}
		}
		if i := slices.Index(groups, ""); i > 0 { // first on screen, so first here
			groups = append([]string{""}, slices.Delete(groups, i, i+1)...)
		}
		for _, g := range groups {
			if !slices.ContainsFunc(blocks, func(k *tileBlock) bool { return k.group == g }) {
				add(g, of[g])
			}
		}
	}
	// pick makes sure one tile is picked: the default, else the first of an open
	// block, else the first there is. It returns that tile.
	pick := func() *gtk.FlowBoxChild {
		if chosen != nil && chosen.tiles.group.selected() >= 0 {
			return chosen.tiles.group.children[chosen.tiles.group.selected()]
		}
		var best *tileBlock
		index, rank := 0, 0
		for _, k := range blocks {
			if len(k.tiles.rows) == 0 {
				continue
			}
			at, r := 0, 1
			if k.fold == nil || k.fold.open {
				r = 2
			}
			if item.Default != nil {
				if i := slices.IndexFunc(k.tiles.rows, func(r config.Row) bool { return r.Key == item.DefaultString() }); i >= 0 {
					at, r = i, 3
				}
			}
			if r > rank {
				best, index, rank = k, at, r
			}
		}
		if best == nil {
			return nil
		}
		if rank == 3 && best.fold != nil && !best.fold.open {
			best.fold.set(true) // as a default of a grouped list opens its group
		}
		g := best.tiles.group
		g.flow.SelectChild(g.children[index])
		choose(best)
		g.mark()
		return g.children[index]
	}

	take(item.Rows, item.Note != "", false)
	picked := pick()
	// The dialog starts on the picked tile, not on a header above it.
	if first == nil {
		b.firstFocus = nil
		if picked != nil && (chosen.fold == nil || chosen.fold.open) {
			b.firstFocus = picked
		}
	}
	b.values[item.ID] = func() string {
		if chosen == nil {
			return ""
		}
		return chosen.value()
	}
	// With no rows yet Enter chooses nothing, as with other tiles.
	b.empties = append(b.empties, func() bool { return chosen == nil })
	if item.Required || item.HasPattern() {
		ck := &check{item: item, widget: &all.Widget}
		if item.Error != "" {
			ck.msg = gtk.NewLabel(item.Error)
			ck.msg.AddCSSClass("spot-item-error")
			ck.msg.SetXAlign(0)
			ck.msg.SetVisible(false)
			defer outer.Append(ck.msg)
		}
		b.checks = append(b.checks, ck)
	}

	if item.Note != "" {
		b.report(item.Note, 1)
	}
	said := b.noteOf(item)
	var stale func()
	stale = b.followList(item, func(_ []string, rows []config.Row, note string) {
		said(note)
		if note != "" && rows == nil { // the tiles stay, their states do not
			for _, k := range blocks {
				k.tiles.fill(k.tiles.rows, true)
			}
			return
		}
		had := len(blocks)
		take(rows, note != "", true)
		for _, k := range blocks[had:] {
			k.tiles.stale = stale
		}
		had = len(blocks)
		to := pick()
		// A dialog that had nothing to be on takes the keyboard to it.
		if root := outer.Root(); to != nil && root != nil && root.Focus() == nil && (chosen.fold == nil || chosen.fold.open) {
			to.GrabFocus()
		}
	})
	if picked != nil {
		b.seenOnce(picked, chosen.tiles.group)
	}
	for _, k := range blocks {
		k.tiles.stale = stale
	}

	// Taller than this they scroll; a window scrolls as a whole.
	if b.cfg.Window {
		outer.Append(all)
		return
	}
	h := item.Height
	if h == 0 || item.Picture != "" {
		h = 400
	}
	scroll := gtk.NewScrolledWindow()
	scroll.AddCSSClass("spot-fold-scroll")
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetPropagateNaturalHeight(true)
	scroll.SetMaxContentHeight(h)
	scroll.SetChild(all)
	outer.Append(scroll)
}

// seenOnce brings tile child of g into view once it has a place on screen: what
// the dialog starts on can be far down.
func (b *builder) seenOnce(child *gtk.FlowBoxChild, g *tileGroup) {
	child.AddTickCallback(func(gtk.Widgetter, gdk.FrameClocker) bool {
		view, ok := scrolledIn(child)
		if !ok {
			return false
		}
		if child.Height() == 0 || view.VAdjustment().PageSize() == 0 {
			return true
		}
		b.tileSeen(g, child.Index())
		return false
	})
}

// moveStops puts the stops made since there were stops of them at pos, within
// the blocks of outer, which end at end. A block made while the dialog is open
// is built after all else, so what counts the stops is told. groups and folds
// are how many there were before it.
func (b *builder) moveStops(outer *gtk.Box, stops, pos, end, groups, folds int) {
	added := len(b.stops) - stops
	if pos == stops {
		return // at the end already: while the dialog is built
	}
	tail := slices.Clone(b.stops[stops:])
	b.stops = slices.Insert(b.stops[:stops], pos, tail...)
	for i, g := range b.nav.groups {
		switch {
		case i >= groups:
			g.stop -= stops - pos
		case g.stop >= pos:
			g.stop += added
		}
	}
	slices.SortStableFunc(b.nav.groups, func(x, y *tileGroup) int { return x.stop - y.stop })
	for i, f := range b.folds {
		switch {
		case i >= folds:
			f.stops[0] -= stops - pos
			f.stops[1] -= stops - pos
		case f.stops[0] > pos:
			f.stops[0] += added
			f.stops[1] += added
		}
	}
	// A tab page or split part holding the blocks grows; one after moves.
	shift := func(r *[2]int, holds bool) {
		switch {
		case holds:
			r[1] += added
		case r[0] >= end:
			r[0] += added
			r[1] += added
		}
	}
	for _, g := range b.tabGroups {
		for _, p := range g.pages {
			shift(&p.stops, outer.IsAncestor(p.box))
		}
	}
	for _, s := range b.splits {
		for i := range s.parts {
			shift(&s.stops[i], outer.IsAncestor(s.parts[i]))
		}
	}
}

// foldKey opens and closes the header the keyboard is on.
func (b *builder) foldKey(keyval uint, state gdk.ModifierType, focus gtk.Widgetter) bool {
	if focus == nil || state&(gdk.ControlMask|gdk.AltMask|gdk.ShiftMask) != 0 {
		return false
	}
	at := b.stopOf(focus)
	if at < 0 {
		return false
	}
	for _, f := range b.folds {
		if b.stops[at].row != f.row {
			continue
		}
		switch keyval {
		case gdk.KEY_Return, gdk.KEY_KP_Enter, gdk.KEY_space:
			f.toggle(!f.open)
		case gdk.KEY_Left, gdk.KEY_KP_Left:
			f.toggle(false)
		case gdk.KEY_Right, gdk.KEY_KP_Right:
			f.toggle(true)
		default:
			return false
		}
		return true
	}
	return false
}
