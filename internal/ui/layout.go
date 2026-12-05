package ui

import (
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func placeRoot(root *gtk.Box, cfg *config.Config) {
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
