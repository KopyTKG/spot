package ui

import (
	"log"
	"slices"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/launcher"
)

// listKeys is what the keyboard needs of one list. A dialog can have several:
// each keeps its own, and the keys go to the one they are pressed in.
type listKeys struct {
	listSelection *gtk.SingleSelection // single-select list
	listView      *gtk.ListView        // for ScrollTo on key nav
	multiSearch   *gtk.SearchEntry     // multi-select list: Down moves into it
	multiView     *gtk.ListView
	groupToggle   func(delta int) bool // grouped list: fold/unfold the selected group; false = not handled
	check         func() bool          // list with check: tick the selected row
	rowActivate   func() bool          // list with switches: flip the selected row; false = not a switch
	sortBy        func(col int) bool   // list with headers: sort by a column (from 0); false = no such column
}

// builder holds what the items of one dialog share while it is built and used.
type builder struct {
	d     *dialog
	cfg   *config.Config
	env   []string // the caller's environment and directory, for commands
	dir   string
	envOf func(string) string
	mods  config.ModSource // for from and call

	values      map[string]func() string   // each item's value, by id
	multiValues map[string]func() []string // multi-select lists: the picked rows
	checks      []*check                   // items with required / pattern rules
	firstFocus  gtk.Widgetter

	// for the key handler
	listKeys // of the list the keys are for

	nav       *tileNav        // keyboard cursor across all tile sections
	textViews []*gtk.TextView // Enter inserts a newline in these; Ctrl+Enter submits

	activeID string            // id of the last tiles group interacted with ({_active})
	appsRes  *launcher.Results // type = "apps": the index the list shows
	appsID   string            // id of that item
	flipApp  func()            // apps with manage: switch the selected one
	submit   func()            // set once every item is built; tile and list clicks call it
	end      func(result)      // set with it; a closing button calls it

	stops []stop // the items the keyboard can walk between, top to bottom

	folds   []*fold       // the collapsibles, and the blocks of grouped tiles
	lastFed *rowTiles     // the fed tiles built last, for grouped ones
	empties []func() bool // of grouped tiles: there are none to pick yet

	// applySearch puts what is typed in each list's search box to its rows now;
	// GTK tells of it only a moment after the last key.
	applySearch []func()

	acts       *actionMenu
	drops      *drops
	itemTarget func() (target, bool) // of the item being built: what its actions act on
	shown      func() string         // of the item being built, if it only shows something: what it shows
	// fallbackFocus is where the keyboard starts in a dialog with nothing else
	// to be on: a row that can only be copied.
	fallbackFocus gtk.Widgetter
	beside        bool // some items stand side by side: Up and Down go by place (toward)

	tabGroups []*tabGroup // the tabs containers (layout_tabs.go)
	building  *tabPage    // the page the item being built is on, nil when none

	steppers []*stepper   // the steppers (item_stepper.go)
	splits   []*splitView // the split containers (layout_split.go)
	picking  *splitView   // the split whose first part is being built: its lists tell it of their pick

	// live controls (see live.go)
	refreshers []func()   // re-read each state
	errLabel   *gtk.Label // where a failed command is reported
}

// focus makes w the widget the dialog starts on, unless an earlier one is.
func (b *builder) focus(w gtk.Widgetter) {
	if b.firstFocus == nil {
		b.firstFocus = w
	}
}

// item builds one [[items]] entry as a row: its label, widget and error text.
// An unknown type gives nil.
func (b *builder) item(item config.Item) *gtk.Box {
	switch item.Type {
	case "tabs":
		return b.tabs(item)
	case "split":
		return b.split(item)
	case "collapsible":
		return b.collapsible(item)
	}
	if item.Container() {
		return b.container(item)
	}
	row := gtk.NewBox(gtk.OrientationVertical, 4)
	row.AddCSSClass("spot-item")
	if item.Label != "" && item.Type != "toggle" && item.Type != "switch" && item.Type != "button" && item.Type != "info" {
		lbl := gtk.NewLabel(item.Label)
		lbl.AddCSSClass("spot-label")
		lbl.SetXAlign(0)
		if item.Type == "password" {
			// It may say what the password is for at length, as the popup
			// of a root command does (#37): within the dialog, never wider
			// than the screen.
			lbl.SetWrap(true)
			lbl.SetWrapMode(pango.WrapWordChar)
			lbl.SetMaxWidthChars(80)
		}
		row.Append(lbl)
	}
	groups := len(b.nav.groups)
	b.shown = nil
	var input gtk.Widgetter // the widget .spot-invalid is put on and focus goes to
	var onEdit func(func()) // registers a callback for edits (clears .spot-invalid)
	switch item.Type {
	case "field":
		input, onEdit = b.field(item, row)
	case "password":
		input, onEdit = b.password(item, row)
	case "text":
		input, onEdit = b.text(item, row)
	case "select":
		input = b.selectOne(item, row)
	case "list", "apps":
		input = b.list(item, row)
	case "tiles":
		b.tiles(item, row)
	case "toggle":
		b.toggle(item, row)
	case "scale":
		b.scale(item, row)
	case "stepper":
		b.stepper(item, row)
	case "meter":
		b.meter(item, row)
	case "graph":
		b.graph(item, row)
	case "info":
		b.info(item, row)
	case "image":
		b.image(item, row)
	case "clock":
		b.clock(item, row)
	case "file":
		b.file(item, row)
	case "switch":
		b.switchItem(item, row)
	case "segmented":
		b.segmented(item, row)
	case "button":
		b.button(item, row)
	case "separator":
		b.separator(row)
	default:
		log.Printf("unknown item type: %q (skipping)", item.Type)
		return nil
	}
	of := b.itemTarget
	b.itemTarget = nil
	if of == nil && item.Actions != "" && item.Type != "tiles" {
		of = b.wholeItem(item, row)
		b.acts.right(row, of)
	}
	if item.Type != "meter" && item.Type != "graph" && item.Type != "image" && item.Type != "clock" && item.Type != "file" && item.Type != "separator" && (item.Type != "info" || item.Copy) {
		s := stop{row: row, kind: item.Type, target: of}
		if len(b.nav.groups) > groups {
			s.tiles = b.nav.groups[groups]
			s.tiles.stop = len(b.stops)
		}
		if b.listSelection != nil || b.multiView != nil {
			k := b.listKeys
			s.list = &k
			b.listKeys = listKeys{}
		}
		b.stops = append(b.stops, s)
	}
	if item.DefaultNote != "" {
		b.report(item.DefaultNote, 1)
	}
	if item.Required || item.HasPattern() {
		if _, ok := b.values[item.ID]; ok {
			ck := &check{item: item, widget: gtk.BaseWidget(input)}
			if onEdit != nil {
				onEdit(ck.clear)
			}
			if item.Error != "" {
				ck.msg = gtk.NewLabel(item.Error)
				ck.msg.AddCSSClass("spot-item-error")
				ck.msg.SetXAlign(0)
				ck.msg.SetVisible(false)
				row.Append(ck.msg)
			}
			b.checks = append(b.checks, ck)
		}
	}
	return row
}

// wholeItem is the target of an item that is one thing: its value now.
func (b *builder) wholeItem(item config.Item, row *gtk.Box) func() (target, bool) {
	shown := b.shown
	return func() (target, bool) {
		t := target{label: item.Label, set: b.cfg.Actions[item.Actions], outside: item.From != "", allowDash: item.AllowLeadingDash, at: row}
		if get := b.values[item.ID]; get != nil {
			t.value = get()
		} else if shown != nil {
			t.value = shown()
		}
		return t, true
	}
}

// current is the thing the keyboard is on, if it has actions.
func (b *builder) current(focus gtk.Widgetter) (target, bool) {
	if g := b.nav.active; g != nil {
		if i := b.nav.cur; i >= 0 && i < len(g.targets) && g.targets[i] != nil {
			return g.targets[i]()
		}
		return target{}, false
	}
	i := b.stopOf(focus)
	if i < 0 { // nowhere in particular: the list, if there is one
		i = slices.IndexFunc(b.stops, func(s stop) bool { return s.list != nil })
	}
	if i < 0 || b.stops[i].target == nil {
		return target{}, false
	}
	return b.stops[i].target()
}
