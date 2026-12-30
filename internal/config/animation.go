package config

import (
	"errors"
	"fmt"
	"strings"
)

// Animation is how what changes in spot moves (#93): what comes in, and what
// goes out. Its own keys are for both, [animation.in] and [animation.out] for
// one. Without any of these, here or in daemon.toml, nothing moves.
type Animation struct {
	Style    string `toml:"style"`    // slide (default) | slide-up | slide-down | zoom | fade | custom | none
	Duration *int   `toml:"duration"` // ms (default 150, 0 = off)
	// style = "custom": the CSS that what comes in starts from, and the one
	// for going back (default: the same). What goes out ends at them.
	From string        `toml:"from"`
	Back string        `toml:"back"`
	In   *AnimationIn  `toml:"in"`
	Out  *AnimationOut `toml:"out"`
}

// AnimationIn is [animation.in]: what comes in, key by key over [animation].
type AnimationIn struct {
	Style    string `toml:"style"`
	Duration *int   `toml:"duration"`
	From     string `toml:"from"` // style = "custom": what it starts from
	Back     string `toml:"back"` // the same going back (default: from)
}

// AnimationOut is [animation.out]: what goes out.
type AnimationOut struct {
	Style    string `toml:"style"`
	Duration *int   `toml:"duration"`
	To       string `toml:"to"`   // style = "custom": what it ends at
	Back     string `toml:"back"` // the same going back or closing (default: to)
}

// Moves is what Animation and daemon.toml come to for a dialog.
type Moves struct{ In, Out Move }

// Move is one way of moving. The zero value is not moving.
type Move struct {
	Style string
	MS    int
	// style = "custom": the CSS to start from (in) or end at (out), going on
	// and going back.
	Forward, Back string
}

// On reports whether there is any moving.
func (m Move) On() bool { return m.MS > 0 }

const animationMost = 2000 // ms

func (a *Animation) check() error {
	if a == nil {
		return nil
	}
	if err := checkMove("animation", "from", a.Style, a.Duration, a.From, a.Back); err != nil {
		return err
	}
	if in := a.In; in != nil {
		if err := checkMove("animation.in", "from", in.Style, in.Duration, in.From, in.Back); err != nil {
			return err
		}
	}
	if out := a.Out; out != nil {
		return checkMove("animation.out", "to", out.Style, out.Duration, out.To, out.Back)
	}
	return nil
}

// checkMove checks one table; key is what its custom CSS is written under.
func checkMove(table, key, style string, ms *int, css, back string) error {
	switch style {
	case "", "slide", "slide-up", "slide-down", "zoom", "fade", "custom", "none":
	default:
		return fmt.Errorf("%s.style: unknown style %q (want \"slide\", \"slide-up\", \"slide-down\", \"zoom\", \"fade\", \"custom\" or \"none\")", table, style)
	}
	if ms != nil && (*ms < 0 || *ms > animationMost) {
		return fmt.Errorf("%s.duration = %d: must be 0-%d (ms)", table, *ms, animationMost)
	}
	switch {
	case style == "custom" && strings.TrimSpace(css) == "":
		return fmt.Errorf("%s.%s: style = \"custom\" needs the CSS", table, key)
	case style != "custom" && (css != "" || back != ""):
		return errors.New(table + "." + key + " and " + table + ".back only apply to style = \"custom\"")
	// They are put inside a rule of spot's own, which they must not end.
	case strings.ContainsAny(css+back, "{}@"):
		return errors.New(table + "." + key + " and " + table + ".back are CSS declarations: no {, } or @")
	}
	return nil
}

// Resolve is how a dialog moves: what it says itself over what daemon.toml
// says, and in each the table of one way over the keys for both.
func (a *Animation) Resolve(def *Animation) Moves {
	var in, out side
	for _, from := range []*Animation{def, a} {
		if from == nil {
			continue
		}
		// A table of one way alone says nothing of the other.
		both := from.Style != "" || from.Duration != nil || from.In == nil && from.Out == nil
		if both {
			in.on, out.on = true, true
			in.take(from.Style, from.Duration, from.From, from.Back)
			ends := from.Back
			if ends == "" {
				ends = from.From
			}
			// Going on, it goes out the way it would come back.
			out.take(from.Style, from.Duration, ends, from.From)
		}
		if t := from.In; t != nil {
			in.on = true
			in.take(t.Style, t.Duration, t.From, t.Back)
		}
		if t := from.Out; t != nil {
			out.on = true
			out.take(t.Style, t.Duration, t.To, t.Back)
		}
	}
	return Moves{In: in.move(), Out: out.move()}
}

// side is one way while its tables are gone through.
type side struct {
	on            bool
	style         string
	ms            *int
	forward, back string
}

func (s *side) take(style string, ms *int, forward, back string) {
	if style != "" { // its CSS is part of it
		s.style, s.forward, s.back = style, forward, back
	}
	if ms != nil {
		s.ms = ms
	}
}

func (s *side) move() Move {
	m := Move{Style: s.style, MS: 150, Forward: s.forward, Back: s.back}
	if m.Style == "" {
		m.Style = "slide"
	}
	if s.ms != nil {
		m.MS = *s.ms
	}
	if m.Back == "" {
		m.Back = m.Forward
	}
	if !s.on || m.Style == "none" || m.MS == 0 {
		return Move{}
	}
	return m
}
