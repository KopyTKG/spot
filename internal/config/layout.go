package config

import (
	"errors"
	"fmt"
	"strings"
)

type hAlign int

type vAlign int

const (
	hCenter hAlign = iota
	hStart
	hEnd
)

const (
	vCenter vAlign = iota
	vStart
	vEnd
)

// The alignments ParseAnchor gives, for who places a surface by its edges.
const (
	HAlignStart = hStart
	HAlignEnd   = hEnd
	AlignStart  = vStart
	AlignEnd    = vEnd
)

// ParseAnchor reads "top right" style anchors; unknown words are ignored.
func ParseAnchor(anchor string) (hAlign, vAlign) {
	h, v := hCenter, vCenter
	for _, part := range strings.Fields(strings.ToLower(anchor)) {
		switch part {
		case "top":
			v = vStart
		case "bottom":
			v = vEnd
		case "left":
			h = hStart
		case "right":
			h = hEnd
		}
	}
	return h, v
}

// PlacementMargins turns margins and offsets into the four GTK margins of the
// dialog, for its alignment. An offset moves the dialog from its anchor: right /
// down when positive. Margins cannot be negative in GTK, so a shift toward an edge
// is the margin on that side growing, a shift away from it the margin shrinking
// (never below zero). On a centred axis the dialog sits in the middle of what the
// margins leave free, so shifting by n px takes a margin difference of 2n.
func PlacementMargins(h hAlign, v vAlign, top, bottom, left, right, ox, oy int) (t, b, l, r int) {
	t, b, l, r = top, bottom, left, right
	switch h {
	case hStart:
		l += ox
	case hEnd:
		r -= ox
	default:
		if ox > 0 {
			l += 2 * ox
		} else {
			r += -2 * ox
		}
	}
	switch v {
	case vStart:
		t += oy
	case vEnd:
		b -= oy
	default:
		if oy > 0 {
			t += 2 * oy
		} else {
			b += -2 * oy
		}
	}
	return max(t, 0), max(b, 0), max(l, 0), max(r, 0)
}

// ValidLayer reports whether layer names a layer a dialog may be shown on:
// top, under fullscreen windows, or overlay, above them. "" is the default.
func ValidLayer(layer string) bool {
	return layer == "" || layer == "top" || layer == "overlay"
}

func (c *Config) checkWidget() error {
	if c.Layer != "" && c.Layer != "bottom" && c.Layer != "background" && !ValidLayer(c.Layer) {
		return fmt.Errorf("layer: unknown layer %q (want \"top\", \"overlay\", \"bottom\" or \"background\")", c.Layer)
	}
	if err := c.checkPlacement(); err != nil {
		return err
	}
	if !c.Widget() {
		if !ValidLayer(c.Layer) {
			return fmt.Errorf("layer: unknown layer %q (want \"top\", \"overlay\", \"bottom\" or \"background\")", c.Layer)
		}
		if c.Monitor != "" {
			return errors.New("monitor only applies to a widget (placement, or layer = \"bottom\" or \"background\")")
		}
		return nil
	}
	switch {
	case c.Window:
		return errors.New("a widget is no window")
	case c.HasPassword():
		return errors.New("a widget cannot ask for a password")
	case c.IsMenu():
		return errors.New("a menu cannot be a widget")
	case c.Keyboard != "" && ParseKeyboard(c.Keyboard) == "exclusive":
		return errors.New("a widget does not take the keyboard: keyboard = \"none\" (default) or \"on-demand\"")
	case c.Submit.Stdout != "" || c.Submit.Format != "":
		return errors.New("a widget has no caller to print to: no submit.stdout or submit.format (use submit.exec)")
	}
	for _, it := range c.Items {
		for _, t := range it.Tiles {
			if t.Dialog != "" {
				return fmt.Errorf("item %q: a widget's tile opens no dialog (dialog)", it.ID)
			}
		}
	}
	return nil
}

// ParseKeyboard normalises the layer-shell keyboard mode.
func ParseKeyboard(mode string) string {
	switch m := strings.ToLower(strings.TrimSpace(mode)); m {
	case "none":
		return "none"
	case "on-demand", "ondemand":
		return "on-demand"
	default:
		return "exclusive"
	}
}
