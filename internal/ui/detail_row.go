package ui

import (
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// A row with details: the name, and what there is to say of it under it. It
// takes the classes of an application's row, so a theme dresses both.
func detailRow(ck *checks, li *gtk.ListItem) *gtk.Box {
	box := gtk.NewBox(gtk.OrientationHorizontal, 12)
	box.AddCSSClass("spot-list-row")
	box.AddCSSClass("spot-app")
	box.AddCSSClass("spot-detail")
	text := gtk.NewBox(gtk.OrientationVertical, 0)
	text.AddCSSClass("spot-app-text")
	text.SetVAlign(gtk.AlignCenter)
	text.SetHExpand(true)
	for _, class := range []string{"spot-app-name", "spot-app-comment"} {
		l := gtk.NewLabel("")
		l.AddCSSClass(class)
		l.SetXAlign(0)
		l.SetEllipsize(pango.EllipsizeEnd)
		text.Append(l)
	}
	if ck != nil {
		box.Append(ck.box(li))
	}
	box.Append(text)
	return box
}

func bindDetailRow(child gtk.Widgetter, li *gtk.ListItem, ck *checks, line string) {
	box, ok := child.(*gtk.Box)
	if !ok {
		return
	}
	if cb, ok := box.FirstChild().(*gtk.CheckButton); ok && ck != nil {
		ck.show(cb, li)
	}
	text, ok := box.LastChild().(*gtk.Box)
	if !ok {
		return
	}
	name, detail, _ := strings.Cut(line, "\t")
	first := text.FirstChild().(*gtk.Label)
	first.SetText(name)
	second := first.NextSibling().(*gtk.Label)
	second.SetText(strings.ReplaceAll(detail, "\t", "  "))
	second.SetVisible(detail != "")
}
