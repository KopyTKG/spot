package ui

import (
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

// tiles is one section of the tile picker.
func (b *builder) tiles(item config.Item, row *gtk.Box) {
	d := b.d
	cols := item.Columns
	if cols <= 0 {
		cols = 3
	}
	flow := gtk.NewFlowBox()
	flow.AddCSSClass("spot-tiles")
	flow.SetSelectionMode(gtk.SelectionSingle)
	flow.SetMinChildrenPerLine(uint(cols))
	flow.SetMaxChildrenPerLine(uint(cols))
	flow.SetHomogeneous(true)

	tiles := item.Tiles
	// current = "default" badges the tile the dialog starts on, which default_run
	// may have found out; unless a tile really has that value.
	current := item.Current
	if current == "default" && !slices.ContainsFunc(tiles, func(t config.Tile) bool { return t.Value == "default" }) {
		current = item.DefaultString()
	}
	children := make([]*gtk.FlowBoxChild, len(tiles))
	picks := make([]*gtk.Label, len(tiles))
	flips := make([]func(), len(tiles)) // of the tiles that switch something; else nil
	targets := make([]func() (target, bool), len(tiles))
	for i, tl := range tiles {
		tileBox := gtk.NewBox(gtk.OrientationVertical, 6)
		tileBox.AddCSSClass("spot-tile-body")
		tileBox.SetHAlign(gtk.AlignCenter)
		tileBox.SetVAlign(gtk.AlignCenter)

		iconLbl := gtk.NewLabel(tl.Icon)
		iconLbl.AddCSSClass("spot-tile-icon")
		iconLbl.SetHAlign(gtk.AlignCenter)
		tileBox.Append(iconLbl)

		if tl.Label != "" {
			nameLbl := gtk.NewLabel(tl.Label)
			nameLbl.AddCSSClass("spot-tile-label")
			nameLbl.SetHAlign(gtk.AlignCenter)
			tileBox.Append(nameLbl)
		}

		pick := gtk.NewLabel("●")
		pick.AddCSSClass("spot-tile-pick")
		pick.SetHAlign(gtk.AlignCenter)
		pick.SetVisible(false)
		tileBox.Append(pick)
		picks[i] = pick

		isCurrent := current != "" && tl.Value == current
		if isCurrent {
			badge := gtk.NewLabel("● active")
			badge.AddCSSClass("spot-tile-badge")
			badge.SetHAlign(gtk.AlignCenter)
			tileBox.Append(badge)
		}

		child := gtk.NewFlowBoxChild()
		child.AddCSSClass("spot-tile")
		if isCurrent {
			child.AddCSSClass("spot-active")
		}
		if v := config.CSSValue(tl.Value); v != "" {
			child.AddCSSClass("spot-value-" + v)
		}
		for _, c := range strings.Fields(tl.Class) {
			child.AddCSSClass(c)
		}
		if tl.Live() {
			state := gtk.NewLabel("")
			state.AddCSSClass("spot-tile-state")
			state.SetHAlign(gtk.AlignCenter)
			tileBox.Append(state)
			flips[i] = b.liveTile(item, tl, child, state)
		}
		if name := tl.Dialog; name != "" { // picking it opens that, also with Enter
			flips[i] = func() {
				openDialog(d, b.cfg.Check, d.path, name, b.env, b.dir, "", b.cfg.Window, func(why string) {
					if why != "" {
						b.report(why, 1)
					}
				}, func() { b.end(result{submitted: true, then: thenNothing}) })
			}
		}
		child.SetChild(tileBox)
		set := tl.Actions
		if set == "" {
			set = item.Actions
		}
		if set != "" || b.cfg.Carries(item.ID) || item.OnDrop != "" {
			targets[i] = func() (target, bool) {
				return target{item: item.ID, label: tl.Label, value: tl.Value, set: b.cfg.Actions[set], at: child}, true
			}
		}
		if set != "" {
			b.acts.right(child, targets[i])
		}
		flow.Append(child)
		children[i] = child
	}

	defaultIdx := 0
	if item.Default != nil {
		for i, tl := range tiles {
			if tl.Value == item.DefaultString() {
				defaultIdx = i
				break
			}
		}
	}
	if len(children) > 0 {
		flow.SelectChild(children[defaultIdx])
	}

	row.Append(flow)

	if b.activeID == "" {
		b.activeID = item.ID
	}
	itemID := item.ID
	group := &tileGroup{id: itemID, flow: flow, children: children, picks: picks, cols: cols, flips: flips, targets: targets}
	b.nav.groups = append(b.nav.groups, group)
	var fed *rowTiles
	if item.Fed() {
		fed = b.fedTiles(item, group, current)
		b.lastFed = fed
	}
	b.tilesMove(item, group)
	group.mark()
	d.hook(flow, flow.ConnectSelectedChildrenChanged(func() {
		if fed != nil && fed.filling { // a new reading, nobody's pick
			return
		}
		b.activeID = itemID
		group.mark()
	}))
	focus := gtk.NewEventControllerFocus()
	d.hook(focus, focus.ConnectEnter(func() {
		b.nav.active, b.nav.cur = group, max(group.selected(), 0)
		b.nav.show(group)
	}))
	d.hook(focus, focus.ConnectLeave(func() {
		if b.nav.active == group {
			b.nav.active = nil
			b.nav.hide()
		}
	}))
	flow.AddController(focus)

	b.values[item.ID] = func() string {
		i := group.selected()
		switch {
		case fed != nil && i >= 0 && i < len(fed.rows):
			return fed.rows[i].Key
		case i >= 0 && i < len(tiles):
			return tiles[i].Value
		}
		return ""
	}

	d.hook(flow, flow.ConnectChildActivated(func(child *gtk.FlowBoxChild) {
		flow.SelectChild(child)
		b.activeID = itemID
		if i := child.Index(); i >= 0 && i < len(group.flips) && group.flips[i] != nil {
			group.flips[i]()
			return
		}
		if b.submit != nil {
			b.submit()
		}
	}))

	b.focus(flow)
}

// liveTile makes a tile show a state: spot-on while it is on, spot-unknown
// while nobody can say, spot-busy while it changes. It returns what picking the
// tile does, or nil for one that only shows.
func (b *builder) liveTile(item config.Item, tl config.Tile, child *gtk.FlowBoxChild, state *gtk.Label) func() {
	as := config.Item{Type: "switch", ID: tl.Value, State: tl.State, OnChange: tl.OnChange,
		From: tl.From, Call: tl.Call, Timeout: item.Timeout}
	c := &control{b: b, item: as, strict: true}
	c.read = func(out string) (string, bool) {
		on, ok := as.ParseSwitch(out)
		if on {
			return "on", ok
		}
		return "off", ok
	}
	c.show = func(v string) {
		classOn(child, "spot-on", v == "on")
		switch v {
		case "on":
			state.SetText("On")
		case "off":
			state.SetText("Off")
		}
	}
	c.busy = func(busy bool) { classOn(child, "spot-busy", busy) }
	c.unsure = func(unsure bool) {
		classOn(child, "spot-unknown", unsure)
		if unsure {
			classOn(child, "spot-on", false)
			state.SetText("…")
		}
	}
	c.unsure(true) // until it has been read
	b.refreshers = append(b.refreshers, c.refresh)
	if !tl.Flips() {
		return nil
	}
	return func() {
		switch c.value {
		case "on":
			c.set("off")
		case "off":
			c.set("on")
		default: // what it is now is not known: ask again rather than guess
			c.refresh()
		}
	}
}

// tileGroup is one `tiles` section.
type tileGroup struct {
	id       string
	flow     *gtk.FlowBox
	children []*gtk.FlowBoxChild
	picks    []*gtk.Label // the "●" of each, shown on the picked one
	cols     int
	fed      bool // its tiles come from a command or a mod (rowTiles): there may be none
	flips    []func()
	targets  []func() (target, bool)
	stop     int // which item of the dialog this is, among those the keyboard walks
}

// mark shows which tile is picked.
func (g *tileGroup) mark() {
	for i, c := range g.children {
		c.RemoveCSSClass("spot-picked")
		g.picks[i].SetVisible(false)
	}
	if i := g.selected(); i >= 0 && i < len(g.children) {
		g.children[i].AddCSSClass("spot-picked")
		// A "●" on a tile that switches something would read as "on".
		g.picks[i].SetVisible(g.flips[i] == nil)
	}
}

// selected is the index of the section's selected tile, or -1.
func (g *tileGroup) selected() int {
	sel := g.flow.SelectedChildren()
	if len(sel) == 0 {
		return -1
	}
	return sel[0].Index()
}

// tileNav is the keyboard cursor over every tile section, drawn with
// .spot-cursor. It moves independently of each section's selection (the
// picked tile), which only changes when the cursor tile is chosen with Enter.
type tileNav struct {
	groups []*tileGroup
	active *tileGroup          // section holding keyboard focus, nil if none
	cur    int                 // cursor tile within active
	beside bool                // items stand side by side: leaving a section goes by place (toward)
	hidden func(stop int) bool // the item is on a tab not shown; nil is never
	// came is told that the keyboard moved the cursor to tile i of g.
	came func(g *tileGroup, i int)
}

// flip switches the tile under the cursor, if it is one that does.
func (n *tileNav) flip() bool {
	if n.active == nil || n.cur < 0 || n.cur >= len(n.active.flips) || n.active.flips[n.cur] == nil {
		return false
	}
	n.active.flow.SelectChild(n.active.children[n.cur])
	n.active.flips[n.cur]()
	return true
}

// choose selects the tile under the cursor and returns its section's id.
func (n *tileNav) choose() string {
	if n.cur >= 0 && n.cur < len(n.active.children) {
		n.active.flow.SelectChild(n.active.children[n.cur])
	}
	return n.active.id
}

// hide removes the cursor from every tile.
func (n *tileNav) hide() {
	for _, g := range n.groups {
		for _, c := range g.children {
			c.RemoveCSSClass("spot-cursor")
		}
	}
}

// show puts the cursor on tile n.cur of g and nowhere else.
func (n *tileNav) show(g *tileGroup) {
	n.hide()
	if n.cur >= 0 && n.cur < len(g.children) {
		g.children[n.cur].AddCSSClass("spot-cursor")
	}
}

// away reports whether section g is on a tab not shown.
func (n *tileNav) away(g *tileGroup) bool { return n.hidden != nil && n.hidden(g.stop) }

// move steps the cursor by (dx, dy) tiles, crossing into the neighbouring
// section past the first or last row. It reports whether it moved; at the
// outer edge it returns false so GTK can move focus on.
func (n *tileNav) move(dx, dy int) bool {
	gi := slices.Index(n.groups, n.active)
	g := n.groups[gi]
	if len(g.children) == 0 {
		return false
	}
	idx := n.cur
	row, col := idx/g.cols, idx%g.cols
	last := len(g.children) - 1

	target, next := g, idx
	switch {
	case dx != 0:
		next = idx + dx
		if next < 0 || next > last || next/g.cols != row {
			if n.beside {
				return false
			}
			return true // end of the row: stay, but the key is ours
		}
	case dy > 0 && idx+g.cols <= last:
		next = idx + g.cols
	case dy > 0 && row < last/g.cols:
		next = last // short final row
	case n.beside:
		return false
	case dy > 0:
		// Only into the grid right below: what lies between must not be skipped.
		if gi+1 >= len(n.groups) || len(n.groups[gi+1].children) == 0 || n.groups[gi+1].stop != g.stop+1 || n.away(n.groups[gi+1]) {
			return false
		}
		target = n.groups[gi+1]
		next = min(col, len(target.children)-1)
	case dy < 0 && idx-g.cols >= 0:
		next = idx - g.cols
	default:
		if gi == 0 || len(n.groups[gi-1].children) == 0 || n.groups[gi-1].stop != g.stop-1 || n.away(n.groups[gi-1]) {
			return false
		}
		target = n.groups[gi-1]
		next = min((len(target.children)-1)/target.cols*target.cols+col, len(target.children)-1)
	}
	target.children[next].GrabFocus()
	n.active, n.cur = target, next
	n.show(target)
	if n.came != nil {
		n.came(target, next)
	}
	return true
}
