package ui

import (
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/config"
)

// Tiles whose rows a command, a parser or a mod gives. They are read again while
// the dialog is open, as a list's rows are. The widgets are places: the first
// shows the first row, and so on, so that a reading only ever makes as many as
// there are rows; the cursor and the picked tile go with their row's key.

// rowPlace is one place of the grid and what it shows.
type rowPlace struct {
	child                    *gtk.FlowBoxChild
	icon                     *gtk.Image
	label, pick, badge, text *gtk.Label
	lines                    *gtk.Label   // a card's list
	picture                  *cardPicture // nil without picture
	class                    string       // spot-value-<key> of the row shown
}

type rowTiles struct {
	b       *builder
	item    config.Item
	group   *tileGroup
	rows    []config.Row
	unsure  bool            // the states shown may be old: nobody can say now
	busy    map[string]bool // by key: the tiles being switched
	places  []*rowPlace     // made so far; the first len(rows) are in the grid
	current string
	stale   func()
	filling bool // the grid is being changed, not by the user
	lost    bool // the keyboard was here when the last tile went

	pictures                map[string]pictured // by key
	picturing, pictureAgain bool                // see readPictures
}

func (r *rowTiles) keys() []string {
	keys := make([]string, len(r.rows))
	for i, row := range r.rows {
		keys[i] = row.Key
	}
	return keys
}

func (r *rowTiles) place() *rowPlace {
	p := &rowPlace{child: gtk.NewFlowBoxChild(), icon: gtk.NewImage()}
	p.child.AddCSSClass("spot-tile")
	box := gtk.NewBox(gtk.OrientationVertical, 6)
	box.AddCSSClass("spot-tile-body")
	box.SetHAlign(gtk.AlignCenter)
	box.SetVAlign(gtk.AlignCenter)
	if r.item.Picture != "" {
		box.SetHAlign(gtk.AlignFill)
		var frame gtk.Widgetter
		p.picture, frame = newCardPicture(r.item.Height)
		box.Append(frame)
	}
	p.icon.AddCSSClass("spot-tile-icon")
	p.icon.SetPixelSize(32)
	box.Append(p.icon)
	text := func(s, class string) *gtk.Label {
		l := gtk.NewLabel(s)
		l.AddCSSClass(class)
		l.SetHAlign(gtk.AlignCenter)
		box.Append(l)
		return l
	}
	p.label = text("", "spot-tile-label")
	p.label.SetEllipsize(pango.EllipsizeEnd) // its length is not the config's to choose
	p.label.SetMaxWidthChars(24)
	p.lines = newCardList()
	box.Append(p.lines)
	p.pick = text("●", "spot-tile-pick")
	p.badge = text("● active", "spot-tile-badge")
	p.text = text("", "spot-tile-state")
	p.child.SetChild(box)

	i := len(r.places)
	if set := r.item.Actions; set != "" {
		r.b.acts.right(p.child, func() (target, bool) { return r.target(i) })
	}
	r.places = append(r.places, p)
	return p
}

func (r *rowTiles) target(i int) (target, bool) {
	if i >= len(r.rows) {
		return target{}, false
	}
	return target{item: r.item.ID, label: r.rows[i].Label, value: r.rows[i].Key, set: r.b.cfg.Actions[r.item.Actions],
		outside: true, allowDash: r.item.AllowLeadingDash, at: r.places[i].child}, true
}

// draw shows row i in its place.
func (r *rowTiles) draw(i int) {
	p, row := r.places[i], r.rows[i]
	p.icon.SetVisible(row.Icon != "")
	if row.Icon != "" {
		p.icon.SetFromIconName(row.Icon)
	}
	p.label.SetText(row.Label)
	p.label.SetVisible(row.Label != "")
	p.lines.SetText(cardText(row.Cells))
	p.lines.SetVisible(len(row.Cells) > 0)
	if p.picture != nil {
		p.picture.show(r.pictures[row.Key])
	}
	class := ""
	if v := config.CSSValue(row.Key); v != "" {
		class = "spot-value-" + v
	}
	if class != p.class {
		if p.class != "" {
			p.child.RemoveCSSClass(p.class)
		}
		if class != "" {
			p.child.AddCSSClass(class)
		}
		p.class = class
	}
	active := r.current != "" && row.Key == r.current
	classOn(p.child, "spot-active", active)
	p.badge.SetVisible(active)

	has := row.State != nil
	on := has && *row.State && !r.unsure
	classOn(p.child, "spot-on", on)
	classOn(p.child, "spot-unknown", r.unsure && has)
	classOn(p.child, "spot-busy", r.busy[row.Key])
	p.text.SetVisible(has)
	switch {
	case r.unsure:
		p.text.SetText("…")
	case on:
		p.text.SetText("On")
	default:
		p.text.SetText("Off")
	}
}

// fill shows rows. The keyboard and the picked tile stay on their row, by its
// key; one whose row went goes to what is in its place now.
func (r *rowTiles) fill(rows []config.Row, unsure bool) {
	g, nav := r.group, r.b.nav
	old, had, cursor := r.keys(), nav.active == r.group, nav.cur
	picked := g.selected()
	states := map[string]*bool{}
	for _, row := range r.rows {
		states[row.Key] = row.State
	}
	r.rows, r.unsure = nil, unsure
	for _, row := range rows {
		if row.Heading { // a menu's; here it would be picked as a tile
			continue
		}
		// The tile being switched keeps its position: the reading may be from
		// before. An old value says no position, but that there is one.
		if s := states[row.Key]; s != nil && (r.busy[row.Key] || unsure && row.State == nil) {
			row.State = s
		}
		r.rows = append(r.rows, row)
	}

	for key := range r.pictures {
		if !slices.ContainsFunc(r.rows, func(row config.Row) bool { return row.Key == key }) {
			delete(r.pictures, key)
		}
	}

	r.filling = true
	for len(r.places) < len(r.rows) {
		r.place()
	}
	for i := len(g.children); i < len(r.rows); i++ {
		g.flow.Append(r.places[i].child)
	}
	for i := len(g.children) - 1; i >= len(r.rows); i-- {
		r.places[i].child.RemoveCSSClass("spot-cursor")
		g.flow.Remove(r.places[i].child)
	}
	g.children, g.picks = g.children[:0], g.picks[:0]
	g.flips, g.targets = g.flips[:0], g.targets[:0]
	for i, row := range r.rows {
		g.children = append(g.children, r.places[i].child)
		g.picks = append(g.picks, r.places[i].pick)
		g.flips = append(g.flips, r.flip(row))
		var of func() (target, bool)
		if r.item.Actions != "" || r.item.OnDrop != "" || r.b.cfg.Carries(r.item.ID) {
			of = func() (target, bool) { return r.target(i) }
		}
		g.targets = append(g.targets, of)
		r.draw(i)
	}

	keys := r.keys()
	// after is where the row that was at i is now.
	after := func(i int) int {
		if i >= 0 && i < len(old) {
			if at := slices.Index(keys, old[i]); at >= 0 {
				return at
			}
		}
		return min(max(i, 0), len(keys)-1)
	}
	if len(keys) > 0 {
		at := after(picked)
		if picked < 0 { // the first tiles there are
			at = max(slices.Index(keys, r.item.DefaultString()), 0)
		}
		if picked >= 0 || !r.item.Fold { // of grouped tiles, one block has the pick
			g.flow.SelectChild(g.children[at])
		}
		if r.lost && !had {
			// Nothing else has taken the keyboard since.
			root := g.flow.Root()
			had = root != nil && root.Focus() == nil
		}
		if len(old) == 0 {
			cursor = -1
		}
		if had {
			to := at
			if cursor >= 0 {
				to = after(cursor)
			}
			if nav.active != g || to != cursor {
				g.children[to].GrabFocus()
			}
			nav.active, nav.cur = g, to
			nav.show(g)
		}
		r.lost = false
	} else if had || r.lost {
		nav.active, r.lost = nil, true
	}
	r.filling = false
	g.mark()
	r.readPictures()
}

// noTiles reports whether the keyboard is where tiles would be chosen from, and
// the command or mod they come from gave none (yet).
func (b *builder) noTiles(focus gtk.Widgetter) bool {
	empty := func(g *tileGroup) bool { return g.fed && len(g.children) == 0 }
	if b.nav.active != nil {
		return empty(b.nav.active)
	}
	return b.stopOf(focus) < 0 && (slices.ContainsFunc(b.nav.groups, empty) ||
		slices.ContainsFunc(b.empties, func(none func() bool) bool { return none() }))
}

// flip is what picking the tile of row does, or nil where it is a choice that is
// submitted: as in a list, a row with a state is a switch if the item says what
// changes it.
func (r *rowTiles) flip(row config.Row) func() {
	if row.State == nil || r.item.OnChange == "" && r.item.Call == "" {
		return nil
	}
	key := row.Key
	return func() {
		i := slices.Index(r.keys(), key)
		if i < 0 || r.busy[key] {
			return
		}
		if r.unsure { // what it is now is not known: ask again rather than guess
			r.b.refreshAll()
			return
		}
		if strings.HasPrefix(key, "-") && !r.item.AllowLeadingDash {
			r.b.report("not switched: "+key+" starts with a dash, which a command may take for an option (allow_leading_dash)", 1)
			return
		}
		was := *r.rows[i].State
		r.busy[key] = true
		r.stale() // a reading under way is from before this
		r.set(key, !was)
		value := "off" // as for other tiles, unless the item has its own words
		if !was {
			value = "on"
		}
		if own := map[string]*string{"on": r.item.On, "off": r.item.Off}[value]; own != nil {
			value = *own
		}
		done := func(stdout, stderr string, status int) {
			delete(r.busy, key)
			r.stale()
			r.b.report(stderr, status)
			now := !was
			if status != 0 {
				now = was // it did not happen: say so
			} else if on, ok := r.item.ParseSwitch(stdout); ok {
				now = on
			}
			r.set(key, now)
			r.b.refreshAll()
		}
		if r.item.Call != "" { // the tile's key first, then the new value
			r.b.call(r.item.Call, []string{key, value}, done)
		} else {
			r.b.command(fill(r.item.OnChange, r.item.ID, key, value), value, r.item.CommandTimeout(), done)
		}
	}
}

// set shows the tile of key on or off, if it is still there.
func (r *rowTiles) set(key string, on bool) {
	if i := slices.Index(r.keys(), key); i >= 0 {
		r.rows[i].State = &on
		r.draw(i)
	}
}

// fedTiles fills g with the rows read before the dialog opened, and again with
// each later reading. When one fails the tiles stay, but not their states: an
// old one could mislead.
func (b *builder) fedTiles(item config.Item, g *tileGroup, current string) *rowTiles {
	r := &rowTiles{b: b, item: item, group: g, busy: map[string]bool{}, pictures: map[string]pictured{}, current: current}
	g.fed = true
	r.fill(item.Rows, item.Note != "")
	r.lost = len(r.rows) == 0
	if item.Note != "" && item.From == "" {
		b.report(item.Note, 1)
	}
	if item.Fold { // the blocks of grouped tiles are read together (layout_fold.go)
		return r
	}
	said := b.noteOf(item)
	r.stale = b.followList(item, func(_ []string, rows []config.Row, note string) {
		said(note)
		if note != "" && rows == nil {
			rows = r.rows
		}
		r.fill(rows, note != "")
	})
	return r
}
