package ui

import (
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// copiedFor is how long, in ms, an info row says that its value was copied.
const copiedFor = 1200

// info shows a value beside its label, without changing it: a kernel, an
// address, whether a battery charges. It is read as a meter is. With copy the
// row can be picked, which puts the value on the clipboard.
func (b *builder) info(item config.Item, row *gtk.Box) {
	name := gtk.NewLabel(item.Label)
	name.AddCSSClass("spot-info-label")
	name.SetXAlign(0)
	name.SetHExpand(true)
	text := gtk.NewLabel("")
	text.AddCSSClass("spot-info-value")
	text.SetXAlign(1)
	text.SetEllipsize(pango.EllipsizeEnd)
	box := gtk.NewBox(gtk.OrientationHorizontal, 12)
	box.Append(name)
	box.Append(text)

	var outer gtk.Widgetter = box
	c := &control{b: b, item: item, strict: true}
	b.shown = func() string { return c.value }
	show := func() {
		said := c.value
		if said == "" {
			said = "–"
		}
		text.SetText(said)
		gtk.BaseWidget(outer).SetTooltipText(c.value) // the row may be too narrow for it
	}
	if item.Copy {
		btn := gtk.NewButton()
		btn.AddCSSClass("spot-control")
		btn.AddCSSClass("flat")
		btn.SetChild(box)
		outer = btn
		b.copies(btn, text, c, show)
		if b.fallbackFocus == nil {
			b.fallbackFocus = btn
		}
	}
	gtk.BaseWidget(outer).AddCSSClass("spot-info-row")
	row.Append(outer)

	if item.State == "" && item.From == "" {
		c.value = item.Value
		show()
		return
	}
	c.read = func(out string) (string, bool) { return config.LastLine(out), true } // nothing is a value too
	c.show = func(string) { show() }
	c.busy = func(bool) {}
	c.unsure = func(unsure bool) {
		classOn(outer, "spot-unknown", unsure)
		if unsure {
			text.SetText("…")
			gtk.BaseWidget(outer).SetTooltipText("")
		}
	}
	c.unsure(true)
	b.keepRead(c)
}

// copies makes btn put c's value on the clipboard, and text say so for a
// moment. A value that is empty or not known is not copied.
func (b *builder) copies(btn *gtk.Button, text *gtk.Label, c *control, show func()) {
	var back coreglib.SourceHandle
	over := func() {
		if back != 0 {
			coreglib.SourceRemove(back)
			back = 0
		}
	}
	b.d.hooks = append(b.d.hooks, over)
	copying := false
	b.d.hook(btn, btn.ConnectClicked(func() {
		if copying || b.d.done || c.value == "" {
			return
		}
		copying = true
		value, env, dir := c.value, b.env, b.dir
		go func() {
			err := copyText(value, env, dir)
			coreglib.IdleAdd(func() {
				copying = false
				if b.d.done {
					return
				}
				if err != nil {
					c.say("copy: "+err.Error(), 1)
					return
				}
				c.say("", 0)
				over()
				btn.AddCSSClass("spot-copied")
				text.SetText("copied")
				back = coreglib.TimeoutAdd(copiedFor, func() bool {
					back = 0
					btn.RemoveCSSClass("spot-copied")
					if !btn.HasCSSClass("spot-unknown") {
						show()
					}
					return false
				})
			})
		}()
	}))
}
