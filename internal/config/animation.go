package config

import "fmt"

// Animation is how what changes in spot moves (#93). Without the table, here
// or in daemon.toml, nothing does.
type Animation struct {
	Style    string `toml:"style"`    // slide (default) | fade | none
	Duration *int   `toml:"duration"` // ms (default 150, 0 = off)
}

const animationMost = 2000 // ms

func (a *Animation) check() error {
	if a == nil {
		return nil
	}
	switch a.Style {
	case "", "slide", "fade", "none":
	default:
		return fmt.Errorf("animation.style: unknown style %q (want \"slide\", \"fade\" or \"none\")", a.Style)
	}
	if a.Duration != nil && (*a.Duration < 0 || *a.Duration > animationMost) {
		return fmt.Errorf("animation.duration = %d: must be 0-%d (ms)", *a.Duration, animationMost)
	}
	return nil
}

// Over is the animation of a dialog: what it says itself, key by key, over what
// daemon.toml says. nil is none.
func (a *Animation) Over(def *Animation) *Animation {
	if a == nil && def == nil {
		return nil
	}
	ms := 150
	out := Animation{Style: "slide", Duration: &ms}
	for _, from := range []*Animation{def, a} {
		if from == nil {
			continue
		}
		if from.Style != "" {
			out.Style = from.Style
		}
		if from.Duration != nil {
			ms = *from.Duration
		}
	}
	if out.Style == "none" || ms == 0 {
		return nil
	}
	return &out
}
