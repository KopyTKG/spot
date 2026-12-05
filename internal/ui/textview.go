package ui

// A view for long text and diffs, for spot's own windows (the manager): what a
// mod or a setup would have run, read before approving it. Lines are numbered,
// a diff's removed and added lines are marked with - and + as well as coloured,
// and what a terminal would obey or hide is written out, as the root writer
// writes it (internal/visible).
//
// It takes no style from a config's or the user's CSS (F14). GTK applies every
// stylesheet on the display to every widget, whatever its class; so the view
// has a stylesheet of its own, above all of those (textViewPriority), that
// first sets every property of the view and of everything inside it back to
// GTK's initial value (all: initial / all: unset) and then sets what the view
// needs. A rule of lower priority can then decide nothing here, however it is
// written. The colours of lines are tags of the text buffer, which no CSS
// reaches. What it cannot keep out: the window around it (a config's CSS could
// make that transparent, which hides the view with it), the font a fontconfig
// file of the user maps "monospace" to, and a program running as the user,
// which can draw a window of its own that looks like this one.

import (
	"strconv"
	"sync"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/visible"
)

// textViewPriority is above every stylesheet GTK or spot loads: the theme's,
// a config's (APPLICATION) and the user's gtk.css (USER).
const textViewPriority = gtk.STYLE_PROVIDER_PRIORITY_USER + 100

// textViewCSS is the whole look of the view. Its own class names are only
// where a stylesheet is chosen; the reset holds whatever another stylesheet
// matches the view's widgets by.
const textViewCSS = `
.spot-textview { all: initial; color: #e8e8e8; background-color: #1c1c1c; font-family: monospace; font-size: 10pt; font-weight: normal; font-style: normal; }
.spot-textview * { all: unset; }
.spot-textview textview, .spot-textview textview text { color: #e8e8e8; background-color: #1c1c1c; }
.spot-textview textview text { padding: 2px 4px; }
.spot-textview text selection { color: #ffffff; background-color: #3b5b8f; }
.spot-textview scrollbar { background-color: #262626; }
.spot-textview scrollbar slider { background-color: #808080; border-radius: 4px; margin: 2px; }
.spot-textview scrollbar.vertical slider { min-width: 8px; min-height: 24px; }
.spot-textview scrollbar.horizontal slider { min-height: 8px; min-width: 24px; }
.spot-textview .spot-textview-bar { padding: 4px 6px; background-color: #262626; border-top: 1px solid #555555; }
.spot-textview entry { color: #e8e8e8; background-color: #111111; border: 1px solid #808080; padding: 2px 6px; min-width: 240px; caret-color: #e8e8e8; }
.spot-textview entry:focus-within { border-color: #8fb4ff; }
.spot-textview .spot-textview-status { padding: 0 8px; }
.spot-textview popover > contents { color: #e8e8e8; background-color: #262626; border: 1px solid #808080; border-radius: 6px; padding: 4px; }
.spot-textview popover > arrow { background-color: #262626; border: 1px solid #808080; }
.spot-textview popover modelbutton { padding: 4px 12px; border-radius: 4px; }
.spot-textview popover modelbutton:hover, .spot-textview popover modelbutton:focus { color: #ffffff; background-color: #3b5b8f; }
.spot-textview popover modelbutton:disabled { color: #808080; }
.spot-textview popover separator { min-height: 1px; margin: 4px 0; background-color: #555555; }
`

var textViewStyle sync.Once

// guardTextViews puts the view's stylesheet on the display, once.
func guardTextViews() {
	textViewStyle.Do(func() {
		p := gtk.NewCSSProvider()
		p.LoadFromString(textViewCSS)
		gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), p, uint(textViewPriority))
	})
}

// The tags lines are drawn with, in order: a later one is drawn over an
// earlier.
var textViewTags = []struct {
	name  string
	props map[string]any
}{
	{"gutter", map[string]any{"foreground": "#8c8c8c"}},
	{"removed", map[string]any{"paragraph-background": "#4a1c20"}},
	{"added", map[string]any{"paragraph-background": "#173d22"}},
	{"removed-mark", map[string]any{"foreground": "#ff9b9b", "weight": int(pango.WeightBold)}},
	{"added-mark", map[string]any{"foreground": "#8fe39f", "weight": int(pango.WeightBold)}},
	{"escaped", map[string]any{"foreground": "#000000", "background": "#ffd75f", "weight": int(pango.WeightBold)}},
	{"found", map[string]any{"foreground": "#000000", "background": "#b08a2e"}},
	{"current", map[string]any{"foreground": "#000000", "background": "#ffffff"}},
}

// TextView shows long text, or the diff of two texts, scrolled, for reading
// with the keyboard.
type TextView struct {
	root   *gtk.Box
	scroll *gtk.ScrolledWindow
	view   *gtk.TextView
	buf    *gtk.TextBuffer
	bar    *gtk.Box
	entry  *gtk.Entry
	status *gtk.Label

	lines  []shownLine
	gutter int      // runes before each line's text
	texts  [][]rune // each line's text, for searching
	found  []found
	more   bool // matches past mostFound
	marked bool // every match is marked in the text
	at     int  // the current match, -1 for none
}

// NewTextView makes an empty view. Call on the GTK main thread, as every
// method.
func NewTextView() *TextView {
	guardTextViews()
	t := &TextView{at: -1}
	t.root = gtk.NewBox(gtk.OrientationVertical, 0)
	t.root.AddCSSClass("spot-textview")

	tags := gtk.NewTextTagTable()
	for _, d := range textViewTags {
		tag := gtk.NewTextTag(d.name)
		for k, v := range d.props {
			tag.SetObjectProperty(k, v)
		}
		tags.Add(tag)
	}
	t.buf = gtk.NewTextBuffer(tags)

	t.view = gtk.NewTextViewWithBuffer(t.buf)
	t.view.SetEditable(false)
	t.view.SetCursorVisible(false)
	t.view.SetMonospace(true)
	t.view.SetWrapMode(gtk.WrapNone)
	// Lines are laid out left to right whatever they hold, so the gutter is
	// always where it is.
	t.view.SetDirection(gtk.TextDirLTR)
	t.view.SetFocusable(true)
	t.view.SetInputHints(gtk.InputHintNoEmoji)

	t.scroll = gtk.NewScrolledWindow()
	t.scroll.SetPolicy(gtk.PolicyAutomatic, gtk.PolicyAutomatic)
	// Always there: how long and how wide the text is shows at a glance.
	t.scroll.SetOverlayScrolling(false)
	t.scroll.SetVExpand(true)
	t.scroll.SetHExpand(true)
	t.scroll.SetChild(t.view)
	t.root.Append(t.scroll)

	t.entry = gtk.NewEntry()
	// The emoji chooser is a window of widgets the stylesheet does not dress;
	// a search has no use for it.
	t.entry.SetInputHints(gtk.InputHintNoEmoji)
	t.entry.SetHExpand(true)
	t.entry.ConnectChanged(t.search)
	t.status = gtk.NewLabel("")
	t.status.AddCSSClass("spot-textview-status")
	t.bar = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.bar.AddCSSClass("spot-textview-bar")
	t.bar.Append(gtk.NewLabel("Find: "))
	t.bar.Append(t.entry)
	t.bar.Append(t.status)
	t.bar.SetVisible(false)
	t.root.Append(t.bar)

	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(keyval, _ uint, state gdk.ModifierType) bool {
		return t.key(keyval, state)
	})
	t.root.AddController(keys)
	return t
}

// Widget is what to put in a window.
func (t *TextView) Widget() gtk.Widgetter { return t.root }

// Focus gives the keyboard to the text.
func (t *TextView) Focus() { t.view.GrabFocus() }

// SetText shows s, numbered.
func (t *TextView) SetText(s string) { t.show(textLines(s)) }

// SetDiff shows every line of old and new, each removed or added one marked.
func (t *TextView) SetDiff(old, new string) { t.show(diffLines(old, new)) }

func (t *TextView) show(lines []shownLine) {
	t.lines = lines
	t.texts = lineTexts(lines)
	t.gutter = 0
	if len(lines) > 0 {
		t.gutter = len([]rune(lines[0].gutter))
	}
	var b []byte
	for i, l := range lines {
		if i > 0 {
			b = append(b, '\n')
		}
		b = append(b, l.gutter...)
		b = append(b, l.text()...)
	}
	t.buf.SetText(string(b))
	for i, l := range lines {
		start, end := t.lineIter(i, 0), t.lineIter(i, t.gutter)
		t.buf.ApplyTagByName("gutter", start, end)
		switch l.op {
		case visible.Removed:
			t.tag("removed", i, 0, -1)
			t.tag("removed-mark", i, 0, 1)
		case visible.Added:
			t.tag("added", i, 0, -1)
			t.tag("added-mark", i, 0, 1)
		}
		at := t.gutter
		for _, p := range l.parts {
			n := len([]rune(p.Text))
			if p.Escaped {
				t.tag("escaped", i, at, at+n)
			}
			at += n
		}
	}
	t.scroll.VAdjustment().SetValue(0)
	t.scroll.HAdjustment().SetValue(0)
	t.search()
}

// lineIter is at rune at of line; past its end it is at the end.
func (t *TextView) lineIter(line, at int) *gtk.TextIter {
	it, _ := t.buf.IterAtLineOffset(line, at)
	return it
}

// tag applies name to line from rune from to rune to; to -1 is the line's end,
// with its newline.
func (t *TextView) tag(name string, line, from, to int) {
	var end *gtk.TextIter
	switch {
	case to >= 0:
		end = t.lineIter(line, to)
	case line+1 < len(t.lines):
		end, _ = t.buf.IterAtLine(line + 1)
	default:
		_, end = t.buf.Bounds()
	}
	t.buf.ApplyTagByName(name, t.lineIter(line, from), end)
}

// ---- keys -------------------------------------------------------------------

// key is every press within the view; it reports whether it used it.
func (t *TextView) key(keyval uint, state gdk.ModifierType) bool {
	ctrl, shift := state&gdk.ControlMask != 0, state&gdk.ShiftMask != 0
	if state&(gdk.AltMask|gdk.SuperMask) != 0 {
		return false
	}
	if t.typing() {
		switch keyval {
		case gdk.KEY_Return, gdk.KEY_KP_Enter:
			t.step(shift)
		case gdk.KEY_Down, gdk.KEY_KP_Down:
			t.step(false)
		case gdk.KEY_Up, gdk.KEY_KP_Up:
			t.step(true)
		case gdk.KEY_Escape:
			t.closeSearch()
		case gdk.KEY_Page_Down, gdk.KEY_KP_Page_Down:
			t.page(1)
		case gdk.KEY_Page_Up, gdk.KEY_KP_Page_Up:
			t.page(-1)
		default:
			return t.findKey(keyval, ctrl, shift)
		}
		return true
	}
	if ctrl && (keyval == gdk.KEY_f || keyval == gdk.KEY_F) || keyval == gdk.KEY_slash && !ctrl {
		t.openSearch()
		return true
	}
	if t.findKey(keyval, ctrl, shift) {
		return true
	}
	if !ctrl && t.entry.Text() != "" && (keyval == gdk.KEY_n || keyval == gdk.KEY_N) {
		t.step(keyval == gdk.KEY_N)
		return true
	}
	if keyval == gdk.KEY_Escape && t.bar.Visible() {
		t.closeSearch()
		return true
	}
	switch keyval {
	case gdk.KEY_Down, gdk.KEY_KP_Down:
		t.lineStep(1)
	case gdk.KEY_Up, gdk.KEY_KP_Up:
		t.lineStep(-1)
	case gdk.KEY_Right, gdk.KEY_KP_Right:
		t.sideways(1)
	case gdk.KEY_Left, gdk.KEY_KP_Left:
		t.sideways(-1)
	case gdk.KEY_Page_Down, gdk.KEY_KP_Page_Down:
		t.page(1)
	case gdk.KEY_Page_Up, gdk.KEY_KP_Page_Up:
		t.page(-1)
	case gdk.KEY_space:
		if shift {
			t.page(-1)
		} else {
			t.page(1)
		}
	case gdk.KEY_Home, gdk.KEY_KP_Home:
		t.toEnd(false)
	case gdk.KEY_End, gdk.KEY_KP_End:
		t.toEnd(true)
	default:
		return false
	}
	return true
}

// findKey is F3 and Ctrl+G, with Shift backwards, the same while typing or not.
func (t *TextView) findKey(keyval uint, ctrl, shift bool) bool {
	if keyval == gdk.KEY_F3 || ctrl && (keyval == gdk.KEY_g || keyval == gdk.KEY_G) {
		if t.entry.Text() == "" {
			t.openSearch()
		} else {
			t.step(shift)
		}
		return true
	}
	return false
}

// typing is whether the keyboard is in the search field.
func (t *TextView) typing() bool {
	return t.bar.Visible() && t.entry.StateFlags()&gtk.StateFlagFocusWithin != 0
}

func (t *TextView) openSearch() {
	t.bar.SetVisible(true)
	t.entry.GrabFocus()
	t.search()
}

// closeSearch hides the field and what it found, and gives the keyboard back
// to the text; what was typed stays for n and F3.
func (t *TextView) closeSearch() {
	t.bar.SetVisible(false)
	t.mark0()
	t.view.GrabFocus()
}

// mark0 takes the marks of a search off the text.
func (t *TextView) mark0() {
	start, end := t.buf.Bounds()
	t.buf.RemoveTagByName("found", start, end)
	t.buf.RemoveTagByName("current", start, end)
	t.marked = false
}

// ---- scrolling ----------------------------------------------------------------

func clampTo(a *gtk.Adjustment, v float64) {
	a.SetValue(max(a.Lower(), min(v, a.Upper()-a.PageSize())))
}

// lineHeight is that of the first line, all being in one font.
func (t *TextView) lineHeight() float64 {
	if it, ok := t.buf.IterAtLine(0); ok {
		if _, h := t.view.LineYrange(it); h > 0 {
			return float64(h)
		}
	}
	return 16
}

// lineStep scrolls by whole lines, so the top line is never cut.
func (t *TextView) lineStep(by int) {
	a := t.scroll.VAdjustment()
	top := a.Value()
	it, y := t.view.LineAtY(int(top))
	line := it.Line()
	if by < 0 && float64(y) < top {
		clampTo(a, float64(y))
		return
	}
	next, ok := t.buf.IterAtLine(line + by)
	if !ok {
		if by < 0 {
			clampTo(a, 0)
		}
		return
	}
	ny, _ := t.view.LineYrange(next)
	clampTo(a, float64(ny))
}

// page scrolls by a page less a line, so the reader keeps their place.
func (t *TextView) page(by int) {
	a := t.scroll.VAdjustment()
	clampTo(a, a.Value()+float64(by)*max(a.PageSize()-t.lineHeight(), t.lineHeight()))
}

func (t *TextView) sideways(by int) {
	a := t.scroll.HAdjustment()
	clampTo(a, a.Value()+float64(by)*4*t.lineHeight())
}

func (t *TextView) toEnd(end bool) {
	a := t.scroll.VAdjustment()
	if end {
		clampTo(a, a.Upper())
	} else {
		clampTo(a, a.Lower())
	}
	t.scroll.HAdjustment().SetValue(0)
}

// topLine is the first line in sight.
func (t *TextView) topLine() int {
	it, _ := t.view.LineAtY(int(t.scroll.VAdjustment().Value()))
	return it.Line()
}

// ---- search ---------------------------------------------------------------------

// mostFound is as many matches as a search marks; past it, the status says
// there are more, and marking every keystroke stays quick on a long text.
const mostFound = 10000

// search finds what is typed, everywhere, and goes to the first match from
// the top of what is in sight.
func (t *TextView) search() {
	t.found, t.more = findAll(t.texts, t.entry.Text(), mostFound)
	t.at = firstMatch(t.found, t.topLine())
	t.markFound()
}

// step goes to the next match, or the one before, round the ends, showing
// the search again if it was closed. Only the current mark moves.
func (t *TextView) step(back bool) {
	if !t.bar.Visible() || !t.marked {
		t.bar.SetVisible(true)
		t.markFound()
	}
	if len(t.found) == 0 {
		return
	}
	t.tagFound(t.at, "found")
	if back {
		t.at = (t.at - 1 + len(t.found)) % len(t.found)
	} else {
		t.at = (t.at + 1) % len(t.found)
	}
	t.tagFound(t.at, "current")
	t.showAt()
}

// tagFound marks match i as name, taking the other mark off it.
func (t *TextView) tagFound(i int, name string) {
	f := t.found[i]
	from, to := t.gutter+f.at, t.gutter+f.at+f.n
	other := "found"
	if name == other {
		other = "current"
	}
	t.buf.RemoveTagByName(other, t.lineIter(f.line, from), t.lineIter(f.line, to))
	t.tag(name, f.line, from, to)
}

// markFound marks every match, the current one apart, says where it is, and
// scrolls it into sight.
func (t *TextView) markFound() {
	t.mark0()
	if !t.bar.Visible() {
		t.showAt()
		return
	}
	for i, f := range t.found {
		name := "found"
		if i == t.at {
			name = "current"
		}
		t.tag(name, f.line, t.gutter+f.at, t.gutter+f.at+f.n)
	}
	t.marked = true
	t.showAt()
}

// showAt says which match is the current one and scrolls it into sight.
func (t *TextView) showAt() {
	of := strconv.Itoa(len(t.found))
	if t.more {
		of += "+"
	}
	switch {
	case t.entry.Text() == "":
		t.status.SetText("")
	case len(t.found) == 0:
		t.status.SetText("not found")
	default:
		t.status.SetText(strconv.Itoa(t.at+1) + " of " + of)
	}
	if t.at >= 0 && t.bar.Visible() {
		f := t.found[t.at]
		t.reveal(f.line, t.gutter+f.at, t.gutter+f.at+f.n)
	}
}

// reveal scrolls as little as it takes to bring runes from to to of line in
// sight, with a line to spare above and below, and the gutter too where it
// fits.
func (t *TextView) reveal(line, from, to int) {
	first, last := t.view.IterLocation(t.lineIter(line, from)), t.view.IterLocation(t.lineIter(line, to))
	h := t.lineHeight()
	v := t.scroll.VAdjustment()
	top, bottom := float64(first.Y())-h, float64(first.Y()+first.Height())+h
	switch {
	case top < v.Value():
		clampTo(v, top)
	case bottom > v.Value()+v.PageSize():
		clampTo(v, bottom-v.PageSize())
	}
	a := t.scroll.HAdjustment()
	left, right := float64(first.X()), float64(last.X())+h
	switch {
	case right <= a.PageSize():
		clampTo(a, 0)
	case left < a.Value():
		clampTo(a, left-4*h)
	case right > a.Value()+a.PageSize():
		clampTo(a, right-a.PageSize())
	}
}
