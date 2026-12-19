package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

const (
	graphHeight = 48  // px, when the item has none
	graphStroke = 1.5 // px, the line's width
)

// history is the readings a graph shows, the newest last. NaN is one that
// could not be read, or is not there yet: a gap in the line.
type history struct {
	points []float64
	keep   int
}

// step starts the next reading. Until it arrives, the one before stands there.
func (h *history) step() {
	h.points = append(h.points, h.points[len(h.points)-1])
	if over := len(h.points) - h.keep; over > 0 {
		h.points = append(h.points[:0], h.points[over:]...)
	}
}

// now is what the newest reading gave.
func (h *history) now(v float64) { h.points[len(h.points)-1] = v }

// span is the lowest and the highest reading; ok is false with none.
func (h *history) span() (low, high float64, ok bool) {
	low, high = math.Inf(1), math.Inf(-1)
	for _, v := range h.points {
		if !math.IsNaN(v) {
			low, high, ok = min(low, v), max(high, v), true
		}
	}
	return low, high, ok
}

// scale is the numbers at the bottom and the top: the item's, or else from zero
// (or the lowest, under it) to the highest reading.
func (h *history) scale(item config.Item) (bottom, top float64) {
	low, high, ok := h.span()
	if !ok {
		low, high = 0, 0
	}
	bottom, top = min(0, low), high
	if item.Min != nil {
		bottom = *item.Min
	}
	if item.Max != nil {
		top = *item.Max
	}
	if top <= bottom { // nothing but zeros, or all of them outside
		if item.Max != nil && item.Min == nil {
			return top - 1, top
		}
		top = bottom + 1
	}
	return bottom, top
}

// lines is the readings as places in w by h, one line for each stretch without
// a gap. The newest is at the right edge, and a graph not full yet starts
// further in. Half a stroke stays free above and below.
func (h *history) lines(item config.Item, w, height float64) [][][2]float64 {
	bottom, top := h.scale(item)
	dx := w / float64(h.keep-1)
	var out [][][2]float64
	open := false
	for i, v := range h.points {
		if math.IsNaN(v) {
			open = false
			continue
		}
		if !open {
			out, open = append(out, nil), true
		}
		part := max(0, min(1, (v-bottom)/(top-bottom)))
		x := w - float64(len(h.points)-1-i)*dx
		y := graphStroke/2 + (1-part)*(height-graphStroke)
		out[len(out)-1] = append(out[len(out)-1], [2]float64{x, y})
	}
	return out
}

// graph shows the last readings of a number as a line. Only refresh moves it
// on, so that it is even in time; what is read in between (F5, a change made in
// the dialog, a mod's new value) is the newest reading made right.
func (b *builder) graph(item config.Item, row *gtk.Box) {
	h := &history{points: []float64{math.NaN()}, keep: 60}
	if item.Points != 0 {
		h.keep = item.Points
	}
	height := item.Height
	if height <= 0 {
		height = graphHeight
	}

	// A widget has one colour, so the line and what is under it are two.
	layer := func(class string, filled bool) *gtk.DrawingArea {
		a := gtk.NewDrawingArea()
		a.AddCSSClass(class)
		a.SetDrawFunc(func(a *gtk.DrawingArea, cr *cairo.Context, w, height int) {
			c := a.Color()
			cr.SetSourceRGBA(float64(c.Red()), float64(c.Green()), float64(c.Blue()), float64(c.Alpha()))
			drawLines(cr, h.lines(item, float64(w), float64(height)), float64(height), filled)
		})
		return a
	}
	fill, line := layer("spot-graph-fill", true), layer("spot-graph-line", false)
	area := gtk.NewOverlay()
	area.AddCSSClass("spot-graph")
	area.SetOverflow(gtk.OverflowHidden)
	area.SetHExpand(true)
	area.SetSizeRequest(60, height)
	area.SetChild(fill)
	area.AddOverlay(line)
	text := gtk.NewLabel("")
	text.AddCSSClass("spot-graph-text")
	box := gtk.NewBox(gtk.OrientationHorizontal, 12)
	box.AddCSSClass("spot-graph-row")
	box.Append(area)
	box.Append(text)
	row.Append(box)

	redraw := func(level string) {
		classOn(box, "spot-graph-warn", level == "warn")
		classOn(box, "spot-graph-crit", level == "crit")
		tip := ""
		if low, high, ok := h.span(); ok {
			tip = fmt.Sprintf("lowest %s, highest %s", item.FormatValue(config.FormatNumber(low)), item.FormatValue(config.FormatNumber(high)))
		}
		box.SetTooltipText(tip)
		fill.QueueDraw()
		line.QueueDraw()
	}

	c := &control{b: b, item: item, strict: true, read: readNumber, busy: func(bool) {}}
	b.shown = func() string { return c.value }
	c.show = func(v string) {
		n, ok := parseNumber(v)
		if !ok {
			return
		}
		h.now(n)
		text.SetText(item.FormatValue(v))
		redraw(item.MeterLevel(n))
	}
	c.unsure = func(unsure bool) {
		classOn(box, "spot-unknown", unsure)
		if unsure {
			h.now(math.NaN())
			text.SetText("…")
			redraw("")
		}
	}
	c.unsure(true)
	b.every(item.Refresh, func() { // before the reading that keepRead starts
		h.step()
		fill.QueueDraw()
		line.QueueDraw()
	})
	b.keepRead(c)
}

// drawLines draws them in the colour that is set: the lines, or the space
// between each and the bottom.
func drawLines(cr *cairo.Context, lines [][][2]float64, height float64, filled bool) {
	cr.SetLineWidth(graphStroke)
	cr.SetLineJoin(cairo.LineJoinRound)
	cr.SetLineCap(cairo.LineCapRound)
	for _, l := range lines {
		first, last := l[0], l[len(l)-1]
		cr.MoveTo(first[0], first[1])
		for _, p := range l[1:] {
			cr.LineTo(p[0], p[1])
		}
		switch {
		case filled:
			cr.LineTo(last[0], height)
			cr.LineTo(first[0], height)
			cr.ClosePath()
			cr.Fill()
		default:
			if len(l) == 1 { // a reading between two gaps is a dot
				cr.LineTo(first[0], first[1])
			}
			cr.Stroke()
		}
	}
}

// readNumber takes a number from what a command or a mod gave; "87%" is as good
// as "87".
func readNumber(out string) (string, bool) {
	v, ok := parseNumber(strings.TrimSpace(strings.TrimSuffix(config.LastLine(out), "%")))
	return config.FormatNumber(v), ok
}
