package ui

// What a menu row is set to now, shown after its label (#85): a command's last
// line (value_run) or a mod's or a backend's value (value_from). It is read when
// the row is shown, again on F5 and when the menu comes back from what a row
// opened; a mod's value is followed while its page is shown. A value that
// cannot be read shows "…", never what it was before.

import (
	"log"
	"slices"
	"strings"
	"time"
	"unicode"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// valueWait is how long value_run may take.
const valueWait = 10 * time.Second

type menuValue struct {
	text    string
	known   bool
	reading bool
	failed  bool // read and could not be: not read again until forgotten
	turn    int  // only the newest reading counts
}

type menuValues struct {
	d      *dialog
	cfg    *config.Config
	env    []string
	dir    string
	mods   config.ModSource
	states map[switchKey]*menuValue
	stop   func() // ends the following of the page shown

	say    func(string)
	redraw func()
}

func newMenuValues(d *dialog, cfg *config.Config, env []string, dir string, mods config.ModSource) *menuValues {
	v := &menuValues{d: d, cfg: cfg, env: env, dir: dir, mods: mods, states: map[switchKey]*menuValue{}}
	d.hooks = append(d.hooks, func() { v.follow("") })
	return v
}

// is reports whether the row shows a value.
func (s *menuValues) is(r menuRow) bool {
	return r.given == nil && (r.entry.ValueRun != "" || r.entry.ValueFrom != "")
}

func (s *menuValues) of(r menuRow) *menuValue {
	k := switchKey{page: r.page, at: r.at}
	v := s.states[k]
	if v == nil {
		v = &menuValue{}
		s.states[k] = v
	}
	return v
}

// text is what to show: the value, or "…" while it is not known.
func (s *menuValues) text(r menuRow) (string, bool) {
	v := s.of(r)
	if !v.known {
		return "…", false
	}
	return v.text, true
}

// shown makes a value fit a row: its last line, without control characters.
func shown(out string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, config.LastLine(out)))
}

// read reads the values of the rows that have none.
func (s *menuValues) read(rows []menuRow) {
	for _, r := range rows {
		if !s.is(r) {
			continue
		}
		v := s.of(r)
		if v.known || v.reading || v.failed {
			continue
		}
		v.reading = true
		v.turn++
		turn, e := v.turn, r.entry
		done := func(text, why string) {
			if s.d.done || turn != v.turn {
				return
			}
			v.reading = false
			if why != "" {
				v.known, v.failed = false, true
				s.say(config.WithoutIcon(e.Label) + ": unknown: " + why)
			} else {
				v.text, v.known = text, true
			}
			s.redraw()
		}
		if e.ValueFrom != "" {
			s.get(e.ValueFrom, done)
			continue
		}
		env := slices.Clip(withoutEnv(s.env, "SPOT_BACK"))
		check, dir := s.cfg.Check, s.dir
		go func() {
			stdout, stderr, status := runBounded(check, e.ValueRun, env, dir, valueWait)
			coreglib.IdleAdd(func() {
				why := ""
				if status != 0 {
					if why = strings.TrimSpace(stderr); why == "" {
						why = "value_run failed"
					}
				}
				done(shown(stdout), why)
			})
		}()
	}
}

// get reads a mod's value, off the main loop.
func (s *menuValues) get(full string, done func(text, why string)) {
	if s.mods == nil {
		done("", "mods are not available here")
		return
	}
	go func() {
		raw, warning, err := s.mods.Get(full)
		failed := ""
		if err != nil {
			failed = err.Error()
		}
		coreglib.IdleAdd(func() { done(modText(raw, warning, failed)) })
	}()
}

// modText is a mod's value as a row shows it, or why there is none: an old
// value is no value.
func modText(raw []byte, warning, failed string) (text, why string) {
	switch {
	case failed != "":
		return "", failed
	case warning != "":
		return "", warning
	}
	v, err := config.Scalar(raw)
	if err != nil {
		return "", err.Error()
	}
	return shown(v), ""
}

// forget drops what was read, so it is read again: a page entered again, F5,
// or the menu back from what a row opened, which may have changed it.
func (s *menuValues) forget() {
	for _, v := range s.states {
		v.turn++ // a reading under way may be of before: it does not count
		v.known, v.failed, v.reading = false, false, false
	}
}

// follow follows the mod values of the entries of a page, where the mods can
// tell of them as they change; "" stops.
func (s *menuValues) follow(page string) {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	w, ok := s.mods.(config.ModWatcher)
	if !ok {
		return
	}
	p := s.cfg.Pages[page]
	if p == nil {
		return
	}
	quit := make(chan struct{})
	for i, e := range p.Entry {
		r := menuRow{entry: e, page: page, at: i}
		if !s.is(r) || e.ValueFrom == "" {
			continue
		}
		v, full := s.of(r), r.entry.ValueFrom
		go func() {
			updates, stop, err := w.Watch(full)
			if err != nil { // F5 still reads it
				log.Printf("menu: not following %s: %v", full, err)
				return
			}
			defer stop()
			for {
				select {
				case <-quit:
					return
				case u := <-updates:
					coreglib.IdleAdd(func() {
						select {
						case <-quit:
							return
						default:
						}
						if s.d.done {
							return
						}
						text, why := modText(u.Result, u.Warning, u.Err)
						v.turn++ // what is being read now is older than this
						v.reading, v.failed = false, why != ""
						v.text, v.known = text, why == ""
						s.redraw()
					})
				}
			}
		}()
	}
	s.stop = func() { close(quit) }
}

// mark is the value drawn after a row's label.
func (s *menuValues) mark(r menuRow) gtk.Widgetter {
	text, known := s.text(r)
	l := gtk.NewLabel(text)
	l.AddCSSClass("spot-menu-value")
	classOn(l, "spot-unknown", !known)
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetMaxWidthChars(30)
	l.SetXAlign(1)
	l.SetCanTarget(false)
	return l
}
