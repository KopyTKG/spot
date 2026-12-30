package ui

// What changes moves in and out, where a config or daemon.toml asks for it
// (#93). What comes in is in place and has the keyboard from the start, so
// nothing typed waits for it. What was there is gone at once: what leaves is a
// still picture of it, which takes no input and keeps the look it had.

import (
	"fmt"
	"strings"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// The way of a change: on to the next thing, or back. What goes back, and what
// is closed, leaves the way it came.
const (
	enterForward = "forward"
	enterBack    = "back"
)

// enterCSS is the classes enter gives. Each direction has two, a and b, with
// animations of their own names: GTK starts an animation again only when its
// name changes, and a widget that stays may come in many times.
func enterCSS(m config.Move) string {
	if !m.On() {
		return ""
	}
	forward, back := styleStates(m.Style)
	if m.Style == "custom" {
		forward, back = m.Forward, m.Back
	}
	var css strings.Builder
	for _, way := range []struct{ name, from string }{{enterForward, forward}, {enterBack, back}} {
		for _, turn := range []string{"a", "b"} {
			name := "spot-enter-" + way.name + "-" + turn
			fmt.Fprintf(&css, "@keyframes %s { from { %s } }\n.%s { animation: %s %dms ease-out; }\n",
				name, way.from, name, name, m.MS)
		}
	}
	return css.String()
}

// leaveCSS is the classes of what goes out. A picture goes out once, so one of
// each direction will do.
func leaveCSS(m config.Move) string {
	if !m.On() {
		return ""
	}
	// Going on, it ends where coming back would start, and the other way round.
	back, forward := styleStates(m.Style)
	if m.Style == "custom" {
		forward, back = m.Forward, m.Back
	}
	var css strings.Builder
	for _, way := range []struct{ name, to string }{{enterForward, forward}, {enterBack, back}} {
		name := "spot-leave-" + way.name
		fmt.Fprintf(&css, "@keyframes %s { to { %s } }\n.%s { animation: %s %dms ease-in forwards; }\n",
			name, way.to, name, name, m.MS)
	}
	return css.String()
}

// styleStates is what a style's coming in starts from, going on and going back.
func styleStates(style string) (forward, back string) {
	moved := func(one, other string) (string, string) {
		return "opacity: 0; transform: " + one + ";", "opacity: 0; transform: " + other + ";"
	}
	switch style {
	case "slide":
		return moved("translateX(32px)", "translateX(-32px)")
	case "slide-up":
		return moved("translateY(32px)", "translateY(-32px)")
	case "slide-down":
		return moved("translateY(-32px)", "translateY(32px)")
	case "zoom":
		return moved("scale(0.92)", "scale(1.08)")
	}
	return "opacity: 0;", "opacity: 0;" // fade
}

// enter moves w in.
func enter(w gtk.Widgetter, way string) { comeIn(w, "spot-enter-"+way) }

// comeIn gives w the class of a coming in, the a or b it did not have last.
func comeIn(w gtk.Widgetter, name string) {
	widget := gtk.BaseWidget(w)
	turn := "a"
	for _, class := range widget.CSSClasses() {
		if strings.HasPrefix(class, "spot-enter-") || strings.HasPrefix(class, "spot-morph-") {
			widget.RemoveCSSClass(class)
			if strings.HasSuffix(class, "-a") {
				turn = "b"
			}
		}
	}
	widget.AddCSSClass(name + "-" + turn)
}

// morph is a card taking the place of one of another size: both are drawn
// from the old size to the new as one goes out and the other comes in.
type morph struct {
	oldW, oldH, newW, newH int
	x, y                   float64 // of the card, what stays put as it resizes: 0, 0.5 or 1
}

func (m morph) wanted() bool {
	return m.oldW > 0 && m.oldH > 0 && m.newW > 0 && m.newH > 0 &&
		(max(m.oldW-m.newW, m.newW-m.oldW) > 2 || max(m.oldH-m.newH, m.newH-m.oldH) > 2)
}

// morphCSS is the class of the card coming in, spot-morph-a or -b, and that of
// the picture going out, spot-morph-out. pad is how far the picture reaches
// past the card.
func morphCSS(in, out config.Move, m morph, padX, padY int) string {
	from, _ := styleStates(in.Style)
	_, to := styleStates(out.Style)
	// The size on top of what the style does.
	sized := func(state string, sx, sy float64) string {
		scale := fmt.Sprintf("scale(%.4f, %.4f)", sx, sy)
		if i := strings.Index(state, "transform: "); i >= 0 {
			return strings.Replace(state[i:], ";", " "+scale+";", 1) + " " + state[:i]
		}
		return state + " transform: " + scale + ";"
	}
	var css strings.Builder
	for _, turn := range []string{"a", "b"} {
		name := "spot-morph-" + turn
		fmt.Fprintf(&css, "@keyframes %s { from { %s } }\n.%s { animation: %s %dms ease-out; transform-origin: %g%% %g%%; }\n",
			name, sized(from, float64(m.oldW)/float64(m.newW), float64(m.oldH)/float64(m.newH)),
			name, name, in.MS, m.x*100, m.y*100)
	}
	fmt.Fprintf(&css, "@keyframes spot-morph-out { to { %s } }\n.spot-morph-out { animation: spot-morph-out %dms ease-out forwards; transform-origin: %gpx %gpx; }\n",
		sized(to, float64(m.newW)/float64(m.oldW), float64(m.newH)/float64(m.oldH)),
		in.MS, float64(padX)+m.x*float64(m.oldW), float64(padY)+m.y*float64(m.oldH))
	return css.String()
}

// morphing is what a dialog taking the place of the one shown resizes from and
// to; the zero morph where neither is a card to do it with.
func (s *Shell) morphing(next *dialog, cfg *config.Config) morph {
	in, out := cfg.Moves.In, s.moves.Out
	if !s.moving() || !in.On() || in.Style == "custom" || out.Style == "custom" || s.shown == next ||
		!s.shown.root.Mapped() || !s.shown.root.Visible() {
		return morph{}
	}
	old, ok := s.shown.root.ComputeBounds(s.shown.root)
	if !ok {
		return morph{}
	}
	root := next.root
	_, width, _, _ := root.Measure(gtk.OrientationHorizontal, -1)
	_, height, _, _ := root.Measure(gtk.OrientationVertical, width)
	m := morph{oldW: int(old.Width()), oldH: int(old.Height()),
		newW: width - root.MarginStart() - root.MarginEnd(),
		newH: height - root.MarginTop() - root.MarginBottom()}
	h, v := config.ParseAnchor(cfg.Anchor)
	m.x, m.y = 0.5, 0.5
	switch h {
	case config.HAlignStart:
		m.x = 0
	case config.HAlignEnd:
		m.x = 1
	}
	switch v {
	case config.AlignStart:
		m.y = 0
	case config.AlignEnd:
		m.y = 1
	}
	return m
}

// outside is how far past a card its picture reaches, for a shadow or a glow
// its stylesheet gives it.
const outside = 128

// depart lets a picture of w move out over the stage, where paint has been
// drawing w. Call it before w changes or goes.
func depart(stage *gtk.Overlay, paint *gtk.WidgetPaintable, w gtk.Widgetter, way string, ms int) {
	if stage == nil || paint == nil || !gtk.BaseWidget(w).Mapped() {
		return
	}
	bounds, ok := gtk.BaseWidget(w).ComputeBounds(stage)
	if !ok || bounds.Width() <= 0 || bounds.Height() <= 0 {
		return
	}
	drift(stage, paint.CurrentImage(), float32(bounds.X()), float32(bounds.Y()), bounds.Width(), bounds.Height(), "spot-leave-"+way, ms)
}

// departCard is depart for a whole dialog, with what its stylesheet draws
// around it: paint draws all that holds the card, and the card is cut out of
// that with room to spare.
func departCard(stage, holder *gtk.Overlay, paint *gtk.WidgetPaintable, card gtk.Widgetter, way string, ms int) (padX, padY int) {
	if stage == nil || holder == nil || paint == nil || !gtk.BaseWidget(card).Mapped() {
		return 0, 0
	}
	bounds, ok := gtk.BaseWidget(card).ComputeBounds(holder)
	if !ok || bounds.Width() <= 0 || bounds.Height() <= 0 {
		return 0, 0
	}
	all := paint.CurrentImage()
	width, height := all.IntrinsicWidth(), all.IntrinsicHeight()
	// As much on one side as on the other, so that it turns and grows around
	// the card's middle.
	x, y := int(bounds.X()), int(bounds.Y())
	right, below := width-x-int(bounds.Width()), height-y-int(bounds.Height())
	dx, dy := max(0, min(outside, x, right)), max(0, min(outside, y, below))
	x, y = x-dx, y-dy
	w, h := int(bounds.Width())+2*dx, int(bounds.Height())+2*dy
	snapshot := gtk.NewSnapshot()
	snapshot.PushClip(bounds.Init(0, 0, float32(w), float32(h))) // read above, ours to reuse
	snapshot.Translate(graphene.NewPointAlloc().Init(float32(-x), float32(-y)))
	all.Snapshot(snapshot, float64(width), float64(height))
	snapshot.Pop()
	cut := snapshot.ToPaintable(graphene.NewSizeAlloc().Init(float32(w), float32(h)))
	drift(stage, cut, float32(x), float32(y), float32(w), float32(h), "spot-leave-"+way, ms)
	return dx, dy
}

// drift puts a picture where it was taken and lets it go out.
func drift(stage *gtk.Overlay, image gdk.Paintabler, x, y, w, h float32, class string, ms int) {
	picture := gtk.NewPictureForPaintable(image)
	picture.SetCanTarget(false)
	picture.SetHAlign(gtk.AlignStart)
	picture.SetVAlign(gtk.AlignStart)
	picture.SetMarginStart(max(0, int(x)))
	picture.SetMarginTop(max(0, int(y)))
	picture.SetSizeRequest(int(w), int(h))
	picture.AddCSSClass(class)
	stage.AddOverlay(picture)
	coreglib.TimeoutAdd(uint(ms), func() bool {
		stage.RemoveOverlay(picture)
		return false
	})
}

// depart lets a picture of a part of the dialog shown go out, as that dialog
// says.
func (s *Shell) depart(paint *gtk.WidgetPaintable, w gtk.Widgetter, way string) {
	if !s.moving() {
		return
	}
	s.load(&s.leaving, leaveCSS(s.moves.Out))
	depart(s.stage, paint, w, way, s.moves.Out.MS)
}

// moving reports whether what the window shows moves as it goes: not in a
// window of its own, which the compositor closes, nor in a widget.
func (s *Shell) moving() bool {
	return s.stage != nil && s.shown != nil && s.moves.Out.On() && !s.window && s.widget == nil
}

// leave moves the dialog shown out, and hides it.
func (s *Shell) leave(way string) bool { return s.leaveFor(way, morph{}) }

// leaveFor is leave for a dialog that another takes the place of, resizing as
// m says.
func (s *Shell) leaveFor(way string, m morph) bool {
	if !s.moving() || s.shown.root == nil || !s.shown.root.Visible() {
		return false
	}
	s.load(&s.leaving, leaveCSS(s.moves.Out))
	padX, padY := departCard(s.stage, s.holder, s.paint, s.shown.root, way, s.moves.Out.MS)
	if m.wanted() {
		if last := s.stage.LastChild(); last != nil {
			picture := gtk.BaseWidget(last)
			if picture.HasCSSClass("spot-leave-" + way) {
				picture.RemoveCSSClass("spot-leave-" + way)
				s.load(&s.morphs, morphCSS(s.next.In, s.moves.Out, m, padX, padY))
				picture.AddCSSClass("spot-morph-out")
			}
		}
	}
	s.gone = time.Now().Add(time.Duration(s.moves.Out.MS) * time.Millisecond)
	s.shown.root.SetVisible(false)
	return true
}

// after runs f once what is leaving has left, unless something is shown first.
func (s *Shell) after(f func()) {
	s.stay()
	s.going = coreglib.TimeoutAdd(uint(max(0, time.Until(s.gone).Milliseconds())), func() bool {
		s.going = 0
		f()
		return false
	})
}

// stay gives up what waits for something to have left.
func (s *Shell) stay() {
	if s.going != 0 {
		coreglib.SourceRemove(s.going)
		s.going = 0
	}
}

// load puts css where the classes of enter or leave come from.
func (s *Shell) load(into **gtk.CSSProvider, css string) {
	if *into == nil {
		if css == "" {
			return
		}
		*into = gtk.NewCSSProvider()
		gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), *into, uint(gtk.STYLE_PROVIDER_PRIORITY_SETTINGS))
	}
	(*into).LoadFromString(css)
}

// grow takes an image to the size wanted, over the time of what comes in.
// want is asked again at each frame, as a list reuses its rows. Without an
// animation the size is set at once.
func grow(img *gtk.Image, m config.Move, span int, growing *bool, want func() int) {
	// GTK's own setting, which it keeps to by itself for the other movement.
	on, _ := gtk.SettingsGetDefault().ObjectProperty("gtk-enable-animations").(bool)
	if !m.On() || !on || !img.Mapped() {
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
		left += float64(span) * float64(now-last) / float64(m.MS*1000)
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
