package ui

import (
	"log"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

// Widget is where a desktop widget sits (#91).
type Widget struct {
	Config  *config.Config
	Monitor string // the connector's name; "" leaves it to the compositor
	Name    string // the config's: the namespace is spot-widget-<name>, for layer rules
	Changed func() // called at the start and as monitors come and go
	// Hidden reports whether the user has hidden it (#100); Say is told as it
	// comes to be seen and ceases to. Either may be nil.
	Hidden func() bool
	Say    func(state, reason string)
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

// layerMonitor is the monitor the window was given, nil when it was given none:
// the binding wraps that too, around no object.
func layerMonitor(win *gtk.Window) *gdk.Monitor {
	if m := gtk4layershell.GetMonitor(win); m != nil && m.Object != nil {
		return m
	}
	return nil
}

// desktop makes the window a widget: anchored only where the config says, so
// that what is beside it stays the desktop's, clicks and all.
func (s *Shell) desktop() {
	win, cfg := &s.win.Window, s.widget.Config
	gtk4layershell.InitForWindow(win)
	gtk4layershell.SetNamespace(win, s.namespace())
	gtk4layershell.SetLayer(win, s.layerOfName(cfg.WidgetLayer()))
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

func (s *Shell) namespace() string {
	return "spot-widget-" + config.SanitizeID(s.widget.Name)
}

// widgetMonitor is the monitor the widget is to be on now: nil where the
// compositor chooses, and ok false where it is not to be seen at all, its
// monitor not there or showing none of its workspaces.
func (s *Shell) widgetMonitor() (m *gdk.Monitor, ok bool) {
	wanted := s.widget.Config.Workspaces()
	if s.userHidden {
		return nil, false
	}
	if s.widget.Monitor != "" {
		m = monitorNamed(s.widget.Monitor)
		return m, m != nil && (len(wanted) == 0 || s.spaces.shows(s.widget.Monitor, wanted))
	}
	if len(wanted) == 0 || !s.spaces.known() {
		return nil, true
	}
	// One that names no monitor follows its workspaces to any.
	for _, name := range Monitors() {
		if s.spaces.shows(name, wanted) {
			return monitorNamed(name), true
		}
	}
	return nil, false
}

// widgetShows puts the widget on its monitor and reports whether it is to be
// seen.
func (s *Shell) widgetShows() bool {
	s.userHidden = s.widget.Hidden != nil && s.widget.Hidden()
	m, ok := s.widgetMonitor()
	if ok && m != nil {
		gtk4layershell.SetMonitor(&s.win.Window, m)
	}
	s.say(ok)
	return ok
}

// settle shows or hides the widget as monitors and workspaces are now. It is
// hidden, not moved, while its monitor is not there.
func (s *Shell) settle(monitorsChanged bool) {
	if !s.mapped || s.held {
		return
	}
	m, ok := s.widgetMonitor()
	s.say(ok)
	on := layerMonitor(&s.win.Window)
	moved := m != nil && s.win.IsVisible() && on != nil && on.Connector() != m.Connector()
	if !ok || moved || monitorsChanged && s.widget.Monitor != "" {
		s.win.SetVisible(false)
	}
	if ok && !s.win.IsVisible() {
		if m != nil {
			gtk4layershell.SetMonitor(&s.win.Window, m)
		}
		s.win.SetVisible(true)
	}
}

// say tells whether the widget is seen, and if not why, when that changes.
func (s *Shell) say(seen bool) {
	if s.widget.Say == nil {
		return
	}
	state, reason := "up", ""
	switch {
	case seen:
	case s.userHidden:
		state, reason = "hidden", "hidden by you"
	case s.widget.Monitor != "" && monitorNamed(s.widget.Monitor) == nil:
		state, reason = "hidden", "its monitor "+s.widget.Monitor+" is not connected"
	default:
		state, reason = "hidden", "none of its workspaces is shown"
	}
	if said := state + " " + reason; said != s.said {
		s.said = said
		s.widget.Say(state, reason)
	}
}

// followHidden looks for the user hiding or showing the widget.
func (s *Shell) followHidden() {
	if s.widget.Hidden == nil {
		return
	}
	coreglib.TimeoutAdd(userHiddenEvery, func() bool {
		if hidden := s.widget.Hidden(); hidden != s.userHidden {
			s.userHidden = hidden
			s.settle(false)
		}
		return true
	})
}

const userHiddenEvery = 300 // ms

// followMonitors keeps the widget on its monitor and its workspaces, and back
// with them.
func (s *Shell) followMonitors() {
	if len(s.widget.Config.Workspaces()) > 0 {
		s.spaces = followWorkspaces(func() { s.settle(false) })
	}
	s.followHidden()
	if s.widget.Config.Placement == config.PlaceReserve {
		s.stackInStrip()
	}
	place := func() {
		if s.spaces != nil {
			s.spaces.read()
		}
		s.settle(true)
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
	switch layer {
	case "background":
		return gtk4layershell.LayerShellLayerBackground
	case "top":
		return gtk4layershell.LayerShellLayerTop
	case "overlay":
		return gtk4layershell.LayerShellLayerOverlay
	}
	return gtk4layershell.LayerShellLayerBottom
}
