package ui

import (
	"strings"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// pickWait is how long the second part of a split waits after the row chosen
// in the first changes before it is read again: going down a list, or typing in
// its search, reads it once, at the row that stays.
const pickWait = 150 // ms

// splitView is one split container: two parts with a divider to drag. The
// second follows the first: when the row chosen in a list of the first changes,
// what the second shows is read again, its commands having every item's value
// as $SPOT_VALUE_<ID>.
type splitView struct {
	b     *builder
	paned *gtk.Paned
	parts [2]*gtk.Box
	// The builder's stops of each part, and the refreshers of the second:
	// b.stops[stops[i][0]:stops[i][1]].
	stops      [2][2]int
	refreshers [2]int
	wait       coreglib.SourceHandle
}

// split builds a split container.
func (b *builder) split(item config.Item) *gtk.Box {
	outer := gtk.NewBox(gtk.OrientationVertical, 4)
	outer.AddCSSClass("spot-split")
	if item.Label != "" {
		l := gtk.NewLabel(item.Label)
		l.AddCSSClass("spot-label")
		l.SetXAlign(0)
		outer.Append(l)
	}
	orientation := gtk.OrientationHorizontal
	if item.Vertical {
		orientation = gtk.OrientationVertical
	} else {
		b.beside, b.nav.beside = true, true // Up and Down go by place
	}
	s := &splitView{b: b, paned: gtk.NewPaned(orientation)}
	// Neither part can be made smaller than it needs; both take a share of
	// more room.
	s.paned.SetShrinkStartChild(false)
	s.paned.SetShrinkEndChild(false)
	s.paned.SetResizeStartChild(true)
	s.paned.SetResizeEndChild(true)
	s.paned.SetVExpand(true)
	for i, it := range b.cfg.Inside(item) {
		s.stops[i][0] = len(b.stops)
		if i == 1 {
			s.refreshers[0] = len(b.refreshers)
		}
		was := b.picking
		if i == 0 {
			b.picking = s
		}
		row := b.item(it)
		b.picking = was
		s.stops[i][1] = len(b.stops)
		if i == 1 {
			s.refreshers[1] = len(b.refreshers)
		}
		s.parts[i] = gtk.NewBox(gtk.OrientationVertical, 0)
		s.parts[i].AddCSSClass("spot-split-part")
		if row != nil {
			row.SetVExpand(true)
			s.parts[i].Append(row)
		}
		if i == 0 {
			s.paned.SetStartChild(s.parts[i])
		} else {
			s.paned.SetEndChild(s.parts[i])
		}
	}
	// The divider starts at position percent once there is a size to take it
	// of; then it stays where it is dragged, for as long as the dialog is open.
	share := item.Position
	if share == 0 {
		share = 50
	}
	placed := false
	b.d.hook(s.paned, s.paned.ConnectMap(func() {
		coreglib.IdleAdd(func() {
			size := s.paned.Width()
			if item.Vertical {
				size = s.paned.Height()
			}
			if placed || size <= 0 || b.d.done {
				return
			}
			placed = true
			s.paned.SetPosition(size * share / 100)
		})
	}))
	b.d.hooks = append(b.d.hooks, func() {
		if s.wait != 0 {
			coreglib.SourceRemove(s.wait)
			s.wait = 0
		}
	})
	outer.Append(s.paned)
	b.splits = append(b.splits, s)
	return outer
}

// picked is told that the row chosen in a list of the first part changed. The
// second part is read again a moment later.
func (s *splitView) picked() {
	if s.wait != 0 {
		coreglib.SourceRemove(s.wait)
	}
	s.wait = coreglib.TimeoutAdd(pickWait, func() bool {
		s.wait = 0
		b := s.b
		if b.d.done || b.d.busy {
			return false
		}
		for i := s.refreshers[0]; i < s.refreshers[1]; i++ {
			if b.refreshes(i) {
				b.refreshers[i]()
			}
		}
		return false
	})
}

// key moves the keyboard to the other part: F6 and Shift+F6, as between the
// panes of other programs.
func (s *splitView) key(keyval uint, state gdk.ModifierType, focus gtk.Widgetter) bool {
	if keyval != gdk.KEY_F6 || state&(gdk.ControlMask|gdk.AltMask) != 0 {
		return false
	}
	to := 0
	if focus != nil && gtk.BaseWidget(focus).IsAncestor(s.parts[0]) {
		to = 1
	}
	b := s.b
	for j := s.stops[to][0]; j < s.stops[to][1]; j++ {
		if !b.hidden(j) && b.enter(b.stops[j], 1, 0) {
			return true
		}
	}
	return true // nothing there takes the keyboard: it stays
}

// splitFor is the split the keys go to: the one the keyboard is in, else the
// first.
func (b *builder) splitFor(focus gtk.Widgetter) *splitView {
	if len(b.splits) == 0 {
		return nil
	}
	if focus != nil {
		for i := len(b.splits) - 1; i >= 0; i-- { // the innermost first
			if gtk.BaseWidget(focus).IsAncestor(b.splits[i].paned) {
				return b.splits[i]
			}
		}
	}
	return b.splits[0]
}

// liveEnv is the environment of a command run while the dialog is open: the
// caller's, with every item's value now as $SPOT_VALUE_<ID>, as a submit has
// them. What a split's second part shows can so be of the row chosen in its
// first. Variables of these names from the caller are left out, and a value
// that cannot be one (a NUL byte) is left empty.
func (b *builder) liveEnv() []string {
	env := make([]string, 0, len(b.env)+len(b.values))
	for _, kv := range b.env {
		if !strings.HasPrefix(kv, "SPOT_VALUE_") {
			env = append(env, kv)
		}
	}
	for id, get := range b.values {
		v := get()
		if strings.ContainsRune(v, 0) {
			v = ""
		}
		env = append(env, config.ValueVar(id)+"="+v)
	}
	return env
}
