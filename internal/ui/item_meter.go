package ui

import (
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// meter shows a number as a bar, without changing it: a battery, a full disk.
// It is read when the dialog opens and after every change made in it.
func (b *builder) meter(item config.Item, row *gtk.Box) {
	low, high := 0.0, 100.0
	if item.Min != nil {
		low = *item.Min
	}
	if item.Max != nil {
		high = *item.Max
	}
	if high <= low {
		high = low + 100
	}
	format := item.Format
	if format == "" {
		format = "{value}"
	}

	bar := gtk.NewProgressBar()
	bar.AddCSSClass("spot-meter")
	bar.SetHExpand(true)
	bar.SetVAlign(gtk.AlignCenter)
	text := gtk.NewLabel("")
	text.AddCSSClass("spot-meter-text")
	box := gtk.NewBox(gtk.OrientationHorizontal, 12)
	box.AddCSSClass("spot-meter-row")
	box.Append(bar)
	box.Append(text)
	row.Append(box)

	c := &control{b: b, item: item, strict: true}
	b.meterValue = func() string { return c.value }
	c.read = func(out string) (string, bool) {
		// "87%" is as good as "87".
		v, ok := parseNumber(strings.TrimSpace(strings.TrimSuffix(config.LastLine(out), "%")))
		return config.FormatNumber(v), ok
	}
	c.show = func(v string) {
		n, ok := parseNumber(v)
		if !ok {
			return
		}
		bar.SetFraction(max(0, min(1, (n-low)/(high-low))))
		said := strings.ReplaceAll(format, "{value}", v)
		text.SetText(said)
		box.SetTooltipText(meterTip(said, v))
	}
	c.busy = func(bool) {}
	c.unsure = func(unsure bool) {
		classOn(box, "spot-unknown", unsure)
		if unsure {
			bar.SetFraction(0)
			text.SetText("…")
			box.SetTooltipText("") // an old number is not shown here either
		}
	}
	c.unsure(true)
	b.refreshers = append(b.refreshers, c.refresh)
}

// meterTip is what hovering a meter says: its text, and under it the number
// when the text does not hold it (format = "full", say).
func meterTip(said, value string) string {
	if strings.Contains(said, value) {
		return said
	}
	return said + "\n" + value
}
