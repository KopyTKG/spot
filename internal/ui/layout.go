package ui

import (
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

// placeRoot puts the dialog where the config says; in a window it has all of it.
func placeRoot(root *gtk.Box, cfg *config.Config) {
	if cfg.Window {
		root.SetSizeRequest(-1, -1) // the window's to start with (inWindow), not its least
		return
	}
	if cfg.Widget() { // its surface is its size, and is placed as a whole
		return
	}
	h, v := config.ParseAnchor(cfg.Anchor)
	root.SetHAlign([]gtk.Align{gtk.AlignCenter, gtk.AlignStart, gtk.AlignEnd}[h])
	root.SetVAlign([]gtk.Align{gtk.AlignCenter, gtk.AlignStart, gtk.AlignEnd}[v])
	t, b, l, r := config.PlacementMargins(h, v, cfg.MarginTop, cfg.MarginBottom, cfg.MarginLeft, cfg.MarginRight, cfg.OffsetX, cfg.OffsetY)
	root.SetMarginTop(t)
	root.SetMarginBottom(b)
	root.SetMarginStart(l)
	root.SetMarginEnd(r)
}

// editingLine puts first in root that the config's setup is in editing mode,
// and until when (#58): every dialog and menu of it says so.
func editingLine(root *gtk.Box, cfg *config.Config) {
	if cfg.Editing == "" {
		return
	}
	guardBuiltIn()
	l := gtk.NewLabel(cfg.Editing)
	l.AddCSSClass("spot-editing")
	l.SetXAlign(0)
	l.SetWrap(true)
	root.Append(l)
}

// placeError puts the line that says what went wrong last in root. In a window
// it goes under the head instead: the window keeps its size, so that a line
// more at the end would be where nobody sees it.
func placeError(root *gtk.Box, line *gtk.Label, head gtk.Widgetter, cfg *config.Config) {
	if cfg.Window {
		root.InsertChildAfter(line, head)
		return
	}
	root.Append(line)
}
