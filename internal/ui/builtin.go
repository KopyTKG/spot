package ui

// spot's own windows, the manager and its text view, take no style from a
// config's or the user's CSS (F14). GTK applies every stylesheet on the display
// to every widget, whatever its class; so they have a stylesheet of their own,
// above all of those (builtInPriority), that first sets every property of the
// window and of everything inside it back to GTK's initial value (all: initial
// on the top, all: unset below) and then sets what is needed. A rule of lower
// priority can then decide nothing there, however it is written.
//
// What it cannot keep out: the font a fontconfig file of the user maps
// "monospace" or "sans-serif" to, and a program running as the user, which can
// draw a window of its own that looks like this one.

import (
	"sync"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// builtInPriority is above every stylesheet GTK or spot loads: the theme's, a
// config's (APPLICATION) and the user's gtk.css (USER).
const builtInPriority = gtk.STYLE_PROVIDER_PRIORITY_USER + 100

var builtInStyle sync.Once

// editingCSS is the look of a dialog's editing mode line (#58): while it is on,
// a setup's stylesheet loads unchecked, so none may hide the line that says so.
const editingCSS = `
label.spot-editing { all: initial; color: #1c1c1c; background-color: #ffcf5c; font-family: sans-serif; font-size: 10pt; font-weight: bold; padding: 4px 8px; opacity: 1; }
`

// guardBuiltIn puts the stylesheet of spot's own windows on the display, once.
// It is one stylesheet: rules of two at one priority would be weighed by the
// order they were added in, not by what they select. The text view's comes
// last, so that inside a window it starts anew.
func guardBuiltIn() {
	builtInStyle.Do(func() {
		p := gtk.NewCSSProvider()
		p.LoadFromString(editingCSS + managerCSS + textViewCSS)
		gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), p, uint(builtInPriority))
	})
}
