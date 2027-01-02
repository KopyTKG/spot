package ui

// The app browser (#107): a card that lists the categories, and beside it one
// with the applications of the category the pointer or the keyboard is on.
// Both are cards as any dialog's (.spot-root), so a theme styles them.

import (
	"math"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/launcher"
	"github.com/KopyTKG/spot/internal/protocol"
)

const (
	browserMain   = 220 // width of the categories
	browserFly    = 340 // width of the applications, unless width says
	browserHeight = 500 // of both, unless height says
	browserGap    = 8
	// How long the pointer rests on another category before it is taken, and
	// how long one heading for the applications is waited for.
	hoverDwell = 60 * time.Millisecond
	hoverAim   = 300 * time.Millisecond
)

// aiming reports whether a pointer that went from (px,py) to (x,y) heads for
// the side of the fly card at edge, which spans top to bottom: the move stays
// inside the triangle from where it was to the ends of that side. The
// categories it crosses on the way are then not taken.
func aiming(px, py, x, y, edge, top, bottom float64) bool {
	dx := x - px
	if dx == 0 || math.Signbit(dx) != math.Signbit(edge-px) {
		return false
	}
	t := (edge - px) / dx
	at := py + (y-py)*t
	return at >= top && at <= bottom
}

// appList is a list of applications: those of one category, or what a search
// found. Only the rows in view are made, whatever the library holds.
type appList struct {
	scroll *gtk.ScrolledWindow
	view   *gtk.ListView
	model  *gtk.StringList
	sel    *gtk.SingleSelection
	apps   []*launcher.AppEntry
	rows   map[uintptr]*gtk.ListItem // by the row's box
}

type browser struct {
	d    *dialog
	cfg  *config.Config
	res  *launcher.Results
	env  []string
	dir  string
	end  func(result)
	menu browserMenu

	root, main, fly *gtk.Box
	search          *gtk.Entry
	cats            *gtk.ListBox
	catRows         []*gtk.ListBoxRow
	catScroll       *gtk.ScrolledWindow
	stack           *gtk.Stack
	pages           map[string]*appList // by category, made when first shown
	found           *appList            // of the search
	none            *gtk.Label          // in its place when it finds nothing
	empty           *gtk.Label          // there is no application at all
	note            *gtk.Label

	groups []launcher.Group
	cat    int // the category shown, -1 for none
	app    int // the application the keyboard is on, -1: it is on the categories
	iconPx int

	pointed      int // the category under the pointer
	waiting      coreglib.SourceHandle
	wait         time.Duration
	lastX, lastY float64
	heading      bool // the pointer last moved toward the applications
}

func newBrowser(cfg *config.Config, item config.Item, env []string, dir string, back *config.BackSpec) *dialog {
	d := &dialog{}
	b := &browser{d: d, cfg: cfg, env: env, dir: dir, cat: -1, app: -1, pointed: -1,
		pages: map[string]*appList{},
		res:   launcher.NewResults(cfg.Apps, nil, launcher.EnvGetter(env), launcher.HomeOf(launcher.EnvGetter(env))),
	}
	d.browser = b
	b.iconPx = cfg.Apps.IconPx()
	if cfg.Apps.IconsShown() {
		ensureIconPaths(b.res.Paths, b.res.Home)
	}
	height := cfg.Height
	if height <= 0 {
		height = browserHeight
	}
	width := cfg.Width
	if width <= 0 {
		width = browserFly
	}

	b.root = gtk.NewBox(gtk.OrientationHorizontal, browserGap)
	b.root.AddCSSClass("spot-browser")
	placeRoot(b.root, cfg)

	card := func(class string, w int) *gtk.Box {
		c := gtk.NewBox(gtk.OrientationVertical, 8)
		c.AddCSSClass("spot-root")
		c.AddCSSClass(class)
		c.SetSizeRequest(w, height)
		return c
	}
	b.main, b.fly = card("spot-browser-main", browserMain), card("spot-browser-fly", width)
	// The applications open toward the middle of the screen.
	if h, _ := config.ParseAnchor(cfg.Anchor); h == 2 {
		b.root.Append(b.fly)
		b.root.Append(b.main)
	} else {
		b.root.Append(b.main)
		b.root.Append(b.fly)
	}

	editingLine(b.main, cfg)
	var goBack func()
	title := gtk.NewLabel(cfg.Title)
	title.AddCSSClass("spot-title")
	if back != nil {
		header := gtk.NewCenterBox()
		header.AddCSSClass("spot-header")
		btn := gtk.NewButtonWithLabel(back.Label)
		btn.AddCSSClass("spot-back")
		btn.SetFocusable(false)
		btn.SetFocusOnClick(false)
		d.hook(btn, btn.ConnectClicked(func() { goBack() }))
		header.SetStartWidget(btn)
		if cfg.Title != "" {
			header.SetCenterWidget(title)
		}
		b.main.Append(header)
	} else if cfg.Title != "" {
		b.main.Append(title)
	}
	b.search = gtk.NewEntry()
	b.search.AddCSSClass("spot-input")
	b.search.SetPlaceholderText(item.Placeholder)
	b.main.Append(b.search)
	b.cats = gtk.NewListBox()
	b.cats.AddCSSClass("spot-list")
	b.cats.SetFocusable(false)
	b.cats.SetFocusOnClick(false)
	b.catScroll = gtk.NewScrolledWindow()
	b.catScroll.AddCSSClass("spot-list-scroll")
	b.catScroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	b.catScroll.SetVExpand(true)
	b.catScroll.SetChild(b.cats)
	d.hook(b.cats, b.cats.ConnectRowActivated(func(row *gtk.ListBoxRow) {
		b.stopWaiting()
		b.menu.close()
		b.show(row.Index())
	}))
	b.empty = note("No application to show. The app center brings hidden ones back.")
	b.empty.SetMaxWidthChars(20)
	b.main.Append(b.empty)
	b.main.Append(b.catScroll)
	b.hoverCategories()
	b.note = gtk.NewLabel("")
	b.note.AddCSSClass("spot-error")
	b.note.SetXAlign(0)
	wrapAnywhere(b.note)
	b.note.SetMaxWidthChars(20) // it wraps in the card, which stays its width
	b.note.SetVisible(false)
	b.main.Append(b.note)
	if cfg.Footer != "" {
		f := gtk.NewLabel(cfg.Footer)
		f.AddCSSClass("spot-footer")
		f.SetXAlign(0)
		b.main.Append(f)
	}

	b.stack = gtk.NewStack()
	b.stack.SetVExpand(true)
	b.stack.SetTransitionDuration(140)
	b.none = note("No application matches.")
	b.stack.AddChild(b.none)
	b.fly.Append(b.stack)

	d.root = b.root
	d.firstFocus = b.search
	d.over = b.over
	d.hook(b.root, b.root.ConnectMap(func() { d.focusFirst() }))
	d.hook(b.search, b.search.ConnectChanged(b.searched))
	over := gtk.NewEventControllerMotion()
	d.hook(over, over.ConnectEnter(func(_, _ float64) { b.stopWaiting() }))
	b.fly.AddController(over)

	// Where the pointer is heading is judged by its last two places.
	motion := gtk.NewEventControllerMotion()
	motion.SetPropagationPhase(gtk.PhaseCapture)
	d.hook(motion, motion.ConnectMotion(func(x, y float64) { b.moved(x, y) }))
	b.root.AddController(motion)

	b.menu.b = b
	// A click beside the menu closes it, and does nothing more.
	click := gtk.NewGestureClick()
	click.SetButton(0)
	click.SetPropagationPhase(gtk.PhaseCapture)
	d.hook(click, click.ConnectPressed(func(_ int, x, y float64) {
		if b.menu.pop == nil || b.within(b.menu.pop, x, y) {
			return
		}
		b.menu.close()
		if click.CurrentButton() != gdk.BUTTON_SECONDARY {
			click.SetState(gtk.EventSequenceClaimed)
		}
	}))
	b.root.AddController(click)
	end := func(r result) {
		if d.done {
			return
		}
		d.done = true
		b.stopWaiting()
		b.menu.close()
		d.finish(r)
	}
	d.cancel = func() { end(result{}) }
	if back != nil {
		goBack = func() {
			if back.Cmd != "" {
				if err := spawn(cfg.Check, back.Cmd, withoutEnv(env, "SPOT_BACK"), dir); err != nil {
					b.say(err)
					return
				}
			}
			end(result{code: protocol.ExitBack})
		}
	}
	d.onKey = func(keyval uint, state gdk.ModifierType, _ gtk.Widgetter) bool {
		return b.key(keyval, state, goBack, end)
	}
	b.end = end

	b.reload()
	if item.Query != "" {
		b.search.SetText(item.Query)
		b.search.SetPosition(-1)
	}
	return d
}

// newList makes a list the keyboard never goes to: it stays in the search box.
// Its rows are styled as those of any list.
func (b *browser) newList() *appList {
	l := &appList{model: gtk.NewStringList(nil), scroll: gtk.NewScrolledWindow(), rows: map[uintptr]*gtk.ListItem{}}
	l.sel = gtk.NewSingleSelection(l.model)
	l.sel.SetAutoselect(false)
	l.sel.SetCanUnselect(true)
	factory := gtk.NewSignalListItemFactory()
	b.d.hook(factory, factory.ConnectSetup(func(obj *coreglib.Object) {
		li, ok := obj.Cast().(*gtk.ListItem)
		if !ok {
			return
		}
		box := browserRow("spot-app")
		if b.cfg.Apps.IconsShown() {
			img := gtk.NewImage()
			img.AddCSSClass("spot-app-icon")
			box.Append(img)
		}
		text := gtk.NewBox(gtk.OrientationVertical, 0)
		text.SetVAlign(gtk.AlignCenter)
		text.SetHExpand(true)
		text.Append(browserLabel("", "spot-app-name"))
		text.Append(browserLabel("", "spot-app-comment"))
		box.Append(text)
		box.Append(browserLabel("pinned", "spot-note"))
		li.SetChild(box)
		l.rows[coreglib.BaseObject(box).Native()] = li
	}))
	b.d.hook(factory, factory.ConnectBind(func(obj *coreglib.Object) {
		li, ok := obj.Cast().(*gtk.ListItem)
		if !ok || int(li.Position()) >= len(l.apps) {
			return
		}
		box, ok := li.Child().(*gtk.Box)
		if !ok {
			return
		}
		e, child := l.apps[li.Position()], box.FirstChild()
		if img, ok := child.(*gtk.Image); ok {
			setAppIcon(img, e.Icon, b.iconPx)
			child = img.NextSibling()
		}
		text := child.(*gtk.Box)
		text.FirstChild().(*gtk.Label).SetText(e.Name)
		comment := text.LastChild().(*gtk.Label)
		comment.SetText(e.Comment)
		comment.SetVisible(b.cfg.Apps.CommentShown() && e.Comment != "")
		gtk.BaseWidget(box.LastChild()).SetVisible(b.res.Pinned(e.ID))
	}))
	b.d.hook(factory, factory.ConnectTeardown(func(obj *coreglib.Object) {
		if li, ok := obj.Cast().(*gtk.ListItem); ok && li.Child() != nil {
			delete(l.rows, coreglib.BaseObject(li.Child()).Native())
		}
	}))
	l.view = gtk.NewListView(l.sel, &factory.ListItemFactory)
	l.view.AddCSSClass("spot-list")
	l.view.SetFocusable(false)
	l.view.SetSingleClickActivate(true) // the pointer marks what Enter then takes
	l.scroll.AddCSSClass("spot-list-scroll")
	l.scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	l.scroll.SetVExpand(true)
	l.scroll.SetChild(l.view)
	b.d.hook(l.view, l.view.ConnectActivate(func(pos uint) {
		if int(pos) < len(l.apps) {
			b.stopWaiting()
			b.menu.close()
			b.launch(l.apps[pos])
		}
	}))
	b.d.hook(l.sel, l.sel.NotifyProperty("selected", func() {
		if at := l.sel.Selected(); b.list() == l && int(at) < len(l.apps) {
			b.app = int(at)
		}
	}))
	right := gtk.NewGestureClick()
	right.SetButton(gdk.BUTTON_SECONDARY)
	b.d.hook(right, right.ConnectPressed(func(_ int, x, y float64) {
		// Up from what is under the pointer to the row's box.
		for w := l.view.Pick(x, y, gtk.PickDefault); w != nil; w = gtk.BaseWidget(w).Parent() {
			if li := l.rows[coreglib.BaseObject(w).Native()]; li != nil {
				at := int(li.Position())
				b.on(at)
				in := -1.0
				if r, ok := gtk.BaseWidget(li.Child()).ComputeBounds(l.view); ok {
					in = x - float64(r.X())
				}
				b.menu.open(l, at, in)
				return
			}
		}
	}))
	l.view.AddController(right)
	return l
}

// set gives the list other applications.
func (l *appList) set(apps []*launcher.AppEntry) {
	l.apps = apps
	ids := make([]string, len(apps))
	for i, e := range apps {
		ids[i] = e.ID
	}
	l.model.Splice(0, l.model.NItems(), ids)
}

// choose marks row i, -1 none, and brings it into view.
func (l *appList) choose(i int) {
	if i < 0 || i >= len(l.apps) {
		l.sel.UnselectAll()
		return
	}
	l.sel.SetSelected(uint(i))
	l.view.ScrollTo(uint(i), gtk.ListScrollNone, nil)
}

// rowBox is the widget of row i, nil while it is not made.
func (l *appList) rowBox(i int) gtk.Widgetter {
	for _, li := range l.rows {
		if li.Child() != nil && int(li.Position()) == i {
			return li.Child()
		}
	}
	return nil
}

// chooseCategory marks the category i, -1 none, and brings it into view.
func (b *browser) chooseCategory(i int) {
	if i < 0 || i >= len(b.catRows) {
		b.cats.UnselectAll()
		return
	}
	row := b.catRows[i]
	b.cats.SelectRow(row)
	if r, ok := row.ComputeBounds(b.cats); ok {
		b.catScroll.VAdjustment().ClampPage(float64(r.Y()), float64(r.Y()+r.Height()))
	}
}

func browserRow(classes ...string) *gtk.Box {
	box := gtk.NewBox(gtk.OrientationHorizontal, 10)
	box.AddCSSClass("spot-list-row")
	for _, c := range classes {
		box.AddCSSClass(c)
	}
	return box
}

func browserLabel(text, class string) *gtk.Label {
	l := gtk.NewLabel(text)
	l.AddCSSClass(class)
	l.SetXAlign(0)
	l.SetEllipsize(pango.EllipsizeEnd)
	return l
}

// reload reads the categories anew, after a start or a change to them, and
// keeps the one shown. Where that one is gone, the one now in its place is.
func (b *browser) reload() {
	shown, was := "", b.cat
	if b.cat >= 0 && b.cat < len(b.groups) {
		shown = b.groups[b.cat].Name
	}
	b.groups = b.res.Groups()
	for _, row := range b.catRows {
		b.cats.Remove(row)
	}
	b.catRows, b.cat = nil, -1
	for i, g := range b.groups {
		box := browserRow("spot-browser-category")
		name := browserLabel(g.Name, "spot-app-name")
		name.SetHExpand(true)
		box.Append(name)
		box.Append(browserLabel("›", "spot-note"))
		row := gtk.NewListBoxRow()
		row.SetFocusable(false)
		row.SetFocusOnClick(false)
		row.SetChild(box)
		b.cats.Append(row)
		b.catRows = append(b.catRows, row)
		if g.Name == shown {
			b.cat = i
		}
		if l := b.pages[g.Name]; l != nil {
			l.set(g.Apps)
		}
	}
	b.empty.SetVisible(len(b.groups) == 0)
	app := b.app
	if b.cat < 0 && shown != "" && len(b.groups) > 0 {
		b.cat, app = min(was, len(b.groups)-1), -1
	}
	if b.search.Text() != "" {
		b.searched()
	} else {
		b.chooseCategory(b.cat)
		b.reveal(gtk.StackTransitionTypeNone)
	}
	if n := len(b.current()); app >= 0 && n > 0 {
		b.on(min(app, n-1))
	} else {
		b.on(-1)
	}
}

// reveal brings the fly card to what is to be shown in it.
func (b *browser) reveal(how gtk.StackTransitionType) {
	var l *appList
	switch {
	case b.search.Text() != "":
		l = b.found
	case b.cat >= 0 && b.cat < len(b.groups):
		g := b.groups[b.cat]
		if l = b.pages[g.Name]; l == nil {
			l = b.newList()
			l.set(g.Apps)
			b.pages[g.Name] = l
			b.stack.AddChild(l.scroll)
		}
	}
	if l == nil { // kept in its place, so that nothing moves when it comes
		b.fly.SetOpacity(0)
		b.fly.SetCanTarget(false)
		return
	}
	if b.fly.Opacity() == 0 {
		how = gtk.StackTransitionTypeNone
	}
	b.fly.SetOpacity(1)
	b.fly.SetCanTarget(true)
	l.sel.UnselectAll()
	l.scroll.VAdjustment().SetValue(0)
	b.stack.SetTransitionType(how)
	if l == b.found && len(l.apps) == 0 {
		b.stack.SetVisibleChild(b.none)
		return
	}
	b.stack.SetVisibleChild(l.scroll)
}

// show takes the category i.
func (b *browser) show(i int) {
	if i < 0 || i >= len(b.groups) {
		return
	}
	if b.search.Text() != "" {
		b.search.SetText("")
	}
	b.app = -1
	if i == b.cat {
		return
	}
	how := gtk.StackTransitionTypeSlideUp
	if i < b.cat {
		how = gtk.StackTransitionTypeSlideDown
	}
	b.cat = i
	b.chooseCategory(i)
	b.reveal(how)
}

// current is the applications in the fly card.
func (b *browser) current() []*launcher.AppEntry {
	if l := b.list(); l != nil {
		return l.apps
	}
	return nil
}

func (b *browser) list() *appList {
	switch {
	case b.search.Text() != "":
		return b.found
	case b.cat >= 0 && b.cat < len(b.groups):
		return b.pages[b.groups[b.cat].Name]
	}
	return nil
}

// on puts the keyboard's mark on application i, -1 back on the categories.
func (b *browser) on(i int) {
	b.app = i
	if l := b.list(); l != nil {
		l.choose(i)
	}
}

// searched shows what every category holds of what is typed, as one list.
func (b *browser) searched() {
	b.stopWaiting()
	b.menu.close()
	query := b.search.Text()
	b.app = -1
	if query == "" {
		b.chooseCategory(b.cat)
		b.reveal(gtk.StackTransitionTypeNone)
		return
	}
	if b.found == nil {
		b.found = b.newList()
		b.stack.AddChild(b.found.scroll)
	}
	b.found.set(b.res.Search(query))
	b.chooseCategory(-1)
	b.reveal(gtk.StackTransitionTypeNone)
	if len(b.found.apps) > 0 {
		b.on(0)
	}
}

func (b *browser) launch(e *launcher.AppEntry) {
	if err := b.res.Launch(b.cfg.Check, e, b.env, b.dir); err != nil {
		b.say(err)
		return
	}
	b.end(result{submitted: true})
}

func (b *browser) say(err error) {
	b.note.SetVisible(err != nil)
	if err != nil {
		b.note.SetText(err.Error())
	}
}

// ---- the pointer -----------------------------------------------------------

// A category is taken by resting the pointer on it: no click. On the way from
// one to its applications the pointer crosses others, which are waited with.
func (b *browser) hoverCategories() {
	motion := gtk.NewEventControllerMotion()
	b.d.hook(motion, motion.ConnectMotion(func(_, y float64) {
		if row := b.cats.RowAtY(int(y)); row != nil {
			b.point(row.Index())
		}
	}))
	b.d.hook(motion, motion.ConnectLeave(func() {
		b.pointed = -1
		b.stopWaiting()
	}))
	b.cats.AddController(motion)
}

func (b *browser) point(i int) {
	if i < 0 || b.menu.pop != nil {
		return
	}
	// Back on the categories: nothing of the applications is marked.
	if b.app >= 0 && b.search.Text() == "" {
		b.on(-1)
	}
	changed := i != b.pointed
	b.pointed = i
	if i == b.cat && b.search.Text() == "" {
		b.stopWaiting()
		return
	}
	if b.cat < 0 || b.search.Text() != "" {
		if b.search.Text() == "" { // a search is not undone by a pointer passing
			b.show(i)
		}
		return
	}
	if changed {
		b.stopWaiting() // another row: its own wait
	}
	if b.waiting == 0 {
		b.after(b.patience())
	}
}

// patience is how long the pointed category is waited with.
func (b *browser) patience() time.Duration {
	if b.heading {
		return hoverAim
	}
	return hoverDwell
}

// moved follows the pointer over both cards, to tell where it is heading. It
// hears of a move before the list under it does.
func (b *browser) moved(x, y float64) {
	px, py := b.lastX, b.lastY
	if x == px && y == py {
		return
	}
	b.lastX, b.lastY, b.heading = x, y, false
	r, ok := b.fly.ComputeBounds(b.root)
	if !ok || b.cat < 0 {
		return
	}
	edge := float64(r.X())
	if edge < x { // the applications are to the left
		edge += float64(r.Width())
	}
	b.heading = aiming(px, py, x, y, edge, float64(r.Y()), float64(r.Y()+r.Height()))
	// A wait that runs starts again from here.
	if b.waiting != 0 {
		b.stopWaiting()
		b.after(b.patience())
	}
}

// after takes the pointed category in a while.
func (b *browser) after(wait time.Duration) {
	b.wait = wait
	b.waiting = coreglib.TimeoutAdd(uint(wait.Milliseconds()), func() bool {
		b.waiting = 0
		if !b.d.done && b.pointed >= 0 {
			b.show(b.pointed)
		}
		return false
	})
}

func (b *browser) stopWaiting() {
	if b.waiting != 0 {
		coreglib.SourceRemove(b.waiting)
		b.waiting = 0
	}
}

// within reports whether the point of root is on w.
func (b *browser) within(w gtk.Widgetter, x, y float64) bool {
	r, ok := gtk.BaseWidget(w).ComputeBounds(b.root)
	return ok && x >= float64(r.X()) && x < float64(r.X()+r.Width()) &&
		y >= float64(r.Y()) && y < float64(r.Y()+r.Height())
}

// over reports whether the point is on the dialog: a click elsewhere closes it.
func (b *browser) over(x, y float64) bool {
	if b.menu.pop != nil && b.within(b.menu.pop, x, y) || b.within(b.main, x, y) {
		return true
	}
	if b.fly.Opacity() == 0 {
		return false
	}
	if b.within(b.fly, x, y) {
		return true
	}
	// The gap between them, on the way across.
	m, ok := b.main.ComputeBounds(b.root)
	f, ok2 := b.fly.ComputeBounds(b.root)
	if !ok || !ok2 {
		return false
	}
	left, right := min(m.X()+m.Width(), f.X()+f.Width()), max(m.X(), f.X())
	return x >= float64(left) && x < float64(right) && y >= float64(m.Y()) && y < float64(m.Y()+m.Height())
}

// ---- the keyboard ----------------------------------------------------------

const browserPage = 8 // rows Page Up and Down go by

// key does what a press means and reports whether it did. The search box has
// the keyboard all along; what is not used here is typed into it.
func (b *browser) key(keyval uint, state gdk.ModifierType, goBack func(), end func(result)) bool {
	b.stopWaiting()
	if b.menu.pop != nil {
		// Typing goes on to the search box.
		if c := gdk.KeyvalToUnicode(keyval); c <= ' ' || c == 0x7f || state&(gdk.ControlMask|gdk.AltMask) != 0 {
			return b.menu.key(keyval)
		}
		b.menu.close()
		return false
	}
	searching := b.search.Text() != ""
	plain := state&(gdk.ControlMask|gdk.AltMask|gdk.ShiftMask) == 0
	atEnd := b.search.Position() >= len([]rune(b.search.Text()))
	apps := b.current()
	into := func() {
		if b.cat < 0 && !searching {
			b.show(0)
		}
		if b.app < 0 && len(b.current()) > 0 {
			b.on(0)
		}
	}
	// step moves by n: among the applications, else among the categories.
	step := func(n int) {
		if searching || b.app >= 0 {
			if len(apps) > 0 {
				b.on(wrapStep(b.app, n, len(apps)))
			}
			return
		}
		if len(b.groups) > 0 {
			b.show(wrapStep(b.cat, n, len(b.groups)))
		}
	}
	switch keyval {
	case gdk.KEY_Escape:
		end(result{})
	case gdk.KEY_Down, gdk.KEY_KP_Down:
		step(1)
	case gdk.KEY_Up, gdk.KEY_KP_Up:
		step(-1)
	case gdk.KEY_Page_Down, gdk.KEY_KP_Page_Down:
		step(browserPage)
	case gdk.KEY_Page_Up, gdk.KEY_KP_Page_Up:
		step(-browserPage)
	case gdk.KEY_Return, gdk.KEY_KP_Enter:
		if b.app >= 0 && b.app < len(apps) {
			b.launch(apps[b.app])
		} else {
			into()
		}
	case gdk.KEY_Tab:
		into()
	case gdk.KEY_ISO_Left_Tab:
		if !searching {
			b.on(-1)
		}
	case gdk.KEY_Left, gdk.KEY_KP_Left:
		switch {
		case state&gdk.AltMask != 0 && goBack != nil:
			goBack()
		case plain && !searching && b.app >= 0:
			b.on(-1)
		default:
			return false
		}
	case gdk.KEY_Right, gdk.KEY_KP_Right:
		if !plain || !atEnd {
			return false
		}
		into()
	case gdk.KEY_BackSpace:
		if searching || goBack == nil || !plain {
			return false
		}
		goBack()
	case gdk.KEY_Menu, gdk.KEY_F10:
		if keyval == gdk.KEY_F10 && state&gdk.ShiftMask == 0 {
			return false
		}
		if l := b.list(); l != nil && b.app >= 0 {
			b.menu.open(l, b.app, -1)
		}
	case gdk.KEY_Delete, gdk.KEY_KP_Delete:
		if state&gdk.ControlMask == 0 || !atEnd || b.app < 0 || b.app >= len(apps) || !b.res.Hideable() {
			return false
		}
		b.changed(b.res.Hide(apps[b.app].ID))
	default:
		return false
	}
	return true
}

// wrapStep moves from at by n among count, round the ends one at a time and no
// further than them otherwise. From nowhere (-1) it starts at an end.
func wrapStep(at, n, count int) int {
	switch {
	case at < 0 && n > 0:
		return 0
	case at < 0:
		return count - 1
	case n == 1 || n == -1:
		return (at + n + count) % count
	}
	return max(0, min(count-1, at+n))
}

// changed takes up what was pinned, hidden or moved.
func (b *browser) changed(err error) {
	b.say(err)
	b.reload()
}
