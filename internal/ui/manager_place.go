package ui

// Where the chosen widget is (#105), in `spot manage`: a switch for each
// workspace, several at once, and the monitor. A press only stages the change
// (#106): Apply writes it, and a widget that is up then moves, once. What is
// staged stays with its widget until applied or discarded.

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/visible"
)

// offered is how many numbered workspaces there are switches for; others the
// widget is on have one too, and any can be named to spot widgets place.
const offered = 10

// staged is what was switched of one widget and not yet applied: first back to
// its config, where reset, and change over that.
type staged struct {
	reset  bool
	change placement.Place
}

func (s staged) dirty() bool { return s.reset || !s.change.None() }

// over is w as it would be with s applied, and s without what would change
// nothing of it: a switch put back is nothing to save.
func (s staged) over(w manage.Widget) (manage.Widget, staged) {
	if !w.Placed {
		s.reset = false // the config decides already
	}
	if s.reset {
		w.Monitor, w.Workspaces = w.ConfigMonitor, w.ConfigWorkspaces
	}
	if on := s.change.Workspaces; on != nil {
		if sameSpaces(*on, w.Workspaces) {
			s.change.Workspaces = nil
		} else {
			w.Workspaces = *on
		}
	}
	if on := s.change.Monitor; on != nil {
		if *on == w.Monitor {
			s.change.Monitor = nil
		} else {
			w.Monitor = *on
		}
	}
	return w, s
}

// sameSpaces reports whether the two are the same workspaces, in any order.
func sameSpaces(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.SortFunc(a, placement.Compare)
	slices.SortFunc(b, placement.Compare)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

// unsaved reports whether something is staged for w.
func (m *Manager) unsaved(w manage.Widget) bool {
	_, s := m.staged[w.Path].over(w)
	return s.dirty()
}

const unsavedNote = "Unsaved placement: Apply or Discard it. Close again to lose it."

// keepOpen stops a first close while a placement is staged, on the widget it
// is staged for; a second, right after, closes.
func (m *Manager) keepOpen() bool {
	if e, ok := m.chosen(); ok && m.note == unsavedNote && m.noteOn == m.rowName(e) {
		return false
	}
	for _, w := range m.seen.Widgets {
		if m.unsaved(w) {
			m.Choose("widget", w.Path)
			m.say(errors.New(unsavedNote))
			return true
		}
	}
	return false
}

// placing is the two rows of switches, and what is done with them.
type placing struct {
	box              *gtk.Box
	spaces, monitors *gtk.FlowBox
	reset            *gtk.Button
	apply, discard   *gtk.Button
	notice           *gtk.Label
	// What the switches were built for: built anew only when that differs, so
	// that the one pressed keeps the keyboard.
	built   string
	choices []placeChoice
	m       *Manager
	widget  manage.Widget // as it would be with what is staged
	saved   manage.Widget // as it is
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
	// One line, so that nothing below or beside a switch moves as it is pressed.
	last := gtk.NewBox(gtk.OrientationHorizontal, 0)
	p.apply = p.button("Apply", p.save)
	p.apply.AddCSSClass("spot-manager-primary")
	p.discard = p.button("Discard", p.drop)
	p.reset = p.button("As the config says", func() { p.stage(staged{reset: true}) })
	p.notice = gtk.NewLabel("")
	p.notice.AddCSSClass("spot-manager-warn")
	p.notice.SetEllipsize(pango.EllipsizeEnd)
	for _, w := range []gtk.Widgetter{p.apply, p.discard, p.reset, p.notice} {
		gtk.BaseWidget(w).SetVAlign(gtk.AlignCenter)
		last.Append(w)
	}
	p.box.Append(last)
	p.box.SetVisible(false)
	return p
}

func (p *placing) button(label string, clicked func()) *gtk.Button {
	b := gtk.NewButtonWithLabel(label)
	b.AddCSSClass("spot-manager-choice")
	b.ConnectClicked(clicked)
	return b
}

// stage puts what a switch asks for beside what is staged already.
func (p *placing) stage(s staged) {
	if p.m == nil || p.m.running != nil {
		return
	}
	_, s = s.over(p.saved)
	if s.dirty() {
		p.m.staged[p.saved.Path] = s
	} else {
		delete(p.m.staged, p.saved.Path)
	}
	p.m.note = ""
	p.m.reload()
}

// set stages a change of the workspaces or the monitor.
func (p *placing) set(change placement.Place) {
	if p.m == nil {
		return
	}
	s := p.m.staged[p.saved.Path]
	if change.Workspaces != nil {
		s.change.Workspaces = change.Workspaces
	}
	if change.Monitor != nil {
		s.change.Monitor = change.Monitor
	}
	p.stage(s)
}

func (p *placing) drop() {
	if p.m != nil {
		p.stage(staged{})
	}
}

// save applies what is staged. What could not be written stays staged.
func (p *placing) save() {
	if p.m == nil || p.m.running != nil {
		return
	}
	_, s := p.m.staged[p.saved.Path].over(p.saved)
	var err error
	if s.reset {
		err = p.m.do.Place(p.saved, placement.Place{})
	}
	if err == nil && !s.change.None() {
		err = p.m.do.Place(p.saved, s.change)
	}
	if err == nil {
		delete(p.m.staged, p.saved.Path)
	}
	p.m.note = ""
	p.m.changed(err)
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
	view, s := m.staged[w.Path].over(*w)
	p.m, p.saved, p.widget = m, *w, view
	w = &view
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
			b := p.button(label, func() { p.set(change(p.widget)) })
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
	p.apply.SetSensitive(s.dirty())
	p.discard.SetSensitive(s.dirty())
	p.reset.SetVisible(p.saved.Placed && !(s.reset && s.change.None()))
	p.notice.SetText("")
	if s.dirty() {
		p.notice.SetText("Unsaved changes")
	}
	p.box.SetVisible(true)
}
