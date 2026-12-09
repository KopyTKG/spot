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

// A list with columns shows each row "A<TAB>B<TAB>C" as cells under a header.
// The list stays a list (its keys, selection, ticks and switches are those of
// any list): the row's own label is kept, hidden, and the cells are drawn
// beside it. Widths are measured over every row, not only those on screen, so
// that a column does not move while scrolling or searching.

const (
	tableGap      = 16  // px between columns
	tableMaxWidth = 360 // px: a column wider than this ends in …
)

type table struct {
	names  []string
	widths []int  // px of each column but the last, which takes what is left
	right  []bool // a column of numbers is aligned right

	sortCol int // -1: the rows as they came
	desc    bool

	header *gtk.Box
	spacer *gtk.Box // as wide as what comes before the cells in a row
	heads  []*gtk.Label
	rows   map[*gtk.Box]bool // the cells of the row widgets
	lv     *gtk.ListView
	tick   uint // the timer that lines the header up, until it has
	resort func()
}

func newTable(d *dialog, names []string, lv *gtk.ListView) *table {
	t := &table{names: names, sortCol: -1, rows: map[*gtk.Box]bool{}, lv: lv}
	t.header = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.header.AddCSSClass("spot-table-header")
	t.spacer = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.header.Append(t.spacer)
	cells := gtk.NewBox(gtk.OrientationHorizontal, tableGap)
	cells.AddCSSClass("spot-cells")
	cells.SetHExpand(true)
	t.header.Append(cells)
	for i, name := range names {
		l := t.cell(i)
		l.SetText(name)
		l.AddCSSClass("spot-table-head")
		click := gtk.NewGestureClick()
		col := i
		d.hook(click, click.ConnectReleased(func(int, float64, float64) { t.sortBy(col) }))
		l.AddController(click)
		l.SetTooltipText("Sort by " + name)
		cells.Append(l)
		t.heads = append(t.heads, l)
	}
	d.hooks = append(d.hooks, func() {
		if t.tick != 0 {
			coreglib.SourceRemove(coreglib.SourceHandle(t.tick))
			t.tick = 0
		}
		clear(t.rows)
	})
	t.line()
	return t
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
}

// line lines the header up with the rows once a row has its place on screen:
// what comes before the cells (a tick box, an icon, the theme's padding) is
// left empty above them. It looks every 50 ms until they line up twice running,
// for 2 s at most: a frame callback would keep the display drawing.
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

// place moves the header's cells over those of a row, by off px; false if it
// cannot yet.
func (t *table) place(cells *gtk.Box) (off int, ok bool) {
	// The first cell of each, padding and all.
	x, _, ok := gtk.BaseWidget(cells.FirstChild()).TranslateCoordinates(t.header, 0, 0)
	if !ok {
		return 0, false
	}
	hx, _, _ := gtk.BaseWidget(t.heads[0]).TranslateCoordinates(t.header, 0, 0)
	// From where the spacer is drawn now, not what was last asked of it: until
	// the window is laid out again the two differ, and asking again must not
	// add up.
	want := max(t.spacer.Width()+int(x-hx), 0)
	if had, _ := t.spacer.SizeRequest(); had != want {
		t.spacer.SetSizeRequest(want, -1)
	}
	return want - t.spacer.Width(), true
}

// measure sets the widths of the columns from every row there is.
func (t *table) measure(rows []string) {
	n := len(t.names)
	t.widths = make([]int, n)
	t.right = make([]bool, n)
	numbers := make([]int, n)
	filled := make([]int, n)
	width := func(s string) int {
		if s == "" {
			return 0
		}
		w, _ := t.lv.CreatePangoLayout(s).PixelSize()
		return w
	}
	for i, name := range t.names {
		t.widths[i] = width(name) + 12 // room for the sort mark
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
				t.widths[i] = max(t.widths[i], width(c))
			}
		}
	}
	for i := range t.widths {
		t.widths[i] = min(t.widths[i], tableMaxWidth)
		t.right[i] = filled[i] > 0 && numbers[i] == filled[i]
	}
	t.size(cellsOf(t.header))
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

// number is a cell read as a number, for sorting and aligning: "443", "-1.5",
// "12%" and "3 MB" count by their number.
func number(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	end := strings.IndexFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789.-+eE", r) })
	if end == 0 {
		return 0, false
	}
	if end > 0 {
		if rest := strings.TrimSpace(s[end:]); len(rest) > 3 { // a unit, not more words
			return 0, false
		}
		s = s[:end]
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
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

// order is the rows in the order the header says.
func (t *table) order(rows []string) []string {
	if t == nil || t.sortCol < 0 {
		return rows
	}
	n, col := len(t.names), t.sortCol
	out := slices.Clone(rows)
	slices.SortStableFunc(out, func(a, b string) int {
		ca, cb := splitCells(a, n)[col], splitCells(b, n)[col]
		na, okA := number(ca)
		nb, okB := number(cb)
		var c int
		switch {
		case okA && okB:
			c = cmp.Compare(na, nb)
		case okA != okB: // numbers first
			if okA {
				c = -1
			} else {
				c = 1
			}
		default:
			c = strings.Compare(strings.ToLower(ca), strings.ToLower(cb))
		}
		if t.desc {
			c = -c
		}
		return c
	})
	return out
}
