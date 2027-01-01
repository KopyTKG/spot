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
	shown, said := "", ""
	look := func() {
		// By what it says, not by its name: a theme may be installed anew.
		css := ""
		if name := theme.Current(); name != theme.None {
			t, err := theme.Load(name)
			switch {
			case err == nil:
				css = t.CSS()
			case err.Error() != said:
				said = err.Error()
				log.Printf("theme: %v", err)
			}
		}
		if css == shown {
			return
		}
		shown = css
		display := gdk.DisplayGetDefault()
		if loaded != nil {
			gtk.StyleContextRemoveProviderForDisplay(display, loaded)
			loaded = nil
		}
		if css == "" {
			return
		}
		loaded = gtk.NewCSSProvider()
		loaded.LoadFromString(css)
		gtk.StyleContextAddProviderForDisplay(display, loaded, uint(themePriority))
	}
	look()
	// A button or an entry of this process switches on another goroutine.
	theme.Used = func() {
		coreglib.IdleAdd(func() { look() })
	}
	coreglib.TimeoutAdd(themeEvery, func() bool {
		look()
		return true
	})
}
