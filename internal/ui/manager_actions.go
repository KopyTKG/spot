package ui

// What `spot manage` can do with the row chosen (#100, #101): approve and take
// an approval back, through root's writer after a password or a security key,
// and switch widgets and mods off and on, or widgets out of sight.

import (
	"fmt"
	"slices"
	"strings"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/theme"
	"github.com/KopyTKG/spot/internal/visible"
	"github.com/KopyTKG/spot/internal/widgetrun"
)

// Run is something started that asks for a password: Wait returns how it ended,
// and Cancel ends it.
type Run struct {
	Wait   func() error
	Cancel func()
}

// ManagerActions are what the window asks to have done.
type ManagerActions struct {
	Approve func(items []approval.Listed) (Run, error)
	Revoke  func(kind, name string) (Run, error)
	Widget  func(w manage.Widget, verb string) error // enable, disable, show or hide
	Mod     func(name string, off bool) error
	// Place puts a widget on workspaces and a monitor; an empty change gives
	// that back to its config.
	Place func(w manage.Widget, change placement.Place) error
	Theme func(name string) error // switch to it, theme.None for none
}

// action is one button of the window: what it says for the row chosen, "" when
// it has no use there.
type managerAction struct {
	key   string // said with it
	label func(e managed) string
	do    func(m *Manager, e managed)
}

// listed is what approving e would approve: each as it was shown, with its
// fingerprint. None for a row that has nothing to approve, or cannot be.
func listed(e managed) []approval.Listed {
	switch {
	case e.waiting != nil:
		var all []approval.Listed
		for _, w := range e.waiting {
			all = append(all, listed(w)...)
		}
		return all
	case e.note != "" || e.widget != nil:
		return nil
	case e.theme != nil:
		x := e.theme
		if x.Own == nil || x.State == approval.Approved {
			return nil
		}
		return []approval.Listed{{Kind: "theme", Name: x.Name, Hash: x.Own.Hash}}
	case e.mod != nil:
		x := e.mod
		if x.Invalid || x.Err != nil || x.Mod == nil || x.State == approval.Approved || len(x.Mod.Refused()) > 0 {
			return nil
		}
		return []approval.Listed{{Kind: "mod", Name: x.Name, Hash: x.Mod.Hash}}
	}
	x := e.setup
	if x.Err != nil || x.Setup == nil || x.State == approval.Approved {
		return nil
	}
	return []approval.Listed{{Kind: "setup", Name: x.Setup.Folder, Hash: x.Setup.Hash}}
}

// approves is what A approves on e: for a widget, the setup that blocks it.
func (m *Manager) approves(e managed) []approval.Listed {
	if e.widget == nil {
		return listed(e)
	}
	for i := range m.seen.Setups {
		if x := &m.seen.Setups[i]; e.widget.Blocked && x.Folder == e.widget.Setup {
			return listed(managed{setup: x})
		}
	}
	return nil
}

// revocable is what R takes back on e.
func revocable(e managed) (kind, name string) {
	switch {
	case e.waiting != nil || e.note != "" || e.widget != nil:
	case e.theme != nil:
		if e.theme.Installed != nil || e.theme.Broken != nil {
			return "theme", e.theme.Name
		}
	case e.mod != nil:
		if !e.mod.Invalid && e.mod.Record != nil {
			return "mod", e.mod.Name
		}
	case e.setup.Record != nil:
		return "setup", e.setup.Record.Folder
	}
	return "", ""
}

// The buttons, in the order they are shown.
func (m *Manager) actionList() []managerAction {
	return []managerAction{
		{"A", func(e managed) string {
			items := m.approves(e)
			switch {
			case len(items) == 0:
				return ""
			case e.waiting != nil && len(items) > approval.MostListed:
				return fmt.Sprintf("Approve first %d of %d", approval.MostListed, len(items))
			case e.waiting != nil:
				return fmt.Sprintf("Approve all %d", len(items))
			case e.widget != nil:
				return "Approve its setup"
			}
			return "Approve"
		}, func(m *Manager, e managed) { m.approve(m.approves(e)) }},
		{"R", func(e managed) string {
			switch kind, _ := revocable(e); kind {
			case "":
				return ""
			case "theme":
				return "Remove"
			}
			return "Revoke"
		}, func(m *Manager, e managed) { m.revoke(e) }},
		{"E", func(e managed) string {
			switch {
			case e.widget != nil && e.widget.Enabled, e.mod != nil && !e.mod.Invalid && !m.seen.ModOff[e.mod.Name]:
				return "Disable"
			case e.widget != nil, e.mod != nil && !e.mod.Invalid:
				return "Enable"
			}
			return ""
		}, func(m *Manager, e managed) { m.enable(e) }},
		{"S", func(e managed) string {
			switch w := e.widget; {
			case w == nil || !w.Enabled:
				return ""
			case w.State == widgetrun.Up:
				return "Hide"
			}
			return "Show"
		}, func(m *Manager, e managed) { m.showOrHide(e) }},
		{"U", func(e managed) string {
			switch x := e.theme; {
			case x == nil || !x.Shipped && x.Installed == nil:
				return ""
			case x.Name == m.seen.Theme:
				return "Use no theme"
			}
			return "Use"
		}, func(m *Manager, e managed) { m.use(e.theme.Name) }},
	}
}

// chosen is the row chosen.
func (m *Manager) chosen() (managed, bool) {
	row := m.items.SelectedRow()
	if row == nil || row.Index() >= len(m.rows) {
		return managed{}, false
	}
	return m.rows[row.Index()], true
}

// press does what key stands for on the row chosen.
func (m *Manager) press(key string) {
	e, ok := m.chosen()
	if !ok || m.running != nil {
		return
	}
	m.note = ""
	for _, a := range m.actions {
		if a.key == key && a.label(e) != "" {
			a.do(m, e)
		}
	}
}

// buttons shows the buttons there are a use for.
func (m *Manager) showButtons(e managed) {
	for i, a := range m.actions {
		label := a.label(e)
		m.buttons[i].SetVisible(label != "" && m.running == nil)
		if label != "" {
			m.buttons[i].SetLabel(label + " (" + a.key + ")")
		}
	}
	m.cancel.SetVisible(m.running != nil)
	m.place.show(m, e)
}

func (m *Manager) approve(items []approval.Listed) {
	if len(items) == 0 || m.do.Approve == nil {
		return
	}
	items = items[:min(len(items), approval.MostListed)]
	var names []string
	for _, i := range items {
		names = append(names, i.Kind+" "+visible.Line(i.Name))
	}
	run, err := m.do.Approve(items)
	m.wait(run, err, "Approving "+strings.Join(names, ", "))
}

func (m *Manager) revoke(e managed) {
	kind, name := revocable(e)
	if kind == "" || m.do.Revoke == nil {
		return
	}
	run, err := m.do.Revoke(kind, name)
	m.wait(run, err, "Taking back the approval of "+kind+" "+visible.Line(name))
}

// wait shows that a password is asked for, and reads everything anew when that
// is over. One at a time: a repeated key starts no second prompt.
func (m *Manager) wait(run Run, err error, what string) {
	if err != nil {
		m.say(err)
		return
	}
	m.running = &run
	m.keys.RemoveCSSClass("spot-manager-warn")
	m.name.SetText("Waiting for your password or security key")
	m.state.SetText(shortLine(what))
	m.about.SetText("Type the password in the popup, or touch your key if it blinks. Touch it only for what is named above.")
	m.keys.SetText("Esc or Cancel ends it: nothing is changed.")
	e, _ := m.chosen()
	m.showButtons(e)
	go func() {
		err := run.Wait()
		coreglib.IdleAdd(func() { m.done(err) })
	}()
}

// done is the end of what asked for a password.
func (m *Manager) done(err error) {
	m.running = nil
	m.reload()
	if err != nil {
		m.say(err)
	}
}

// say shows why something was not done. It stays for as long as its row is the
// one chosen: the row is chosen again as the window is read anew and as focus
// comes back to the list.
func (m *Manager) say(err error) {
	e, ok := m.chosen()
	if err == nil || !ok {
		return
	}
	m.note, m.noteOn = shortLine(err.Error()), m.rowName(e)
	m.showKeys(e)
}

// showKeys is the line below: what was last said of the row, or its keys.
func (m *Manager) showKeys(e managed) {
	if m.note != "" && m.noteOn == m.rowName(e) {
		m.keys.AddCSSClass("spot-manager-warn")
		m.keys.SetText(m.note)
		return
	}
	m.note = ""
	m.keys.RemoveCSSClass("spot-manager-warn")
	m.keys.SetText(keysFor(e))
}

func (m *Manager) enable(e managed) {
	var err error
	switch {
	case e.widget != nil && m.do.Widget != nil:
		verb := "disable"
		if !e.widget.Enabled {
			verb = "enable"
		}
		err = m.do.Widget(*e.widget, verb)
	case e.mod != nil && m.do.Mod != nil:
		err = m.do.Mod(e.mod.Name, !m.seen.ModOff[e.mod.Name])
	}
	m.changed(err)
}

// use switches to the theme, or from it when it is the one in use.
func (m *Manager) use(name string) {
	if m.do.Theme == nil {
		return
	}
	if name == m.seen.Theme {
		name = theme.None
	}
	m.changed(m.do.Theme(name))
}

func (m *Manager) showOrHide(e managed) {
	if m.do.Widget == nil {
		return
	}
	verb := "show"
	if e.widget.State == widgetrun.Up {
		verb = "hide"
	}
	m.changed(m.do.Widget(*e.widget, verb))
}

// changed reads everything anew after a switch, and again in a moment: a widget
// takes one to come up or to end.
func (m *Manager) changed(err error) {
	m.reload()
	if err != nil {
		m.say(err)
		return
	}
	coreglib.TimeoutAdd(1200, func() bool {
		if m.running == nil {
			m.reload()
		}
		return false
	})
}

// Choose selects the row of a mod, a setup or a widget, by kind and name, as a
// notification asks for it.
func (m *Manager) Choose(kind, name string) {
	i := slices.IndexFunc(m.rows, func(e managed) bool { return m.rowName(e) == kind+" "+name })
	if i >= 0 {
		m.items.SelectRow(m.items.RowAtIndex(i))
	}
}

// widgetPages are what there is to read about w.
func widgetPages(w manage.Widget) []manage.Page {
	return manage.WidgetPages(w)
}
