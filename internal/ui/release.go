package ui

// An overlay with keyboard = "exclusive" keeps the keyboard wherever the pointer
// is, also on a monitor where someone wants to type. With keyboard_release it
// lets go while the pointer is on another monitor, and takes the keyboard back
// when the pointer is over the dialog again (#90).
//
// A Wayland client is not told where the pointer is once it has left, and under
// an exclusive grab is not reliably told that it has, so Hyprland is asked. On
// another compositor the dialog keeps the keyboard, as without the key.
//
// Hyprland is also asked what bars keep of the monitor, to know where on it the
// dialog is.

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/launcher"
	"github.com/KopyTKG/spot/internal/scheduler"
)

const pointerEvery = 150 // ms

type follower struct {
	byDefault bool // daemon.toml
	timer     coreglib.SourceHandle
	released  bool
}

type rect struct{ x, y, w, h float64 }

func (r rect) has(x, y float64) bool { return x >= r.x && y >= r.y && x < r.x+r.w && y < r.y+r.h }

// releases is whether the keyboard should be let go, given whether it is now:
// gone once the pointer leaves the dialog's monitor, and back only when the
// pointer is over the dialog, not merely on its monitor again.
func releases(released bool, x, y float64, monitor, dialog rect) bool {
	if released {
		return !dialog.has(x, y)
	}
	return !monitor.has(x, y)
}

// wantsRelease: only an exclusive overlay has anything to let go, and what is
// typed into a password prompt must not go anywhere else.
func wantsRelease(cfg *config.Config, byDefault bool) bool {
	on := byDefault
	if cfg.Release != nil {
		on = *cfg.Release
	}
	return on && !cfg.Window && !cfg.Widget() && !cfg.HasPassword() && config.ParseKeyboard(cfg.Keyboard) == "exclusive"
}

// watchPointer starts following the pointer for j's dialog, if it is to.
func (s *Shell) watchPointer(j *scheduler.Job) {
	s.unwatchPointer()
	if s.window || s.raised || !wantsRelease(j.Cfg, s.follow.byDefault) {
		return
	}
	env := launcher.EnvGetter(j.Env)
	runtime, signature := env("XDG_RUNTIME_DIR"), env("HYPRLAND_INSTANCE_SIGNATURE")
	if runtime == "" || signature == "" {
		return
	}
	socket := filepath.Join(runtime, "hypr", signature, ".socket.sock")
	s.follow.timer = coreglib.TimeoutAdd(pointerEvery, func() bool {
		s.followPointer(socket)
		return true
	})
}

func (s *Shell) unwatchPointer() {
	if s.follow.timer != 0 {
		coreglib.SourceRemove(s.follow.timer)
	}
	s.follow.timer, s.follow.released = 0, false
}

func (s *Shell) followPointer(socket string) {
	d := s.live()
	if d == nil || s.held || d.root == nil {
		return
	}
	surface := s.win.Surface()
	if surface == nil {
		return
	}
	mon := gdk.DisplayGetDefault().MonitorAtSurface(surface)
	if mon == nil {
		return
	}
	g := mon.Geometry()
	monitor := rect{float64(g.X()), float64(g.Y()), float64(g.Width()), float64(g.Height())}
	bounds, ok := d.root.ComputeBounds(s.win)
	if !ok {
		return
	}
	dialog := rect{monitor.x + float64(bounds.X()), monitor.y + float64(bounds.Y()), float64(bounds.Width()), float64(bounds.Height())}
	// The surface covers the monitor, less what bars keep for themselves, so it
	// starts after the bars at the left and top. Asked only when it matters.
	if s.follow.released {
		left, top := reservedAt(socket, mon.Connector())
		dialog.x += min(left, max(0, monitor.w-float64(s.win.Width())))
		dialog.y += min(top, max(0, monitor.h-float64(s.win.Height())))
	}
	x, y, err := cursorPos(socket)
	if err != nil {
		return
	}
	now := releases(s.follow.released, x, y, monitor, dialog)
	if now == s.follow.released {
		return
	}
	s.follow.released = now
	if now {
		s.setKeyboard(gtk4layershell.LayerShellKeyboardModeNone)
	} else {
		s.applyKeyboard(s.keyboard)
	}
}

// cursorPos asks Hyprland where the pointer is, in the layout's coordinates.
func cursorPos(socket string) (x, y float64, err error) {
	reply, err := askHyprland(socket, "cursorpos")
	if err != nil {
		return 0, 0, err
	}
	_, err = fmt.Sscanf(strings.TrimSpace(string(reply)), "%g, %g", &x, &y)
	return x, y, err
}

// reservedAt is what bars keep at the left and top of the monitor.
func reservedAt(socket, monitor string) (left, top float64) {
	reply, err := askHyprland(socket, "j/monitors")
	if err != nil {
		return 0, 0
	}
	return reserved(reply, monitor)
}

// reserved reads Hyprland's list of monitors, where "reserved" is left, top,
// right, bottom.
func reserved(reply []byte, monitor string) (left, top float64) {
	var list []struct {
		Name     string
		Reserved []float64
	}
	if json.Unmarshal(reply, &list) != nil {
		return 0, 0
	}
	for _, m := range list {
		if m.Name == monitor && len(m.Reserved) == 4 {
			return m.Reserved[0], m.Reserved[1]
		}
	}
	return 0, 0
}

func askHyprland(socket, what string) ([]byte, error) {
	c, err := net.DialTimeout("unix", socket, 100*time.Millisecond)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(100 * time.Millisecond))
	if _, err := io.WriteString(c, what); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(c, 1<<20))
}
