// Package hyprland is spot's built-in Hyprland actions (#36, #62): the
// hyprland.read, .window, .monitor, .look and .input kinds of
// docs/framework.md, "Hyprland actions (decided)".
//
// spot talks to Hyprland's request socket itself; it runs no hyprctl. Every
// request is a fixed template of this file with holes filled by spot from
// checked values only: a number spot formatted, a word of a fixed list, or a
// name (monitor, device, window address) that a read just returned and that
// is made of plain characters, so that put between quotes it stays one Lua
// string. No string a mod or a config gave is ever sent as it was given:
// a name is first found in what Hyprland said.
//
// Hyprland 0.57 with a Lua config has no other way to change gaps, opacity,
// a workspace's layout, a monitor or a device than `eval` of hl.config,
// hl.workspace_rule, hl.monitor or hl.device (`keyword` does not work with a
// Lua config), and `dispatch` takes a Lua expression (hl.dsp.…). So spot
// sends those, from its templates; `switchxkblayout` and hyprsunset's own
// socket are used where they exist.
package hyprland

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// Kind is the permissions table of these actions.
const Kind = "hyprland"

// Layouts are the tiled layouts Hyprland 0.57 has.
var Layouts = []string{"dwindle", "master", "scrolling", "monocle"}

var states = []string{"on", "off", "toggle"}

// lock makes each action one read and one write: two toggles at once would
// both read the same state. It is a channel, so that waiting for it ends with
// the action's time.
var lock = make(chan struct{}, 1)

// budget is the most one action may take, all its requests together, and
// the wait for lock: well under a mod function's time (5 s), so that a
// Hyprland that does not answer is an error a mod can catch with pcall, not
// a mod that hangs and is stopped. A sooner deadline of the caller's stands.
const budget = 2 * time.Second

// touchpadOff is what spot turned off: Hyprland has no getter for a
// device's enabled, so a toggle knows only what spot did (since the daemon
// started; a fresh session starts with the touchpad on).
var touchpadOff = map[string]bool{}

func init() {
	for _, a := range specs() {
		action.Register(a.spec, a.do)
	}
}

type def struct {
	spec action.Spec
	do   action.Doer
}

// locked runs do under lock, all of it within budget.
func locked(do func(context.Context, action.Checked) (any, error)) action.Doer {
	return func(ctx context.Context, c action.Checked) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		select {
		case lock <- struct{}{}:
		case <-ctx.Done():
			return nil, stopped(ctx)
		}
		defer func() { <-lock }()
		v, err := do(ctx, c)
		if err != nil && ctx.Err() != nil {
			return nil, stopped(ctx)
		}
		return v, err
	}
}

func specs() []def {
	win := action.Param{Name: "window", Type: action.Name, Optional: true, About: "address (0x…) as hyprland.read said it; the active window if not given"}
	mon := action.Param{Name: "monitor", Type: action.Name, Optional: true, About: "a monitor as hyprland.read said it; the focused one if not given"}
	state := action.Param{Name: "state", Type: action.Choice, Choices: states}
	setOrToggle := [][]string{{"set", "toggle"}}
	gaps := []action.Elem{{Name: "in", Min: 0, Max: 50}, {Name: "out", Min: 0, Max: 100}}
	read := func(do, about string, f func(context.Context) (any, error)) def {
		return def{action.Spec{Do: do, Kind: Kind, Grant: "read", Read: true, About: about},
			locked(func(ctx context.Context, _ action.Checked) (any, error) { return f(ctx) })}
	}
	return []def{
		read("hyprland.read.monitors", "monitors: name, mode, modes, scale, transform, position, enabled, dpms, focused, vrr, mirror", readMonitors),
		read("hyprland.read.window", "the active window: address, class, title (private: what you are looking at), floating, pinned", readWindow),
		read("hyprland.read.clients", "every window: address, class, title (private: what you are looking at), workspace, floating, pinned, fullscreen", readClients),
		read("hyprland.read.workspaces", "workspaces: id, name, monitor, layout, which is active", readWorkspaces),
		read("hyprland.read.devices", "keyboards with their layouts, and touchpads", readDevices),
		read("hyprland.read.binds", "every key binding: keys (\"SUPER + SHIFT + Q\"), description, dispatcher (exec_cmd, focus, …; never its command), submap, and whether it repeats, works when locked, on release, or is the mouse's", readBinds),
		read("hyprland.read.look", "gaps (in, out), opacity (active, inactive) and the nightlight (hyprsunset's temperature, 0 for off; left out when it is not running)", readLook),

		{action.Spec{Do: "hyprland.window.float", Kind: Kind, Grant: "window", About: "float a window or tile it",
			Params: []action.Param{win, state}}, locked(doFloatPin("float"))},
		{action.Spec{Do: "hyprland.window.pin", Kind: Kind, Grant: "window", About: "pin a window to all workspaces, or unpin it",
			Params: []action.Param{win, state}}, locked(doFloatPin("pin"))},
		{action.Spec{Do: "hyprland.window.size", Kind: Kind, Grant: "window", About: "resize a window, in pixels, at most its monitor",
			Params: []action.Param{win,
				{Name: "width", Type: action.Int, Min: 1, Max: 16384},
				{Name: "height", Type: action.Int, Min: 1, Max: 16384}}}, locked(doSize)},
		{action.Spec{Do: "hyprland.window.move", Kind: Kind, Grant: "window", About: "move a window's top left corner, in pixels from its monitor's, within it",
			Params: []action.Param{win,
				{Name: "x", Type: action.Int, Min: 0, Max: 16384},
				{Name: "y", Type: action.Int, Min: 0, Max: 16384}}}, locked(doMove)},
		{action.Spec{Do: "hyprland.window.close", Kind: Kind, Grant: "window", About: "close a window, as its close button does",
			Params: []action.Param{win}}, locked(doClose)},
		{action.Spec{Do: "hyprland.window.focus", Kind: Kind, Grant: "window", About: "focus a window, and go to its workspace",
			Params: []action.Param{{Name: "window", Type: action.Name, About: "address (0x…) as hyprland.read said it"}}}, locked(doFocus)},
		{action.Spec{Do: "hyprland.workspace.focus", Kind: Kind, Grant: "window", About: "go to a workspace: by number, by name, or the next or previous one that has windows",
			OneOf: [][]string{{"id", "name", "step"}}, Params: []action.Param{
				{Name: "id", Type: action.Int, Min: 1, Max: 1000, Optional: true},
				{Name: "name", Type: action.Name, Optional: true, About: "a named workspace: made when it is not there"},
				{Name: "step", Type: action.Choice, Choices: []string{"next", "prev"}, Optional: true, About: "among the workspaces that have windows, around"}}}, locked(doWorkspace)},
		{action.Spec{Do: "hyprland.window.opaque", Kind: Kind, Grant: "window", About: "make a window opaque, whatever the opacity of windows, or not; a toggle reads it first",
			Params: []action.Param{win, state}}, locked(doOpaque)},

		{action.Spec{Do: "hyprland.monitor.scale", Kind: Kind, Grant: "monitor", About: "a monitor's scale, or the next of a list; what Hyprland made it, read back",
			OneOf: setOrToggle, Params: []action.Param{mon,
				{Name: "set", Type: action.Number, Min: 0.5, Max: 4, Optional: true},
				{Name: "toggle", Type: action.Number, Min: 0.5, Max: 4, Toggle: true, Optional: true}}}, locked(doScale)},
		{action.Spec{Do: "hyprland.monitor.dpms", Kind: Kind, Grant: "monitor", About: "turn a monitor's screen on or off",
			Params: []action.Param{mon, state}}, locked(doDPMS)},
		{action.Spec{Do: "hyprland.monitor.set", Kind: Kind, Grant: "monitor", About: "set a monitor up: what is not given stays as it is; read back, an error if Hyprland did not apply it",
			Params: []action.Param{mon,
				{Name: "mode", Type: action.Name, Optional: true, About: "one of the monitor's modes as read says them (2560x1600@60.00), or preferred"},
				{Name: "position", Type: action.Int, Min: -16384, Max: 16384, Len: 2, Optional: true, About: "[x, y]"},
				{Name: "scale", Type: action.Number, Min: 0.5, Max: 4, Optional: true},
				{Name: "transform", Type: action.Int, Min: 0, Max: 7, Optional: true},
				{Name: "vrr", Type: action.Int, Min: 0, Max: 2, Optional: true},
				{Name: "mirror", Type: action.Name, Optional: true, About: "another monitor, as read said it; none stops mirroring"},
				{Name: "disabled", Type: action.Bool, Optional: true, About: "true turns it off; never the last one"}}}, locked(doMonitorSet)},

		{action.Spec{Do: "hyprland.look.gaps", Kind: Kind, Grant: "look", About: "gaps [in, out] in pixels: in 0–50, out 0–100",
			OneOf: setOrToggle, Params: []action.Param{
				{Name: "set", Type: action.Int, Min: 0, Max: 100, Len: 2, Elems: gaps, Optional: true},
				{Name: "toggle", Type: action.Int, Min: 0, Max: 100, Len: 2, Elems: gaps, Toggle: true, Optional: true}}}, locked(doGaps)},
		{action.Spec{Do: "hyprland.look.opacity", Kind: Kind, Grant: "look", About: "opacity [active, inactive] of windows, 0.1–1",
			OneOf: setOrToggle, Params: []action.Param{
				{Name: "set", Type: action.Number, Min: 0.1, Max: 1, Len: 2, Optional: true},
				{Name: "toggle", Type: action.Number, Min: 0.1, Max: 1, Len: 2, Toggle: true, Optional: true}}}, locked(doOpacity)},
		{action.Spec{Do: "hyprland.look.layout", Kind: Kind, Grant: "look", About: "the tiled layout of the active workspace",
			OneOf: setOrToggle, Params: []action.Param{
				{Name: "set", Type: action.Choice, Choices: Layouts, Optional: true},
				{Name: "toggle", Type: action.Choice, Choices: Layouts, Toggle: true, Optional: true}}}, locked(doLayout)},
		{action.Spec{Do: "hyprland.look.nightlight", Kind: Kind, Grant: "look", About: "the nightlight through hyprsunset: 1000–20000 K, or 0 for off",
			OneOf: setOrToggle, Static: temperatures, Params: []action.Param{
				{Name: "set", Type: action.Int, Min: 0, Max: 20000, Optional: true},
				{Name: "toggle", Type: action.Int, Min: 0, Max: 20000, Toggle: true, Optional: true}}}, locked(doNightlight)},

		{action.Spec{Do: "hyprland.input.touchpad", Kind: Kind, Grant: "input", About: "turn a touchpad on or off",
			Params: []action.Param{
				{Name: "device", Type: action.Name, Optional: true, About: "a touchpad as read said it; the first one if not given"},
				state}}, locked(doTouchpad)},
		{action.Spec{Do: "hyprland.input.layout", Kind: Kind, Grant: "input", About: "the keyboard layout: the next, the previous, or one by its index",
			OneOf: [][]string{{"step", "index"}}, Params: []action.Param{
				{Name: "keyboard", Type: action.Name, Optional: true, About: "a keyboard as read said it; all of them if not given"},
				{Name: "step", Type: action.Choice, Choices: []string{"next", "prev"}, Optional: true},
				{Name: "index", Type: action.Int, Min: 0, Max: 31, Optional: true, About: "below the number of layouts"}}}, locked(doKeyboardLayout)},

		{action.Spec{Do: "hyprland.reload", Kind: Kind, Grant: "look", About: "reload your Hyprland config: undoes what look, monitor and input changed"},
			locked(func(ctx context.Context, _ action.Checked) (any, error) {
				err := done(request(ctx, "/reload"))
				if err == nil {
					clear(touchpadOff) // the config's input is back
				}
				return nil, err
			})},
	}
}

// ---- reads

func readMonitors(ctx context.Context) (any, error) {
	ms, err := monitors(ctx)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, m := range ms {
		mirror := currentMirror(m, ms)
		modes := []any{}
		for _, s := range m.modes() {
			modes = append(modes, s)
		}
		out = append(out, map[string]any{
			"name": m.Name, "mode": m.mode(), "modes": modes, "scale": m.Scale, "transform": m.Transform,
			"position": []any{m.X, m.Y}, "enabled": !m.Disabled, "dpms": m.DPMS, "focused": m.Focused,
			"vrr": m.VRR, "mirror": mirror,
		})
	}
	return out, nil
}

func readWindow(ctx context.Context) (any, error) {
	w, err := activeWindow(ctx)
	if err != nil || w.Address == "" {
		return nil, err
	}
	return map[string]any{"address": w.Address, "class": w.Class, "title": w.Title, "floating": w.Floating, "pinned": w.Pinned}, nil
}

func readClients(ctx context.Context) (any, error) {
	ws, err := clients(ctx)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, w := range ws {
		out = append(out, map[string]any{"address": w.Address, "class": w.Class, "title": w.Title, "workspace": w.Workspace.ID,
			"floating": w.Floating, "pinned": w.Pinned, "fullscreen": int64(w.Fullscreen)})
	}
	return out, nil
}

// bind is a key binding as hyprctl binds says it.
type bind struct {
	Locked, Mouse, Release, Repeat bool
	Modmask                        int
	Submap, Key, Description       string
	Keycode                        int
	Dispatcher                     string
}

// modNames are Hyprland's modifier bits, in the order a binding names them.
var modNames = []struct {
	bit  int
	name string
}{{64, "SUPER"}, {4, "CTRL"}, {8, "ALT"}, {1, "SHIFT"}, {2, "CAPS"}, {16, "MOD2"}, {32, "MOD3"}, {128, "MOD5"}}

// dispatcherName is the dispatcher of a binding without Lua's wrapping:
// "HL.Dispatcher(exec_cmd)" is exec_cmd.
var dispatcherName = regexp.MustCompile(`^HL\.Dispatcher\(([A-Za-z0-9_.]+)\)$`)

// plainDispatcher is one named as hyprlang configs name them: "movewindow".
var plainDispatcher = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

func readBinds(ctx context.Context) (any, error) {
	var bs []bind
	if err := read(ctx, "binds", &bs); err != nil {
		return nil, err
	}
	out := []any{}
	for _, b := range bs {
		var keys []string
		for _, m := range modNames {
			if b.Modmask&m.bit != 0 {
				keys = append(keys, m.name)
			}
		}
		key := b.Key
		if key == "" {
			key = "code:" + strconv.Itoa(b.Keycode)
		}
		keys = append(keys, key)
		// Only a dispatcher's name: anything else Hyprland may say there
		// (a function of a Lua config) is not passed on, whatever it holds.
		d := ""
		if m := dispatcherName.FindStringSubmatch(b.Dispatcher); m != nil {
			d = m[1]
		} else if plainDispatcher.MatchString(b.Dispatcher) {
			d = b.Dispatcher
		}
		out = append(out, map[string]any{"keys": shown(strings.Join(keys, " + ")), "description": shown(b.Description),
			"dispatcher": shown(d), "submap": shown(b.Submap),
			"repeat": b.Repeat, "locked": b.Locked, "release": b.Release, "mouse": b.Mouse})
	}
	return out, nil
}

func readWorkspaces(ctx context.Context) (any, error) {
	var ws []workspace
	if err := read(ctx, "workspaces", &ws); err != nil {
		return nil, err
	}
	var active workspace
	if err := read(ctx, "activeworkspace", &active); err != nil {
		return nil, err
	}
	out := []any{}
	for _, w := range ws {
		out = append(out, map[string]any{"id": w.ID, "name": w.Name, "monitor": w.Monitor, "layout": w.Layout,
			// A named workspace's id is null: 0 for all of them, told apart by name.
			"active": w.ID == active.ID && w.Name == active.Name})
	}
	return out, nil
}

func readDevices(ctx context.Context) (any, error) {
	var d devices
	if err := read(ctx, "devices", &d); err != nil {
		return nil, err
	}
	kbs := []any{}
	for _, k := range d.Keyboards {
		layouts := []any{}
		for _, l := range strings.Split(k.Layout, ",") {
			layouts = append(layouts, l)
		}
		kbs = append(kbs, map[string]any{"name": k.Name, "layouts": layouts, "index": k.Index, "keymap": k.Keymap, "main": k.Main})
	}
	tps := []any{}
	for _, n := range touchpads(d) {
		tps = append(tps, map[string]any{"name": n, "enabled": !touchpadOff[n]})
	}
	return map[string]any{"keyboards": kbs, "touchpads": tps}, nil
}

func readLook(ctx context.Context) (any, error) {
	g, err := gaps(ctx)
	if err != nil {
		return nil, err
	}
	o, err := opacity(ctx)
	if err != nil {
		return nil, err
	}
	look := map[string]any{"gaps": []any{g[0], g[1]}, "opacity": []any{o[0], o[1]}}
	switch n, err := nightlight(ctx); {
	case err == nil:
		look["nightlight"] = n
	case !errors.Is(err, errNoSunset):
		return nil, err
	}
	return look, nil
}

// ---- window

// address is the window parameter, "" for the active window.
func address(c action.Checked) string {
	a, _ := c.Values["window"].(string)
	return a
}

// want is the state asked for: on, off, or the other of now for toggle.
func want(c action.Checked, now bool) bool {
	switch c.Values["state"] {
	case "on":
		return true
	case "off":
		return false
	}
	return !now
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func enable(b bool) string {
	if b {
		return `"enable"`
	}
	return `"disable"`
}

func doFloatPin(what string) func(context.Context, action.Checked) (any, error) {
	return func(ctx context.Context, c action.Checked) (any, error) {
		w, err := target(ctx, address(c))
		if err != nil {
			return nil, err
		}
		now := w.Floating
		if what == "pin" {
			now = w.Pinned
		}
		on := want(c, now)
		if on == now { // nothing to do; Hyprland warns of pinning what cannot be
			return onOff(on), nil
		}
		return onOff(on), done(request(ctx, "/dispatch hl.dsp.window."+what+"({ window = "+str("address:"+w.Address)+", action = "+enable(on)+" })"))
	}
}

// onMonitor is the monitor a window is on.
func onMonitor(ctx context.Context, w window) (monitor, error) {
	ms, err := monitors(ctx)
	if err != nil {
		return monitor{}, err
	}
	for _, m := range ms {
		if m.ID == w.Monitor && !m.Disabled {
			return m, nil
		}
	}
	return monitor{}, fmt.Errorf("hyprland: window %s is on no monitor", w.Address)
}

func doSize(ctx context.Context, c action.Checked) (any, error) {
	w, err := target(ctx, address(c))
	if err != nil {
		return nil, err
	}
	m, err := onMonitor(ctx, w)
	if err != nil {
		return nil, err
	}
	width, height := c.Values["width"].(int64), c.Values["height"].(int64)
	if mw, mh := m.logical(); width > mw || height > mh {
		return nil, fmt.Errorf("hyprland: %dx%d is larger than monitor %s (%dx%d)", width, height, m.Name, mw, mh)
	}
	return nil, done(request(ctx, "/dispatch hl.dsp.window.resize({ window = "+str("address:"+w.Address)+", x = "+integer(width)+", y = "+integer(height)+" })"))
}

func doMove(ctx context.Context, c action.Checked) (any, error) {
	w, err := target(ctx, address(c))
	if err != nil {
		return nil, err
	}
	m, err := onMonitor(ctx, w)
	if err != nil {
		return nil, err
	}
	x, y := c.Values["x"].(int64), c.Values["y"].(int64)
	if mw, mh := m.logical(); x >= mw || y >= mh {
		return nil, fmt.Errorf("hyprland: %d,%d is outside monitor %s (%dx%d)", x, y, m.Name, mw, mh)
	}
	return nil, done(request(ctx, "/dispatch hl.dsp.window.move({ window = "+str("address:"+w.Address)+", x = "+integer(m.X+x)+", y = "+integer(m.Y+y)+" })"))
}

func doClose(ctx context.Context, c action.Checked) (any, error) {
	w, err := target(ctx, address(c))
	if err != nil {
		return nil, err
	}
	return nil, done(request(ctx, "/dispatch hl.dsp.window.close({ window = "+str("address:"+w.Address)+" })"))
}

func doFocus(ctx context.Context, c action.Checked) (any, error) {
	w, err := target(ctx, address(c))
	if err != nil {
		return nil, err
	}
	return nil, done(request(ctx, "/dispatch hl.dsp.focus({ window = "+str("address:"+w.Address)+" })"))
}

func doWorkspace(ctx context.Context, c action.Checked) (any, error) {
	var ws string
	switch {
	case c.Values["id"] != nil:
		ws = strconv.FormatInt(c.Values["id"].(int64), 10)
	case c.Values["name"] != nil:
		ws = str("name:" + c.Values["name"].(string))
	case c.Values["step"] == "prev":
		ws = `"e-1"`
	default:
		ws = `"e+1"`
	}
	return nil, done(request(ctx, "/dispatch hl.dsp.focus({ workspace = "+ws+" })"))
}

// opaque is whether a window is opaque now, as getprop says it.
func opaque(ctx context.Context, w window) (bool, error) {
	reply, err := request(ctx, "/getprop "+"address:"+w.Address+" opaque")
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(reply) {
	case "1", "true":
		return true, nil
	case "0", "false":
		return false, nil
	}
	return false, fmt.Errorf("hyprland: %s", shown(luaWhere.ReplaceAllString(strings.TrimSpace(reply), "")))
}

func doOpaque(ctx context.Context, c action.Checked) (any, error) {
	w, err := target(ctx, address(c))
	if err != nil {
		return nil, err
	}
	var now bool
	if c.Values["state"] == "toggle" {
		if now, err = opaque(ctx, w); err != nil {
			return nil, err
		}
	}
	on := want(c, now)
	value := `"0"`
	if on {
		value = `"1"`
	}
	return onOff(on), done(request(ctx, "/dispatch hl.dsp.window.set_prop({ window = "+str("address:"+w.Address)+", prop = \"opaque\", value = "+value+" })"))
}

// ---- monitor

func monitorName(c action.Checked) string {
	n, _ := c.Values["monitor"].(string)
	return n
}

// setOrToggle is the value asked for: set, or the alternative of toggle
// after the one in effect (the first when none is). Exactly one is given.
func setOrToggle(c action.Checked, same func(any) bool) (any, error) {
	set, hasSet := c.Values["set"]
	toggle, hasToggle := c.Values["toggle"]
	if hasSet == hasToggle {
		return nil, fmt.Errorf("%s: give set or toggle, one of them", c.Spec.Do)
	}
	if hasSet {
		return set, nil
	}
	alts := toggle.([]any)
	for i, a := range alts {
		if same(a) {
			return alts[(i+1)%len(alts)], nil
		}
	}
	return alts[0], nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func near(a, b float64, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

// noMirror is the mirror that stops mirroring. It is also what Hyprland
// reports in mirrorOf for a monitor that mirrors none, so a monitor that is
// called that (a headless output can be) cannot be mirrored.
const noMirror = "none"

// monitorRule is hl.monitor for a monitor, from what is now and what is
// asked; a monitor that is off is turned on. mirror is a monitor's name, ""
// for none as now, or noMirror to stop mirroring.
func monitorRule(m monitor, mode, position string, scale float64, transform int64, vrr *int64, mirror string) string {
	var b strings.Builder
	b.WriteString("/eval hl.monitor({ output = " + str(m.Name) + ", mode = " + str(mode) + ", position = " + quotedPosition(position) +
		", scale = " + num(scale) + ", transform = " + integer(transform))
	if vrr != nil {
		b.WriteString(", vrr = " + integer(*vrr))
	}
	if m.Disabled {
		b.WriteString(", disabled = false") // else Hyprland keeps it off
	}
	switch mirror {
	case "":
	case noMirror:
		b.WriteString(`, mirror = ""`) // Hyprland keeps a mirror a rule does not clear
	default:
		b.WriteString(", mirror = " + str(mirror))
	}
	b.WriteString(" })")
	return b.String()
}

// positionForm is a position as spot writes it: auto, or two whole numbers.
var positionForm = regexp.MustCompile(`^(auto|-?[0-9]{1,6}x-?[0-9]{1,6})$`)

// quotedPosition is a position as a Lua string. It is made by spot of whole
// numbers, and may start with a minus, which a name may not (#36 review).
func quotedPosition(p string) string {
	if !positionForm.MatchString(p) {
		panic("hyprland: unchecked position " + strconv.Quote(p))
	}
	return `"` + p + `"`
}

func position(m monitor) string {
	if m.Disabled {
		return "auto"
	}
	return integer(m.X) + "x" + integer(m.Y)
}

func currentMode(m monitor) string {
	if m.Disabled || m.Width <= 0 || m.Height <= 0 {
		return "preferred"
	}
	return m.mode()
}

// currentMirror is the name of the monitor m mirrors, or "". Hyprland gives
// mirrorOf as that monitor's id; a name is taken only if it is one of ms.
func currentMirror(m monitor, ms []monitor) string {
	for _, o := range ms {
		if m.MirrorOf == "" || m.MirrorOf == noMirror {
			return ""
		}
		if o.Name != m.Name && (m.MirrorOf == strconv.FormatInt(o.ID, 10) || m.MirrorOf == o.Name) && action.PlainName(o.Name) {
			return o.Name
		}
	}
	return ""
}

func doScale(ctx context.Context, c action.Checked) (any, error) {
	ms, err := monitors(ctx)
	if err != nil {
		return nil, err
	}
	m, err := pick(ms, monitorName(c))
	if err != nil {
		return nil, err
	}
	if m.Disabled {
		return nil, fmt.Errorf("hyprland: monitor %s is off", m.Name)
	}
	// Hyprland rounds a scale to one that fits whole pixels: 1.33 is 1.3333334.
	v, err := setOrToggle(c, func(a any) bool { return near(a.(float64), m.Scale, 0.01) })
	if err != nil {
		return nil, err
	}
	s := v.(float64)
	if err := done(request(ctx, monitorRule(m, currentMode(m), position(m), s, m.Transform, nil, currentMirror(m, ms)))); err != nil {
		return nil, err
	}
	now, err := applied(ctx, m.Name, func(n monitor) string {
		if near(n.Scale, s, scaleTolerance) {
			return ""
		}
		return "scale " + num(s) + " (it is " + num(n.Scale) + fits(n, s) + ")"
	})
	if err != nil {
		return nil, err
	}
	return now.Scale, nil
}

// scaleTolerance is how far Hyprland moves a scale to fit whole pixels:
// 1.33 is 1.3333334.
const scaleTolerance = 0.01

// fits says why a scale may not have been taken: the monitor's pixels do
// not divide by it.
func fits(m monitor, s float64) string {
	w, h := float64(m.Width)/s, float64(m.Height)/s
	if m.Width > 0 && m.Height > 0 && (!near(w, math.Round(w), 0.01) || !near(h, math.Round(h), 0.01)) {
		return fmt.Sprintf("; %g does not fit %dx%d", s, m.Width, m.Height)
	}
	return ""
}

// settle is how long a change of a monitor is waited on to show: Hyprland
// applies a monitor rule at its next turn, not as it answers.
var settle = 600 * time.Millisecond

// applied reads the monitor named back until differs says nothing of it, or
// settle has passed: then it is an error, that Hyprland did not apply what
// differs says.
func applied(ctx context.Context, name string, differs func(monitor) string) (monitor, error) {
	until := time.Now().Add(settle)
	for {
		ms, err := monitors(ctx)
		if err != nil {
			return monitor{}, err
		}
		var what string
		var now monitor
		found := false
		for _, m := range ms {
			if m.Name == name {
				now, found = m, true
				break
			}
		}
		if !found {
			what = "anything: the monitor is gone"
		} else if what = differs(now); what == "" {
			return now, nil
		}
		if time.Now().After(until) {
			return monitor{}, fmt.Errorf("hyprland: Hyprland did not apply %s to %s", what, name)
		}
		select {
		case <-ctx.Done():
			return monitor{}, stopped(ctx)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func doDPMS(ctx context.Context, c action.Checked) (any, error) {
	ms, err := monitors(ctx)
	if err != nil {
		return nil, err
	}
	m, err := pick(ms, monitorName(c))
	if err != nil {
		return nil, err
	}
	on := want(c, m.DPMS)
	return onOff(on), done(request(ctx, "/dispatch hl.dsp.dpms({ monitor = "+str(m.Name)+", action = "+enable(on)+" })"))
}

func doMonitorSet(ctx context.Context, c action.Checked) (any, error) {
	ms, err := monitors(ctx)
	if err != nil {
		return nil, err
	}
	m, err := pick(ms, monitorName(c))
	if err != nil {
		return nil, err
	}
	if off, _ := c.Values["disabled"].(bool); off {
		if len(c.Values) > 2 || len(c.Values) == 2 && monitorName(c) == "" {
			return nil, errors.New("hyprland.monitor.set: disabled goes alone")
		}
		on := 0
		for _, o := range ms {
			if !o.Disabled && o.Name != m.Name {
				on++
			}
		}
		if on == 0 {
			return nil, fmt.Errorf("hyprland: %s is the last monitor on", m.Name)
		}
		if err := done(request(ctx, "/eval hl.monitor({ output = "+str(m.Name)+", disabled = true })")); err != nil {
			return nil, err
		}
		_, err := applied(ctx, m.Name, func(n monitor) string {
			if n.Disabled {
				return ""
			}
			return "disabled"
		})
		return nil, err
	}
	mode := currentMode(m)
	if v, ok := c.Values["mode"].(string); ok {
		if v != "preferred" && !contains(m.modes(), v) {
			return nil, fmt.Errorf("hyprland: monitor %s has no mode %q", m.Name, v)
		}
		mode = v
	}
	pos := position(m)
	if v, ok := c.Values["position"].([]any); ok {
		pos = integer(v[0].(int64)) + "x" + integer(v[1].(int64))
	}
	scale := m.Scale
	if v, ok := c.Values["scale"].(float64); ok {
		scale = v
	}
	if scale <= 0 {
		scale = 1
	}
	transform := m.Transform
	if v, ok := c.Values["transform"].(int64); ok {
		transform = v
	}
	var vrr *int64
	if v, ok := c.Values["vrr"].(int64); ok {
		vrr = &v
	}
	mirror := currentMirror(m, ms)
	stop := false // asked to stop mirroring
	if v, ok := c.Values["mirror"].(string); ok && v == noMirror {
		stop = true
		_, named := c.Values["monitor"]
		if mirror == "" && !m.Disabled && len(c.Values) == 1+btoi(named) {
			return nil, nil // only "no mirror" asked, and it mirrors none
		}
		mirror = noMirror
	} else if ok {
		if v == m.Name {
			return nil, fmt.Errorf("hyprland: %s cannot mirror itself", m.Name)
		}
		o, err := pick(ms, v)
		if err != nil {
			return nil, err
		}
		if o.Disabled {
			return nil, fmt.Errorf("hyprland: monitor %s is off", o.Name)
		}
		mirror = o.Name
	}
	if err := done(request(ctx, monitorRule(m, mode, pos, scale, transform, vrr, mirror))); err != nil {
		return nil, err
	}
	_, err = applied(ctx, m.Name, func(n monitor) string {
		var not []string
		if v, ok := c.Values["mode"].(string); ok && v != "preferred" && n.mode() != v {
			not = append(not, "mode "+v+" (it is "+n.mode()+")")
		}
		if _, ok := c.Values["position"]; ok && (mirror == "" || stop) && position(n) != pos {
			not = append(not, "position "+pos+" (it is "+position(n)+")")
		}
		if _, ok := c.Values["scale"]; ok && !near(n.Scale, scale, scaleTolerance) {
			not = append(not, "scale "+num(scale)+" (it is "+num(n.Scale)+fits(n, scale)+")")
		}
		if _, ok := c.Values["transform"]; ok && n.Transform != transform {
			not = append(not, "transform "+integer(transform)+" (it is "+integer(n.Transform)+")")
		}
		if stop && currentMirror(n, ms) != "" {
			not = append(not, "no mirror (it mirrors "+currentMirror(n, ms)+")")
		}
		if n.Disabled {
			not = append(not, "anything: it is off")
		}
		return strings.Join(not, ", ")
	})
	return nil, err
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ---- look

func gaps(ctx context.Context) ([2]float64, error) {
	in, err := option(ctx, "general:gaps_in")
	if err != nil {
		return [2]float64{}, err
	}
	out, err := option(ctx, "general:gaps_out")
	return [2]float64{in, out}, err
}

func opacity(ctx context.Context) ([2]float64, error) {
	a, err := option(ctx, "decoration:active_opacity")
	if err != nil {
		return [2]float64{}, err
	}
	i, err := option(ctx, "decoration:inactive_opacity")
	return [2]float64{a, i}, err
}

func doGaps(ctx context.Context, c action.Checked) (any, error) {
	var now [2]float64
	if _, ok := c.Values["toggle"]; ok {
		var err error
		if now, err = gaps(ctx); err != nil {
			return nil, err
		}
	}
	v, err := setOrToggle(c, func(a any) bool {
		p := a.([]any)
		return float64(p[0].(int64)) == now[0] && float64(p[1].(int64)) == now[1]
	})
	if err != nil {
		return nil, err
	}
	p := v.([]any)
	return v, done(request(ctx, "/eval hl.config({ general = { gaps_in = "+integer(p[0].(int64))+", gaps_out = "+integer(p[1].(int64))+" } })"))
}

func doOpacity(ctx context.Context, c action.Checked) (any, error) {
	var now [2]float64
	if _, ok := c.Values["toggle"]; ok {
		var err error
		if now, err = opacity(ctx); err != nil {
			return nil, err
		}
	}
	v, err := setOrToggle(c, func(a any) bool {
		p := a.([]any)
		return near(p[0].(float64), now[0], 0.005) && near(p[1].(float64), now[1], 0.005)
	})
	if err != nil {
		return nil, err
	}
	p := v.([]any)
	return v, done(request(ctx, "/eval hl.config({ decoration = { active_opacity = "+num(p[0].(float64))+", inactive_opacity = "+num(p[1].(float64))+" } })"))
}

func doLayout(ctx context.Context, c action.Checked) (any, error) {
	var ws workspace
	if err := read(ctx, "activeworkspace", &ws); err != nil {
		return nil, err
	}
	if ws.ID < 1 {
		return nil, errors.New("hyprland: the active workspace is a named or special one; only a numbered workspace's layout is changed")
	}
	v, err := setOrToggle(c, func(a any) bool { return a.(string) == ws.Layout })
	if err != nil {
		return nil, err
	}
	l := v.(string)
	if !contains(Layouts, l) {
		return nil, fmt.Errorf("hyprland: no layout %q", l)
	}
	return l, done(request(ctx, "/eval hl.workspace_rule({ workspace = "+str(integer(ws.ID))+", layout = "+str(l)+" })"))
}

// nightlight is hyprsunset's temperature now, 0 when it is off.
func nightlight(ctx context.Context) (int64, error) {
	id, err := sunset(ctx, "identity get")
	if err != nil {
		return 0, err
	}
	if strings.Contains(strings.ToLower(id), "true") {
		return 0, nil
	}
	t, err := sunset(ctx, "temperature")
	if err != nil {
		return 0, err
	}
	for _, f := range strings.FieldsFunc(t, func(r rune) bool { return r < '0' || r > '9' }) {
		if n, err := strconv.ParseInt(f, 10, 64); err == nil {
			return n, nil
		}
	}
	return 0, fmt.Errorf("hyprland: hyprsunset said %q", shown(t))
}

// temperatures refuses what hyprsunset takes no temperature of: below 1000
// K, but 0 for off.
func temperatures(values map[string]any) error {
	for _, k := range []string{"set", "toggle"} {
		vs := []any{values[k]}
		if l, ok := values[k].([]any); ok {
			vs = l
		}
		for _, v := range vs {
			if t, ok := v.(int64); ok && t > 0 && t < 1000 {
				return fmt.Errorf("%s: a temperature is from 1000 to 20000, or 0 for off", k)
			}
		}
	}
	return nil
}

func doNightlight(ctx context.Context, c action.Checked) (any, error) {
	var now int64 = -1
	if _, ok := c.Values["toggle"]; ok {
		var err error
		if now, err = nightlight(ctx); err != nil {
			return nil, err
		}
	}
	v, err := setOrToggle(c, func(a any) bool { return a.(int64) == now })
	if err != nil {
		return nil, err
	}
	t := v.(int64)
	msg := "identity"
	if t > 0 {
		msg = "temperature " + integer(t)
	}
	reply, err := sunset(ctx, msg)
	if err != nil {
		return nil, err
	}
	if r := strings.ToLower(strings.TrimSpace(reply)); strings.Contains(r, "invalid") || strings.Contains(r, "not") || strings.Contains(r, "error") {
		return nil, fmt.Errorf("hyprland: hyprsunset: %s", shown(r))
	}
	return t, nil
}

// ---- input

// touchpads are the pointer devices Hyprland names a touchpad.
func touchpads(d devices) []string {
	var out []string
	for _, m := range d.Mice {
		if strings.Contains(strings.ToLower(m.Name), "touchpad") && action.PlainName(m.Name) {
			out = append(out, m.Name)
		}
	}
	return out
}

func doTouchpad(ctx context.Context, c action.Checked) (any, error) {
	var d devices
	if err := read(ctx, "devices", &d); err != nil {
		return nil, err
	}
	tps := touchpads(d)
	name, _ := c.Values["device"].(string)
	switch {
	case name == "" && len(tps) == 0:
		return nil, errors.New("hyprland: no touchpad")
	case name == "":
		name = tps[0]
	case !contains(tps, name):
		return nil, fmt.Errorf("hyprland: no touchpad %q", name)
	}
	on := want(c, !touchpadOff[name])
	if err := done(request(ctx, "/eval hl.device({ name = "+str(name)+", enabled = "+strconv.FormatBool(on)+" })")); err != nil {
		return nil, err
	}
	touchpadOff[name] = !on
	return onOff(on), nil
}

func doKeyboardLayout(ctx context.Context, c action.Checked) (any, error) {
	step, hasStep := c.Values["step"].(string)
	index, hasIndex := c.Values["index"].(int64)
	if hasStep == hasIndex {
		return nil, errors.New("hyprland.input.layout: give step or index, one of them")
	}
	var d devices
	if err := read(ctx, "devices", &d); err != nil {
		return nil, err
	}
	if len(d.Keyboards) == 0 {
		return nil, errors.New("hyprland: no keyboard")
	}
	name, _ := c.Values["keyboard"].(string)
	kb := d.Keyboards[0]
	found := false
	for _, k := range d.Keyboards {
		if name != "" && k.Name == name || name == "" && k.Main {
			kb, found = k, true
			break
		}
	}
	if name != "" && !found {
		return nil, fmt.Errorf("hyprland: no keyboard %q", name)
	}
	device := "all"
	if name != "" {
		if err := checkName(kb.Name); err != nil {
			return nil, err
		}
		device = kb.Name
	}
	arg := step
	if hasIndex {
		if n := int64(len(strings.Split(kb.Layout, ","))); index >= n {
			return nil, fmt.Errorf("hyprland: keyboard %s has %d layouts", kb.Name, n)
		}
		arg = integer(index)
	}
	return nil, done(request(ctx, "/switchxkblayout "+device+" "+arg))
}
