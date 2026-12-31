package ui

// Widgets with placement = "reserve" at the same edge of a monitor share one
// strip and stack in it (#97). Each is a process of its own, so each writes its
// place and size in a folder they share and reads the others'. The first of
// them holds the strip: an empty surface whose exclusive zone windows are laid
// out around. All of them, that one too, are pushed aside by the zone like any
// window, and are moved back into the strip by a negative margin.

import (
	"cmp"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	"github.com/diamondburned/gotk4/pkg/cairo"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

const stripEvery = 200 // ms

// member is one widget of a strip. Thick is across the strip and Long along it,
// margins counted.
type member struct {
	Order int
	Name  string
	PID   int
	End   bool // stacks from the far end (anchor bottom, or right in a row)
	Thick int
	Long  int
}

// stripPlace is how far along its end of the strip me is, how thick the strip
// is, and whether me holds it.
func stripPlace(all []member, me member) (offset, thick int, first bool) {
	slices.SortFunc(all, func(a, b member) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.Name, b.Name), cmp.Compare(a.PID, b.PID))
	})
	before := true
	for i, m := range all {
		thick = max(thick, m.Thick)
		if m.PID == me.PID {
			before, first = false, i == 0
		} else if before && m.End == me.End {
			offset += m.Long
		}
	}
	return offset, thick, first
}

type stacked struct {
	s      *Shell
	edge   string
	dir    string // of the strip the widget is in now, "" while in none
	wrote  member
	holder *gtk.Window
	zone   int
	over   bool // said already: it does not fit
}

func (s *Shell) stackInStrip() {
	k := &stacked{s: s, edge: s.widget.Config.ReserveEdge()}
	coreglib.TimeoutAdd(stripEvery, func() bool {
		k.update()
		return true
	})
	s.win.ConnectMap(func() { coreglib.IdleAdd(k.update) })
	s.app.ConnectShutdown(k.leave)
}

func (k *stacked) update() {
	s := k.s
	surface := s.win.Surface()
	if !s.win.Mapped() || surface == nil {
		k.leave()
		return
	}
	mon := gtk4layershell.GetMonitor(&s.win.Window)
	if mon == nil { // the compositor chose
		mon = gtk.BaseWidget(s.win).Display().MonitorAtSurface(surface)
	}
	runtime := os.Getenv("XDG_RUNTIME_DIR")
	width, height := s.win.Width(), s.win.Height()
	if mon == nil || runtime == "" || width <= 0 || height <= 0 {
		return
	}
	dir := filepath.Join(runtime, "spot-strip-"+config.SanitizeID(os.Getenv("WAYLAND_DISPLAY"))+"-"+config.SanitizeID(mon.Connector())+"-"+k.edge)
	if dir != k.dir {
		k.leave()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			log.Printf("widget: reserve: %v", err)
			return
		}
		k.dir = dir
	}

	cfg := s.widget.Config
	h, v := config.ParseAnchor(cfg.Anchor)
	top, bottom, left, right := config.PlacementMargins(h, v, cfg.MarginTop, cfg.MarginBottom, cfg.MarginLeft, cfg.MarginRight, cfg.OffsetX, cfg.OffsetY)
	column := k.edge == "left" || k.edge == "right"
	me := member{Order: cfg.Order, Name: s.widget.Name, PID: os.Getpid()}
	if column {
		me.End, me.Thick, me.Long = v == config.AlignEnd, width+left+right, height+top+bottom
	} else {
		me.End, me.Thick, me.Long = h == config.HAlignEnd, height+top+bottom, width+left+right
	}
	mine := filepath.Join(dir, strconv.Itoa(me.PID))
	if _, err := os.Stat(mine); err != nil || me != k.wrote {
		data, _ := json.Marshal(me)
		tmp := filepath.Join(dir, "."+strconv.Itoa(me.PID))
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			log.Printf("widget: reserve: %v", err)
			return
		}
		if err := os.Rename(tmp, mine); err != nil {
			log.Printf("widget: reserve: %v", err)
			return
		}
		k.wrote = me
	}
	offset, thick, first := stripPlace(readStrip(dir), me)

	room := mon.Geometry().Height()
	if !column {
		room = mon.Geometry().Width()
	}
	if over := offset+me.Long > room; over != k.over {
		k.over = over
		if over {
			log.Printf("widget: reserve: the strip at the %s of %s has no room for it: part of it is off the screen", k.edge, mon.Connector())
		}
	}

	// Into the strip from beside it, and along it past those before.
	win := &s.win.Window
	set := func(edge gtk4layershell.Edge, anchored bool, margin int) {
		if gtk4layershell.GetAnchor(win, edge) != anchored {
			gtk4layershell.SetAnchor(win, edge, anchored)
		}
		if gtk4layershell.GetMargin(win, edge) != margin {
			gtk4layershell.SetMargin(win, edge, margin)
		}
	}
	across := map[string]struct {
		edge, opposite gtk4layershell.Edge
		margin         int
	}{
		"left":   {gtk4layershell.LayerShellEdgeLeft, gtk4layershell.LayerShellEdgeRight, left},
		"right":  {gtk4layershell.LayerShellEdgeRight, gtk4layershell.LayerShellEdgeLeft, right},
		"top":    {gtk4layershell.LayerShellEdgeTop, gtk4layershell.LayerShellEdgeBottom, top},
		"bottom": {gtk4layershell.LayerShellEdgeBottom, gtk4layershell.LayerShellEdgeTop, bottom},
	}[k.edge]
	set(across.edge, true, across.margin-thick)
	set(across.opposite, false, 0)
	start, end := gtk4layershell.LayerShellEdgeTop, gtk4layershell.LayerShellEdgeBottom
	before, after := top, bottom
	if !column {
		start, end = gtk4layershell.LayerShellEdgeLeft, gtk4layershell.LayerShellEdgeRight
		before, after = left, right
	}
	if me.End {
		set(start, false, 0)
		set(end, true, after+offset)
	} else {
		set(start, true, before+offset)
		set(end, false, 0)
	}

	if !first {
		k.drop()
		return
	}
	if k.holder == nil {
		k.holder = k.strip(across.edge, column)
		gtk4layershell.SetMonitor(k.holder, mon)
		k.zone = 0
	}
	if k.zone != thick {
		k.zone = thick
		if column {
			k.holder.SetSizeRequest(thick, 1)
		} else {
			k.holder.SetSizeRequest(1, thick)
		}
		gtk4layershell.SetExclusiveZone(k.holder, thick)
		k.holder.Present()
	}
}

// stripLayer is where the holder goes for the strip to take only what bars and
// panels leave (#99). Zones are handed out layer by layer, and whoever comes
// first gets the whole edge: Hyprland starts at the background, so there the
// holder has to be on the last layer; Sway starts at the overlay.
func stripLayer(hyprland bool) gtk4layershell.Layer {
	if hyprland {
		return gtk4layershell.LayerShellLayerOverlay
	}
	return gtk4layershell.LayerShellLayerBackground
}

// strip is the empty surface that keeps windows off the edge.
func (k *stacked) strip(edge gtk4layershell.Edge, column bool) *gtk.Window {
	win := gtk.NewWindow()
	k.s.app.AddWindow(win)
	win.AddCSSClass("spot-strip")
	css := gtk.NewCSSProvider()
	// A surface with nothing to draw is never mapped, and keeps no zone: it
	// draws what cannot be seen.
	css.LoadFromString("window.spot-strip { background: rgba(0, 0, 0, 0.004); box-shadow: none; border: none; }")
	gtk.StyleContextAddProviderForDisplay(gtk.BaseWidget(win).Display(), css, uint(gtk.STYLE_PROVIDER_PRIORITY_USER))
	gtk4layershell.InitForWindow(win)
	gtk4layershell.SetNamespace(win, "spot-strip")
	gtk4layershell.SetLayer(win, stripLayer(os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != ""))
	gtk4layershell.SetAnchor(win, edge, true)
	ends := []gtk4layershell.Edge{gtk4layershell.LayerShellEdgeTop, gtk4layershell.LayerShellEdgeBottom}
	if !column {
		ends = []gtk4layershell.Edge{gtk4layershell.LayerShellEdgeLeft, gtk4layershell.LayerShellEdgeRight}
	}
	for _, e := range ends {
		gtk4layershell.SetAnchor(win, e, true)
	}
	win.SetChild(gtk.NewBox(gtk.OrientationHorizontal, 0))
	// The desktop under it stays the desktop's to click.
	win.ConnectMap(func() {
		if surface := win.Surface(); surface != nil {
			if region, err := cairo.RegionCreate(); err == nil {
				gdk.BaseSurface(surface).SetInputRegion(region)
			}
		}
	})
	return win
}

func (k *stacked) drop() {
	if k.holder != nil {
		k.holder.Destroy()
		k.holder = nil
	}
}

func (k *stacked) leave() {
	k.drop()
	if k.dir != "" {
		os.Remove(filepath.Join(k.dir, strconv.Itoa(os.Getpid())))
		k.dir = ""
	}
}

// readStrip reads who is in the strip, and clears what those that were killed
// left.
func readStrip(dir string) []member {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var all []member
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			os.Remove(path)
			continue
		}
		var m member
		data, err := os.ReadFile(path)
		if err == nil && json.Unmarshal(data, &m) == nil && m.PID == pid {
			all = append(all, m)
		}
	}
	return all
}
