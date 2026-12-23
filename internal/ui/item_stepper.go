package ui

import (
	"math"
	"strings"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// stepWait is how long a live stepper waits after a step before it applies the
// number: holding a key, or clicking + quickly, runs on_change once.
const stepWait = 250 // ms

// stepper is a number with − and + beside it (#84). The number can be typed
// too: it is checked against min and max when Enter is pressed or the keyboard
// leaves it.
type stepper struct {
	b      *builder
	item   config.Item
	entry  *gtk.Entry
	value  float64
	lo, hi float64
	// changed is told of a new number from the user; nil without a command.
	changed func()
}

func (b *builder) stepper(item config.Item, row *gtk.Box) {
	lo, hi := item.StepperBounds()
	s := &stepper{b: b, item: item, entry: gtk.NewEntry(), value: item.StepperDefault(), lo: lo, hi: hi}
	box := gtk.NewBox(gtk.OrientationHorizontal, 4)
	box.AddCSSClass("spot-stepper")
	button := func(text, class string, by float64) *gtk.Button {
		bt := gtk.NewButtonWithLabel(text)
		bt.AddCSSClass(class)
		bt.SetFocusOnClick(false)
		bt.SetCanFocus(false) // Tab goes to the number, not past two buttons
		b.d.hook(bt, bt.ConnectClicked(func() { s.step(by) }))
		return bt
	}
	down, up := button("−", "spot-stepper-down", -1), button("+", "spot-stepper-up", 1)
	s.entry.AddCSSClass("spot-stepper-value")
	s.entry.SetHExpand(true)
	s.entry.SetInputPurpose(gtk.InputPurposeNumber)
	box.Append(down)
	box.Append(s.entry)
	box.Append(up)
	row.Append(box)
	s.show()

	// The keyboard leaving takes what was typed, or puts the number back.
	leave := gtk.NewEventControllerFocus()
	b.d.hook(leave, leave.ConnectLeave(func() {
		if !s.take() {
			s.show()
		}
	}))
	s.entry.AddController(leave)
	b.values[item.ID] = func() string { return config.FormatNumber(s.value) }
	if item.State != "" || item.OnChange != "" || item.From != "" || item.Call != "" {
		s.live()
	}
	b.steppers = append(b.steppers, s)
	b.focus(s.entry)
}

// text is the number as it is shown: in format.
func (s *stepper) text(v float64) string {
	n := config.FormatNumber(v)
	if s.item.Format == "" {
		return n
	}
	return strings.Replace(s.item.Format, "{value}", n, 1)
}

func (s *stepper) show() {
	s.entry.SetText(s.text(s.value))
	s.entry.RemoveCSSClass("spot-invalid")
}

// typed is the number in the text, without format's words around it.
func (s *stepper) typed() (float64, bool) {
	t := strings.TrimSpace(s.entry.Text())
	if pre, post, ok := strings.Cut(s.item.Format, "{value}"); ok {
		t = strings.TrimSuffix(strings.TrimPrefix(t, strings.TrimSpace(pre)), strings.TrimSpace(post))
	}
	v, ok := parseNumber(strings.TrimSpace(t))
	return v, ok && v >= s.lo && v <= s.hi
}

// take makes what was typed the number. It reports false for text that is not
// a number within the bounds, and marks it.
func (s *stepper) take() bool {
	if s.entry.Text() == s.text(s.value) {
		return true
	}
	v, ok := s.typed()
	if !ok {
		s.entry.AddCSSClass("spot-invalid")
		return false
	}
	s.set(v)
	return true
}

// step moves the number by so many steps, from what is typed if that is one.
func (s *stepper) step(by float64) {
	from := s.value
	if v, ok := s.typed(); ok {
		from = v
	}
	st := s.item.StepValue()
	s.set(math.Min(math.Max(roundTo(from+by*st, st), s.lo), s.hi))
}

func (s *stepper) set(v float64) {
	changed := v != s.value
	s.value = v
	s.show()
	if changed && s.changed != nil {
		s.changed()
	}
}

// key takes the stepper's keys while it has the keyboard: + and − step, Page
// Up and Page Down ten steps. Up and Down go to the next item, as off a slider,
// so that Down alone reaches every item. Once something is typed, + and − are
// part of it (a sign). Enter takes what was typed; it goes on to the dialog's
// Enter, and submits, unless that made a change applied at once.
func (s *stepper) key(keyval uint, state gdk.ModifierType) bool {
	if state&(gdk.ControlMask|gdk.AltMask) != 0 {
		return false
	}
	typing := s.entry.Text() != s.text(s.value)
	switch keyval {
	case gdk.KEY_Page_Up, gdk.KEY_KP_Page_Up:
		s.step(10)
	case gdk.KEY_Page_Down, gdk.KEY_KP_Page_Down:
		s.step(-10)
	case gdk.KEY_plus, gdk.KEY_KP_Add, gdk.KEY_minus, gdk.KEY_KP_Subtract:
		if typing {
			return false
		}
		if keyval == gdk.KEY_plus || keyval == gdk.KEY_KP_Add {
			s.step(1)
		} else {
			s.step(-1)
		}
	case gdk.KEY_Return, gdk.KEY_KP_Enter:
		was := s.value
		if !s.take() {
			return true
		}
		return s.value != was && s.changed != nil
	default:
		return false
	}
	return true
}

// stepperFor is the stepper that has the keyboard, or nil.
func (b *builder) stepperFor(focus gtk.Widgetter) *stepper {
	if focus == nil {
		return nil
	}
	w := gtk.BaseWidget(focus)
	for _, s := range b.steppers {
		if w.IsAncestor(s.entry) || s.entry.HasFocus() {
			return s
		}
	}
	return nil
}

// live makes a stepper with state, on_change, from or call apply its number at
// once, and show the number read.
func (s *stepper) live() {
	b, item := s.b, s.item
	c := &control{b: b, item: item, value: config.FormatNumber(s.value)}
	c.read = func(out string) (string, bool) {
		v, ok := parseNumber(config.LastLine(out))
		return config.FormatNumber(v), ok
	}
	c.show = func(v string) {
		if n, ok := parseNumber(v); ok {
			typing := s.entry.Text() != s.text(s.value) // what is being typed stays
			s.value = n
			if !typing {
				s.show()
			}
		}
	}
	c.busy = func(busy bool) { classOn(s.entry, "spot-busy", busy) }
	b.modControl(c, s.entry, s.entry)

	var pending coreglib.SourceHandle
	cancel := func() {
		if pending != 0 {
			coreglib.SourceRemove(pending)
			pending = 0
		}
	}
	b.d.hooks = append(b.d.hooks, cancel)
	c.holding = func() bool { return pending != 0 }
	s.changed = func() {
		cancel()
		c.reads++ // or a read already under way would put the old number back
		pending = coreglib.TimeoutAdd(stepWait, func() bool {
			pending = 0
			c.set(config.FormatNumber(s.value))
			return false
		})
	}
	b.keepRead(c)
}
