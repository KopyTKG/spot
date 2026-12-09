package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// A list with headers shows each row "A<TAB>B<TAB>C" as cells under them.
// The list stays a list (its keys, selection, ticks and switches are those of
// any list): the row's own label is kept, hidden, and the cells are drawn
// beside it. Widths are measured over every row, not only those on screen, so
// that a column does not move while scrolling or searching.

const (
	tableGap      = 16     // px between columns
	tableMaxWidth = 360    // px: a column wider than this ends in …
	tableCache    = 100000 // widths of texts remembered, at most
)

type table struct {
	names  []string
	widths []int  // px of each column but the last, which takes what is left
	right  []bool // a column of numbers is aligned right

	sortCol int // -1: the rows as they came
	desc    bool

	// header scrolls sideways with the list, so a wide table does not make
	// the dialog wider than the screen.
	header *gtk.ScrolledWindow
	bar    *gtk.Box // in the header: lead, the cells, tail
	lead   *gtk.Box // as wide as what comes before the cells in a row
	tail   *gtk.Box // and after them (a switch)
	heads  []*gtk.Label
	probe  *gtk.Label // styled as a row's cell: what texts are measured with

	rows   map[*gtk.Box]bool // the cells of the row widgets there are
	all    []string          // the rows last measured
	sized  map[string]int    // px of a cell's text
	tick   uint              // the timer that lines the header up, until it has
	resort func()
}

func newTable(d *dialog, names []string) *table {
	t := &table{names: names, sortCol: -1, rows: map[*gtk.Box]bool{}, sized: map[string]int{}}
	t.bar = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.bar.AddCSSClass("spot-table-header")
	t.lead = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.tail = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.bar.Append(t.lead)
	cells := gtk.NewBox(gtk.OrientationHorizontal, tableGap)
	cells.AddCSSClass("spot-cells")
	cells.SetHExpand(true)
	t.bar.Append(cells)
	t.bar.Append(t.tail)
	for i, name := range names {
		l := t.cell(i)
		l.SetText(name)
		l.AddCSSClass("spot-table-head")
		click := gtk.NewGestureClick()
		col := i
		d.hook(click, click.ConnectReleased(func(int, float64, float64) { t.sortBy(col) }))
		l.AddController(click)
		l.SetTooltipText("Sort by " + name + " (Alt+" + strconv.Itoa(i+1) + ")")
		cells.Append(l)
		t.heads = append(t.heads, l)
	}
	// A row's cell, never shown: its style (font and all) is what the cells have.
	probeRow := gtk.NewBox(gtk.OrientationHorizontal, 0)
	probeRow.AddCSSClass("spot-cells")
	probeRow.AddCSSClass("spot-list-row")
	probeRow.SetVisible(false)
	t.probe = t.cell(0)
	probeRow.Append(t.probe)
	t.bar.Append(probeRow)

	t.header = gtk.NewScrolledWindow()
	t.header.AddCSSClass("spot-table-scroll")
	t.header.SetPolicy(gtk.PolicyExternal, gtk.PolicyNever)
	t.header.SetChild(t.bar)
	// Measured before the dialog is on screen, a theme's font may not have
	// reached it yet: measured again once it is.
	d.hook(t.bar, t.bar.ConnectMap(func() {
		clear(t.sized)
		t.measure(t.all)
	}))
	d.hooks = append(d.hooks, func() {
		if t.tick != 0 {
			coreglib.SourceRemove(coreglib.SourceHandle(t.tick))
			t.tick = 0
		}
		clear(t.rows)
		clear(t.sized)
	})
	return t
}

// follow makes the header scroll sideways with the list.
func (t *table) follow(list *gtk.ScrolledWindow) {
	t.header.SetHAdjustment(list.HAdjustment())
}

// cell makes the label of column i.
func (t *table) cell(i int) *gtk.Label {
	l := gtk.NewLabel("")
	l.AddCSSClass("spot-cell")
	l.SetXAlign(0)
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetMaxWidthChars(1) // its width is the column's, not its text's
	if i == len(t.names)-1 {
		l.SetHExpand(true)
	}
	return l
}

// cells makes the cells of a row widget; row is the row's own label, hidden.
func (t *table) cells(row *gtk.Label) *gtk.Box {
	row.SetVisible(false)
	box := gtk.NewBox(gtk.OrientationHorizontal, tableGap)
	box.AddCSSClass("spot-cells")
	box.AddCSSClass("spot-list-row")
	box.SetHExpand(true)
	for i := range t.names {
		box.Append(t.cell(i))
	}
	t.rows[box] = true
	t.size(box)
	return box
}

// drop forgets the cells of a row widget the list has thrown away.
func (t *table) drop(child gtk.Widgetter) {
	if box := cellsOf(child); box != nil {
		delete(t.rows, box)
	}
}

// splitCells is a row's text as n cells: the last takes what is left over.
func splitCells(text string, n int) []string {
	parts := strings.SplitN(text, "\t", n)
	if len(parts) == n {
		parts[n-1] = strings.ReplaceAll(parts[n-1], "\t", "  ")
	}
	for len(parts) < n {
		parts = append(parts, "")
	}
	return parts
}

// fill shows text in the cells of a row widget.
func (t *table) fill(child gtk.Widgetter, text string) {
	box := cellsOf(child)
	if box == nil {
		return
	}
	parts := splitCells(text, len(t.names))
	i := 0
	for c := box.FirstChild(); c != nil && i < len(parts); c = gtk.BaseWidget(c).NextSibling() {
		if l, ok := c.(*gtk.Label); ok {
			l.SetText(parts[i])
			l.SetTooltipText(parts[i])
			i++
		}
	}
	t.line()
}

// cellsOf finds the cells of a row widget.
func cellsOf(w gtk.Widgetter) *gtk.Box {
	if w == nil {
		return nil
	}
	if b, ok := w.(*gtk.Box); ok && b.HasCSSClass("spot-cells") {
		return b
	}
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		if b := cellsOf(c); b != nil {
			return b
		}
	}
	return nil
}

// line lines the header up with the rows once a row has its place on screen:
// what comes before the cells (a tick box, an icon, the theme's padding) is
// left empty above them, and so is what comes after (a switch). It looks every
// 50 ms until they line up twice running, for 2 s at most: a frame callback
// would keep the display drawing.
func (t *table) line() {
	if t.tick != 0 {
		return
	}
	tries, steady := 0, 0
	t.tick = uint(coreglib.TimeoutAdd(50, func() bool {
		tries++
		for box := range t.rows {
			if !box.Mapped() || box.Width() == 0 {
				continue
			}
			if off, ok := t.place(box); ok {
				if off == 0 {
					steady++
				} else {
					steady = 0
				}
				break
			}
		}
		if steady >= 2 || tries >= 40 {
			t.tick = 0
			return false
		}
		return true
	}))
}

// place moves the header's cells over those of a row, by off px; false if it
// cannot yet.
func (t *table) place(cells *gtk.Box) (off int, ok bool) {
	first, last := cells.FirstChild(), cells.LastChild()
	x, _, ok := gtk.BaseWidget(first).TranslateCoordinates(t.bar, 0, 0)
	if !ok {
		return 0, false
	}
	hx, _, _ := gtk.BaseWidget(t.heads[0]).TranslateCoordinates(t.bar, 0, 0)
	// Where the last cell ends, in the row and in the header.
	rx, _, _ := gtk.BaseWidget(last).TranslateCoordinates(t.bar, float64(gtk.BaseWidget(last).Width()), 0)
	head := t.heads[len(t.heads)-1]
	hrx, _, _ := gtk.BaseWidget(head).TranslateCoordinates(t.bar, float64(head.Width()), 0)
	// From where the spacers are drawn now, not what was last asked of them:
	// until the window is laid out again the two differ, and asking again
	// must not add up. (Right to left, the lead is on the right: the same
	// sums, mirrored, are not made; the header then starts at the edge.)
	lead := max(t.lead.Width()+int(x-hx), 0)
	tail := max(t.tail.Width()+int(hrx-rx), 0)
	if had, _ := t.lead.SizeRequest(); had != lead {
		t.lead.SetSizeRequest(lead, -1)
	}
	if had, _ := t.tail.SizeRequest(); had != tail {
		t.tail.SetSizeRequest(tail, -1)
	}
	return abs(lead-t.lead.Width()) + abs(tail-t.tail.Width()), true
}

func abs(n int) int { return max(n, -n) }

// width is the px of a text in a cell, remembered.
func (t *table) width(s string, head bool) int {
	if s == "" {
		return 0
	}
	if head {
		w, _ := t.heads[0].CreatePangoLayout(s).PixelSize()
		return w
	}
	if w, ok := t.sized[s]; ok {
		return w
	}
	if len(t.sized) >= tableCache {
		clear(t.sized)
	}
	w, _ := t.probe.CreatePangoLayout(s).PixelSize()
	t.sized[s] = w
	return w
}

// measure sets the widths of the columns from every row there is.
func (t *table) measure(rows []string) {
	t.all = rows
	n := len(t.names)
	widths := make([]int, n)
	right := make([]bool, n)
	numbers := make([]int, n)
	filled := make([]int, n)
	for i, name := range t.names {
		widths[i] = t.width(name, true) + 12 // room for the sort mark
	}
	for _, r := range rows {
		for i, c := range splitCells(r, n) {
			if c = strings.TrimSpace(c); c != "" {
				filled[i]++
				if _, ok := number(c); ok {
					numbers[i]++
				}
			}
			if i < n-1 {
				widths[i] = max(widths[i], t.width(c, false))
			}
		}
	}
	for i := range widths {
		widths[i] = min(widths[i], tableMaxWidth)
		right[i] = filled[i] > 0 && numbers[i] == filled[i]
	}
	if slices.Equal(widths, t.widths) && slices.Equal(right, t.right) {
		return
	}
	t.widths, t.right = widths, right
	t.size(cellsOf(t.bar))
	for box := range t.rows {
		t.size(box)
	}
	t.line()
}

// size gives the cells of one row the widths of the columns.
func (t *table) size(box *gtk.Box) {
	if box == nil || t.widths == nil {
		return
	}
	i := 0
	for c := box.FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		l, ok := c.(*gtk.Label)
		if !ok || i >= len(t.widths) {
			continue
		}
		if i < len(t.widths)-1 {
			l.SetSizeRequest(t.widths[i], -1)
		}
		if t.right[i] {
			l.SetXAlign(1)
		} else {
			l.SetXAlign(0)
		}
		i++
	}
}

// units are what a number in a cell may be followed by; sizes count by what
// they are ("500K" is less than "2G"), the rest by the number alone.
var units = map[string]float64{
	"": 1, "%": 1, "ms": 1, "s": 1,
	"B": 1, "b": 1,
	"K": 1 << 10, "k": 1 << 10, "KB": 1 << 10, "kB": 1 << 10, "KiB": 1 << 10,
	"M": 1 << 20, "MB": 1 << 20, "MiB": 1 << 20,
	"G": 1 << 30, "GB": 1 << 30, "GiB": 1 << 30,
	"T": 1 << 40, "TB": 1 << 40, "TiB": 1 << 40,
}

// number is a cell read as a number, for sorting and aligning: "443", "-1.5",
// "12%", "3 MB" and "20G". "0x1F", "1 and more" and "v2" are text.
func number(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	end := strings.IndexFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789.-+", r) })
	if end == 0 {
		return 0, false
	}
	unit := ""
	if end > 0 {
		unit, s = strings.TrimSpace(s[end:]), s[:end]
	}
	by, ok := units[unit]
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	return f * by, err == nil
}

// sortBy sorts by column i; again, the other way; a third time, as they came.
func (t *table) sortBy(i int) {
	switch {
	case t.sortCol != i:
		t.sortCol, t.desc = i, false
	case !t.desc:
		t.desc = true
	default:
		t.sortCol = -1
	}
	for j, l := range t.heads {
		mark := ""
		if j == t.sortCol {
			mark = " ▲"
			if t.desc {
				mark = " ▼"
			}
		}
		l.SetText(t.names[j] + mark)
		classOn(l, "spot-sorted", j == t.sortCol)
	}
	if t.resort != nil {
		t.resort()
	}
}

// order is the rows in the order the header says: numbers before text either
// way, each sorted up or down.
func (t *table) order(rows []string) []string {
	if t == nil || t.sortCol < 0 {
		return rows
	}
	type keyed struct {
		row   string
		text  string
		num   float64
		isNum bool
	}
	ks := make([]keyed, len(rows)) // each row's key once, not at every comparison
	for i, r := range rows {
		c := splitCells(r, len(t.names))[t.sortCol]
		n, ok := number(c)
		ks[i] = keyed{r, strings.ToLower(c), n, ok}
	}
	slices.SortStableFunc(ks, func(a, b keyed) int {
		if a.isNum != b.isNum {
			if a.isNum {
				return -1
			}
			return 1
		}
		var c int
		if a.isNum {
			c = cmp.Compare(a.num, b.num)
		} else {
			c = strings.Compare(a.text, b.text)
		}
		if t.desc {
			c = -c
		}
		return c
	})
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = k.row
	}
	return out
}
