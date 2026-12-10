package ui

// Switch rows of a menu: flipping one applies it and the menu stays. A position
// is only shown once it has been read; one that cannot be read is shown as
// unknown, never as what it was before.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// switchKey names a switch: an entry of a page, or a mod's row of it by its key.
type switchKey struct {
	page string
	at   int
	key  string
}

type menuSwitch struct{ on, known, busy, reading, failed bool }

type menuSwitches struct {
	d      *dialog
	cfg    *config.Config
	env    []string
	dir    string
	mods   config.ModSource
	states map[switchKey]*menuSwitch

	say     func(string)
	redraw  func() // the rows on screen show their switch again
	refetch func() // a mod's rows are asked for anew
}

func (s *menuSwitches) is(r menuRow) bool {
	if r.given == nil {
		return r.entry.State != ""
	}
	return r.given.State != nil && s.cfg.Pages[r.page].Call != ""
}

func (s *menuSwitches) of(r menuRow) *menuSwitch {
	k := switchKey{page: r.page, at: r.at}
	if r.given != nil {
		k = switchKey{page: r.page, at: -1, key: r.given.Key}
	}
	v := s.states[k]
	if v == nil {
		v = &menuSwitch{}
		s.states[k] = v
	}
	return v
}

// position is what to show of a switch.
func (s *menuSwitches) position(r menuRow) (on, known, busy bool) {
	v := s.of(r)
	if r.given != nil && !v.busy { // the mod said it with the row
		return *r.given.State, true, false
	}
	return v.on, v.known, v.busy
}

func entryItem(e config.Entry) config.Item {
	return config.Item{Type: "switch", On: e.On, Off: e.Off}
}

// run runs a switch's command, off the main loop.
func (s *menuSwitches) run(cmd, value string, done func(stdout, stderr string, status int)) {
	env := append(slices.Clip(withoutEnv(s.env, "SPOT_BACK")), "SPOT_VALUE="+value)
	go func() {
		stdout, stderr, status := runBounded(s.cfg.Check, cmd, env, s.dir, 10*time.Second)
		coreglib.IdleAdd(func() {
			if !s.d.done {
				done(stdout, stderr, status)
			}
		})
	}()
}

// read asks for the positions of the rows that have none.
func (s *menuSwitches) read(rows []menuRow) {
	for _, r := range rows {
		if r.given != nil || !s.is(r) {
			continue
		}
		v := s.of(r)
		if v.known || v.busy || v.reading || v.failed {
			continue
		}
		v.reading = true
		it, e := entryItem(r.entry), r.entry
		s.run(fill(e.State, "", "", ""), "", func(stdout, stderr string, status int) {
			v.reading = false
			if v.busy {
				return
			}
			on, ok := it.ParseSwitch(stdout)
			if status != 0 || !ok {
				v.known, v.failed = false, true
				why := strings.TrimSpace(stderr)
				if why == "" {
					why = fmt.Sprintf("%q is no position of a switch", config.LastLine(stdout))
				}
				s.say(config.WithoutIcon(e.Label) + ": unknown: " + why)
			} else {
				v.on, v.known = on, true
			}
			s.redraw()
		})
	}
}

// forget drops what was read: a page entered again, or something was changed,
// which may well have changed another.
func (s *menuSwitches) forget() {
	for _, v := range s.states {
		if !v.busy && !v.reading {
			v.known, v.failed = false, false
		}
	}
}

// flip changes a switch. shown are the rows on screen, to read again after.
func (s *menuSwitches) flip(r menuRow, shown func() []menuRow) {
	v := s.of(r)
	if v.busy || v.reading {
		return
	}
	s.say("")
	if r.given != nil {
		p := s.cfg.Pages[r.page]
		if strings.HasPrefix(r.given.Key, "-") && !p.AllowLeadingDash {
			s.say(fmt.Sprintf("%q starts with a dash and would be read as an option (allow_leading_dash = true if that is meant)", r.given.Key))
			return
		}
		if s.mods == nil {
			s.say("mods are not available here")
			return
		}
		v.on, v.busy = !*r.given.State, true
		value := "false"
		if v.on {
			value = "true"
		}
		s.redraw()
		go func(key string) {
			err := s.mods.Call(p.Call, []string{key, value})
			coreglib.IdleAdd(func() {
				if s.d.done {
					return
				}
				v.busy = false
				s.refetch() // what it is now is the mod's to say
				if err != nil {
					// It did not happen: the row shows again what the mod last
					// said at once, also while, or if, asking it again fails;
					// and why stays (asked again, the rows clear what was said
					// before the asking, not this).
					s.say(err.Error())
					s.redraw()
				}
			})
		}(r.given.Key)
		return
	}
	if !v.known { // what it is now is not known: ask again rather than guess
		v.failed = false
		s.read([]menuRow{r})
		return
	}
	it, e := entryItem(r.entry), r.entry
	v.on, v.busy = !v.on, true
	value := it.OffValue()
	if v.on {
		value = it.OnValue()
	}
	s.redraw()
	s.run(fill(e.OnChange, "", "", value), value, func(_, stderr string, status int) {
		v.busy = false
		if status != 0 {
			v.on = !v.on // it did not happen
			if stderr = strings.TrimSpace(stderr); stderr == "" {
				stderr = "command failed"
			}
			s.say(stderr)
		}
		s.forget()
		s.read(shown())
		s.redraw()
	})
}

// classes marks w with where the switch stands.
func (s *menuSwitches) classes(w gtk.Widgetter, r menuRow) {
	is := s.is(r)
	var on, known, busy bool
	if is {
		on, known, busy = s.position(r)
	}
	classOn(w, "spot-on", is && known && on)
	classOn(w, "spot-unknown", is && !known)
	classOn(w, "spot-busy", is && busy)
}

// mark is the switch drawn at the end of a row, in the entry's look. The row
// takes the clicks and the search keeps the keyboard.
func (s *menuSwitches) mark(r menuRow) gtk.Widgetter {
	on, known, _ := s.position(r)
	look := r.entry.Look
	if look == "" {
		look = "switch"
	}
	var w gtk.Widgetter
	switch {
	case !known:
		w = gtk.NewLabel("…")
	case look == "checkbox":
		cb := gtk.NewCheckButton()
		cb.SetActive(on)
		w = cb
	case look == "button":
		text := "Off"
		if on {
			text = "On"
		}
		btn := gtk.NewToggleButtonWithLabel(text)
		btn.SetActive(on)
		w = btn
	default:
		sw := gtk.NewSwitch()
		sw.SetActive(on)
		sw.AddCSSClass("spot-row-switch")
		w = sw
	}
	base := gtk.BaseWidget(w)
	base.AddCSSClass("spot-menu-switch")
	base.AddCSSClass("spot-switch-" + look)
	base.SetVAlign(gtk.AlignCenter)
	base.SetCanTarget(false)
	base.SetFocusable(false)
	return w
}
