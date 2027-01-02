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

// browserList is one list of rows: the categories, the applications of one, or
// what a search found.
type browserList struct {
	scroll *gtk.ScrolledWindow
	list   *gtk.ListBox
	apps   []*launcher.AppEntry // nil for the categories
	rows   []*gtk.ListBoxRow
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
	cats            *browserList
	stack           *gtk.Stack
	pages           []*browserList // by category, built when first shown
	found           *browserList   // of the search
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
		res: launcher.NewResults(cfg.Apps, nil, launcher.EnvGetter(env), launcher.HomeOf(launcher.EnvGetter(env))),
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
	if cfg.Title != "" {
		t := gtk.NewLabel(cfg.Title)
		t.AddCSSClass("spot-title")
		b.main.Append(t)
	}
	b.search = gtk.NewEntry()
	b.search.AddCSSClass("spot-input")
	b.search.SetPlaceholderText(item.Placeholder)
	b.main.Append(b.search)
	b.cats = b.newList()
	b.main.Append(b.cats.scroll)
	b.hoverCategories()
	b.note = gtk.NewLabel("")
	b.note.AddCSSClass("spot-error")
	b.note.SetXAlign(0)
	wrapAnywhere(b.note)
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
	var goBack func()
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
func (b *browser) newList() *browserList {
	l := &browserList{list: gtk.NewListBox(), scroll: gtk.NewScrolledWindow()}
	l.list.AddCSSClass("spot-list")
	l.list.SetSelectionMode(gtk.SelectionSingle)
	l.list.SetFocusable(false)
	l.list.SetFocusOnClick(false)
	l.scroll.AddCSSClass("spot-list-scroll")
	l.scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	l.scroll.SetVExpand(true)
	l.scroll.SetChild(l.list)
	b.d.hook(l.list, l.list.ConnectRowActivated(func(row *gtk.ListBoxRow) {
		b.stopWaiting()
		b.menu.close()
		if l.apps == nil {
			b.show(row.Index())
			return
		}
		b.launch(l.apps[row.Index()])
	}))
	return l
}

func (l *browserList) append(child gtk.Widgetter) {
	row := gtk.NewListBoxRow()
	row.SetFocusable(false)
	row.SetFocusOnClick(false)
	row.SetChild(child)
	l.list.Append(row)
	l.rows = append(l.rows, row)
}

// rowAt is the index of the row at y of the list, -1 for none.
func (l *browserList) rowAt(y float64) int {
	if row := l.list.RowAtY(int(y)); row != nil {
		return row.Index()
	}
	return -1
}

// choose marks row i, -1 none, and brings it into view.
func (l *browserList) choose(i int) {
	if i < 0 || i >= len(l.rows) {
		l.list.UnselectAll()
		return
	}
	row := l.rows[i]
	l.list.SelectRow(row)
	if r, ok := row.ComputeBounds(l.list); ok {
		adj := l.scroll.VAdjustment()
		adj.ClampPage(float64(r.Y()), float64(r.Y()+r.Height()))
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

// appList is a list of applications.
func (b *browser) appList(apps []*launcher.AppEntry) *browserList {
	l := b.newList()
	l.apps = apps
	if l.apps == nil {
		l.apps = []*launcher.AppEntry{}
	}
	for _, e := range apps {
		box := browserRow("spot-app")
		if b.cfg.Apps.IconsShown() {
			img := gtk.NewImage()
			img.AddCSSClass("spot-app-icon")
			setAppIcon(img, e.Icon, b.iconPx)
			box.Append(img)
		}
		text := gtk.NewBox(gtk.OrientationVertical, 0)
		text.SetVAlign(gtk.AlignCenter)
		text.SetHExpand(true)
		text.Append(browserLabel(e.Name, "spot-app-name"))
		if b.cfg.Apps.CommentShown() && e.Comment != "" {
			text.Append(browserLabel(e.Comment, "spot-app-comment"))
		}
		box.Append(text)
		if b.res.Pinned(e.ID) {
			box.Append(browserLabel("pinned", "spot-note"))
		}
		l.append(box)
	}
	// The pointer marks what Enter would then take.
	motion := gtk.NewEventControllerMotion()
	b.d.hook(motion, motion.ConnectMotion(func(_, y float64) {
		if i := l.rowAt(y); i >= 0 && b.menu.pop == nil {
			b.app = i
			l.list.SelectRow(l.rows[i])
		}
	}))
	l.list.AddController(motion)
	right := gtk.NewGestureClick()
	right.SetButton(gdk.BUTTON_SECONDARY)
	b.d.hook(right, right.ConnectPressed(func(_ int, x, y float64) {
		if i := l.rowAt(y); i >= 0 {
			b.app = i
			l.list.SelectRow(l.rows[i])
			b.menu.open(l, i, x)
		}
	}))
	l.list.AddController(right)
	return l
}

// reload reads the categories anew, after a start or a change to them, and
// keeps the one shown.
func (b *browser) reload() {
	shown := ""
	if b.cat >= 0 && b.cat < len(b.groups) {
		shown = b.groups[b.cat].Name
	}
	b.groups = b.res.Groups()
	for _, row := range b.cats.rows {
		b.cats.list.Remove(row)
	}
	b.cats.rows, b.cat = nil, -1
	for i, g := range b.groups {
		box := browserRow("spot-browser-category")
		name := browserLabel(g.Name, "spot-app-name")
		name.SetHExpand(true)
		box.Append(name)
		box.Append(browserLabel("›", "spot-note"))
		b.cats.append(box)
		if g.Name == shown {
			b.cat = i
		}
	}
	for _, p := range b.pages {
		if p != nil {
			b.stack.Remove(p.scroll)
		}
	}
	b.pages = make([]*browserList, len(b.groups))
	app := b.app
	switch {
	case b.search.Text() != "":
		b.searched()
	case b.cat >= 0:
		b.cats.choose(b.cat)
		b.reveal(gtk.StackTransitionTypeNone)
	default:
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
	var l *browserList
	switch {
	case b.search.Text() != "":
		l = b.found
	case b.cat >= 0:
		if b.pages[b.cat] == nil {
			b.pages[b.cat] = b.appList(b.groups[b.cat].Apps)
			b.stack.AddChild(b.pages[b.cat].scroll)
		}
		l = b.pages[b.cat]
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
	l.list.UnselectAll()
	l.scroll.VAdjustment().SetValue(0)
	b.stack.SetTransitionType(how)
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
	b.cats.choose(i)
	b.reveal(how)
}

// current is the applications in the fly card.
func (b *browser) current() []*launcher.AppEntry {
	if l := b.list(); l != nil {
		return l.apps
	}
	return nil
}

func (b *browser) list() *browserList {
	switch {
	case b.search.Text() != "":
		return b.found
	case b.cat >= 0:
		return b.pages[b.cat]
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
	if b.found != nil {
		b.stack.Remove(b.found.scroll)
		b.found = nil
	}
	if query == "" {
		b.app = -1
		b.cats.choose(b.cat)
		b.reveal(gtk.StackTransitionTypeNone)
		return
	}
	b.found = b.appList(b.res.Search(query))
	if len(b.found.apps) == 0 {
		b.found.list.SetPlaceholder(note("No application matches."))
	}
	b.stack.AddChild(b.found.scroll)
	b.cats.choose(-1)
	b.reveal(gtk.StackTransitionTypeNone)
	b.app = -1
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
	b.d.hook(motion, motion.ConnectMotion(func(_, y float64) { b.point(b.cats.rowAt(y)) }))
	b.d.hook(motion, motion.ConnectLeave(func() {
		b.pointed = -1
		b.stopWaiting()
	}))
	b.cats.list.AddController(motion)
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

// over reports whether the point is on the dialog: a click elsewhere closes it.
func (b *browser) over(x, y float64) bool {
	in := func(w gtk.Widgetter) bool {
		r, ok := gtk.BaseWidget(w).ComputeBounds(b.root)
		return ok && x >= float64(r.X()) && x < float64(r.X()+r.Width()) &&
			y >= float64(r.Y()) && y < float64(r.Y()+r.Height())
	}
	if b.menu.pop != nil && in(b.menu.pop) {
		return true
	}
	if in(b.main) {
		return true
	}
	if b.fly.Opacity() == 0 {
		return false
	}
	if in(b.fly) {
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
		return b.menu.key(keyval)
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
