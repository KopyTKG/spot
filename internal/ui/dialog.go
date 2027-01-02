// Package ui draws dialogs with GTK: the layer-shell window and one widget tree
// per dialog.
package ui

import (
	"bytes"
	"context"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/launcher"
	"github.com/KopyTKG/spot/internal/protocol"
)

// result is how a dialog ended.
type result struct {
	submitted bool
	code      int // non-zero: end with this status (on_error = "exit")
	then      follow
}

// follow is what a dialog knows of what comes after it, when it knows.
type follow int

const (
	asAsked     follow = iota // as the caller said (--chain, --last)
	thenNothing               // let go of the screen at once
	thenDialog                // another dialog is coming: keep the window for it
)

// dialog is one config rendered as a widget tree. It does not own a window:
// the shell puts d.root into the one layer-shell window and routes keys to
// d.onKey, so dialogs can be swapped without the surface ever going away.
type dialog struct {
	root       *gtk.Box
	firstFocus gtk.Widgetter
	saved      gtk.Widgetter // focus to restore when a covering dialog closes

	out, errOut bytes.Buffer // what `spot` prints to stdout / stderr when this ends

	moves *drops                                                              // what is being moved onto a tile
	onKey func(keyval uint, state gdk.ModifierType, focus gtk.Widgetter) bool // window key press, capture phase
	// forward gives the key press onKey is handling to another widget, as it
	// came (a dead key, an input method's): nil outside a press, and in tests.
	forward func(gtk.Widgetter) bool
	// open shows another config in this window; failed is told why it did not
	// happen. nil outside a shell.
	open    func(name string, failed func(error))
	path    string // the config file, "" when there is none
	resumed func() // back on screen after one it opened: states may have changed
	seen    bool   // it has been in the window: coming back, it moves the other way
	widget  string // the layer namespace of a widget, "" for a dialog
	// over reports whether a point of root is on the dialog; nil: all of root is.
	over    func(x, y float64) bool
	browser *browser // nil unless the dialog is one (#107)
	// depart lets a picture of a part of it move out (#93): set by the shell.
	depart  func(paint *gtk.WidgetPaintable, w gtk.Widgetter, way string)
	running func()       // a command or mod call of its submit starts: set by the shell
	idle    func()       // a command or mod call it ran is over and it stays: set by the shell
	cancel  func()       // Esc, click outside, client gone
	finish  func(result) // set by the shell

	done bool
	busy bool // submit.exec, a mod call or a built-in action is running
	// stopRun stops the submit.exec that runs (Esc): nil when none does.
	stopRun func()
	// acting: what runs is a built-in action, which Esc may give up (a mod
	// call goes on whatever the menu does, so Esc waits for it).
	acting bool

	// actions is what the dialog's built-in actions run in, cancelled by
	// stopActions when it ends; see actionContext.
	actions     context.Context
	stopActions context.CancelFunc

	hooks []func() // undo every callback registered on the widgets; see release
}

// hook records a signal connection so release can undo it.
//
// Every callback must go through here. The bindings keep a callback alive as long
// as the object it is connected to, and one that refers back to that object, or to
// a parent of it, then keeps the whole widget tree alive for ever: in the daemon
// each closed dialog stayed in memory.
func (d *dialog) hook(obj coreglib.Objector, h coreglib.SignalHandle) {
	o := coreglib.BaseObject(obj)
	d.hooks = append(d.hooks, func() { o.HandlerDisconnect(h) })
}

// release lets a finished dialog's widgets be freed. Call it once they are no
// longer on screen: a list without its callbacks cannot draw its rows.
func (d *dialog) release() {
	for _, undo := range d.hooks {
		undo()
	}
	d.hooks, d.onKey, d.cancel = nil, nil, nil
	d.firstFocus, d.saved = nil, nil
	d.depart = nil
}

// focusFirst puts the keyboard on the first input.
func (d *dialog) focusFirst() {
	if g, ok := d.firstFocus.(interface{ GrabFocus() bool }); ok {
		g.GrabFocus()
	}
}

// newDialog builds the widgets for cfg. env and dir are what submit.exec and
// submit.spawn commands run with: the caller's, not the daemon's.
const nothingApplies = "Nothing here applies to this machine."

func newDialog(cfg *config.Config, env []string, dir string, back *config.BackSpec, mods config.ModSource) *dialog {
	if it := cfg.Browsing(); it != nil {
		return newBrowser(cfg, *it, env, dir, back)
	}
	d := &dialog{}
	var goBack func() // late-bound: needs `end`, defined below

	root := gtk.NewBox(gtk.OrientationVertical, 12)
	root.AddCSSClass("spot-root")
	if cfg.Width > 0 || cfg.Height > 0 {
		w, h := cfg.Width, cfg.Height
		if w == 0 {
			w = -1
		}
		if h == 0 {
			h = -1
		}
		root.SetSizeRequest(w, h)
	}
	placeRoot(root, cfg)
	editingLine(root, cfg)

	if back != nil {
		// Header row: the Back button on the left, the title truly centred (a
		// CenterBox, so the button's width does not push it off-centre).
		header := gtk.NewCenterBox()
		header.AddCSSClass("spot-header")
		btn := gtk.NewButtonWithLabel(back.Label)
		btn.AddCSSClass("spot-back")
		btn.SetFocusable(false) // Enter and Tab belong to the dialog's input
		btn.SetFocusOnClick(false)
		btn.SetVAlign(gtk.AlignCenter)
		d.hook(btn, btn.ConnectClicked(func() { goBack() }))
		header.SetStartWidget(btn)
		if cfg.Title != "" {
			t := gtk.NewLabel(cfg.Title)
			t.AddCSSClass("spot-title")
			t.SetXAlign(0.5)
			header.SetCenterWidget(t)
		}
		root.Append(header)
	} else if cfg.Title != "" {
		t := gtk.NewLabel(cfg.Title)
		t.AddCSSClass("spot-title")
		t.SetXAlign(0.5)
		root.Append(t)
	}

	head := root.LastChild() // the title, if any

	// Shown when an exec command fails and on_error = "show", or a control's does.
	execErr := gtk.NewLabel("")
	execErr.AddCSSClass("spot-error")
	execErr.SetXAlign(0)
	wrapAnywhere(execErr)
	execErr.SetVisible(false)

	b := &builder{
		errLabel: execErr,
		d:        d, cfg: cfg, env: env, dir: dir, mods: mods,
		envOf:       launcher.EnvGetter(env),
		values:      map[string]func() string{},
		multiValues: map[string]func() []string{},
		nav:         &tileNav{},
	}
	b.nav.hidden, b.nav.came = b.hidden, b.tileSeen
	runner := &actionRunner{d: d, cfg: cfg, env: env, dir: dir,
		say: func(why string) {
			if why == "" {
				b.report("", 0)
			} else {
				b.report(why, 1)
			}
		},
		// As Esc does: running an action submits nothing.
		end:   func() { b.end(result{}) },
		after: b.refreshAll,
	}
	b.acts = newActionMenu(d, root, runner.run)
	b.acts.current = b.current
	b.drops = &drops{b: b}
	d.moves = b.drops

	for _, item := range cfg.TopItems() {
		if row := b.item(item); row != nil {
			root.Append(row)
		}
	}
	if len(cfg.Items) == 0 && len(cfg.Hidden) > 0 {
		root.Append(note(nothingApplies))
	}
	// An item show_if left out has an empty value, as one not filled in.
	for _, id := range cfg.Hidden {
		b.values[id] = func() string { return "" }
	}

	if cfg.Footer != "" {
		f := gtk.NewLabel(cfg.Footer)
		f.AddCSSClass("spot-footer")
		f.SetXAlign(0)
		root.Append(f)
	}

	placeError(root, execErr, head, cfg)
	d.root = root
	d.firstFocus = b.firstFocus
	if d.firstFocus == nil {
		d.firstFocus = b.fallbackFocus
	}
	d.hook(root, root.ConnectMap(func() {
		if d.saved == nil {
			d.focusFirst()
		}
	}))

	end := func(r result) {
		if d.done || cfg.Widget() { // a widget stays until it is turned off
			return
		}
		d.done = true
		d.endActions()
		d.finish(r)
	}
	d.cancel = func() { end(result{}) }
	if back != nil {
		goBack = func() {
			if d.done || d.busy {
				return
			}
			if back.Cmd != "" {
				// The command must not see SPOT_BACK itself, or the dialog it
				// opens would offer a Back to where it is.
				if err := spawn(cfg.Check, back.Cmd, withoutEnv(env, "SPOT_BACK"), dir); err != nil {
					b.report(err.Error(), 1)
					return
				}
			}
			end(result{code: protocol.ExitBack})
		}
	}

	b.end = end
	b.submit = b.submitter(root, execErr, end)
	b.drops.follow(root)
	d.onKey = b.keys(back, goBack, end)
	d.resumed = b.refreshAll
	// Once all, a hidden tab's too: what it holds has its value for the submit.
	for _, f := range b.refreshers {
		f()
	}
	return d
}
