package ui

import (
	"log"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// Widget is where a desktop widget sits (#91).
type Widget struct {
	Config  *config.Config
	Monitor string // the connector's name; "" leaves it to the compositor
	Name    string // the config's: the namespace is spot-widget-<name>, for layer rules
	Changed func() // called at the start and as monitors come and go
}

// AsWidget makes the shell show its dialog as a desktop widget: a surface of its
// own size under the windows. Call it before Init.
func (s *Shell) AsWidget(w Widget) { s.widget = &w }

// Monitors are the names of the connected monitors. GTK must be initialised.
func Monitors() []string {
	var names []string
	list := gdk.DisplayGetDefault().Monitors()
	for i := range list.NItems() {
		if m, ok := list.Item(i).Cast().(*gdk.Monitor); ok {
			names = append(names, m.Connector())
		}
	}
	return names
}

func monitorNamed(name string) *gdk.Monitor {
	list := gdk.DisplayGetDefault().Monitors()
	for i := range list.NItems() {
		if m, ok := list.Item(i).Cast().(*gdk.Monitor); ok && m.Connector() == name {
			return m
		}
	}
	return nil
}

// desktop makes the window a widget: anchored only where the config says, so
// that what is beside it stays the desktop's, clicks and all.
func (s *Shell) desktop() {
	win, cfg := &s.win.Window, s.widget.Config
	gtk4layershell.InitForWindow(win)
	gtk4layershell.SetNamespace(win, "spot-widget-"+config.SanitizeID(s.widget.Name))
	gtk4layershell.SetLayer(win, s.layerOfName(cfg.Layer))
	s.fit(cfg)
	if m := monitorNamed(s.widget.Monitor); m != nil {
		gtk4layershell.SetMonitor(win, m)
	} else if s.widget.Monitor != "" {
		log.Printf("widget: no monitor %q: it shows when one is connected", s.widget.Monitor)
	}
	h, v := config.ParseAnchor(cfg.Anchor)
	t, b, l, r := config.PlacementMargins(h, v, cfg.MarginTop, cfg.MarginBottom, cfg.MarginLeft, cfg.MarginRight, cfg.OffsetX, cfg.OffsetY)
	sides := []struct {
		edge   gtk4layershell.Edge
		on     bool
		margin int
	}{
		{gtk4layershell.LayerShellEdgeTop, v == config.AlignStart, t},
		{gtk4layershell.LayerShellEdgeBottom, v == config.AlignEnd, b},
		{gtk4layershell.LayerShellEdgeLeft, h == config.HAlignStart, l},
		{gtk4layershell.LayerShellEdgeRight, h == config.HAlignEnd, r},
	}
	for _, side := range sides {
		gtk4layershell.SetAnchor(win, side.edge, side.on)
		gtk4layershell.SetMargin(win, side.edge, side.margin)
	}
}

// fit keeps a widget's size within the largest monitor's: a surface larger than
// any is never shown, and nothing says why.
func (s *Shell) fit(cfg *config.Config) {
	w, h := 0, 0
	list := gdk.DisplayGetDefault().Monitors()
	for i := range list.NItems() {
		if m, ok := list.Item(i).Cast().(*gdk.Monitor); ok {
			g := m.Geometry()
			w, h = max(w, g.Width()), max(h, g.Height())
		}
	}
	if w > 0 && cfg.Width > w {
		log.Printf("widget: width = %d is wider than the monitor: %d", cfg.Width, w)
		cfg.Width = w
	}
	if h > 0 && cfg.Height > h {
		log.Printf("widget: height = %d is taller than the monitor: %d", cfg.Height, h)
		cfg.Height = h
	}
}

// shownOnItsMonitor reports whether the widget has somewhere to be.
func (s *Shell) shownOnItsMonitor() bool {
	return s.widget.Monitor == "" || monitorNamed(s.widget.Monitor) != nil
}

// followMonitors keeps the widget on its monitor: hidden while that one is not
// there, not moved onto another, and back with it.
func (s *Shell) followMonitors() {
	place := func() {
		if s.widget.Monitor != "" && s.mapped {
			s.win.SetVisible(false)
			if m := monitorNamed(s.widget.Monitor); m != nil {
				gtk4layershell.SetMonitor(&s.win.Window, m)
				s.win.SetVisible(true)
			}
		}
		if s.widget.Changed != nil {
			s.widget.Changed()
		}
	}
	// A monitor just plugged in may not have its name yet, and nothing can be
	// told about it before it does.
	list := gdk.DisplayGetDefault().Monitors()
	list.ConnectItemsChanged(func(position, _, added uint) {
		for i := position; i < position+added; i++ {
			if m, ok := list.Item(i).Cast().(*gdk.Monitor); ok && m.Connector() == "" {
				m.NotifyProperty("connector", func() { coreglib.IdleAdd(place) })
			}
		}
		coreglib.IdleAdd(place)
	})
	if s.widget.Changed != nil {
		s.widget.Changed()
	}
}

func (s *Shell) layerOfName(layer string) gtk4layershell.Layer {
	if layer == "background" {
		return gtk4layershell.LayerShellLayerBackground
	}
	return gtk4layershell.LayerShellLayerBottom
}
