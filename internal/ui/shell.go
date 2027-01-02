package ui

import (
	"errors"
	"fmt"
	"time"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/scheduler"
)

// Shell is the one window every dialog is shown in: a layer surface, or a normal
// window for a dialog that asks for one (AsWindow). It is created
// once and reused: swapping dialogs replaces the window's child, so the
// compositor never sees a surface appear, vanish and appear again.
//
// All methods run on the GTK main thread.
type Shell struct {
	animation *config.Animation     // daemon.toml
	entering  *gtk.CSSProvider      // the classes of what comes in
	leaving   *gtk.CSSProvider      // and of what goes out
	moves     config.Moves          // of the dialog shown
	stage     *gtk.Overlay          // holds an animated dialog, and what leaves over it
	holder    *gtk.Overlay          // in the stage, holds the dialog alone
	paint     *gtk.WidgetPaintable  // draws the holder, for a dialog to leave with
	morphs    *gtk.CSSProvider      // of a card resizing into the next
	next      config.Moves          // of the dialog taking the place of the one shown
	going     coreglib.SourceHandle // what waits for a dialog to have left
	gone      time.Time             // when the one leaving has
	app       *gtk.Application
	win       *gtk.ApplicationWindow
	fade      *fader
	Sched     *scheduler.Scheduler
	mapped    bool
	layer     string   // of dialogs that name none (daemon.toml)
	window    bool     // a normal window, not an overlay: without layer shell (AsWindow)
	widget    *Widget  // a desktop widget, not a dialog (AsWidget)
	spaces    *spaces  // the workspaces shown, for a widget limited to some
	follow    follower // keyboard_release: whose keyboard it is (release.go)
	raised    bool     // a dialog of its own process: always overlay, above the daemon's
	// held: a password prompt is up, so the window is off the screen and away
	// from the keyboard until it is gone (see prompt.go).
	held       bool
	userHidden bool    // the widget is hidden by the user (#100)
	said       string  // what was last said of the widget
	keyboard   string  // the keyboard mode of the dialog shown
	prompt     *Prompt // the lock of the password prompt this process shows; nil without one

	style *gtk.CSSProvider // the current dialog's stylesheet
	shown *dialog          // whose widgets are in the window
}

func NewShell(app *gtk.Application, oneshot bool, dc *config.DaemonConfig) *Shell {
	s := &Shell{app: app, layer: dc.Layer}
	s.follow.byDefault = dc.Release
	s.animation = dc.Animation
	s.Sched = &scheduler.Scheduler{
		P: s, T: glibTimers{}, Oneshot: oneshot,
		OnIdle: func() {
			if s.leave(enterBack) || time.Until(s.gone) > 0 {
				s.after(app.Quit) // in place of what else waits for it
				return
			}
			app.Quit()
		},
		Grace: dc.GraceMillis(), Chain: dc.ChainMillis(),
	}
	return s
}

// Init creates the window. It is not shown until the first dialog arrives.
func (s *Shell) Init() {
	if s.win != nil { // activate can fire again; the window is made once
		return
	}
	// Default look of the keyboard cursor; any theme CSS overrides it.
	cursor := gtk.NewCSSProvider()
	cursor.LoadFromString(".spot-picked { background: alpha(currentColor, 0.18); }\n.spot-tile.spot-on { box-shadow: inset 0 -4px currentColor; }\n.spot-tile.spot-unknown { opacity: 0.5; }\n.spot-detail .spot-app-name { font-weight: bold; }\n.spot-preview-text { font-family: monospace; font-size: smaller; padding: 6px 8px; }\n.spot-image-note { opacity: 0.7; }\n.spot-info-label { opacity: 0.7; }\n.spot-info-row.spot-unknown .spot-info-value { opacity: 0.5; }\n.spot-detail .spot-app-comment { opacity: 0.65; font-size: smaller; }\n.spot-tile:hover { background: alpha(currentColor, 0.08); }\n.spot-busy { opacity: 0.6; }\n.spot-control:focus-visible, .spot-scale:focus-visible, .spot-toggle:focus-visible { outline: 2px solid alpha(currentColor, 0.8); outline-offset: 2px; }\n.spot-cursor { outline: 2px solid alpha(currentColor, 0.8); outline-offset: -2px; border-radius: 12px; }")
	gtk.StyleContextAddProviderForDisplay(
		gdk.DisplayGetDefault(), cursor, uint(gtk.STYLE_PROVIDER_PRIORITY_FALLBACK))
	// The chosen action and a meter or graph past its limit must show over the GTK theme,
	// which styles buttons and bars; a
	// config's CSS is still above this.
	actions := gtk.NewCSSProvider()
	actions.LoadFromString(".spot-action.spot-cursor { background: alpha(currentColor, 0.15); }\n.spot-action-key { opacity: 0.6; font-size: smaller; }\n.spot-action-question { padding: 6px 10px; }\n.spot-meter-warn > .spot-meter > trough > progress { background: #e5a50a; }\n.spot-meter-crit > .spot-meter > trough > progress { background: #e01b24; }\n.spot-takes > .spot-tile { outline: 1px dashed alpha(currentColor, 0.4); outline-offset: -3px; }\n.spot-takes > .spot-tile.spot-drop, .spot-takes > .spot-tile.spot-cursor { outline: 2px solid currentColor; }\n.spot-graph-fill { opacity: 0.2; }\n.spot-graph-warn .spot-graph-line, .spot-graph-warn .spot-graph-fill { color: #e5a50a; }\n.spot-graph-crit .spot-graph-line, .spot-graph-crit .spot-graph-fill { color: #e01b24; }\n.spot-heading { opacity: 0.6; font-size: smaller; font-weight: bold; padding-top: 6px; }\n.spot-menu-value { opacity: 0.6; margin-left: 12px; }")
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), actions, uint(gtk.STYLE_PROVIDER_PRIORITY_SETTINGS))

	// The password popup's look is root's alone, and no theme's.
	if !guarded {
		followTheme()
	}

	win := gtk.NewApplicationWindow(s.app)
	s.win = win
	win.AddCSSClass("spot-window")
	if guarded {
		guardBuiltIn()
		win.AddCSSClass("spot-guarded")
	}
	if s.window {
		win.AddCSSClass("spot-windowed")
		win.SetDecorated(false) // the dialog has its title; it is dragged by any free spot
	} else if s.widget != nil {
		win.AddCSSClass("spot-widget")
		s.desktop()
		s.followMonitors()
	} else {
		s.overlay()
	}

	s.fade = newFader(&win.Window)

	keys := gtk.NewEventControllerKey()
	// Capture phase so we see Esc/Enter before SearchEntry's built-in
	// "clear-on-Esc" / "activate-on-Enter" handlers eat them.
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(keyval, _ uint, state gdk.ModifierType) bool {
		d := s.live()
		if d == nil {
			return false
		}
		s.fade.keyPressed()
		s.win.SetFocusVisible(true) // whoever uses keys must see where they are
		d.forward = func(w gtk.Widgetter) bool { return keys.Forward(w) }
		defer func() { d.forward = nil }()
		return d.onKey(keyval, state, s.win.Focus())
	})
	win.AddController(keys)

	// The compositor can close a layer surface (output unplugged). Treat it as
	// Esc rather than letting GTK destroy the window the daemon reuses.
	win.ConnectCloseRequest(func() bool {
		if s.widget != nil { // its monitor went: it waits for it
			win.SetVisible(false)
			return true
		}
		if d := s.live(); d != nil {
			d.cancel()
		}
		s.Unmap()
		return true
	})
}

// AsWindow makes the shell show its dialog in a normal window, which the
// compositor places, moves and tiles as any other. Call it before Init.
func (s *Shell) AsWindow() { s.window = true }

// overlay makes the window a layer surface that a click beside the dialog closes.
func (s *Shell) overlay() {
	win := s.win
	gtk4layershell.InitForWindow(&win.Window)
	gtk4layershell.SetLayer(&win.Window, gtk4layershell.LayerShellLayerTop)
	gtk4layershell.SetNamespace(&win.Window, "spot")
	// The layer surface covers the whole output so clicks outside the dialog
	// land on it and can dismiss it; the dialog is positioned inside.
	for _, e := range []gtk4layershell.Edge{
		gtk4layershell.LayerShellEdgeTop, gtk4layershell.LayerShellEdgeBottom,
		gtk4layershell.LayerShellEdgeLeft, gtk4layershell.LayerShellEdgeRight,
	} {
		gtk4layershell.SetAnchor(&win.Window, e, true)
	}

	// Click outside the dialog dismisses it (same as Esc).
	click := gtk.NewGestureClick()
	click.SetPropagationPhase(gtk.PhaseCapture)
	click.ConnectPressed(func(_ int, x, y float64) {
		d := s.live()
		if d == nil {
			return
		}
		if rx, ry, ok := win.TranslateCoordinates(d.root, x, y); ok && d.root.Contains(rx, ry) &&
			(d.over == nil || d.over(rx, ry)) {
			return
		}
		d.cancel()
	})
	win.AddController(click)
}

// setKeyboard is the keyboard mode of the overlay; a window has the keyboard
// when the compositor gives it.
func (s *Shell) setKeyboard(mode gtk4layershell.KeyboardMode) {
	if !s.window {
		gtk4layershell.SetKeyboardMode(&s.win.Window, mode)
	}
}

// put makes root what the window shows. A normal window may be smaller than its
// dialog, which then scrolls, and is moved by any spot that does nothing else.
func (s *Shell) put(root *gtk.Box, cfg *config.Config) {
	if !s.window {
		if s.stage != nil {
			s.holder.SetChild(nil) // root may be the one in it, coming back
		}
		// A dialog that does not move still shows under one that is leaving.
		still := cfg.Moves == (config.Moves{}) && (s.stage == nil || time.Until(s.gone) <= 0)
		if still || s.widget != nil {
			s.win.SetChild(root)
			return
		}
		if s.stage == nil {
			s.stage, s.holder = gtk.NewOverlay(), gtk.NewOverlay()
			s.stage.SetChild(s.holder)
			s.paint = gtk.NewWidgetPaintable(s.holder)
		}
		if root.Parent() != nil && s.win.Child() != nil {
			s.win.SetChild(nil) // shown without an animation before
		}
		s.holder.SetChild(root)
		s.stage.SetVisible(true)
		s.win.SetChild(s.stage)
		return
	}
	if old := root.Parent(); old != nil { // back from a dialog it opened
		if v, ok := old.(*gtk.Viewport); ok {
			v.SetChild(nil)
		}
	}
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyAutomatic, gtk.PolicyAutomatic)
	scroll.SetPropagateNaturalWidth(true)
	scroll.SetPropagateNaturalHeight(true)
	scroll.SetChild(root)
	handle := gtk.NewWindowHandle()
	handle.SetChild(scroll)
	if !s.mapped { // later it has the size the user gave it
		size := func(n int) int {
			if n <= 0 {
				return -1
			}
			return n
		}
		s.win.SetDefaultSize(size(cfg.Width), size(cfg.Height))
	}
	s.win.SetChild(handle)
}

// view is the dialog built for j, nil before it is presented.
func view(j *scheduler.Job) *dialog {
	d, _ := j.View.(*dialog)
	return d
}

// Raise puts the window above ordinary dialogs. For a dialog shown by its own
// process, which cannot be stacked inside the daemon's window. prompt is the
// lock it holds.
func (s *Shell) Raise(prompt *Prompt) {
	s.raised, s.prompt = true, prompt
	gtk4layershell.SetLayer(&s.win.Window, gtk4layershell.LayerShellLayerOverlay)
}

// layerOf is the layer a dialog is shown on: its own; else, shown on top of
// another, that one's (it must not drop under the fullscreen window the other
// is above); else the daemon's; else top. Overlay is above fullscreen windows
// (#75).
func (s *Shell) layerOf(j *scheduler.Job) gtk4layershell.Layer {
	layer := j.Layer()
	if j.Cfg.Widget() {
		return s.layerOfName(j.Cfg.WidgetLayer())
	}
	switch layer {
	case "bottom":
		return gtk4layershell.LayerShellLayerBottom
	case "background":
		return gtk4layershell.LayerShellLayerBackground
	}
	if layer == "" {
		layer = s.layer
	}
	if s.raised || layer == "overlay" {
		return gtk4layershell.LayerShellLayerOverlay
	}
	return gtk4layershell.LayerShellLayerTop
}

// live is the dialog that currently takes input, or nil.
func (s *Shell) live() *dialog {
	if cur := s.Sched.Cur; cur != nil {
		if d := view(cur); d != nil && !d.done {
			return d
		}
	}
	return nil
}

// ---- presenter ------------------------------------------------------------

func (s *Shell) Present(j *scheduler.Job) {
	j.Cfg.Window = s.window // what it is shown in, whatever was asked for
	j.Cfg.Moves = j.Cfg.Animation.Resolve(s.animation)
	var d *dialog
	if j.Cfg.IsMenu() {
		d = newMenu(j.Cfg, j.Config, j.Page, j.Env, j.Dir, j.Back, j.Mods)
	} else {
		d = newDialog(j.Cfg, j.Env, j.Dir, j.Back, j.Mods)
	}
	if s.widget != nil {
		d.widget = s.namespace()
	}
	opening := false
	d.open = func(name string, failed func(error)) {
		if opening || d.done {
			return
		}
		opening = true
		req := scheduler.ChildRequest(j, name)
		go func() { // its commands may take a moment
			child, err := scheduler.Child(req, j.Mods)
			coreglib.IdleAdd(func() {
				opening = false
				if d.done {
					return
				}
				if err == nil && !s.Sched.Nest(j, child) {
					err = errors.New("too many dialogs are already waiting")
				}
				if err != nil {
					failed(err)
				}
			})
		}()
	}
	d.finish = func(r result) {
		if r.then != asAsked {
			j.Follows(r.then == thenDialog)
		}
		s.Sched.Complete(j, s.answer(d, r))
	}
	d.running = func() {
		if s.prompt != nil {
			s.prompt.Release() // nothing is typed now, and the command may open a dialog
		}
	}
	d.idle = func() {
		if s.prompt != nil {
			s.retake()
		}
		s.Sched.Ready()
	}
	d.path = j.Config
	d.depart = s.depart
	j.View = d
	s.show(j)
	if !s.mapped {
		s.mapped = true
		if !s.held && (s.widget == nil || s.widgetShows()) {
			s.win.Present()
		}
	}
}

// hold keeps the window off the screen and away from the keyboard while a
// password prompt is up: what is typed there is the password, and this window,
// taking the keyboard last, would be given it while drawn under the prompt.
// The dialog waits, as one asked for while another is showing does.
func (s *Shell) hold() {
	s.setKeyboard(gtk4layershell.LayerShellKeyboardModeNone)
	if s.held {
		return
	}
	s.held = true
	if s.mapped {
		s.win.SetVisible(false)
	}
	afterPrompt(s.unhold)
}

// unhold shows the window again once no prompt is up, and gives the keyboard
// back to a dialog that is still open.
func (s *Shell) unhold() {
	if !s.held {
		return
	}
	if promptUp() { // another came up meanwhile
		afterPrompt(s.unhold)
		return
	}
	s.held = false
	if !s.mapped {
		return
	}
	if s.shown != nil && !s.shown.done {
		s.applyKeyboard(s.keyboard)
	}
	if s.widget == nil || s.widgetShows() {
		s.win.Present()
	}
}

// retake makes the window the password prompt again after its command failed:
// the password may be typed anew. Another prompt that came up meanwhile goes
// first; and a dialog that did has the keyboard, which only a window that
// comes up takes from it.
func (s *Shell) retake() {
	if s.prompt.tryHold() {
		if !s.win.IsActive() {
			s.win.SetVisible(false)
			s.win.Present()
		}
		return
	}
	s.win.SetVisible(false)
	go func() {
		s.prompt.wait()
		coreglib.IdleAdd(func() {
			if s.mapped {
				s.win.Present()
			}
		})
	}()
}

func (s *Shell) Suspend(j *scheduler.Job) {
	view(j).saved = s.win.Focus()
}

func (s *Shell) Resume(j *scheduler.Job) {
	s.show(j)
	if f := view(j).resumed; f != nil {
		f()
	}
	switch f := view(j).saved.(type) {
	case interface{ GrabFocusWithoutSelecting() bool }: // what is typed next is added
		coreglib.IdleAdd(func() { f.GrabFocusWithoutSelecting() })
	case interface{ GrabFocus() bool }:
		coreglib.IdleAdd(func() { f.GrabFocus() })
	}
}

// Busy reports whether j's dialog runs its submit.exec, which cancelling it now
// would stop halfway, or a mod call, which would go on unheard. A built-in
// action does not count: it is given up.
func (s *Shell) Busy(j *scheduler.Job) bool {
	d := view(j)
	return d != nil && d.busy && !d.acting
}

func (s *Shell) Retire(j *scheduler.Job) {
	d := view(j)
	if d == nil {
		return
	}
	d.done = true
	d.endActions() // --dismiss, a client gone: what its actions still wait on is given up
	if d != s.shown {
		d.release() // covered by a --sub dialog: nothing will replace it on screen
		return
	}
	// The window may keep showing it for a moment (--chain, Back); it must not
	// react, and must not keep the keyboard either, or the first keys typed into
	// whatever opens next would vanish. The next dialog asks for it again.
	d.root.SetSensitive(false)
	s.setKeyboard(gtk4layershell.LayerShellKeyboardModeNone)
}

func (s *Shell) Conceal() {
	if s.leave(enterBack) {
		return
	}
	if c := s.win.Child(); c != nil {
		gtk.BaseWidget(c).SetVisible(false)
	}
}

func (s *Shell) Unmap() {
	if !s.mapped {
		return
	}
	s.unwatchPointer()
	if s.going != 0 {
		return // already leaving
	}
	if s.leave(enterBack) || time.Until(s.gone) > 0 {
		s.after(s.unmap)
		return
	}
	s.unmap()
}

func (s *Shell) unmap() {
	s.win.SetVisible(false)
	s.win.SetChild(nil)
	if s.holder != nil {
		s.holder.SetChild(nil)
	}
	s.mapped = false
	s.replaceShown(nil)
}

// replaceShown notes whose widgets the window holds now, and releases the dialog
// they replaced if it is finished (one under a --sub dialog comes back).
func (s *Shell) replaceShown(d *dialog) {
	old := s.shown
	s.shown = d
	if old != nil && old != d && old.done {
		old.release()
	}
}

// show puts j's dialog into the window and applies the look it asks for.
func (s *Shell) show(j *scheduler.Job) {
	cfg, d := j.Cfg, view(j)
	// What is there leaves first, while it is as it was.
	s.stay()
	way := enterForward
	if d.seen {
		way = enterBack
	}
	var resize morph
	if s.shown != d {
		s.next = cfg.Moves
		resize = s.morphing(d, cfg)
		s.leaveFor(way, resize) // as it goes out, not as what comes does
	}
	if cfg.Title != "" {
		s.win.SetTitle(cfg.Title)
	} else {
		s.win.SetTitle("spot")
	}
	s.keyboard = cfg.Keyboard
	switch {
	case !s.raised && promptUp():
		s.hold()
	case !s.held:
		s.applyKeyboard(cfg.Keyboard)
	}
	// Set before it is shown; the window is the daemon's for every dialog, so
	// it is set each time.
	if layer := s.layerOf(j); !s.window && gtk4layershell.GetLayer(&s.win.Window) != layer {
		gtk4layershell.SetLayer(&s.win.Window, layer)
	}
	s.setStyle(j.Style)
	s.watchPointer(j)
	op := cfg.Opacity
	if op == nil || s.widget != nil { // a widget does not fade
		op = nil
	}
	if op == nil {
		op = &config.Opacity{}
		if s.window || s.widget != nil { // it is looked at while another has the pointer
			full := 100.0
			op.Outside = &full
		}
	}
	s.fade.reset(op, d.root)
	d.root.SetVisible(true)
	if s.widget != nil {
		s.fade.wake() // the pointer is not hidden over the desktop
	}
	s.put(d.root, cfg)
	s.load(&s.entering, enterCSS(cfg.Moves.In))
	s.moves = cfg.Moves
	if s.shown != d {
		switch {
		case resize.wanted():
			comeIn(d.root, "spot-morph")
		case cfg.Moves.In.On():
			enter(d.root, way)
		}
	}
	d.seen = true
	s.win.SetFocusVisible(true) // a dialog is usually opened from the keyboard
	s.replaceShown(d)
}

// setStyle swaps the display-wide stylesheet for the one of the dialog being
// shown. It was read when the config was opened, each time, so theme edits
// show on the next open; what is shown is what was checked (#56).
func (s *Shell) setStyle(css string) {
	display := gdk.DisplayGetDefault()
	if s.style != nil {
		gtk.StyleContextRemoveProviderForDisplay(display, s.style)
		s.style = nil
	}
	if css == "" {
		return
	}
	s.style = gtk.NewCSSProvider()
	s.style.LoadFromString(css)
	gtk.StyleContextAddProviderForDisplay(display, s.style, uint(gtk.STYLE_PROVIDER_PRIORITY_APPLICATION))
}

// answer turns how a dialog ended into what the caller of `spot` gets.
func (s *Shell) answer(d *dialog, r result) protocol.Response {
	code := protocol.ExitCancelled
	if r.submitted {
		code = protocol.ExitSubmitted
	}
	if r.code != 0 {
		code = r.code
	}
	return protocol.Response{Code: code, Stdout: d.out.String(), Stderr: d.errOut.String(), Version: protocol.Version}
}

func (s *Shell) applyKeyboard(mode string) {
	if s.widget != nil && mode == "" { // it takes the keyboard only if asked to
		mode = "none"
	}
	switch config.ParseKeyboard(mode) {
	case "none":
		s.setKeyboard(gtk4layershell.LayerShellKeyboardModeNone)
	case "on-demand":
		s.setKeyboard(gtk4layershell.LayerShellKeyboardModeOnDemand)
	default:
		s.setKeyboard(gtk4layershell.LayerShellKeyboardModeExclusive)
	}
}

// ---- opacity --------------------------------------------------------------

// fader fades the dialog between its "pointer over" and "pointer outside"
// opacities. One lives as long as the window; reset points it at the dialog
// being shown. keyPressed is called on every key press: the pointer is then
// hidden and ignored (the dialog counts as "inside") until it really moves
// again. Each dialog starts in that state.
//
// Ignored means the dialog is not a pointer target: hiding the cursor alone
// would leave GTK highlighting (:hover) whatever lies under it, and collapsible
// lists would even move their selection there.
type fader struct {
	win  *gtk.Window
	root *gtk.Box // the dialog being shown
	prov *gtk.CSSProvider

	in, out float64
	ms      int

	inside, typing bool
	lastX, lastY   float64
	haveLast       bool
}

func newFader(win *gtk.Window) *fader {
	f := &fader{win: win, in: 1, out: 0.85, ms: 150, inside: true, typing: true}
	f.prov = gtk.NewCSSProvider()
	gtk.StyleContextAddProviderForDisplay(
		gdk.DisplayGetDefault(), f.prov, uint(gtk.STYLE_PROVIDER_PRIORITY_USER))

	motion := gtk.NewEventControllerMotion()
	motion.SetPropagationPhase(gtk.PhaseCapture)
	// While the keyboard is in use the pointer is hidden and its position
	// ignored. GTK can re-send motion at the same spot (e.g. after a
	// relayout), so only a changed position counts as the pointer moving.
	//
	// A dialog starts in this state too: it was usually opened from the
	// keyboard (or from another dialog), so showing the cursor and fading to
	// "outside" because of wherever the pointer happens to rest would flash
	// the cursor and then blink the opacity on the first key press. The
	// position reported when the pointer enters is only a baseline.
	motion.ConnectEnter(func(x, y float64) {
		if f.typing {
			f.lastX, f.lastY, f.haveLast = x, y, true
		}
	})
	motion.ConnectMotion(func(x, y float64) {
		moved := !f.haveLast || x != f.lastX || y != f.lastY
		f.lastX, f.lastY, f.haveLast = x, y, true
		if f.typing {
			if !moved {
				return
			}
			f.wake()
		}
		if f.root == nil {
			return
		}
		rx, ry, ok := win.TranslateCoordinates(f.root, x, y)
		f.update(ok && f.root.Contains(rx, ry))
	})
	motion.ConnectLeave(func() {
		if !f.typing {
			f.update(false)
		}
	})
	win.AddController(motion)

	// A wheel turn or a button press is the pointer in use too, even if it has
	// not moved.
	scroll := gtk.NewEventControllerScroll(gtk.EventControllerScrollBothAxes)
	scroll.SetPropagationPhase(gtk.PhaseCapture)
	scroll.ConnectScroll(func(_, _ float64) bool {
		f.wake()
		return false
	})
	win.AddController(scroll)
	press := gtk.NewGestureClick()
	press.SetButton(0)
	press.SetPropagationPhase(gtk.PhaseCapture)
	press.ConnectPressed(func(int, float64, float64) { f.wake() })
	win.AddController(press)
	return f
}

// reset starts a dialog: its opacities, "inside", pointer hidden. The last
// pointer position is kept as the baseline, so a pointer that merely rests
// where it was does not count as movement.
func (f *fader) reset(o *config.Opacity, root *gtk.Box) {
	pct := func(p *float64, def float64) float64 {
		if p != nil {
			def = *p
		}
		return max(0, min(100, def)) / 100
	}
	f.in, f.out = pct(o.Inside, 100), pct(o.Outside, 85)
	f.ms = 150
	if o.Transition != nil {
		f.ms = *o.Transition
	}
	f.root = root
	f.inside = true
	f.sleep()
	f.set(f.in)
}

// sleep hides the pointer and stops the dialog reacting to it.
func (f *fader) sleep() {
	f.typing = true
	f.win.SetCursorFromName("none")
	if f.root != nil {
		f.root.SetCanTarget(false)
	}
}

// wake gives the pointer back.
func (f *fader) wake() {
	if !f.typing {
		return
	}
	f.typing = false
	f.win.SetCursor(nil)
	if f.root != nil {
		f.root.SetCanTarget(true)
	}
}

func (f *fader) set(a float64) {
	f.prov.LoadFromString(fmt.Sprintf(
		".spot-root { opacity: %.3f; transition: opacity %dms ease; }", a, f.ms))
}

func (f *fader) update(now bool) {
	if now == f.inside {
		return
	}
	f.inside = now
	if now {
		f.set(f.in)
	} else {
		f.set(f.out)
	}
}

func (f *fader) keyPressed() {
	if f.typing {
		return
	}
	f.sleep()
	f.update(true)
}
