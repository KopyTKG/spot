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

// guarded is set in a process whose dialogs are spot's own: the password
// popup of a root command (#37). They take the look below, and over it only what
// root's own stylesheet says (rootCSS), which no config, gtk.css or theme can
// change: else a stylesheet of the user's, which a mod
// may have written, could hide what runs as root or show something else.
var guarded bool

// rootCSS is root's stylesheet for guarded dialogs, "" for none.
var rootCSS string

// Guard gives every dialog of this process spot's own look (guardedCSS), with
// css over it: a stylesheet only root can write (askpass.Style). Called before
// any is shown.
func Guard(css string) { guarded, rootCSS = true, css }

// guardedCSS is the look of a guarded dialog: window.spot-guarded holds it,
// and its root box .spot-root.
const guardedCSS = `
window.spot-guarded { all: initial; background-color: transparent; }
.spot-guarded * { all: unset; }
.spot-guarded .spot-root { color: #e8e8e8; background-color: #1c1c1c; border: 1px solid #6a6a6a; border-radius: 10px; padding: 18px; font-family: sans-serif; font-size: 10pt; font-weight: normal; font-style: normal; }
.spot-guarded .spot-title { font-weight: bold; font-size: 12pt; padding-bottom: 6px; }
.spot-guarded .spot-label { padding-bottom: 6px; }
.spot-guarded .spot-footer { color: #a0a0a0; font-size: 9pt; padding-top: 8px; }
.spot-guarded .spot-error, .spot-guarded .spot-invalid { color: #ffb0b0; }
.spot-guarded passwordentry { background-color: #2a2a2a; border: 1px solid #808080; border-radius: 4px; padding: 6px 8px; min-height: 20px; }
.spot-guarded passwordentry:focus-within { border-color: #8fb4ff; }
.spot-guarded passwordentry image { -gtk-icon-size: 16px; padding-left: 6px; }
.spot-guarded selection { color: #ffffff; background-color: #3b5b8f; }
`

// guardBuiltIn puts the stylesheet of spot's own windows on the display, once.
// It is one stylesheet: rules of two at one priority would be weighed by the
// order they were added in, not by what they select. The text view's comes
// last, so that inside a window it starts anew.
func guardBuiltIn() {
	builtInStyle.Do(func() {
		p := gtk.NewCSSProvider()
		p.LoadFromString(editingCSS + managerCSS + guardedCSS + textViewCSS)
		gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), p, uint(builtInPriority))
		if rootCSS != "" {
			// One above: a plain rule of root's wins over the look above,
			// however that one selects.
			r := gtk.NewCSSProvider()
			r.LoadFromString(rootCSS)
			gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), r, uint(builtInPriority)+1)
		}
	})
}
