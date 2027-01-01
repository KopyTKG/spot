package ui

// A widget reads nothing while it cannot be seen (#96). Most compositors ask a
// surface that is covered, or on a screen that is off, for no new frames, so a
// read that waits for the next frame waits until the widget is seen again.
// Hyprland keeps asking, so it is also asked.

import (
	"encoding/json"
	"path/filepath"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/launcher"
)

const hiddenEvery = 500 // ms, how often a hidden widget looks whether it still is

// onceSeen makes f wait until the widget can be seen, and run once then,
// however often it was called meanwhile.
func (b *builder) onceSeen(f func()) func() {
	waiting := false
	var timer coreglib.SourceHandle
	b.d.hooks = append(b.d.hooks, func() {
		if timer != 0 {
			coreglib.SourceRemove(timer)
			timer = 0
		}
	})
	run := func() {
		waiting = false
		if !b.d.done {
			f()
		}
	}
	return func() {
		if waiting {
			return
		}
		waiting = true
		b.d.root.AddTickCallback(func(gtk.Widgetter, gdk.FrameClocker) bool {
			if !b.hyprlandHides() {
				run()
				return false
			}
			timer = coreglib.TimeoutAdd(hiddenEvery, func() bool {
				if !b.d.root.Mapped() { // off its workspace meanwhile: wait to be drawn again
					timer, waiting = 0, false
					b.onceSeen(f)()
					return false
				}
				if b.hyprlandHides() {
					return true
				}
				timer = 0
				run()
				return false
			})
			return false
		})
	}
}

// hyprlandHides reports whether Hyprland says the monitor the widget is on
// shows none of it. Anything it cannot tell counts as seen.
func (b *builder) hyprlandHides() bool {
	env := launcher.EnvGetter(b.env)
	runtime, signature := env("XDG_RUNTIME_DIR"), env("HYPRLAND_INSTANCE_SIGNATURE")
	native := gtk.BaseWidget(b.d.root).Native()
	if runtime == "" || signature == "" || native == nil {
		return false
	}
	surface := native.Surface()
	if surface == nil {
		return false
	}
	mon := gdk.DisplayGetDefault().MonitorAtSurface(surface)
	if mon == nil {
		return false
	}
	socket := filepath.Join(runtime, "hypr", signature, ".socket.sock")
	monitors, err := askHyprland(socket, "j/monitors")
	if err != nil {
		return false
	}
	clients, err := askHyprland(socket, "j/clients")
	if err != nil {
		return false
	}
	name := mon.Connector()
	// A widget on the overlay layer is over fullscreen windows too.
	if b.cfg.WidgetLayer() == "overlay" {
		clients = []byte("[]")
	}
	if widgetHidden(monitors, clients, name) {
		return true
	}
	under := b.cfg.WidgetLayer() == "bottom" || b.cfg.WidgetLayer() == "background"
	if b.d.widget == "" || !under || b.cfg.Placement == config.PlaceReserve || !opaqueWindows(socket) {
		return false
	}
	layers, err := askHyprland(socket, "j/layers")
	if err != nil {
		return false
	}
	at, ok := layerRect(layers, name, b.d.widget)
	return ok && covered(at, windowRects(monitors, clients, name))
}

// opaqueWindows reports whether Hyprland draws windows solid, as far as its
// settings say: through a see-through one the widget is still looked at.
func opaqueWindows(socket string) bool {
	for _, option := range []string{"decoration:active_opacity", "decoration:inactive_opacity"} {
		reply, err := askHyprland(socket, "j/getoption "+option)
		var value struct{ Float *float64 }
		if err != nil || json.Unmarshal(reply, &value) != nil || value.Float != nil && *value.Float < 1 {
			return false
		}
	}
	return true
}

type area struct{ x, y, w, h int }

// layerRect is where Hyprland has the surface of that namespace on the monitor.
func layerRect(layers []byte, monitor, namespace string) (area, bool) {
	var screens map[string]struct {
		Levels map[string][]struct {
			X, Y, W, H int
			Namespace  string
		}
	}
	if json.Unmarshal(layers, &screens) != nil {
		return area{}, false
	}
	for _, level := range screens[monitor].Levels {
		for _, l := range level {
			if l.Namespace == namespace {
				return area{l.X, l.Y, l.W, l.H}, true
			}
		}
	}
	return area{}, false
}

// windowRects are the windows the monitor shows: those of its workspace, and of
// the special one open over it.
func windowRects(monitors, clients []byte, name string) []area {
	var screens []struct {
		Name             string
		ActiveWorkspace  struct{ ID int }
		SpecialWorkspace struct{ Name string }
	}
	var windows []struct {
		Mapped    bool
		Hidden    bool
		At, Size  [2]int
		Workspace hyprlandSpace
	}
	if json.Unmarshal(monitors, &screens) != nil || json.Unmarshal(clients, &windows) != nil {
		return nil
	}
	var rects []area
	for _, m := range screens {
		if m.Name != name {
			continue
		}
		for _, w := range windows {
			if w.Mapped && !w.Hidden && w.Workspace.on(m.ActiveWorkspace.ID, m.SpecialWorkspace.Name) {
				rects = append(rects, area{w.At[0], w.At[1], w.Size[0], w.Size[1]})
			}
		}
	}
	return rects
}

// covered reports whether the rectangles leave nothing of at to be seen.
func covered(at area, by []area) bool {
	if at.w <= 0 || at.h <= 0 {
		return true
	}
	for i, r := range by {
		left, top := max(at.x, r.x), max(at.y, r.y)
		right, bottom := min(at.x+at.w, r.x+r.w), min(at.y+at.h, r.y+r.h)
		if left >= right || top >= bottom {
			continue
		}
		// What r leaves of at: over it, under it, and beside it.
		rest := by[i+1:]
		return covered(area{at.x, at.y, at.w, top - at.y}, rest) &&
			covered(area{at.x, bottom, at.w, at.y + at.h - bottom}, rest) &&
			covered(area{at.x, top, left - at.x, bottom - top}, rest) &&
			covered(area{right, top, at.x + at.w - right, bottom - top}, rest)
	}
	return false
}

// hyprlandSpace is a workspace as Hyprland names it. A special one has no id in
// every version, only its name.
type hyprlandSpace struct {
	ID   int
	Name string
}

// on reports whether it is the active workspace, or the special one over it.
func (w hyprlandSpace) on(active int, special string) bool {
	return w.ID != 0 && w.ID == active || special != "" && w.Name == special
}

// widgetHidden reads Hyprland's monitors and windows: whether the screen of the
// monitor is off, or a fullscreen window is on the workspace it shows.
func widgetHidden(monitors, clients []byte, name string) bool {
	var screens []struct {
		Name             string
		DPMSStatus       *bool
		ActiveWorkspace  struct{ ID int }
		SpecialWorkspace struct{ Name string }
	}
	var windows []struct {
		Mapped     bool
		Hidden     bool
		Fullscreen int // 1 maximized, which leaves the bars and gaps; 2 fullscreen
		Workspace  hyprlandSpace
	}
	if json.Unmarshal(monitors, &screens) != nil || json.Unmarshal(clients, &windows) != nil {
		return false
	}
	for _, m := range screens {
		if m.Name != name {
			continue
		}
		if m.DPMSStatus != nil && !*m.DPMSStatus {
			return true
		}
		for _, w := range windows {
			if w.Mapped && !w.Hidden && w.Fullscreen >= 2 && w.Workspace.on(m.ActiveWorkspace.ID, m.SpecialWorkspace.Name) {
				return true
			}
		}
	}
	return false
}
