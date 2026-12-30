package ui

// The actions of a thing on screen: a small menu at it, opened by a right click,
// the Menu key or Shift+F10. The keyboard stays with the dialog, which hands the
// keys on while the menu is open.

import (
	"fmt"
	"strings"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/launcher"
)

// target is the thing acted on.
type target struct {
	item         string // the id of the list or tiles it is in
	label, value string
	set          []config.Action
	outside      bool // the value is from a command, a mod or stdin
	allowDash    bool
	at           gtk.Widgetter // what the menu points at

	remove func() // apps: take it out of the launcher

	question string // set when the menu asks before doing yes
	yes      func()
}

type actionMenu struct {
	d       *dialog
	root    *gtk.Box
	current func(focus gtk.Widgetter) (target, bool) // what the keyboard is on
	run     func(config.Action, target)

	pop   *gtk.Popover // nil while closed
	rows  []*gtk.Button
	shown target
	at    int
}

// newActionMenu serves one dialog. Without any [actions] it does nothing.
func newActionMenu(d *dialog, root *gtk.Box, run func(config.Action, target)) *actionMenu {
	a := &actionMenu{d: d, root: root, run: run}
	// A click anywhere else in the dialog closes the menu.
	away := gtk.NewGestureClick()
	away.SetButton(0)
	away.SetPropagationPhase(gtk.PhaseCapture)
	d.hook(away, away.ConnectPressed(func(int, float64, float64) { a.close() }))
	root.AddController(away)
	d.hooks = append(d.hooks, a.close)
	return a
}

// right makes a right click on w open the actions of what of says is there.
func (a *actionMenu) right(w gtk.Widgetter, of func() (target, bool)) {
	click := gtk.NewGestureClick()
	click.SetButton(gdk.BUTTON_SECONDARY)
	click.SetPropagationPhase(gtk.PhaseCapture)
	a.d.hook(click, click.ConnectPressed(func(_ int, x, y float64) {
		t, ok := of()
		if !ok {
			return
		}
		click.SetState(gtk.EventSequenceClaimed)
		if rx, ry, ok := gtk.BaseWidget(w).TranslateCoordinates(a.root, x, y); ok {
			a.open(t, int(rx), int(ry))
		}
	}))
	gtk.BaseWidget(w).AddController(click)
}

// open shows the actions of t, pointing at x, y of the dialog.
func (a *actionMenu) open(t target, x, y int) {
	a.close()
	// A popover of a widget that is not on screen would crash GTK.
	if a.d.done || a.d.busy || len(t.set) == 0 || !a.root.Mapped() {
		return
	}
	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.AddCSSClass("spot-actions")
	a.rows = nil
	if t.question != "" {
		q := gtk.NewLabel(t.question)
		q.AddCSSClass("spot-action-question")
		q.SetXAlign(0)
		q.SetWrap(true)
		q.SetMaxWidthChars(36)
		box.Append(q)
	}
	for i, act := range t.set {
		line := gtk.NewBox(gtk.OrientationHorizontal, 24)
		name := gtk.NewLabel(act.Label)
		name.SetXAlign(0)
		name.SetHExpand(true)
		line.Append(name)
		if act.Key != "" {
			key := gtk.NewLabel(act.Key)
			key.AddCSSClass("spot-action-key")
			line.Append(key)
		}
		btn := gtk.NewButton()
		btn.SetChild(line)
		btn.AddCSSClass("spot-action")
		btn.AddCSSClass("flat")
		btn.SetFocusable(false)
		a.d.hook(btn, btn.ConnectClicked(func() { a.pick(i) }))
		box.Append(btn)
		a.rows = append(a.rows, btn)
	}
	pop := gtk.NewPopover()
	pop.AddCSSClass("spot-actions-popup")
	pop.SetAutohide(false) // it would take the keyboard from the dialog
	pop.SetCanFocus(false)
	pop.SetChild(box)
	pop.SetParent(a.root)
	at := gdk.NewRectangle(x, y, 1, 1)
	pop.SetPointingTo(&at)
	a.pop, a.shown = pop, t
	a.choose(0)
	pop.Popup()
}

// openAt shows the actions of t below the widget it is about.
func (a *actionMenu) openAt(t target) {
	var w gtk.Widgetter = a.root
	if t.at != nil {
		w = t.at
	}
	x, y := 0, 0
	if r, ok := gtk.BaseWidget(w).ComputeBounds(a.root); ok {
		x, y = int(r.X()+r.Width()/2), int(r.Y()+r.Height())
	}
	a.open(t, x, y)
}

func (a *actionMenu) close() {
	if a.pop == nil {
		return
	}
	pop := a.pop
	a.pop, a.rows = nil, nil
	pop.Popdown()
	pop.Unparent()
}

func (a *actionMenu) choose(i int) {
	if len(a.rows) == 0 {
		return
	}
	a.at = (i + len(a.rows)) % len(a.rows)
	for n, r := range a.rows {
		classOn(r, "spot-cursor", n == a.at)
	}
}

func (a *actionMenu) pick(i int) {
	if i < 0 || i >= len(a.shown.set) {
		return
	}
	act, t := a.shown.set[i], a.shown
	a.close()
	if t.question != "" {
		if i == 1 {
			t.yes()
		}
		return
	}
	a.do(act, t)
}

// do runs an action, asking first when it says so.
func (a *actionMenu) do(act config.Action, t target) {
	if act.Remove {
		t.remove()
		return
	}
	if act.Confirm != "" {
		a.ask(act.Confirm, t.at, func() { a.run(act, t) })
		return
	}
	a.run(act, t)
}

// ask asks before yes is done. "Cancel" is what is chosen to begin with, so
// that Enter twice does nothing; where it cannot be asked, nothing is done.
func (a *actionMenu) ask(question string, at gtk.Widgetter, yes func()) {
	a.openAt(target{set: []config.Action{{Label: "Cancel"}, {Label: "Yes"}}, question: question, yes: yes, at: at})
}

// pressed reports whether the key is the one of the shortcut.
func pressed(shortcut string, keyval uint, state gdk.ModifierType) bool {
	k, err := config.ParseShortcut(shortcut)
	if err != nil {
		return false
	}
	var want gdk.ModifierType
	if k.Ctrl {
		want |= gdk.ControlMask
	}
	if k.Alt {
		want |= gdk.AltMask
	}
	if k.Shift {
		want |= gdk.ShiftMask
	}
	if keyval == gdk.KEY_KP_Enter {
		keyval = gdk.KEY_Return
	}
	return state&(gdk.ControlMask|gdk.AltMask|gdk.ShiftMask) == want && gdk.KeyvalToLower(keyval) == gdk.KeyvalToLower(gdk.KeyvalFromName(k.Name))
}

// editing reports whether the keyboard is inside a text, with something selected
// or after the cursor for ctrl+Delete to delete: the key is the text's then.
func editing(focus gtk.Widgetter) bool {
	t, ok := focus.(*gtk.Text)
	if !ok {
		return false
	}
	_, _, selected := t.SelectionBounds()
	return selected || t.Position() < len([]rune(t.Text()))
}

// key gets every key press first, and reports whether it was used.
func (a *actionMenu) key(keyval uint, state gdk.ModifierType, focus gtk.Widgetter) bool {
	opens := keyval == gdk.KEY_Menu || keyval == gdk.KEY_F10 && state&gdk.ShiftMask != 0
	if a.pop != nil {
		for i, act := range a.shown.set {
			if act.Key != "" && pressed(act.Key, keyval, state) {
				a.pick(i)
				return true
			}
		}
		switch {
		case keyval == gdk.KEY_Escape || opens:
			a.close()
		case keyval == gdk.KEY_Up || keyval == gdk.KEY_KP_Up:
			a.choose(a.at - 1)
		case keyval == gdk.KEY_Down || keyval == gdk.KEY_KP_Down || keyval == gdk.KEY_Tab:
			a.choose(a.at + 1)
		case keyval == gdk.KEY_Return || keyval == gdk.KEY_KP_Enter:
			a.pick(a.at)
		}
		return true // nothing reaches what is under the menu
	}
	if a.current == nil {
		return false
	}
	t, ok := a.current(focus)
	if !ok {
		return false
	}
	if opens {
		a.openAt(t)
		return true
	}
	for _, act := range t.set {
		if act.Key != "" && pressed(act.Key, keyval, state) && !(act.Remove && editing(focus)) {
			a.do(act, t)
			return true
		}
	}
	return false
}

// actionRunner runs an action. The command is what the config says; the thing
// acted on is only ever in its environment.
type actionRunner struct {
	d     *dialog
	cfg   *config.Config
	env   []string
	dir   string
	say   func(string) // why something did not work; "" clears
	end   func()       // close the dialog
	after func()       // an action that stays has run
}

func (r *actionRunner) run(act config.Action, t target) {
	if r.d.done {
		return
	}
	if t.outside && !t.allowDash && strings.HasPrefix(t.value, "-") {
		r.say(fmt.Sprintf("%q starts with a dash and would be read as an option (allow_leading_dash = true if that is meant)", t.value))
		return
	}
	row := menuRow{entry: config.Entry{Exec: act.Exec, Terminal: act.Terminal, Hold: act.Hold, Open: act.Open}}
	cmd, env := menuCommand(r.cfg, "", row, r.env, []string{"SPOT_VALUE=" + t.value, "SPOT_LABEL=" + t.label})
	if !act.Stay {
		start, err := launcher.Detached(r.cfg.Check, cmd, env, r.dir, inside(row.entry)...)
		if err != nil {
			if r.say != nil {
				r.say(err.Error())
			}
			return
		}
		r.end() // first: what runs may want the keyboard or the screen
		start()
		return
	}
	go func() {
		_, stderr, status := runBounded(r.cfg.Check, cmd, env, r.dir, 10*time.Second, inside(row.entry)...)
		coreglib.IdleAdd(func() {
			if r.d.done {
				return
			}
			why := ""
			if status != 0 {
				if why = strings.TrimSpace(stderr); why == "" {
					why = "command failed"
				}
			}
			r.say(why)
			if r.after != nil {
				r.after()
			}
		})
	}()
}
