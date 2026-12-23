package ui

import (
	"math"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// container builds a row, column or grid with the items it names. Those side by
// side are equally wide.
func (b *builder) container(item config.Item) *gtk.Box {
	outer := gtk.NewBox(gtk.OrientationVertical, 4)
	outer.AddCSSClass("spot-" + item.Type)
	if item.Label != "" {
		l := gtk.NewLabel(item.Label)
		l.AddCSSClass("spot-label")
		l.SetXAlign(0)
		outer.Append(l)
	}
	inside := b.cfg.Inside(item)
	cols := 1
	switch item.Type {
	case "row":
		cols = len(inside)
	case "grid":
		if cols = item.Columns; cols <= 0 {
			cols = 2
		}
	}
	if cols > 1 {
		b.beside, b.nav.beside = true, true
	}
	grid := gtk.NewGrid()
	grid.SetColumnHomogeneous(true)
	grid.SetColumnSpacing(12)
	grid.SetRowSpacing(8)
	n := 0
	for _, it := range inside {
		row := b.item(it)
		if row == nil { // an unknown type, skipped as elsewhere
			continue
		}
		row.SetHExpand(true)
		grid.Attach(row, n%cols, n/cols, 1, 1)
		n++
	}
	outer.Append(grid)
	return outer
}

// toward moves the keyboard from item i to the nearest one in a direction, by
// where they are on screen: in a dialog with items side by side the next one of
// the list may be beside this one, not below it. col is as for walk.
func (b *builder) toward(i, dx, dy, col int) bool {
	type side struct{ x0, x1, y0, y1 float64 }
	at := func(s stop) (side, bool) {
		r, ok := s.row.ComputeBounds(b.d.root)
		if !ok {
			return side{}, false
		}
		x, y := float64(r.X()), float64(r.Y())
		return side{x, x + float64(r.Width()), y, y + float64(r.Height())}, true
	}
	from, ok := at(b.stops[i])
	if !ok {
		return false
	}
	// apart is how far two stretches are from each other, 0 when they overlap.
	apart := func(a0, a1, b0, b1 float64) float64 { return max(0, b0-a1, a0-b1) }
	tried := map[int]bool{i: true}
	for {
		best, least := -1, math.Inf(1)
		for j, s := range b.stops {
			if tried[j] || b.hidden(j) {
				continue
			}
			to, ok := at(s)
			if !ok {
				continue
			}
			var ahead, aside float64
			if dy != 0 {
				ahead, aside = to.y0-from.y1, apart(from.x0, from.x1, to.x0, to.x1)
				if dy < 0 {
					ahead = from.y0 - to.y1
				}
			} else {
				ahead, aside = to.x0-from.x1, apart(from.y0, from.y1, to.y0, to.y1)
				if dx < 0 {
					ahead = from.x0 - to.x1
				}
				if aside > 0 { // left and right stay in what stands beside it
					continue
				}
			}
			if ahead < -1 { // not in that direction
				continue
			}
			// Those straight ahead come before those to the side.
			if d := ahead + 1000*aside; d < least {
				best, least = j, d
			}
		}
		if best < 0 {
			return false
		}
		if b.enter(b.stops[best], dy, col) {
			return true
		}
		tried[best] = true // nothing there takes the keyboard
	}
}
