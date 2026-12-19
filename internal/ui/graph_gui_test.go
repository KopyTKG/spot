//go:build gui

package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// Where the readings stand: the newest at the right edge, the oldest gone when
// there are more than kept, a line for each stretch between gaps.
func TestAGraphsPlaces(t *testing.T) {
	nan, ten, hundred := math.NaN(), 10.0, 100.0
	for _, c := range []struct {
		name     string
		readings []float64
		min, max *float64
		want     string
	}{
		{"not full yet", []float64{0, 100}, nil, &hundred, "[[66 bottom] [99 top]]"},
		{"more than kept", []float64{100, 0, 0, 0, 100}, nil, &hundred, "[[0 bottom] [33 bottom] [66 bottom] [99 top]]"},
		{"a gap", []float64{0, nan, 5, 5}, nil, nil, "[[0 bottom]] [[66 top] [99 top]]"},
		{"outside", []float64{5, 500}, &ten, &hundred, "[[66 bottom] [99 top]]"},
		{"under zero", []float64{-4, 4}, nil, nil, "[[66 bottom] [99 top]]"},
		{"only zeros", []float64{0, 0}, nil, nil, "[[66 bottom] [99 bottom]]"},
		{"nothing", []float64{nan, nan}, nil, nil, ""},
	} {
		h := &history{points: []float64{nan}, keep: 4}
		for i, v := range c.readings {
			if i > 0 {
				h.step()
			}
			h.now(v)
		}
		var got []string
		for _, l := range h.lines(config.Item{Min: c.min, Max: c.max}, 99, 50) {
			var ps []string
			for _, p := range l {
				y := fmt.Sprint(p[1])
				switch p[1] {
				case graphStroke / 2:
					y = "top"
				case 50 - graphStroke/2:
					y = "bottom"
				}
				ps = append(ps, fmt.Sprintf("[%v %s]", math.Round(p[0]), y))
			}
			got = append(got, "["+strings.Join(ps, " ")+"]")
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %s, want %s", c.name, s, c.want)
		}
	}
}

// What is drawn: the line where the reading is, the fill under it, nothing in a gap.
func TestAGraphIsDrawn(t *testing.T) {
	lines := [][][2]float64{{{0, 10}, {20, 10}}, {{50, 10}}}
	ink := func(filled bool, x, y int) bool {
		s := cairo.CreateImageSurface(cairo.FormatARGB32, 60, 40)
		cr := cairo.Create(s)
		cr.SetSourceRGBA(1, 1, 1, 1)
		drawLines(cr, lines, 40, filled)
		s.Flush()
		return s.Data()[y*s.Stride()+x*4+3] > 100
	}
	for _, c := range []struct {
		filled bool
		x, y   int
		want   bool
	}{{false, 10, 10, true}, {false, 10, 30, false}, {false, 35, 10, false}, {false, 50, 10, true}, {true, 10, 30, true}, {true, 10, 5, false}, {true, 35, 30, false}} {
		if got := ink(c.filled, c.x, c.y); got != c.want {
			t.Errorf("filled %v at %d,%d: ink %v", c.filled, c.x, c.y, got)
		}
	}
}

func graphShown(d *dialog) string {
	row := gtk.BaseWidget(widgetByClass(d.root, "spot-graph-row"))
	s := widgetByClass(d.root, "spot-graph-text").(*gtk.Label).Text()
	for _, l := range []string{"warn", "crit"} {
		if row.HasCSSClass("spot-graph-" + l) {
			s += " " + l
		}
	}
	return s + "|" + row.TooltipText()
}

// refresh moves the graph on; a reading that fails is a gap, not a zero.
func TestAGraphIsReadAgain(t *testing.T) {
	file := filepath.Join(t.TempDir(), "n")
	put(t, file, "50%")
	d, _ := jobDialog(t, "[[items]]\ntype='graph'\nstate='cat "+file+"'\nrefresh=500\npoints=30\nformat='{value} W'\nwarn_above=90\n", nil)
	for _, step := range [][2]string{{"50%", "50 W|lowest 50 W, highest 50 W"}, {"95", "95 W warn|lowest 50 W, highest 95 W"}, {"nan", "…|lowest 50 W, highest 95 W"}, {"20", "20 W|lowest 20 W, highest 95 W"}} {
		put(t, file, step[0])
		waitFor(t, step[1], func() bool { return graphShown(d) == step[1] })
		if said := errorShown(d); (said != "") != (step[0] == "nan") {
			t.Errorf("%s: said %q", step[0], said)
		}
	}
}

// A mod's new value is the newest reading, and does not move the graph: two of
// them before the next refresh leave no trace of the first.
func TestAGraphFollowsItsMod(t *testing.T) {
	m := &watchMods{updates: make(chan config.ModUpdate, 1), stopped: make(chan struct{})}
	m.values = map[string]string{"net.rate": "7"}
	d, _ := jobDialog(t, "[[items]]\ntype='graph'\nfrom='net.rate'\nrefresh=60000\n", m)
	waitFor(t, "7", func() bool { return graphShown(d) == "7|lowest 7, highest 7" })
	for _, v := range []string{"900", "3"} {
		m.updates <- config.ModUpdate{Result: json.RawMessage(v)}
		waitFor(t, v, func() bool { return graphShown(d) == v+"|lowest "+v+", highest "+v })
	}
	d.release()
}
