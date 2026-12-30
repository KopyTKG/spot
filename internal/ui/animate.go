package ui

// What changes comes in moving, where a config or daemon.toml asks for it
// (#93). Only what is coming in moves: it is in place and has the keyboard from
// the start, so nothing typed waits for it, and what was there is gone at once,
// with its stylesheet.

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// What can come in: the next thing, or the one gone back to.
const (
	enterForward = "forward"
	enterBack    = "back"
)

// enterCSS is the classes enter gives. Each direction has two, a and b, with
// animations of their own names: GTK starts an animation again only when its
// name changes, and a widget that stays may come in many times.
func enterCSS(a *config.Animation) string {
	if a == nil {
		return ""
	}
	var css strings.Builder
	for _, way := range []struct{ name, from string }{{enterForward, "32px"}, {enterBack, "-32px"}} {
		move := ""
		if a.Style == "slide" {
			move = " transform: translateX(" + way.from + ");"
		}
		for _, turn := range []string{"a", "b"} {
			name := "spot-enter-" + way.name + "-" + turn
			fmt.Fprintf(&css, "@keyframes %s { from { opacity: 0;%s } }\n.%s { animation: %s %dms ease-out; }\n",
				name, move, name, name, *a.Duration)
		}
	}
	return css.String()
}

// enter moves w in.
func enter(w gtk.Widgetter, way string) {
	widget := gtk.BaseWidget(w)
	turn := "a"
	for _, class := range widget.CSSClasses() {
		if strings.HasPrefix(class, "spot-enter-") {
			widget.RemoveCSSClass(class)
			if strings.HasSuffix(class, "-a") {
				turn = "b"
			}
		}
	}
	widget.AddCSSClass("spot-enter-" + way + "-" + turn)
}

// setAnimation loads the classes for the dialog being shown.
func (s *Shell) setAnimation(a *config.Animation) {
	css := enterCSS(a)
	if s.motion == nil {
		if css == "" {
			return
		}
		s.motion = gtk.NewCSSProvider()
		gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), s.motion, uint(gtk.STYLE_PROVIDER_PRIORITY_SETTINGS))
	}
	s.motion.LoadFromString(css)
}

// grow takes an image to the size wanted, over the dialog's animation time.
// want is asked again at each frame, as a list reuses its rows. Without an
// animation the size is set at once.
func grow(img *gtk.Image, a *config.Animation, span int, growing *bool, want func() int) {
	// GTK's own setting, which it keeps to by itself for the other movement.
	on, _ := gtk.SettingsGetDefault().ObjectProperty("gtk-enable-animations").(bool)
	if a == nil || !on || !img.Mapped() {
		img.SetPixelSize(want())
		return
	}
	if *growing {
		return
	}
	*growing = true
	last := int64(0)
	left := 0.0
	img.AddTickCallback(func(_ gtk.Widgetter, clock gdk.FrameClocker) bool {
		now := gdk.BaseFrameClock(clock).FrameTime() // µs
		if last == 0 {
			last = now
			return true
		}
		left += float64(span) * float64(now-last) / float64(*a.Duration*1000)
		last = now
		size, to := img.PixelSize(), want()
		step := int(left)
		left -= float64(step)
		if size < to {
			size = min(to, size+step)
		} else {
			size = max(to, size-step)
		}
		img.SetPixelSize(size)
		*growing = size != to
		return *growing
	})
}
