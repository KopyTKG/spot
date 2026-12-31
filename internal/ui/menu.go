package ui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/launcher"
	"gitlab.com/KopyTKG/spot/internal/match"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
)

// menuRow is a line of the list: an entry, and where it is.
type menuRow struct {
	text  string
	entry config.Entry
	page  string      // the page it is on
	below []string    // pages between the one shown and that one, for a search hit
	given *config.Row // a row a mod gave; the page says what picking it does
	at    int         // which of the page's entries it is
}

// rowLabel is the label of a menu row's box: after its tick box.
func rowLabel(box *gtk.Box) *gtk.Label {
	return gtk.BaseWidget(box.FirstChild()).NextSibling().(*gtk.Label)
}

// heading is the title of a section; nothing can be done with it.
func (r menuRow) heading() bool {
	if r.given != nil {
		return r.given.Heading
	}
	return r.entry.Heading != ""
}

// menuStep is a page left behind, the row to come back to, and the key that
// had been picked to get to that page.
type menuStep struct {
	page               string
	row                int
	picked, pickedName string
}

// source is where the rows of a page come from: pages with the same one share
// them. A page whose rows depend on the pick before has them per pick, a live
// page per query.
type source struct{ from, run, parse, ask, picked, query string }

type fetched struct {
	rows []config.Row
	note string
	done bool
	prev []config.Row // fetched again: the rows shown until these come
}

// failed is a fetch that ended with no rows and a reason: it is not kept, so
// that the page asks again when it is opened again (#72). A note with rows
// (rows that are old) is kept with them.
func (f *fetched) failed() bool { return f.done && len(f.rows) == 0 && f.note != "" }

// menu is the state of a menu: where it is and what it shows.
type menu struct {
	cfg        *config.Config
	page       string
	history    []menuStep
	rows       []menuRow
	query      string // what rows were made for
	picked     string // the key picked on the page before: a group's, or what the page's rows are fetched for
	pickedName string // its label
	sources    map[source]*fetched
	best       int // the row a search would pick

	ticked []config.Row // a check page's ticked rows, in the order ticked
	live   source       // a live page: the query whose rows are shown
}

// sourceOf is where the rows of p come from now; query is a live page's.
func (m *menu) sourceOf(p *config.Page, query string) source {
	s := source{from: p.From, run: p.Run, parse: p.Parse, ask: p.Ask}
	if p.Picks() {
		s.picked = m.picked
	}
	if p.Live {
		s.query = query
	}
	return s
}

// isTicked reports whether the row with key is ticked.
func (m *menu) isTicked(key string) bool {
	return slices.ContainsFunc(m.ticked, func(r config.Row) bool { return r.Key == key })
}

// tick ticks or unticks a row.
func (m *menu) tick(r config.Row, on bool) {
	i := slices.IndexFunc(m.ticked, func(t config.Row) bool { return t.Key == r.Key })
	switch {
	case on && i < 0:
		m.ticked = append(m.ticked, r)
	case !on && i >= 0:
		m.ticked = slices.Delete(m.ticked, i, i+1)
	}
}

// newMenu builds a menu: one list whose pages are swapped in place. page, when
// set, is where it starts; Back then goes up the way that leads there. It looks
// like a dialog with a list: the same classes, so the same stylesheet fits.
func newMenu(cfg *config.Config, path, page string, env []string, dir string, back *config.BackSpec, mods config.ModSource) *dialog {
	d := &dialog{}
	m := &menu{cfg: cfg, page: cfg.StartPage(), sources: map[source]*fetched{}}
	if page != "" {
		m.page = page
		if way := cfg.PagePath(page); way != nil {
			for i, p := range way[:len(way)-1] {
				m.history = append(m.history, menuStep{page: p, row: entryTo(cfg, p, way[i+1])})
			}
		}
	}

	root := gtk.NewBox(gtk.OrientationVertical, 12)
	root.AddCSSClass("spot-root")
	if cfg.Width > 0 || cfg.Height > 0 {
		w, h := cfg.Width, cfg.Height
		if w == 0 {
			w = -1
		}
		if h == 0 {
			h = -1
		}
		root.SetSizeRequest(w, h)
	}
	placeRoot(root, cfg)
	editingLine(root, cfg)

	// The first page has its title alone; further down a header with Back.
	plain := gtk.NewLabel("")
	plain.AddCSSClass("spot-title")
	plain.SetXAlign(0.5)
	header := gtk.NewCenterBox()
	header.AddCSSClass("spot-header")
	label := "‹ Back"
	if back != nil {
		label = back.Label
	} else if cfg.Back != nil && cfg.Back.Label != "" {
		label = cfg.Back.Label
	}
	btn := gtk.NewButtonWithLabel(label)
	btn.AddCSSClass("spot-back")
	btn.SetFocusable(false)
	btn.SetFocusOnClick(false)
	btn.SetVAlign(gtk.AlignCenter)
	header.SetStartWidget(btn)
	titled := gtk.NewLabel("")
	titled.AddCSSClass("spot-title")
	titled.SetXAlign(0.5)
	header.SetCenterWidget(titled)
	root.Append(plain)
	root.Append(header)

	search := gtk.NewSearchEntry()
	search.AddCSSClass("spot-search")
	height := 320
	if cfg.Menu != nil {
		search.SetPlaceholderText(cfg.Menu.Placeholder)
		if cfg.Menu.Height > 0 {
			height = cfg.Menu.Height
		}
	}
	model := gtk.NewStringList(nil)
	selection := gtk.NewSingleSelection(model)
	var rowItems []*gtk.ListItem
	var onRow func(gtk.Widgetter, *gtk.ListItem) // set once the action menu exists
	var drawRow func(*gtk.ListItem)              // set once there are rows to draw
	var tickRow func(config.Row, bool)           // tick a row of a check page, or not
	var showTicks func()
	drawing := false // a tick box is set from code, not ticked
	var reflow *movingRows
	factory := gtk.NewSignalListItemFactory()
	d.hook(factory, factory.ConnectSetup(func(obj *coreglib.Object) {
		if li, ok := obj.Cast().(*gtk.ListItem); ok {
			lbl := gtk.NewLabel("")
			lbl.AddCSSClass("spot-list-row")
			lbl.SetXAlign(0)
			lbl.SetHExpand(true)
			// A long label gives way: it must not push a switch out of the list.
			lbl.SetEllipsize(pango.EllipsizeEnd)
			box := gtk.NewBox(gtk.OrientationHorizontal, 12)
			box.AddCSSClass("spot-menu-row")
			// The tick box of a check page's rows; hidden on other rows.
			cb := gtk.NewCheckButton()
			cb.AddCSSClass("spot-check")
			cb.SetName("tick")
			cb.SetFocusable(false)
			cb.SetVAlign(gtk.AlignCenter)
			cb.SetVisible(false)
			d.hook(cb, cb.ConnectToggled(func() {
				i := int(li.Position())
				if !drawing && i >= 0 && i < len(m.rows) && m.rows[i].given != nil {
					tickRow(*m.rows[i].given, cb.Active())
				}
			}))
			box.Append(cb)
			box.Append(lbl)
			li.SetChild(box)
			rowItems = append(rowItems, li)
			reflow.add(li)
			if len(cfg.Actions) > 0 {
				onRow(box, li)
			}
		}
	}))
	d.hook(factory, factory.ConnectBind(func(obj *coreglib.Object) {
		li, ok := obj.Cast().(*gtk.ListItem)
		if !ok {
			return
		}
		box, ok := li.Child().(*gtk.Box)
		so, ok2 := li.Item().Cast().(*gtk.StringObject)
		if !ok || !ok2 {
			return
		}
		rowLabel(box).SetText(so.String())
		drawRow(li)
	}))
	lv := gtk.NewListView(selection, &factory.ListItemFactory)
	reflow = moveRows(cfg, lv, model)
	lv.AddCSSClass("spot-list")
	scrolled := gtk.NewScrolledWindow()
	scrolled.SetMinContentHeight(height)
	scrolled.SetChild(lv)
	scrolled.SetHExpand(true)
	scrolled.SetVExpand(true)
	scrolled.AddCSSClass("spot-list-scroll")
	// A page can be a grid of tiles instead; search results are always the list.
	grid := newMenuGrid(height)
	row := gtk.NewBox(gtk.OrientationVertical, 4)
	row.AddCSSClass("spot-item")
	row.Append(search)
	row.Append(scrolled)
	row.Append(grid.scrolled)
	none := note(nothingApplies) // a page show_if left nothing of
	none.SetVisible(false)
	row.Append(none)
	// What is ticked, on a check page: also what a search has moved away.
	ticks := gtk.NewLabel("")
	ticks.AddCSSClass("spot-checked")
	ticks.SetXAlign(0)
	ticks.SetEllipsize(pango.EllipsizeEnd)
	ticks.SetVisible(false)
	row.Append(ticks)
	root.Append(row)
	// Why a mod's rows are not there, or are old; or why a request failed.
	problem := gtk.NewLabel("")
	problem.AddCSSClass("spot-error")
	problem.SetXAlign(0)
	wrapAnywhere(problem)
	problem.SetVisible(false)
	if cfg.Footer != "" {
		f := gtk.NewLabel(cfg.Footer)
		f.AddCSSClass("spot-footer")
		f.SetXAlign(0)
		root.Append(f)
	}
	placeError(root, problem, header, cfg)
	d.root = root
	d.firstFocus = search
	// search = false: the box only while something is typed. The keys reach
	// onKey first whatever has focus, and the first printable one brings it.
	hideSearch := !cfg.SearchShown()
	if hideSearch {
		search.SetVisible(false)
		root.SetFocusable(true)
		d.firstFocus = root
	}
	// focusSearch focuses the box, or the menu while the box is hidden.
	focusSearch := func() {
		if search.Visible() {
			search.GrabFocus()
		} else {
			root.GrabFocus()
		}
	}

	var stopEnd func() // gives up a live query when the menu ends
	end := func(r result) {
		if d.done {
			return
		}
		d.done = true
		if stopEnd != nil {
			stopEnd()
		}
		d.endActions()
		d.finish(r)
	}
	d.cancel = func() { end(result{}) }

	runner := &actionRunner{d: d, cfg: cfg, env: env, dir: dir,
		end: func() { end(result{submitted: true, then: thenNothing}) }}
	acts := newActionMenu(d, root, runner.run)
	switches := &menuSwitches{d: d, cfg: cfg, env: env, dir: dir, mods: mods, states: map[switchKey]*menuSwitch{}}
	values := newMenuValues(d, cfg, env, dir, mods)
	// drawRow shows a row as what it is: a heading, a switch, or neither.
	drawRow = func(li *gtk.ListItem) {
		box, ok := li.Child().(*gtk.Box)
		i := int(li.Position())
		if !ok || i < 0 || i >= len(m.rows) {
			return
		}
		r := m.rows[i]
		lbl := rowLabel(box)
		classOn(lbl, "spot-heading", r.heading())
		li.SetSelectable(!r.heading())
		li.SetActivatable(!r.heading())
		for old := lbl.NextSibling(); old != nil; old = lbl.NextSibling() {
			box.Remove(old)
		}
		if values.is(r) {
			box.Append(values.mark(r))
		}
		switches.classes(box, r)
		if switches.is(r) {
			box.Append(switches.mark(r))
		}
		cb := box.FirstChild().(*gtk.CheckButton)
		tickable := r.given != nil && !r.given.Heading && r.given.State == nil && cfg.Pages[r.page].Check
		cb.SetVisible(tickable)
		drawing = true
		cb.SetActive(tickable && m.isTicked(r.given.Key))
		drawing = false
	}
	rowWidget := func(i int) gtk.Widgetter {
		for _, li := range rowItems {
			if c := li.Child(); c != nil && int(li.Position()) == i && gtk.BaseWidget(c).Mapped() {
				return c
			}
		}
		return nil
	}
	// targetAt is the row at i, if it has actions.
	targetAt := func(i int) (target, bool) {
		if i < 0 || i >= len(m.rows) {
			return target{}, false
		}
		r := m.rows[i]
		if r.heading() {
			return target{}, false
		}
		p := cfg.Pages[r.page]
		set := r.entry.Actions
		if set == "" {
			set = p.Actions
		}
		if set == "" {
			return target{}, false
		}
		name := config.WithoutIcon(r.text)
		t := target{label: name, value: name, set: cfg.Actions[set]}
		if r.given != nil {
			t.label, t.value, t.outside, t.allowDash = r.given.Label, r.given.Key, true, p.AllowLeadingDash
		}
		return t, true
	}
	onRow = func(w gtk.Widgetter, li *gtk.ListItem) {
		acts.right(w, func() (target, bool) {
			selection.SetSelected(li.Position())
			return targetAt(int(li.Position()))
		})
	}

	say := func(text string) {
		problem.SetText(text)
		problem.SetVisible(text != "")
	}
	runner.say = say
	// showTicks says what is ticked, on a check page.
	showTicks = func() {
		on := cfg.Pages[m.page].Check
		ticks.SetVisible(on) // there from the start: appearing, it would move the rows
		text := ""
		if len(m.ticked) > 0 {
			names := make([]string, len(m.ticked))
			for i, t := range m.ticked {
				names[i] = t.Label
			}
			text = fmt.Sprintf("%d ticked: %s", len(m.ticked), strings.Join(names, ", "))
		}
		ticks.SetText(text)
	}
	tickRow = func(r config.Row, on bool) {
		if m.isTicked(r.Key) == on {
			return
		}
		m.tick(r, on)
		showTicks()
		for _, li := range rowItems {
			if li.Item() != nil {
				drawRow(li)
			}
		}
	}
	acts.current = func(gtk.Widgetter) (target, bool) {
		i := int(selection.Selected())
		if grid.on {
			i = grid.at
		}
		t, ok := targetAt(i)
		if !ok {
			return t, false
		}
		if grid.on {
			t.at = grid.tiles[i]
		} else if w := rowWidget(i); w != nil {
			t.at = w
		}
		return t, true
	}
	grid.rows = func(i int) menuRow { return m.rows[i] }
	grid.made = func(tile *gtk.FlowBoxChild, i int) {
		if i < len(m.rows) && switches.is(m.rows[i]) {
			state := gtk.NewLabel("")
			state.AddCSSClass("spot-tile-state")
			tile.Child().(*gtk.Box).Append(state)
			switches.classes(tile, m.rows[i])
			grid.states[i] = state
			grid.label(i, switches)
		} else if i < len(m.rows) && values.is(m.rows[i]) {
			state := gtk.NewLabel("")
			state.AddCSSClass("spot-tile-state")
			state.AddCSSClass("spot-menu-value")
			tile.Child().(*gtk.Box).Append(state)
			grid.states[i] = state
			text, known := values.text(m.rows[i])
			state.SetText(text)
			classOn(state, "spot-unknown", !known)
		}
		acts.right(tile, func() (target, bool) {
			grid.choose(i)
			return targetAt(i)
		})
	}
	// show puts the rows for what is typed on screen, with row sel selected.
	var show func(int)
	// fetch gets the rows of at, once, and shows them if they are still wanted.
	var liveStop context.CancelFunc // gives up the live query being fetched
	// A mod answers one request at a time, and one typed over runs on in it: a
	// live ask page has one in flight, and the query typed meanwhile waits.
	asking := false
	var carried *fetched // fetched again: what the fetch replaces, shown until it ends
	var carriedAt source
	var queued func()
	var fetch func(p *config.Page, at source, sel int, ctx context.Context)
	fetch = func(p *config.Page, at source, sel int, ctx context.Context) {
		f := &fetched{}
		if carried != nil && carriedAt == at && carried.done && !carried.failed() {
			f.prev = carried.rows
		}
		carried = nil
		if len(m.sources) >= maxSources { // a long visit's picks and queries
			for k := range m.sources {
				if k != m.live && k != m.sourceOf(cfg.Pages[m.page], m.live.query) {
					delete(m.sources, k)
				}
			}
		}
		m.sources[at] = f
		asked := scheduler.Asked{Query: at.query}
		if p.Picks() { // a group page's one fetch is no pick's
			asked.Picked, asked.PickedLabel = m.picked, m.pickedName
		}
		serial := p.Live && p.Ask != ""
		if serial {
			asking = true
			ctx = context.Background() // the mod cannot be stopped: its answer is waited for
		}
		go func() {
			rows, note := scheduler.FetchPage(ctx, cfg.Check, p, asked, env, dir, mods)
			coreglib.IdleAdd(func() {
				if serial {
					asking = false
					if next := queued; next != nil {
						queued = nil
						next()
					}
				}
				if ctx.Err() != nil { // typed over, or the page left
					if m.sources[at] == f {
						delete(m.sources, at)
					}
					return
				}
				f.rows, f.note, f.done = rows, note, true
				now := cfg.Pages[m.page]
				if m.sources[at] != f { // fetched again since (F5, a switch): that one says
					return
				}
				if d.done || m.sourceOf(now, at.query) != at || now.Live && strings.TrimSpace(search.Text()) != at.query {
					return
				}
				if now.Live {
					if m.live != at {
						delete(m.sources, m.live) // one query's rows are kept: the one shown
					}
					m.live = at
				}
				// Fetched again, rows that came cleanly clear nothing: what was
				// said was cleared when asked, and what is said now came since.
				if f.note != "" || f.prev == nil {
					say(f.note)
				}
				if f.prev != nil { // fetched again: the row selected now stays so
					sel = int(selection.Selected())
					if grid.on {
						sel = grid.at
					}
					key := ""
					if sel >= 0 && sel < len(m.rows) && m.rows[sel].given != nil && !m.rows[sel].heading() {
						key = m.rows[sel].given.Key
					}
					if now.Check { // a row that went is no longer ticked
						m.ticked = slices.DeleteFunc(m.ticked, func(t config.Row) bool {
							return !slices.ContainsFunc(f.rows, func(r config.Row) bool { return r.Key == t.Key })
						})
					}
					if key != "" {
						for i, r := range m.find(search.Text()) {
							if r.given != nil && !r.heading() && r.given.Key == key {
								sel = i
								break
							}
						}
					}
				}
				show(sel)
			})
		}()
	}
	var liveTimer coreglib.SourceHandle
	// stopLive gives up the live query waiting or being fetched.
	stopLive := func() {
		if liveTimer != 0 {
			coreglib.SourceRemove(liveTimer)
			liveTimer = 0
		}
		if liveStop != nil {
			liveStop()
			liveStop = nil
		}
		queued = nil
	}
	stopEnd = stopLive
	// want asks for the rows of the page shown, once for each source; on a
	// live page for what is typed, a moment after the last key.
	want := func(sel int) {
		p := cfg.Pages[m.page]
		if !p.Dynamic() {
			say("")
			return
		}
		if !p.Live {
			at := m.sourceOf(p, "")
			if f := m.sources[at]; f != nil && !f.failed() {
				say(f.note)
				return
			}
			say("")
			fetch(p, at, sel, context.Background())
			return
		}
		stopLive()
		query := strings.TrimSpace(search.Text())
		if len([]rune(query)) < p.MinQuery() {
			delete(m.sources, m.live)
			m.live = source{}
			say("")
			return
		}
		at := m.sourceOf(p, query)
		// A query that failed is asked again when come back to from another,
		// not for a space typed after it.
		if f := m.sources[at]; f != nil && f.done && (!f.failed() || at == m.live) {
			m.live = at
			say(f.note)
			return
		}
		ctx, stop := context.WithCancel(context.Background())
		liveStop = stop
		liveTimer = coreglib.TimeoutAdd(uint(p.Debounce().Milliseconds()), func() bool {
			liveTimer = 0
			if p.Ask != "" && asking {
				queued = func() { fetch(p, at, 0, ctx) }
				return false
			}
			fetch(p, at, 0, ctx)
			return false
		})
	}
	var shownTexts []string // what show last drew
	shownGrid, shownCols, shownPage := false, 0, ""
	show = func(sel int) {
		m.query = search.Text()
		m.rows = m.find(m.query)
		texts := make([]string, len(m.rows))
		for i, r := range m.rows {
			texts[i] = r.text
		}
		if sel == 0 && strings.TrimSpace(m.query) != "" {
			sel = m.best
		}
		if sel < 0 || sel >= len(texts) {
			sel = 0
		}
		for sel < len(m.rows)-1 && m.rows[sel].heading() {
			sel++
		}
		cols := cfg.PageColumns(m.page)
		if p := cfg.Pages[m.page]; p.Check || p.Live {
			cols = 1 // ticks and a query are the list's
		}
		grid.on = cols > 1 && strings.TrimSpace(m.query) == ""
		scrolled.SetVisible(!grid.on)
		grid.scrolled.SetVisible(grid.on)
		page := cfg.Pages[m.page]
		none.SetVisible(len(m.rows) == 0 && m.query == "" && !page.Dynamic() && len(page.Entry) == 0)
		same := slices.Equal(texts, shownTexts) && grid.on == shownGrid && cols == shownCols && m.page == shownPage
		shownTexts, shownGrid, shownCols, shownPage = texts, grid.on, cols, m.page
		switch {
		case same && grid.on: // as it was (fetched again): nothing is drawn anew
			if grid.at != sel {
				grid.choose(sel)
			}
		case same:
			if len(texts) > 0 && int(selection.Selected()) != sel {
				selection.SetSelected(uint(sel))
				lv.ScrollTo(uint(sel), gtk.ListScrollFocus|gtk.ListScrollSelect, nil)
			}
		case grid.on:
			model.Splice(0, model.NItems(), nil)
			grid.fill(texts, cols)
			grid.choose(sel)
		default:
			grid.fill(nil, cols)
			model.Splice(0, model.NItems(), texts)
			if len(texts) > 0 {
				selection.SetSelected(uint(sel))
				lv.ScrollTo(uint(sel), gtk.ListScrollFocus|gtk.ListScrollSelect, nil)
				if sel == 1 && m.rows[0].heading() { // its heading stays in sight
					scrolled.VAdjustment().SetValue(0)
				}
			}
		}
		switches.read(m.rows)
		values.read(m.rows)
		title := cfg.PageTitle(m.page)
		deeper := len(m.history) > 0 || back != nil
		plain.SetText(title)
		titled.SetText(title)
		plain.SetVisible(!deeper && title != "")
		header.SetVisible(deeper)
		showTicks()
	}
	var armRefresh func()   // the page shown's refresh timer, set below
	depth := len(m.history) // of the page shown, to tell going back from going on
	var paint *gtk.WidgetPaintable
	if cfg.Moves.Out.On() {
		paint = gtk.NewWidgetPaintable(row) // the page to leave with
	}
	enterPage := func(page, picked, pickedName string, sel int) {
		way := enterForward
		if len(m.history) < depth {
			way = enterBack
		}
		depth = len(m.history)
		reflow.forget() // a page comes as a whole
		if paint != nil && d.depart != nil {
			d.depart(paint, row, way)
		}
		if cfg.Pages[m.page].Live {
			delete(m.sources, m.live) // asked again on coming back
		}
		m.page, m.picked, m.pickedName = page, picked, pickedName
		m.ticked, m.live = nil, source{}
		stopLive()
		if cfg.Pages[page].Live {
			search.SetSearchDelay(0) // the page waits delay itself
		} else {
			search.SetSearchDelay(150)
		}
		switches.forget()
		values.forget()
		values.follow(page)
		search.SetText("")
		want(sel)
		show(sel)
		armRefresh()
		if cfg.Moves.In.On() {
			enter(row, way)
		}
	}
	goBack := func() {
		if d.done {
			return
		}
		if n := len(m.history); n > 0 {
			step := m.history[n-1]
			m.history = m.history[:n-1]
			enterPage(step.page, step.picked, step.pickedName, step.row)
			return
		}
		if back == nil {
			return
		}
		if back.Cmd != "" {
			if err := spawn(cfg.Check, back.Cmd, withoutEnv(env, "SPOT_BACK"), dir); err != nil {
				say(err.Error())
				return
			}
		}
		end(result{code: protocol.ExitBack})
	}
	activate := func() {
		if d.done {
			return
		}
		if p := cfg.Pages[m.page]; p.Live {
			if search.Text() != m.query { // typed faster than the search follows
				want(0)
				show(0)
			}
			// Until the rows of what is typed are here, Enter picks nothing:
			// not a row of the query before, nor a written entry.
			if q := strings.TrimSpace(search.Text()); len([]rune(q)) >= p.MinQuery() && m.live.query != q {
				return
			}
		} else if search.Text() != m.query {
			show(0)
		}
		i := int(selection.Selected())
		if grid.on {
			i = grid.at
		}
		if i < 0 || i >= len(m.rows) || m.rows[i].heading() {
			return
		}
		r := m.rows[i]
		if switches.is(r) {
			switches.flip(r, func() []menuRow { return m.rows })
			return
		}
		var given []string // a mod's row, for the command, in its environment
		if r.given != nil {
			p := cfg.Pages[r.page]
			if p.Then != "" {
				m.history = append(m.history, menuStep{m.page, i, m.picked, m.pickedName})
				enterPage(p.Then, r.given.Key, r.given.Label, 0)
				return
			}
			// What is acted on: the ticked rows, else the one picked.
			chosen := []config.Row{*r.given}
			if p.Check && len(m.ticked) > 0 {
				chosen = slices.Clone(m.ticked)
			}
			for _, c := range chosen {
				// Nothing from outside may pass for an option of the command.
				if strings.HasPrefix(c.Key, "-") && !p.AllowLeadingDash {
					say(fmt.Sprintf("%q starts with a dash and would be read as an option (allow_leading_dash = true if that is meant)", c.Key))
					return
				}
				// One a line: a key of several lines would read as more than one.
				if strings.ContainsAny(c.Key, "\n\r") && len(chosen) > 1 {
					say(fmt.Sprintf("%q is more than one line: it cannot be one of several", c.Key))
					return
				}
			}
			keys := make([]string, len(chosen))
			names := make([]string, len(chosen))
			for j, c := range chosen {
				keys[j], names[j] = c.Key, c.Label
			}
			if p.Call != "" {
				if mods == nil {
					say("mods are not available here")
					return
				}
				d.busy = true
				root.SetSensitive(false)
				go func(keys []string) {
					err := mods.Call(p.Call, keys)
					coreglib.IdleAdd(func() {
						d.busy = false
						root.SetSensitive(true)
						if d.done {
							return
						}
						if err != nil {
							say(err.Error())
							focusSearch()
							if d.idle != nil {
								d.idle() // a replace that waited for the call goes now
							}
							return
						}
						end(result{submitted: true, then: thenNothing})
					})
				}(keys)
				return
			}
			r.entry = config.Entry{Exec: p.Exec, Terminal: p.Terminal, Hold: p.Hold}
			given = []string{"SPOT_VALUE=" + r.given.Key, "SPOT_LABEL=" + r.given.Label,
				"SPOT_VALUES=" + strings.Join(keys, "\n"), "SPOT_LABELS=" + strings.Join(names, "\n"),
				"SPOT_PICKED=" + m.picked, "SPOT_PICKED_LABEL=" + m.pickedName}
			if p.Live {
				given = append(given, "SPOT_QUERY="+m.live.query)
			}
		}
		if r.given == nil && r.page == m.page {
			// A written entry of a page reached by a pick, or of a live page,
			// gets them too: "all versions of $SPOT_PICKED".
			if m.picked != "" {
				given = append(given, "SPOT_PICKED="+m.picked, "SPOT_PICKED_LABEL="+m.pickedName)
			}
			if cfg.Pages[m.page].Live {
				given = append(given, "SPOT_QUERY="+m.live.query)
			}
		}
		if r.entry.Page != "" {
			// Back leads up the pages it is really on, each with its row.
			at := m.page
			for _, next := range append(slices.Clone(r.below), r.entry.Page) {
				sel := entryTo(cfg, at, next)
				step := menuStep{page: at, row: sel}
				if at == m.page { // Back here comes to the rows of the same pick
					step.picked, step.pickedName = m.picked, m.pickedName
				}
				m.history = append(m.history, step)
				at = next
			}
			enterPage(at, "", "", 0)
			return
		}
		perform := func() {
			if r.entry.Dialog != "" {
				self, err := os.Executable()
				if err != nil || !utf8.ValidString(self) {
					self = "spot"
				}
				openDialog(d, cfg.Check, path, r.entry.Dialog, env, dir, shellQuote(self)+" --page "+shellQuote(r.page)+" "+shellQuote(path),
					cfg.Window, say, func() { end(result{submitted: true, then: thenNothing}) })
				return
			}
			if r.entry.Action != nil {
				// A built-in action, done here as a mod's request is: the menu
				// waits, and what refuses or fails is said in it.
				d.busy, d.acting = true, true
				root.SetSensitive(false)
				ctx := d.actionContext()
				go func(a config.ActionCall) {
					err := doAction(ctx, a)
					coreglib.IdleAdd(func() {
						d.busy, d.acting = false, false
						root.SetSensitive(true)
						if d.done {
							return
						}
						if err != nil {
							say(err.Error())
							focusSearch()
							return
						}
						end(result{submitted: true, then: thenNothing})
					})
				}(r.entry.Action)
				return
			}
			cmd, runEnv := menuCommand(cfg, path, r, env, given)
			start, err := launcher.Detached(cfg.Check, cmd, runEnv, dir, inside(r.entry)...)
			if err != nil {
				say(err.Error())
				return
			}
			// Close first: what runs may want the keyboard or the screen. One that
			// opens a dialog with a Back here gets the window handed over.
			then := thenNothing
			if r.entry.Back {
				then = thenDialog
			}
			end(result{submitted: true, then: then})
			start()
		}
		if r.entry.Confirm != "" {
			var at gtk.Widgetter
			if grid.on {
				at = grid.tiles[i]
			} else if w := rowWidget(i); w != nil {
				at = w
			}
			// Where it cannot be asked, it is not done.
			acts.ask(r.entry.Confirm, at, perform)
			return
		}
		perform()
	}

	switches.say = say
	values.say = say
	switches.redraw = func() {
		if grid.on {
			for i, tile := range grid.tiles {
				switch {
				case i >= len(m.rows):
				case switches.is(m.rows[i]):
					switches.classes(tile, m.rows[i])
					grid.label(i, switches)
				case values.is(m.rows[i]) && grid.states[i] != nil:
					text, known := values.text(m.rows[i])
					grid.states[i].SetText(text)
					classOn(grid.states[i], "spot-unknown", !known)
				}
			}
			return
		}
		for _, li := range rowItems {
			if li.Item() != nil {
				drawRow(li)
			}
		}
	}
	switches.refetch = func() {
		p := cfg.Pages[m.page]
		sel := int(selection.Selected())
		if grid.on {
			sel = grid.at
		}
		carriedAt = m.sourceOf(p, m.live.query)
		carried = m.sources[carriedAt]
		delete(m.sources, carriedAt)
		want(sel)
	}
	// fetchAgain fetches the page shown again, as the mod manager reads again;
	// not while any are still being fetched: a mod asked twice could ask for a
	// password twice.
	fetchAgain := func() {
		p := cfg.Pages[m.page]
		if !p.Dynamic() {
			return
		}
		query := ""
		if p.Live {
			query = strings.TrimSpace(search.Text())
		}
		f := m.sources[m.sourceOf(p, query)]
		if (f == nil || f.done) && liveTimer == 0 && !(p.Ask != "" && asking) {
			switches.refetch() // the rows shown stay until the new ones come
		}
	}
	// A page with refresh is fetched again every so often while it is shown.
	var refreshTimer coreglib.SourceHandle
	armRefresh = func() {
		if refreshTimer != 0 {
			coreglib.SourceRemove(refreshTimer)
			refreshTimer = 0
		}
		p := cfg.Pages[m.page]
		if d.done || p.Refresh <= 0 {
			return
		}
		refreshTimer = coreglib.TimeoutAdd(uint(p.Refresh), func() bool {
			if d.done {
				refreshTimer = 0
				return false
			}
			if !d.busy {
				fetchAgain()
			}
			return true
		})
	}
	stopEnd = func() {
		stopLive()
		if refreshTimer != 0 {
			coreglib.SourceRemove(refreshTimer)
			refreshTimer = 0
		}
	}
	// step moves the selection, past headings.
	step := func(by int) {
		n := len(m.rows)
		if n == 0 {
			return
		}
		i := max(0, min(n-1, int(selection.Selected())+by))
		one := 1
		if by < 0 {
			one = -1
		}
		for i >= 0 && i < n && m.rows[i].heading() {
			i += one
		}
		if i < 0 || i >= n {
			if i < 0 { // up to the heading above the first row
				scrolled.VAdjustment().SetValue(0)
			}
			return
		}
		moveSelection(selection, lv, i-int(selection.Selected()))
	}

	values.redraw = func() { switches.redraw() }
	d.resumed = func() {
		switches.forget()
		switches.read(m.rows)
		values.forget()
		values.read(m.rows)
		switches.redraw()
	}

	d.hook(btn, btn.ConnectClicked(goBack))
	d.hook(search, search.ConnectSearchChanged(func() {
		switch text := search.Text(); {
		case hideSearch && text == "" && search.Visible():
			search.SetVisible(false)
			root.GrabFocus()
		case hideSearch && text != "" && !search.Visible(): // a paste that came late
			search.SetVisible(true)
			search.GrabFocus()
			search.SetPosition(-1)
		}
		if search.Text() != m.query {
			if cfg.Pages[m.page].Live {
				want(0)
			}
			show(0)
		}
	}))
	d.hook(lv, lv.ConnectActivate(func(pos uint) {
		selection.SetSelected(pos)
		activate()
	}))
	d.hook(grid.flow, grid.flow.ConnectChildActivated(func(child *gtk.FlowBoxChild) {
		grid.choose(child.Index())
		activate()
	}))
	d.hook(root, root.ConnectMap(func() {
		if d.saved == nil {
			d.focusFirst()
		}
	}))
	d.onKey = func(keyval uint, state gdk.ModifierType, focus gtk.Widgetter) bool {
		if d.busy {
			// Esc while a built-in action runs gives it up, and closes the
			// menu as Esc does: what the action did so far stays done. A mod
			// call cannot be given up: Esc waits for it, as before.
			if keyval == gdk.KEY_Escape && d.acting {
				end(result{})
				return true
			}
			return false
		}
		if acts.key(keyval, state, focus) {
			return true
		}
		switch {
		case keyval == gdk.KEY_Escape:
			end(result{})
		case keyval == gdk.KEY_F5 || (keyval == gdk.KEY_r || keyval == gdk.KEY_R) && state&gdk.ControlMask != 0:
			startAgain(mods)
			fetchAgain()
			values.forget()
			values.read(m.rows)
			switches.redraw()
		case keyval == gdk.KEY_Left && state&gdk.AltMask != 0:
			goBack()
		case keyval == gdk.KEY_BackSpace && state&(gdk.ShiftMask|gdk.ControlMask|gdk.AltMask) == 0 && search.Text() == "":
			goBack()
		case keyval == gdk.KEY_Return || keyval == gdk.KEY_KP_Enter:
			activate()
		case cfg.Pages[m.page].Check && (keyval == gdk.KEY_Tab && state&(gdk.ShiftMask|gdk.ControlMask|gdk.AltMask) == 0 ||
			keyval == gdk.KEY_space && search.Text() == ""):
			i := int(selection.Selected())
			if i >= 0 && i < len(m.rows) && m.rows[i].given != nil && !m.rows[i].heading() && m.rows[i].given.State == nil {
				tickRow(*m.rows[i].given, !m.isTicked(m.rows[i].given.Key))
			}
			if keyval == gdk.KEY_Tab {
				step(1)
			}
		case grid.on && grid.key(keyval, state, search.Text() == ""):
		case keyval == gdk.KEY_Up || keyval == gdk.KEY_KP_Up:
			step(-1)
		case keyval == gdk.KEY_Down || keyval == gdk.KEY_KP_Down:
			step(1)
		case keyval == gdk.KEY_Page_Up:
			step(-10)
		case keyval == gdk.KEY_Page_Down:
			step(10)
		case hideSearch && !search.Visible() && d.forward != nil && func() bool { ok, _ := mayType(keyval, state); return ok }():
			// The key itself to the box's text: a dead key, compose or an
			// input method makes of it what typing into a shown box would.
			// A paste comes later (search-changed shows the box then); a key
			// the text did not take hides it again. A dead key waiting for
			// its letter keeps it.
			_, paste := mayType(keyval, state)
			search.SetVisible(true)
			search.GrabFocus()
			if !d.forward(textOf(search)) || paste && search.Text() == "" {
				search.SetVisible(false)
				root.GrabFocus()
			}
		case hideSearch && !search.Visible() && typed(keyval, state) != 0: // no key press to forward
			search.SetVisible(true)
			search.GrabFocus()
			search.SetText(string(typed(keyval, state)))
			search.SetPosition(-1)
		default:
			return false
		}
		return true
	}
	values.follow(m.page)
	want(0)
	show(0)
	armRefresh()
	return d
}

// shortcut is what a key held with these is: never typing.
const shortcut = gdk.ControlMask | gdk.AltMask | gdk.SuperMask | gdk.MetaMask | gdk.HyperMask

// mayType is whether a key press may start a search: a character (not a
// space), a dead or compose key, which an input method turns into one, or a
// paste (Ctrl+V, Shift+Insert). paste says it was a paste.
func mayType(keyval uint, state gdk.ModifierType) (ok, paste bool) {
	if (keyval == gdk.KEY_v || keyval == gdk.KEY_V) && state&shortcut == gdk.ControlMask ||
		keyval == gdk.KEY_Insert && state&gdk.ShiftMask != 0 && state&shortcut == 0 {
		return true, true
	}
	if state&shortcut != 0 {
		return false, false
	}
	dead := keyval >= gdk.KEY_dead_grave && keyval <= gdk.KEY_dead_greek || keyval == gdk.KEY_Multi_key
	return dead || typed(keyval, state) != 0, false
}

// textOf is the text widget inside a search box, which takes the keys.
func textOf(search *gtk.SearchEntry) gtk.Widgetter {
	for c := search.FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		if t, ok := c.(*gtk.Text); ok {
			return t
		}
	}
	return search
}

// typed is the character keyval types, 0 for none or for a shortcut (Ctrl,
// Alt, Super held) or a space, which starts no search.
func typed(keyval uint, state gdk.ModifierType) rune {
	if state&shortcut != 0 {
		return 0
	}
	r := rune(gdk.KeyvalToUnicode(keyval))
	if r == ' ' || !unicode.IsPrint(r) {
		return 0
	}
	return r
}

// entryTo is the row of page that leads to next.
func entryTo(cfg *config.Config, page, next string) int {
	return max(0, slices.IndexFunc(cfg.Pages[page].Entry, func(e config.Entry) bool { return e.Page == next }))
}

// maxSources is how many pages' rows, per pick and query, a menu keeps.
const maxSources = 64

// maxFound limits the hits from deeper pages.
const maxFound = 200

// find is the rows for query: the entries of this page that match, best first,
// then those of the pages below it, shown with the way there.
func (m *menu) find(query string) []menuRow {
	page := m.cfg.Pages[m.page]
	here := page.Entry
	all, ready := m.here()
	if !ready {
		// Until a mod's rows are here nothing is shown: a written row at the top
		// would be what an early Enter picks.
		return nil
	}
	m.best = 0
	if strings.TrimSpace(query) == "" || page.Live { // a live page's rows are its query's answer
		return all
	}
	type hit struct {
		row   menuRow
		score int
	}
	var near, far []hit
	sections := slices.ContainsFunc(all, menuRow.heading)
	var head *menuRow // of the section being looked at, until one under it matches
	best := -1
	for _, r := range all {
		if r.heading() {
			head = &r
			continue
		}
		s := match.SmartScore(r.text, query)
		if s < 0 && hasWords(r.entry.Keywords, query) { // words that are not shown count less
			s = 1
		}
		if s < 0 {
			continue
		}
		if head != nil {
			near = append(near, hit{*head, 0})
			head = nil
		}
		if sections && s > best {
			best, m.best = s, len(near)
		}
		near = append(near, hit{r, s})
	}
	// Breadth first, so that of equal hits the nearest comes first. A page
	// reached twice, or that leads back, is looked at once.
	type place struct {
		page string
		way  []string // after the page shown, this one included
	}
	seen := map[string]bool{m.page: true}
	for _, h := range m.history {
		seen[h.page] = true // what is above is not below
	}
	var queue []place
	// A page reached by picking a mod's row (then) means nothing without that
	// row, so search follows written entries only.
	follow := func(entries []config.Entry, way []string) {
		for _, e := range entries {
			if e.Page != "" && !seen[e.Page] {
				seen[e.Page] = true
				queue = append(queue, place{e.Page, append(slices.Clone(way), e.Page)})
			}
		}
	}
	follow(here, nil)
	for i := 0; i < len(queue); i++ {
		p := queue[i]
		var crumbs []string
		for _, name := range p.way {
			crumbs = append(crumbs, config.WithoutIcon(m.cfg.PageTitle(name)))
		}
		for at, e := range m.cfg.Pages[p.page].Entry {
			if e.Heading != "" {
				continue
			}
			name := config.WithoutIcon(e.Label)
			// A hit on the entry's own name beats one that needs the way too.
			score := match.SmartScore(name, query)
			if score >= 0 {
				score += 10000
			} else if score = match.SmartScore(strings.Join(crumbs, " ")+" "+name, query); score < 0 {
				if !hasWords(e.Keywords+" "+name+" "+strings.Join(crumbs, " "), query) || e.Keywords == "" {
					continue
				}
				score = 1
			}
			text := iconOf(e.Label) + strings.Join(append(slices.Clone(crumbs), name), " › ")
			far = append(far, hit{menuRow{text: text, entry: e, page: p.page, below: p.way, at: at}, score})
		}
		follow(m.cfg.Pages[p.page].Entry, p.way)
	}
	var rows []menuRow
	for n, hits := range [][]hit{near, far} {
		if n != 0 || !sections { // under headings the rows keep their places
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
		}
		for _, h := range hits {
			rows = append(rows, h.row)
		}
		if len(rows) > maxFound {
			return rows[:maxFound]
		}
	}
	return rows
}

// here is every row of the page shown; ready is false while a mod's are fetched.
func (m *menu) here() (rows []menuRow, ready bool) {
	p := m.cfg.Pages[m.page]
	if p.Dynamic() {
		at := m.sourceOf(p, "")
		if p.Live {
			at = m.live
		}
		f := m.sources[at]
		if p.Live && f == nil { // nothing asked yet: no rows, the written ones work
			f = &fetched{done: true}
		}
		if f == nil || !f.done && f.prev == nil {
			return nil, false
		}
		given := f.rows
		if !f.done { // fetched again: the rows before, until the new ones come
			given = f.prev
		}
		for i, r := range given {
			if p.Group && m.picked != "" && r.Group != m.picked {
				continue
			}
			rows = append(rows, menuRow{text: r.Label, page: m.page, given: &given[i], at: -1})
		}
	}
	for at, e := range p.Entry {
		text := e.Label
		if e.Heading != "" {
			text = e.Heading
		}
		rows = append(rows, menuRow{text: text, entry: e, page: m.page, at: at})
	}
	return rows, true
}

// iconOf is what WithoutIcon takes off a label.
func iconOf(label string) string {
	return label[:max(0, len(label)-len(config.WithoutIcon(label)))]
}

// inside is what the command menuCommand makes for e runs in turn: a
// terminal's line, which is checked too (#56).
func inside(e config.Entry) []string {
	if e.Exec == "" && e.Terminal != "" {
		return []string{e.Terminal}
	}
	return nil
}

// menuCommand is the shell command an entry runs, and its environment. Nothing
// but what the config says becomes part of the command: given, the row of a mod
// as NAME=value, is only ever in the environment.
func menuCommand(cfg *config.Config, path string, r menuRow, env, given []string) (string, []string) {
	env = withoutEnv(env, "SPOT_BACK")
	// What the caller inherited from another dialog is not this row's.
	env = slices.DeleteFunc(env, func(kv string) bool {
		return strings.HasPrefix(kv, "SPOT_VALUE") || strings.HasPrefix(kv, "SPOT_LABEL=") || strings.HasPrefix(kv, "SPOT_LABELS=") ||
			strings.HasPrefix(kv, "SPOT_PICKED") || strings.HasPrefix(kv, "SPOT_QUERY=")
	})
	env = append(env, given...)
	e := r.entry
	switch {
	case e.Exec != "":
		if e.Back {
			self, err := os.Executable()
			if err != nil || !utf8.ValidString(self) {
				self = "spot"
			}
			env = append(env, "SPOT_BACK="+shellQuote(self)+" --page "+shellQuote(r.page)+" "+shellQuote(path))
		}
		return e.Exec, env
	case e.Terminal != "":
		terminal := "xdg-terminal-exec"
		if cfg.Menu != nil && cfg.Menu.Terminal != "" {
			terminal = cfg.Menu.Terminal
		}
		inside := e.Terminal
		if e.Hold {
			inside += "\nprintf '\\nPress Enter to close.'; read -r _"
		}
		// A terminal may not pass its caller's environment on (one started by a
		// session service does not), so the row is set inside it too.
		// The config's folder goes in the same way.
		for _, kv := range env {
			if strings.HasPrefix(kv, scheduler.ConfigDirVar+"=") {
				given = append(slices.Clip(given), kv)
			}
		}
		run := "sh -c "
		if len(given) > 0 {
			run = "env "
			for _, kv := range given {
				run += shellQuote(kv) + " "
			}
			run += "sh -c "
		}
		return terminal + " " + run + shellQuote(inside), env
	default:
		return "xdg-open " + shellQuote(e.Open), env
	}
}

// shellQuote makes s one word of a shell command.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// hasWords reports whether every word typed begins one of words. Words that
// are not shown must not match by letters scattered over them: a long list
// would match nearly anything.
func hasWords(words, query string) bool {
	have := strings.Fields(strings.ToLower(words))
	typed := strings.Fields(strings.ToLower(query))
	for _, w := range typed {
		if !slices.ContainsFunc(have, func(h string) bool { return strings.HasPrefix(h, w) }) {
			return false
		}
	}
	return len(typed) > 0 && len(have) > 0
}
