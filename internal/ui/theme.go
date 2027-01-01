package ui

import (
	"log"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/theme"
)

// The theme lies over GTK's look and spot's defaults, and under spot.css and a
// config's style, which are at the application's priority (#102).
const themePriority = gtk.STYLE_PROVIDER_PRIORITY_APPLICATION - 1

const themeEvery = 500 // ms

// followTheme puts the theme in use on the display, and another when the user
// switches, while what is shown stays up.
func followTheme() {
	var loaded *gtk.CSSProvider
	name := theme.None
	look := func() {
		now := theme.Current()
		if now == name {
			return
		}
		name = now
		display := gdk.DisplayGetDefault()
		if loaded != nil {
			gtk.StyleContextRemoveProviderForDisplay(display, loaded)
			loaded = nil
		}
		if now == theme.None {
			return
		}
		t, err := theme.Load(now)
		if err != nil {
			log.Printf("theme: %v", err)
			return
		}
		loaded = gtk.NewCSSProvider()
		loaded.LoadFromString(t.CSS())
		gtk.StyleContextAddProviderForDisplay(display, loaded, uint(themePriority))
	}
	look()
	coreglib.TimeoutAdd(themeEvery, func() bool {
		look()
		return true
	})
}
