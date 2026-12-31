package ui

// The rows of a list ease in and reflow as the list changes under them: typing,
// a group folding (#93). Nothing waits for it. After each layout the place of
// each row is noted; after one that follows a change of the list, a row that was
// elsewhere starts from there, and one that was not there comes in. A row that
// is gone is gone at once.

import (
	"fmt"
	"strings"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// rowCSS holds the keyframes of rows, made as distances come up.
var rowCSS struct {
	provider *gtk.CSSProvider
	ms       int
	made     map[string]bool
	all      strings.Builder
}

// rowClass is the class that moves a row from d px off its place; 0 brings one
// in. Each has two, a and b, so that it can start again.
func rowClass(d, ms int, turn string) string {
	name, from := fmt.Sprintf("spot-row-in-%s", turn), "opacity: 0; transform: translateY(-8px);"
	if d != 0 {
		name, from = fmt.Sprintf("spot-row-%d-%s", d, turn), fmt.Sprintf("transform: translateY(%dpx);", d)
		if d < 0 {
			name = fmt.Sprintf("spot-row-u%d-%s", -d, turn)
		}
	}
	if rowCSS.ms != ms {
		rowCSS.ms, rowCSS.made = ms, map[string]bool{}
		rowCSS.all.Reset()
	}
	if !rowCSS.made[name] {
		rowCSS.made[name] = true
		fmt.Fprintf(&rowCSS.all, "@keyframes %s { from { %s } }\n.%s { animation: %s %dms ease-out; }\n",
			name, from, name, name, ms)
		if rowCSS.provider == nil {
			rowCSS.provider = gtk.NewCSSProvider()
			gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), rowCSS.provider, uint(gtk.STYLE_PROVIDER_PRIORITY_SETTINGS))
		}
		rowCSS.provider.LoadFromString(rowCSS.all.String())
	}
	return name
}

type movingRows struct {
	items   []*gtk.ListItem
	places  map[string]int // of each row shown, at the last layout
	changed bool           // the list changed since
	turn    bool
}

// add is told of each row widget the list makes.
func (r *movingRows) add(li *gtk.ListItem) {
	if r != nil {
		r.items = append(r.items, li)
	}
}

// forget makes the next change come as a whole, as a new page does.
func (r *movingRows) forget() {
	if r != nil {
		r.places = nil
	}
}

// moveRows animates the rows of lv as model changes, where the config moves
// what comes in. nil where it does not.
func moveRows(cfg *config.Config, lv *gtk.ListView, model interface {
	ConnectItemsChanged(func(uint, uint, uint)) coreglib.SignalHandle
}) *movingRows {
	on, _ := gtk.SettingsGetDefault().ObjectProperty("gtk-enable-animations").(bool)
	m := cfg.Moves.In
	if !on || !m.On() || cfg.Widget() {
		return nil
	}
	r := &movingRows{}
	model.ConnectItemsChanged(func(uint, uint, uint) { r.changed = true })
	var clock *gdk.FrameClock
	var handle coreglib.SignalHandle
	lv.ConnectMap(func() {
		clock = gdk.BaseFrameClock(lv.FrameClock())
		handle = clock.ConnectLayout(func() { r.laidOut(m.MS) })
	})
	lv.ConnectUnmap(func() {
		if clock != nil {
			clock.HandlerDisconnect(handle)
			clock = nil
		}
		r.places = nil
	})
	return r
}

// laidOut notes where the rows are, and moves those a change put elsewhere.
func (r *movingRows) laidOut(ms int) {
	places := map[string]int{}
	rows := map[string]*gtk.Widget{}
	for _, li := range r.items {
		child := li.Child()
		if child == nil || li.Item() == nil {
			continue
		}
		so, ok := li.Item().Cast().(*gtk.StringObject)
		if !ok {
			continue
		}
		parent := gtk.BaseWidget(child).Parent()
		if parent == nil {
			continue
		}
		row := gtk.BaseWidget(parent)
		if !row.Mapped() || !row.ChildVisible() {
			continue
		}
		key := so.String()
		// Where it is laid out: an animation under way does not count.
		places[key], rows[key] = row.Allocation().Y(), row
	}
	before, changed := r.places, r.changed
	if len(places) == 0 {
		return
	}
	r.places, r.changed = places, false
	if !changed || before == nil {
		return
	}
	// Where a row went that is no longer listed. One that is new there has taken
	// its place, as a row read again with another value does: it does not come in.
	gone := map[int]bool{}
	for key, y := range before {
		if _, listed := places[key]; !listed {
			gone[y] = true
		}
	}
	r.turn = !r.turn
	turn := "a"
	if r.turn {
		turn = "b"
	}
	for key, row := range rows {
		was, there := before[key]
		d := was - places[key]
		if there && d == 0 || !there && gone[places[key]] {
			continue
		}
		if !there {
			d = 0
		}
		for _, class := range row.CSSClasses() {
			if strings.HasPrefix(class, "spot-row-") {
				row.RemoveCSSClass(class)
			}
		}
		class := rowClass(d, ms, turn)
		row.AddCSSClass(class)
		coreglib.TimeoutAdd(uint(ms)+20, func() bool {
			row.RemoveCSSClass(class)
			return false
		})
	}
}
