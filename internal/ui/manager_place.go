package ui

// Where the chosen widget is (#105), in `spot manage`: a switch for each
// workspace, several at once, and the monitor. Each press is done at once, and
// a widget that is up moves by itself.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/visible"
)

// offered is how many numbered workspaces there are switches for; others the
// widget is on have one too, and any can be named to spot widgets place.
const offered = 10

// placing is the two rows of switches, and Reset.
type placing struct {
	box              *gtk.Box
	spaces, monitors *gtk.FlowBox
	reset            *gtk.Button
	// What the switches were built for: built anew only when that differs, so
	// that the one pressed keeps the keyboard.
	built   string
	choices []placeChoice
	m       *Manager
	widget  manage.Widget
}

type placeChoice struct {
	button *gtk.Button
	on     func(w manage.Widget) bool
}

func newPlacing() *placing {
	p := &placing{box: gtk.NewBox(gtk.OrientationVertical, 0)}
	p.box.AddCSSClass("spot-manager-place")
	row := func(name string) *gtk.FlowBox {
		line := gtk.NewBox(gtk.OrientationHorizontal, 8)
		label := gtk.NewLabel(name)
		label.AddCSSClass("spot-manager-sub")
		label.SetXAlign(0)
		label.SetVAlign(gtk.AlignStart)
		label.SetMarginTop(4)
		label.SetSizeRequest(80, -1)
		line.Append(label)
		f := gtk.NewFlowBox()
		f.SetSelectionMode(gtk.SelectionNone)
		f.SetMaxChildrenPerLine(100)
		f.SetHExpand(true)
		f.SetHAlign(gtk.AlignStart)
		f.SetSizeRequest(120, -1)
		line.Append(f)
		p.box.Append(line)
		return f
	}
	p.spaces, p.monitors = row("Workspaces"), row("Monitor")
	p.reset = p.button("As the config says", func() { p.do(placement.Place{}) })
	p.reset.SetHAlign(gtk.AlignStart)
	p.box.Append(p.reset)
	p.box.SetVisible(false)
	return p
}

func (p *placing) button(label string, clicked func()) *gtk.Button {
	b := gtk.NewButtonWithLabel(label)
	b.AddCSSClass("spot-manager-choice")
	b.ConnectClicked(clicked)
	return b
}

func (p *placing) do(change placement.Place) {
	if p.m == nil || p.m.running != nil {
		return
	}
	p.m.note = ""
	p.m.changed(p.m.do.Place(p.widget, change))
}

// toggled is the workspaces with that one switched: from every workspace it is
// that one alone, and with none left it is every workspace again.
func toggled(on []string, one string) []string {
	out := slices.Clone(on)
	if i := slices.Index(out, one); i >= 0 {
		out = slices.Delete(out, i, i+1)
	} else {
		out = append(out, one)
	}
	slices.SortFunc(out, placement.Compare)
	return append([]string{}, out...)
}

// show is the switches for the row chosen, none where it is no widget.
func (p *placing) show(m *Manager, e managed) {
	w := e.widget
	if w == nil || m.running != nil || m.do.Place == nil || w.Placement == "" {
		p.box.SetVisible(false)
		return
	}
	p.m, p.widget = m, *w
	var names []string
	for i := range offered {
		names = append(names, strconv.Itoa(i+1))
	}
	for _, n := range w.Workspaces {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.SortFunc(names, placement.Compare)
	monitors := Monitors()
	if w.Monitor != "" && w.Monitor != placement.All && !slices.Contains(monitors, w.Monitor) {
		monitors = append(monitors, w.Monitor) // not connected now
	}
	if key := strings.Join(names, " ") + "\n" + strings.Join(monitors, " "); key != p.built {
		p.built = key
		p.choices = nil
		p.spaces.RemoveAll()
		p.monitors.RemoveAll()
		add := func(f *gtk.FlowBox, label string, on func(manage.Widget) bool, change func(manage.Widget) placement.Place) {
			b := p.button(label, func() { p.do(change(p.widget)) })
			f.Append(b)
			gtk.BaseWidget(b.Parent()).SetFocusable(false) // the button takes it
			p.choices = append(p.choices, placeChoice{b, on})
		}
		add(p.spaces, "All", func(w manage.Widget) bool { return len(w.Workspaces) == 0 },
			func(manage.Widget) placement.Place { return placement.Place{Workspaces: &[]string{}} })
		for _, n := range names {
			add(p.spaces, visible.Line(n), func(w manage.Widget) bool { return slices.Contains(w.Workspaces, n) },
				func(w manage.Widget) placement.Place {
					to := toggled(w.Workspaces, n)
					return placement.Place{Workspaces: &to}
				})
		}
		monitor := func(label, name string) {
			add(p.monitors, label, func(w manage.Widget) bool { return w.Monitor == name },
				func(manage.Widget) placement.Place { return placement.Place{Monitor: &name} })
		}
		monitor("Any", "")
		monitor("Each", placement.All)
		for _, n := range monitors {
			monitor(visible.Line(n), n)
		}
	}
	for _, c := range p.choices {
		if c.on(p.widget) {
			c.button.AddCSSClass("spot-manager-on")
		} else {
			c.button.RemoveCSSClass("spot-manager-on")
		}
	}
	p.reset.SetVisible(w.Placed)
	p.box.SetVisible(true)
}
