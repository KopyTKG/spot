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

	"gitlab.com/KopyTKG/spot/internal/launcher"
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
	// A widget on the overlay layer is over fullscreen windows too.
	if b.cfg.WidgetLayer() == "overlay" {
		clients = []byte("[]")
	}
	return widgetHidden(monitors, clients, mon.Connector())
}

// widgetHidden reads Hyprland's monitors and windows: whether the screen of the
// monitor is off, or a fullscreen window is on the workspace it shows. Windows
// that only lie over the widget do not count: it may show through them.
func widgetHidden(monitors, clients []byte, name string) bool {
	var screens []struct {
		Name            string
		DPMSStatus      *bool
		ActiveWorkspace struct{ ID int }
	}
	var windows []struct {
		Mapped     bool
		Hidden     bool
		Fullscreen int // 1 maximized, which leaves the bars and gaps; 2 fullscreen
		Workspace  struct{ ID int }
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
			if w.Mapped && !w.Hidden && w.Fullscreen >= 2 && w.Workspace.ID == m.ActiveWorkspace.ID {
				return true
			}
		}
	}
	return false
}
