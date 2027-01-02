package ui

import (
	"context"
	"slices"
	"strings"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/launcher"
	"github.com/KopyTKG/spot/internal/match"
	"github.com/KopyTKG/spot/internal/shell"
)

// list is a searchable list: plain, multi-select, grouped, or the app launcher.
func (b *builder) list(item config.Item, row *gtk.Box) (input gtk.Widgetter) {
	d := b.d
	opts := item.Options
	var apps *launcher.Results
	var way *appsWay // the app center's choice of how apps are chosen
	if item.Type == "apps" {
		apps = launcher.NewResults(b.cfg.Apps, b.cfg.Sources, b.envOf, launcher.HomeOf(b.envOf))
		b.appsRes, b.appsID = apps, item.ID
		if item.Manage {
			apps.Manage()
		}
		opts = apps.StartLines()
	}
	// Grouped list: the rows shown are the flattened groups; `entries`
	// says what each shown line is (a header or a row).
	var gs *match.GroupSet
	var entries []match.GroupEntry
	var collapsed map[string]bool
	if item.Fold {
		gs = match.ParseGroups(opts, match.DefaultGroupSep)
		collapsed = map[string]bool{}
		for _, g := range gs.Order {
			collapsed[g] = !b.opened(g, item.FoldOpen)
		}
		entries = gs.Flatten(collapsed, "", item.Match)
		// default names a group, or a row of one: that group starts open.
		if item.Default != nil {
			want := item.DefaultString()
			if slices.Contains(gs.Order, want) {
				collapsed[want] = false
			} else {
				for _, e := range gs.Flatten(map[string]bool{}, "", item.Match) {
					if !e.Header && e.Value == want {
						collapsed[e.Group] = false
						break
					}
				}
			}
			entries = gs.Flatten(collapsed, "", item.Match)
		}
		opts = match.EntryTexts(entries)
	}
	var sw *switchRows
	switch {
	case item.Lines() && !item.Switches:
		if item.Note != "" { // why there are no rows
			b.errLabel.SetText(item.Note)
			b.errLabel.SetVisible(true)
		}
	case item.From != "" || item.Parse != "":
		sw = modRows(item.Rows, len(item.Headers) > 0)
		opts = sw.labels
		if item.Note != "" && item.From == "" {
			b.errLabel.SetText(item.Note)
			b.errLabel.SetVisible(true)
		}
	case item.Switches:
		if item.Note != "" {
			b.errLabel.SetText(item.Note)
			b.errLabel.SetVisible(true)
		}
		sw = parseSwitchRows(&item, opts)
		opts = sw.labels
	}
	// A click flips a switch row; where there is none a click only selects.
	clickActs := gsOrSwitches(item, sw)
	model := gtk.NewStringList(opts)

	search := gtk.NewSearchEntry()
	search.AddCSSClass("spot-search")
	if item.Placeholder != "" {
		search.SetPlaceholderText(item.Placeholder)
	}

	var query string
	// match = "smart" on a single-select list reorders the list itself
	// (best match first), so the filter lets everything through.
	ranked := item.Match == "smart" && !item.Multi
	filt := gtk.NewCustomFilter(func(obj *coreglib.Object) bool {
		if query == "" || ranked || gs != nil || apps != nil {
			return true
		}
		so, ok := obj.Cast().(*gtk.StringObject)
		if !ok {
			return false
		}
		if item.Match == "smart" {
			return match.SmartScore(so.String(), query) >= 0
		}
		return strings.Contains(
			strings.ToLower(so.String()),
			strings.ToLower(query),
		)
	})
	filterModel := gtk.NewFilterListModel(model, &filt.Filter)
	var selection *gtk.SingleSelection
	var multiSel *gtk.MultiSelection
	var selModel gtk.SelectionModeller
	if item.Multi {
		multiSel = gtk.NewMultiSelection(filterModel)
		selModel = multiSel
	} else {
		selection = gtk.NewSingleSelection(filterModel)
		selModel = selection
		if s := b.picking; s != nil { // in a split's first part: the second follows its pick
			b.d.hook(selection, selection.NotifyProperty("selected-item", s.picked))
		}
	}

	// Apps with icons get a richer row: icon, name and comment. The app center
	// has it without icons too: the row holds the switch.
	appRows := apps != nil && (apps.Cfg.IconsShown() || item.Manage)
	if appRows && apps.Cfg.IconsShown() {
		ensureIconPaths(apps.Paths, apps.Home)
	}
	var ck *checks
	if item.Check {
		ck = b.newChecks()
		if apps != nil { // rows of a source: ticks are kept by their value
			ck.has = func(pos int, _ string) bool { return apps.Ticked(pos) }
			ck.set = func(pos int, _ string, on bool) { apps.Tick(pos, on) }
			ck.picked = apps.TickedValues
		}
	}
	// With details a row is "NAME<TAB>DETAIL": the name is what it is.
	nameOf := func(line string) string {
		if item.Details || len(item.Headers) > 0 { // the first column
			line, _, _ = strings.Cut(line, "\t")
		}
		return line
	}
	if ck != nil && apps == nil {
		ck.name = nameOf
	}
	var tbl *table                      // columns: made with the list view, below
	var rowTarget func() (target, bool) // the selected row, for its actions
	var rowItems []*gtk.ListItem
	moves := b.cfg.Carries(item.ID) // its rows can be put on tiles
	// An application can be taken out of the launcher from its row.
	removes := apps != nil && !item.Manage && apps.Hideable()
	acted := item.Actions != "" || removes
	var reflow *movingRows
	factory := gtk.NewSignalListItemFactory()
	d.hook(factory, factory.ConnectSetup(func(obj *coreglib.Object) {
		li, ok := obj.Cast().(*gtk.ListItem)
		if !ok {
			return
		}
		reflow.add(li)
		if moves || acted || item.Manage {
			rowItems = append(rowItems, li)
		}
		if acted {
			defer func() { // once the row has its widget
				b.acts.right(li.Child(), func() (target, bool) {
					if rowTarget == nil || selection == nil {
						return target{}, false
					}
					selection.SetSelected(li.Position())
					return rowTarget()
				})
			}()
		}
		if appRows {
			box := gtk.NewBox(gtk.OrientationHorizontal, 12)
			box.AddCSSClass("spot-list-row")
			box.AddCSSClass("spot-app")
			img := gtk.NewImage()
			img.AddCSSClass("spot-app-icon")
			img.SetVAlign(gtk.AlignCenter)
			text := gtk.NewBox(gtk.OrientationVertical, 0)
			text.AddCSSClass("spot-app-text")
			text.SetVAlign(gtk.AlignCenter)
			name := gtk.NewLabel("")
			name.AddCSSClass("spot-app-name")
			name.SetXAlign(0)
			name.SetEllipsize(pango.EllipsizeEnd)
			comment := gtk.NewLabel("")
			comment.AddCSSClass("spot-app-comment")
			comment.SetXAlign(0)
			comment.SetEllipsize(pango.EllipsizeEnd)
			text.Append(name)
			text.Append(comment)
			if ck != nil {
				box.Append(ck.box(li))
			}
			box.Append(img)
			box.Append(text)
			if item.Manage {
				sw := gtk.NewSwitch()
				sw.AddCSSClass("spot-row-switch")
				sw.SetVAlign(gtk.AlignCenter)
				sw.SetCanTarget(false) // the row takes the click
				sw.SetFocusable(false) // the search box keeps the keyboard
				text.SetHExpand(true)
				box.Append(sw)
			}
			li.SetChild(box)
			// The selected row can have a bigger icon (icon_size_selected).
			if apps.Cfg.SelectedIconPx() != apps.Cfg.IconPx() {
				growing := false
				d.hook(li, li.NotifyProperty("selected", func() {
					grow(img, b.cfg.Moves.In, apps.Cfg.SelectedIconPx()-apps.Cfg.IconPx(), &growing, func() int {
						if li.Selected() {
							return apps.Cfg.SelectedIconPx()
						}
						return apps.Cfg.IconPx()
					})
				}))
			}
			return
		}
		if item.Details {
			li.SetChild(detailRow(ck, li))
			return
		}
		lbl := gtk.NewLabel("")
		lbl.AddCSSClass("spot-list-row")
		lbl.SetXAlign(0)
		// A long row ends in … rather than running out of the list.
		lbl.SetEllipsize(pango.EllipsizeEnd)
		lbl.SetHExpand(true)
		if sw != nil {
			box := newSwitchRow(lbl)
			if tbl != nil { // the switch comes after the cells
				box.Append(tbl.cells(lbl))
			}
			li.SetChild(box)
			return
		}
		if ck != nil {
			box := gtk.NewBox(gtk.OrientationHorizontal, 10)
			box.AddCSSClass("spot-check-row")
			box.Append(ck.box(li))
			box.Append(lbl)
			if tbl != nil {
				box.Append(tbl.cells(lbl))
			}
			li.SetChild(box)
			return
		}
		if tbl != nil {
			box := gtk.NewBox(gtk.OrientationHorizontal, 0)
			box.Append(lbl)
			box.Append(tbl.cells(lbl))
			li.SetChild(box)
			return
		}
		li.SetChild(lbl)
	}))
	if len(item.Headers) > 0 {
		d.hook(factory, factory.ConnectTeardown(func(obj *coreglib.Object) {
			if li, ok := obj.Cast().(*gtk.ListItem); ok && tbl != nil {
				tbl.drop(li.Child())
			}
		}))
	}
	d.hook(factory, factory.ConnectBind(func(obj *coreglib.Object) {
		li, ok := obj.Cast().(*gtk.ListItem)
		if !ok {
			return
		}
		if tbl != nil {
			defer func() { // whatever kind of row it is, its cells
				if text, ok := rowText(li); ok {
					tbl.fill(li.Child(), text)
				}
			}()
		}
		if appRows {
			box, ok := li.Child().(*gtk.Box)
			so, ok2 := li.Item().Cast().(*gtk.StringObject)
			if !ok || !ok2 {
				return
			}
			first := box.FirstChild()
			if ck != nil {
				if cb, ok := first.(*gtk.CheckButton); ok {
					ck.show(cb, li)
					cb.SetVisible(apps.Src != nil) // applications are not ticked
					first = cb.NextSibling()
				}
			}
			img := first.(*gtk.Image)
			text := img.NextSibling().(*gtk.Box)
			name := text.FirstChild().(*gtk.Label)
			comment := name.NextSibling().(*gtk.Label)
			if apps.Src != nil { // a source's row: its label, comment and the source's icon
				if pos := int(li.Position()); pos < len(apps.SrcRows) {
					row := apps.SrcRows[pos]
					name.SetText(row.Label)
					comment.SetText(row.Comment)
					comment.SetVisible(row.Comment != "")
					if apps.Src.Icon != "" {
						img.SetVisible(true)
						setAppIcon(img, apps.Src.Icon, apps.Cfg.IconPx())
					} else {
						img.SetVisible(false)
					}
					return
				}
			}
			// A heading of a list ordered for a target.
			heading := launcher.IsHeading(so.String())
			li.SetSelectable(!heading)
			li.SetActivatable(!heading)
			classOn(name, "spot-heading", heading)
			classOn(box, "spot-app-default", false)
			classOn(box, "spot-app-recent", false)
			if heading {
				img.SetVisible(false)
				name.SetText(launcher.Heading(so.String()))
				comment.SetVisible(false)
				return
			}
			img.SetVisible(apps.Cfg.IconsShown())
			e := apps.EntryOf(so.String())
			if e == nil { // not an app line: show it as it is
				setAppIcon(img, "", apps.Cfg.IconPx())
				name.SetText(so.String())
				comment.SetVisible(false)
				return
			}
			if apps.Cfg.IconsShown() {
				size := apps.Cfg.IconPx()
				if li.Selected() {
					size = apps.Cfg.SelectedIconPx()
				}
				setAppIcon(img, e.Icon, size)
			}
			if sw, ok := box.LastChild().(*gtk.Switch); ok {
				sw.SetActive(apps.On(e.ID))
			}
			name.SetText(e.Name)
			comment.SetText(e.Comment)
			comment.SetVisible(apps.Cfg.CommentShown() && e.Comment != "")
			classOn(box, "spot-app-new", apps.IsNew(e.ID))
			if apps.IsNew(e.ID) { // said in words, whatever the theme
				said := "New"
				if apps.Cfg.CommentShown() && e.Comment != "" {
					said += "  ·  " + e.Comment
				}
				comment.SetText(said)
				comment.SetVisible(true)
			}
			classOn(box, "spot-app-default", apps.IsDefault(e))
			classOn(box, "spot-app-recent", !apps.IsDefault(e) && apps.Fits(e))
			if apps.IsDefault(e) { // said in words too, whatever the theme
				said := "Default"
				if apps.Cfg.CommentShown() && e.Comment != "" {
					said += "  ·  " + e.Comment
				}
				comment.SetText(said)
				comment.SetVisible(true)
			}
			return
		}
		if sw != nil {
			if so, ok := li.Item().Cast().(*gtk.StringObject); ok {
				sw.bind(li.Child(), so.String())
			}
			return
		}
		child := li.Child()
		if item.Details {
			if so, ok := li.Item().Cast().(*gtk.StringObject); ok {
				bindDetailRow(child, li, ck, so.String())
			}
			return
		}
		if ck != nil {
			if box, ok := child.(*gtk.Box); ok {
				if cb, ok := box.FirstChild().(*gtk.CheckButton); ok {
					ck.show(cb, li)
					child = cb.NextSibling()
				}
			}
		}
		lbl, ok := child.(*gtk.Label)
		if !ok {
			return
		}
		so, ok := li.Item().Cast().(*gtk.StringObject)
		if !ok {
			return
		}
		lbl.SetText(so.String())
		if apps != nil {
			heading := launcher.IsHeading(so.String())
			li.SetSelectable(!heading)
			li.SetActivatable(!heading)
			classOn(lbl, "spot-heading", heading)
			lbl.SetText(launcher.Heading(so.String()))
		}
		if gs != nil {
			lbl.RemoveCSSClass("spot-group-header")
			lbl.RemoveCSSClass("spot-group-row")
			if pos := int(li.Position()); pos < len(entries) {
				if entries[pos].Header {
					lbl.AddCSSClass("spot-group-header")
				} else {
					lbl.AddCSSClass("spot-group-row")
				}
			}
		}
	}))

	lv := gtk.NewListView(selModel, &factory.ListItemFactory)
	reflow = moveRows(b.cfg, lv, filterModel)
	lv.AddCSSClass("spot-list")
	if len(item.Headers) > 0 {
		tbl = newTable(d, item.Headers)
		lv.AddCSSClass("spot-table")
	}
	lv.SetSingleClickActivate(clickActs) // a click on a group header folds it, on a switch flips it
	b.listView = lv

	scrolled := gtk.NewScrolledWindow()
	h := item.Height
	if h == 0 {
		h = 320
	}
	scrolled.SetMinContentHeight(h)
	scrolled.SetChild(lv)
	scrolled.SetHExpand(true)
	scrolled.SetVExpand(true)
	scrolled.AddCSSClass("spot-list-scroll")
	// What the list is in the dialog: with headers, the header over it.
	var listW gtk.Widgetter = scrolled
	if tbl != nil {
		tbl.follow(scrolled)
		box := gtk.NewBox(gtk.OrientationVertical, 0)
		box.SetHExpand(true)
		box.Append(tbl.header)
		box.Append(scrolled)
		listW = box
	}

	// rebuild redraws a grouped list; keep, when set, is the group
	// whose header the selection should land on.
	var pendingSource coreglib.SourceHandle // the debounce timer of a source run
	rebuild := func(keep string) {
		entries = gs.Flatten(collapsed, query, item.Match)
		model.Splice(0, model.NItems(), match.EntryTexts(entries))
		if i := match.HeaderIndex(entries, keep); keep != "" && i >= 0 {
			selection.SetSelected(uint(i))
			lv.ScrollTo(uint(i), gtk.ListScrollFocus|gtk.ListScrollSelect, nil)
		} else if len(entries) > 0 {
			selection.SetSelected(0)
		}
	}
	if gs != nil {
		toggle := func(delta int) bool {
			pos := int(selection.Selected())
			if pos < 0 || pos >= len(entries) {
				return false
			}
			e := entries[pos]
			searching := strings.TrimSpace(query) != ""
			switch {
			case e.Header && searching:
				return delta == 0 // matching groups are open; Enter must not submit a header
			case e.Header:
				switch delta {
				case 0:
					collapsed[e.Group] = !collapsed[e.Group]
				case -1:
					collapsed[e.Group] = true
				case 1:
					collapsed[e.Group] = false
				}
				b.remember(e.Group, !collapsed[e.Group])
				rebuild(e.Group)
				return true
			case delta == -1 && !searching:
				collapsed[e.Group] = true // Left on a row: fold its group, land on the header
				b.remember(e.Group, false)
				rebuild(e.Group)
				return true
			}
			return false
		}
		b.groupToggle = toggle
		d.hook(lv, lv.ConnectActivate(func(pos uint) {
			if int(pos) < len(entries) && entries[pos].Header {
				selection.SetSelected(pos)
				toggle(0)
			}
		}))
	}
	if sw != nil {
		b.switchList(item, sw, selection, lv)
	}
	if item.Manage {
		// Enter or a click flips the application under the cursor.
		b.flipApp = func() {
			// Changed elsewhere since: show that first, and flip nothing by a
			// switch that said something else.
			if apps.Reread() {
				way.changed() // made further down, there by now
				return
			}
			e := apps.EntryOf(b.selectedLine(selection))
			if e == nil {
				return
			}
			if err := apps.SetShown(e.ID, !apps.On(e.ID)); err != nil {
				b.report(err.Error(), 1)
				return
			}
			for _, li := range rowItems {
				if box, ok := li.Child().(*gtk.Box); ok && li.Position() == selection.Selected() {
					if sw, ok := box.LastChild().(*gtk.Switch); ok {
						sw.SetActive(apps.On(e.ID))
					}
				}
			}
			way.said()
		}
		lv.SetSingleClickActivate(true)
	}
	if apps != nil {
		d.hook(lv, lv.ConnectActivate(func(uint) {
			if b.submit != nil {
				b.submit()
			}
		}))
	}

	d.hooks = append(d.hooks, func() {
		if pendingSource != 0 {
			coreglib.SourceRemove(pendingSource)
			pendingSource = 0
		}
	})
	searched := func() {
		query = search.Text()
		switch {
		case gs != nil:
			rebuild("")
		case apps != nil:
			lines, req := apps.SetQuery(query)
			if pendingSource != 0 {
				coreglib.SourceRemove(pendingSource)
				pendingSource = 0
			}
			model.Splice(0, model.NItems(), lines)
			if req != nil {
				runIt := func() {
					ctx, cancel := context.WithCancel(context.Background())
					apps.SrcCancel = cancel
					go func() {
						rows, err := launcher.RunSource(ctx, b.cfg.Check, req.Src, req.Query, b.env, b.dir)
						coreglib.IdleAdd(func() {
							if shell.IsRefused(err) && !b.d.done {
								b.report(err.Error(), 1)
							}
							if err != nil || ctx.Err() != nil {
								return
							}
							if got, ok := apps.FinishSource(req.Seq, rows); ok {
								model.Splice(0, model.NItems(), got)
								if selection != nil && filterModel.NItems() > 0 {
									selection.SetSelected(0)
								}
							}
						})
					}()
				}
				if wait := req.Src.Debounce(); wait > 0 {
					pendingSource = coreglib.TimeoutAdd(uint(wait.Milliseconds()), func() bool {
						pendingSource = 0
						runIt()
						return false
					})
				} else {
					runIt()
				}
			}
		case ranked:
			model.Splice(0, model.NItems(), match.RankSmart(tbl.order(opts), query))
		}
		filt.Changed(gtk.FilterChangeDifferent)
		if gs == nil && selection != nil && filterModel.NItems() > 0 {
			selection.SetSelected(0)
			if apps != nil {
				moveSelection(selection, lv, 0) // past a heading
			}
		}
	}
	applied := false // what is typed, by a key, before GTK told of it
	d.hook(search, search.ConnectSearchChanged(func() {
		if applied && search.Text() == query {
			applied = false
			return // the row chosen since stays
		}
		applied = false
		searched()
	}))
	b.applySearch = append(b.applySearch, func() {
		if search.Text() != query {
			applied = true
			searched()
		}
	})

	// Ordered for a target, the default may change while open ("set as default"):
	// it is asked again whenever states are.
	if apps != nil && apps.Opening() {
		first := true
		b.refreshers = append(b.refreshers, func() {
			if first { // known when the dialog was made
				first = false
				return
			}
			mime := launcher.EnvGetter(b.env)(launcher.MimeVar)
			b.command("xdg-mime query default "+launcher.ShellQuote(mime), "", 3*time.Second, func(stdout, _ string, status int) {
				if status != 0 && stdout == "" {
					return
				}
				// The app that is highlighted stays so, wherever it moves to.
				var on *launcher.AppEntry
				if so, ok := selection.SelectedItem().Cast().(*gtk.StringObject); ok {
					on = apps.EntryOf(so.String())
				}
				if lines, changed := apps.SetDefault(config.LastLine(stdout), query); changed {
					model.Splice(0, model.NItems(), lines)
					at := slices.IndexFunc(lines, func(line string) bool { return on != nil && apps.EntryOf(line) == on })
					selection.SetSelected(uint(max(at, 0)))
					moveSelection(selection, lv, 0)
					lv.ScrollTo(selection.Selected(), gtk.ListScrollNone, nil)
				}
			})
		})
	}
	if item.HideEmpty { // a bare search bar until there is something to list
		shown := func() {
			scrolled.SetVisible(filterModel.NItems() > 0) // the model the list shows, after filtering
			if tbl != nil {
				tbl.header.SetVisible(scrolled.Visible())
			}
		}
		shown()
		d.hook(filterModel, filterModel.ConnectItemsChanged(func(_, _, _ uint) { shown() }))
	}
	if item.Manage {
		way = b.appsWay(apps, row, search, searched)
	}
	row.Append(search)
	row.Append(listW)
	if way != nil {
		row.Append(way.note)
	}
	// A launcher that stays up takes up what is chosen meanwhile.
	if apps != nil && !item.Manage && apps.Hideable() && (b.cfg.Widget() || b.cfg.Window) {
		look := coreglib.TimeoutAdd(uint(choiceEvery.Milliseconds()), func() bool {
			if apps.Src == nil && apps.Reread() {
				searched()
			}
			return true
		})
		d.hooks = append(d.hooks, func() { coreglib.SourceRemove(look) })
	}
	if apps != nil {
		gone := note("The launcher has no application to show. The app center chooses them.")
		row.Append(gone)
		said := func() { gone.SetVisible(apps.Src == nil && apps.AllRemoved()) }
		said()
		d.hook(model, model.ConnectItemsChanged(func(_, _, _ uint) { said() }))
	}
	if ck != nil {
		row.Append(ck.summary)
	}
	if item.Query != "" { // the search box starts with this text (a prefix, say)
		search.SetText(item.Query)
		search.SetPosition(-1)
	}

	selectedOf := func(obj *coreglib.Object) string {
		so, ok := obj.Cast().(*gtk.StringObject)
		if !ok {
			return ""
		}
		return so.String()
	}
	if item.Multi {
		b.multiValues[item.ID] = func() []string {
			var picked []string
			for i := uint(0); i < filterModel.NItems(); i++ {
				if multiSel.IsSelected(i) {
					picked = append(picked, nameOf(selectedOf(filterModel.Item(i))))
				}
			}
			return picked
		}
		b.values[item.ID] = func() string {
			return strings.Join(b.multiValues[item.ID](), item.JoinWith())
		}
		if item.Default != nil {
			want := map[string]bool{}
			for _, v := range strings.Split(item.DefaultString(), item.JoinWith()) {
				want[v] = true
			}
			for i, opt := range opts {
				if want[nameOf(opt)] {
					multiSel.SelectItem(uint(i), false)
				}
			}
		}
		b.multiSearch, b.multiView = search, lv
	} else {
		b.values[item.ID] = func() string {
			obj := selection.SelectedItem()
			if obj == nil {
				return ""
			}
			switch {
			case gs != nil: // a row's text without its group; a header has no value
				if pos := int(selection.Selected()); pos >= 0 && pos < len(entries) && !entries[pos].Header {
					return entries[pos].Value
				}
				return ""
			case apps != nil && apps.Src != nil: // a source row's value
				if row := apps.PickedRow(); row != nil {
					return row.Value
				}
				return ""
			case sw != nil: // the row's key
				return sw.key(selectedOf(obj))
			case apps != nil: // the desktop id
				if e := apps.EntryOf(selectedOf(obj)); e != nil {
					return e.ID
				}
				return ""
			}
			return nameOf(selectedOf(obj))
		}
		if item.Default != nil && gs == nil && apps == nil {
			for i, opt := range opts {
				if nameOf(opt) == item.DefaultString() || sw != nil && (item.From != "" || item.Parse != "") && sw.key(opt) == item.DefaultString() {
					selection.SetSelected(uint(i))
					break
				}
			}
		}
		b.listSelection = selection
		if gs != nil && item.Default != nil {
			want := item.DefaultString()
			at := slices.IndexFunc(entries, func(e match.GroupEntry) bool { return !e.Header && e.Value == want })
			if at < 0 {
				at = slices.IndexFunc(entries, func(e match.GroupEntry) bool { return e.Header && e.Group == want })
			}
			if at >= 0 {
				selection.SetSelected(uint(at))
				coreglib.IdleAdd(func() { // once there are rows to scroll to
					if !d.done {
						lv.ScrollTo(uint(at), gtk.ListScrollFocus|gtk.ListScrollSelect, nil)
					}
				})
			}
		}
		if item.Preview != "" {
			pv := b.newPreview(item, h)
			value := b.values[item.ID] // of the one selected row
			update := func() {
				obj := selection.SelectedItem()
				if obj == nil {
					pv.follow("", "", false, false)
					return
				}
				label := nameOf(selectedOf(obj))
				if apps != nil {
					if row := apps.PickedRow(); apps.Src != nil && row != nil {
						label = row.Label
					} else if e := apps.EntryOf(label); e != nil {
						label = e.Name
					}
				}
				pv.follow(label, value(), item.Stdin || item.Run != "" || item.From != "" || apps != nil, true)
			}
			d.hook(selection, selection.NotifyProperty("selected-item", update))
			side := gtk.NewBox(gtk.OrientationHorizontal, 12)
			side.AddCSSClass("spot-preview-row")
			row.InsertChildAfter(side, listW)
			row.Remove(listW)
			side.Append(listW)
			side.Append(pv.view)
			update()
		}
		if moves || acted {
			value := b.values[item.ID] // of the one row, ticked or not
			rowTarget = func() (target, bool) {
				obj := selection.SelectedItem()
				if obj == nil {
					return target{}, false
				}
				t := target{item: item.ID, label: nameOf(selectedOf(obj)), value: value(), set: b.cfg.Actions[item.Actions],
					outside: item.Stdin || item.Run != "" || item.From != "" || apps != nil, allowDash: item.AllowLeadingDash}
				if apps != nil {
					if row := apps.PickedRow(); apps.Src != nil && row != nil {
						t.label = row.Label
					} else if e := apps.EntryOf(t.label); e != nil {
						t.label = e.Name
						if removes && apps.Removable() {
							t.set = append(slices.Clip(t.set), config.Action{Label: "Remove from launcher", Key: "ctrl+Delete", Remove: true})
							t.remove = func() {
								at := selection.Selected()
								if err := apps.SetShown(e.ID, false); err != nil {
									b.report(err.Error(), 1)
									return
								}
								model.Splice(0, model.NItems(), apps.Lines(query))
								if n := filterModel.NItems(); n > 0 {
									selection.SetSelected(min(at, n-1))
									moveSelection(selection, lv, 0)
								}
							}
						}
					}
				}
				if t.value == "" { // a group's header
					return target{}, false
				}
				for _, li := range rowItems {
					if c := li.Child(); c != nil && li.Position() == selection.Selected() && gtk.BaseWidget(c).Mapped() {
						t.at = c
					}
				}
				return t, true
			}
			b.itemTarget = rowTarget
			if moves {
				b.drops.carriers = append(b.drops.carriers, carrier{item.ID, func(x, y float64) (target, bool) {
					if !b.on(scrolled, x, y) { // a row scrolled away has a place too
						return target{}, false
					}
					for _, li := range rowItems {
						if c := li.Child(); c != nil && b.on(c, x, y) {
							selection.SetSelected(li.Position())
							return rowTarget()
						}
					}
					return target{}, false
				}})
			}
		}
		if ck != nil {
			b.check = ck.key(selection)
			if apps == nil { // what is ticked, else the selected row
				one := b.values[item.ID]
				b.multiValues[item.ID] = func() []string {
					if picked := ck.picked(); len(picked) > 0 {
						for i := range picked {
							picked[i] = nameOf(picked[i])
						}
						return picked
					}
					if v := one(); v != "" {
						return []string{v}
					}
					return nil
				}
				b.values[item.ID] = func() string { return strings.Join(b.multiValues[item.ID](), item.JoinWith()) }
			}
		}
		if apps != nil {
			apps.Pick = func() int { return int(selection.Selected()) }
			moveSelection(selection, lv, 0) // past a heading at the top
		}
	}

	ls := listState{
		item: item, sw: sw, ck: ck, tbl: tbl, nameOf: nameOf, selectedOf: selectedOf,
		model: model, filterModel: filterModel, selection: selection, multiSel: multiSel, lv: lv,
		opts: &opts, gs: &gs, entries: &entries, collapsed: collapsed, query: &query, ranked: ranked,
	}
	if tbl != nil {
		tbl.measure(opts)
		tbl.resort = func() { b.reshow(ls, nil) }
		b.sortBy = func(col int) bool {
			if col >= len(tbl.names) {
				return false
			}
			tbl.sortBy(col)
			return true
		}
	}
	if rowsFollowed(item) && apps == nil {
		said := b.noteOf(item)
		stale := b.followList(item, func(lines []string, rows []config.Row, note string) {
			said(note)
			if note != "" && rows == nil { // the rows shown stay
				return
			}
			b.newRows(ls, lines, rows)
		})
		if sw != nil {
			sw.stale = stale
		}
	}

	input = search
	b.focus(search)
	return input
}

// listState is what newRows needs of a list being built: pointers where it
// sets what the list's own closures read.
type listState struct {
	item        config.Item
	sw          *switchRows
	ck          *checks
	tbl         *table // columns: their widths and order
	nameOf      func(string) string
	selectedOf  func(*coreglib.Object) string
	model       *gtk.StringList
	filterModel *gtk.FilterListModel
	selection   *gtk.SingleSelection
	multiSel    *gtk.MultiSelection
	lv          *gtk.ListView

	opts      *[]string
	gs        **match.GroupSet
	entries   *[]match.GroupEntry
	collapsed map[string]bool
	query     *string
	ranked    bool
}

// newRows shows a new reading of a list's rows (lines of a command, or rows of
// a mod or a parser). The selected row, the picked rows of a multi list, ticks,
// folded groups and the search stay, found again by the row's key or name.
func (b *builder) newRows(l listState, lines []string, rows []config.Row) {
	item := l.item
	b.reshow(l, func() {
		switch {
		case l.sw != nil && item.Run != "" && item.Parse == "": // switches = true: lines
			l.sw.replace(parseSwitchRows(&item, lines), item.State != "")
			*l.opts = l.sw.labels
		case l.sw != nil:
			l.sw.replace(modRows(rows, len(item.Headers) > 0), false)
			*l.opts = l.sw.labels
		default:
			*l.opts = lines
		}
	})
}

// reshow draws the rows of a list again: after set has put new ones in place,
// or (set nil) in another order. What is selected, picked and ticked stays.
func (b *builder) reshow(l listState, set func()) {
	item := l.item
	// What is selected and picked, by what tells a row apart: a mod's row by
	// its key; a table's by all its cells, as rows may share a first column
	// (found again by that alone only when the row itself has gone).
	keyOf := func(text string) string {
		if l.sw != nil {
			return l.sw.key(text)
		}
		if l.tbl != nil {
			return text
		}
		return l.nameOf(text)
	}
	selName := ""
	selKey, selGroup, selHeader, selPos := "", "", false, -1
	if l.selection != nil {
		if obj := l.selection.SelectedItem(); obj != nil {
			selPos = int(l.selection.Selected())
			switch {
			case *l.gs != nil:
				if selPos < len(*l.entries) {
					e := (*l.entries)[selPos]
					selHeader, selKey, selGroup = e.Header, e.Value, e.Group
					if e.Header {
						selKey = e.Group
					}
				}
			default:
				selKey = keyOf(l.selectedOf(obj))
				selName = l.nameOf(l.selectedOf(obj))
			}
		}
	}
	var picked map[string]bool
	if l.multiSel != nil {
		picked = map[string]bool{}
		for i := uint(0); i < l.filterModel.NItems(); i++ {
			if l.multiSel.IsSelected(i) {
				picked[keyOf(l.selectedOf(l.filterModel.Item(i)))] = true
			}
		}
	}

	before := *l.opts
	if set != nil {
		set()
	}
	opts := *l.opts
	query := *l.query
	var shown []string
	switch {
	case *l.gs != nil:
		*l.gs = match.ParseGroups(opts, match.DefaultGroupSep)
		for _, g := range (*l.gs).Order {
			if _, ok := l.collapsed[g]; !ok {
				l.collapsed[g] = !b.opened(g, item.FoldOpen)
			}
		}
		*l.entries = (*l.gs).Flatten(l.collapsed, query, item.Match)
		shown = match.EntryTexts(*l.entries)
	case l.ranked && query != "":
		shown = match.RankSmart(l.tbl.order(opts), query)
	default:
		shown = l.tbl.order(opts)
	}
	if set != nil && l.tbl != nil && !slices.Equal(before, opts) {
		l.tbl.measure(opts) // only for rows that changed: it reads every one
	}
	if l.ck != nil && set != nil {
		present := map[string]bool{}
		for _, o := range opts {
			present[l.nameOf(o)] = true
		}
		l.ck.prune(present)
	}
	if !spliceDiff(l.model, shown) {
		return
	}

	// The same row selected again, wherever it is now; else the one now where
	// it was.
	n := int(l.filterModel.NItems())
	if l.selection != nil && n > 0 && selPos >= 0 {
		at := -1
		if *l.gs != nil {
			for i, e := range *l.entries {
				if e.Header == selHeader && (e.Header && e.Group == selKey || !e.Header && e.Value == selKey && e.Group == selGroup) {
					at = i
					break
				}
			}
		} else {
			for i := range n {
				if keyOf(l.selectedOf(l.filterModel.Item(uint(i)))) == selKey {
					at = i
					break
				}
			}
			for i := 0; at < 0 && l.tbl != nil && l.sw == nil && i < n; i++ {
				if l.nameOf(l.selectedOf(l.filterModel.Item(uint(i)))) == selName { // its cells changed
					at = i
				}
			}
		}
		if at < 0 {
			at = min(selPos, n-1)
		}
		if int(l.selection.Selected()) != at {
			l.selection.SetSelected(uint(at))
		}
		if set == nil { // sorted: the row stays in sight
			l.lv.ScrollTo(uint(at), gtk.ListScrollNone, nil)
		}
	}
	if picked != nil {
		for i := range n {
			want := picked[keyOf(l.selectedOf(l.filterModel.Item(uint(i))))]
			if want != l.multiSel.IsSelected(uint(i)) {
				if want {
					l.multiSel.SelectItem(uint(i), false)
				} else {
					l.multiSel.UnselectItem(uint(i))
				}
			}
		}
	}
}

// gsOrSwitches reports whether one click on a row of the list does something.
func gsOrSwitches(item config.Item, sw *switchRows) bool {
	if item.Fold {
		return true
	}
	if sw == nil {
		return false
	}
	if item.From == "" && item.Parse == "" {
		return true // switches = true, as before
	}
	for _, r := range sw.rows {
		if r.has {
			return true
		}
	}
	return false
}

// selectedLine is the text of the selected row, "" with none.
func (b *builder) selectedLine(selection *gtk.SingleSelection) string {
	if selection == nil {
		return ""
	}
	so, ok := selection.SelectedItem().Cast().(*gtk.StringObject)
	if !ok {
		return ""
	}
	return so.String()
}

// note is a line that says why there is nothing to see.
func note(text string) *gtk.Label {
	l := gtk.NewLabel(text)
	l.AddCSSClass("spot-note")
	l.SetWrap(true)
	l.SetMaxWidthChars(40)
	return l
}

// wrapAnywhere makes a label break also inside a word: a long path in an error
// must not widen the dialog past the screen.
func wrapAnywhere(l *gtk.Label) {
	l.SetWrap(true)
	l.SetWrapMode(pango.WrapWordChar)
	l.SetMaxWidthChars(60)
}

// choiceEvery is how often a launcher that stays up reads the user's choice.
const choiceEvery = time.Second

// appsWay is the app center's choice between its two ways (#104), and the line
// under the list that says what the choice comes to where it may surprise.
type appsWay struct {
	note    *gtk.Label
	said    func() // the line anew, after a switch
	changed func() // buttons, line and list anew, after the choice changed
}

// appsWay puts the choice into row. again draws the list anew.
func (b *builder) appsWay(apps *launcher.Results, row *gtk.Box, search *gtk.SearchEntry, again func()) *appsWay {
	w := &appsWay{note: note("")}
	w.note.AddCSSClass("spot-apps-none")
	w.said = func() {
		text := ""
		switch {
		case apps.NonePicked():
			text = "Nothing is picked: the launcher shows every application."
		case apps.NoneInstalled():
			text = "None of the picked applications is installed: the launcher is empty."
		}
		w.note.SetText(text)
		w.note.SetVisible(text != "")
	}
	box := gtk.NewBox(gtk.OrientationHorizontal, 0)
	box.AddCSSClass("spot-segmented")
	box.AddCSSClass("linked")
	box.AddCSSClass("spot-apps-way")
	box.SetHomogeneous(true)
	var buttons [2]*gtk.ToggleButton // by what PickOnly says
	showing := false
	show := func() {
		showing = true
		at := 0
		if apps.PickOnly() {
			at = 1
		}
		for i, btn := range buttons {
			btn.SetActive(i == at)
			classOn(btn, "spot-on", i == at)
		}
		w.said()
		showing = false
	}
	w.changed = func() {
		show()
		again() // the switches say the other list now
	}
	for i, label := range []string{"Hide what I switch off", "Show only what I pick"} {
		btn := gtk.NewToggleButtonWithLabel(label)
		btn.AddCSSClass("spot-segment")
		btn.AddCSSClass("spot-control")
		btn.SetFocusOnClick(false) // the search box keeps the keyboard
		if i > 0 {
			btn.SetGroup(buttons[0])
		}
		b.d.hook(btn, btn.ConnectToggled(func() {
			if showing || !btn.Active() {
				return
			}
			if err := apps.SetPickOnly(i == 1); err != nil {
				b.report(err.Error(), 1)
			}
			w.changed()
		}))
		// Chosen by a key, and typing goes on in the search box: also when
		// it was the way in use already.
		b.d.hook(btn, btn.ConnectClicked(func() { search.GrabFocus() }))
		buttons[i] = btn
		box.Append(btn)
	}
	show()
	row.Append(box)
	return w
}
