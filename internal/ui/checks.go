package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// checks are the tick boxes of a list with check. What is ticked is kept apart
// from what the list shows, so that it stays while one searches for more.
type checks struct {
	b *builder

	has    func(pos int, text string) bool     // is the row ticked
	set    func(pos int, text string, on bool) // tick it or not
	picked func() []string                     // all that are ticked

	boxes   map[*gtk.CheckButton]*gtk.ListItem // the boxes on rows
	name    func(string) string                // of a row, as the summary says it
	summary *gtk.Label
	syncing bool // a box is being set from code
}

// newChecks keeps ticks by the row's own text, for a plain list.
func (b *builder) newChecks() *checks {
	c := &checks{b: b, boxes: map[*gtk.CheckButton]*gtk.ListItem{}, summary: gtk.NewLabel(""), name: func(s string) string { return s }}
	c.summary.AddCSSClass("spot-checked")
	c.summary.SetXAlign(0)
	c.summary.SetEllipsize(pango.EllipsizeEnd)
	// Always there, empty or not: appearing at the first tick, it would make the
	// window grow and move every row from under the pointer.
	// Ticks are kept by the row's name: a list read again may show it with
	// another detail.
	var ticked []string
	at := func(text string) int {
		return slices.IndexFunc(ticked, func(t string) bool { return c.name(t) == c.name(text) })
	}
	c.has = func(_ int, text string) bool { return at(text) >= 0 }
	c.set = func(_ int, text string, on bool) {
		switch i := at(text); {
		case on && i < 0:
			ticked = append(ticked, text)
		case !on && i >= 0:
			ticked = slices.Delete(ticked, i, i+1)
		}
	}
	c.picked = func() []string { return slices.Clone(ticked) }
	return c
}

// box makes the tick box of one row widget.
func (c *checks) box(li *gtk.ListItem) *gtk.CheckButton {
	cb := gtk.NewCheckButton()
	cb.AddCSSClass("spot-check")
	cb.SetFocusable(false)
	cb.SetVAlign(gtk.AlignCenter)
	c.boxes[cb] = li
	c.b.d.hook(cb, cb.ConnectToggled(func() {
		if text, ok := rowText(li); ok && !c.syncing {
			c.set(int(li.Position()), text, cb.Active())
			c.tell()
		}
	}))
	return cb
}

func rowText(li *gtk.ListItem) (string, bool) {
	item := li.Item()
	if item == nil {
		return "", false
	}
	so, ok := item.Cast().(*gtk.StringObject)
	if !ok {
		return "", false
	}
	return so.String(), true
}

// show sets a box to what its row is.
func (c *checks) show(cb *gtk.CheckButton, li *gtk.ListItem) {
	if text, ok := rowText(li); ok {
		c.syncing = true
		cb.SetActive(c.has(int(li.Position()), text))
		c.syncing = false
	}
}

// toggle ticks or unticks the row at pos.
func (c *checks) toggle(pos int, text string) {
	c.set(pos, text, !c.has(pos, text))
	for cb, li := range c.boxes {
		c.show(cb, li)
	}
	c.tell()
}

// prune unticks the rows a new reading of the list no longer has.
func (c *checks) prune(present map[string]bool) {
	for _, t := range c.picked() {
		if !present[c.name(t)] {
			c.set(-1, t, false)
		}
	}
	for cb, li := range c.boxes {
		c.show(cb, li)
	}
	c.tell()
}

// tell says what is ticked, also what a search has moved out of sight.
func (c *checks) tell() {
	picked := c.picked()
	text := ""
	if len(picked) > 0 {
		names := make([]string, len(picked))
		for i, p := range picked {
			names[i] = c.name(p)
		}
		text = fmt.Sprintf("%d ticked: %s", len(picked), strings.Join(names, ", "))
	}
	c.summary.SetText(text)
}

// key is what Tab and Space do: tick the selected row.
func (c *checks) key(selection *gtk.SingleSelection) func() bool {
	return func() bool {
		obj := selection.SelectedItem()
		if obj == nil {
			return false
		}
		so, ok := obj.Cast().(*gtk.StringObject)
		if !ok {
			return false
		}
		c.toggle(int(selection.Selected()), so.String())
		return true
	}
}
