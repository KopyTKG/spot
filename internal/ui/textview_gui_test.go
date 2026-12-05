//go:build gui

package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// openTextView shows a view in a window of its own, with text enough to
// scroll.
func openTextView(t *testing.T, extra ...gtk.Widgetter) *TextView {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	tv := NewTextView()
	var lines []string
	for i := range 500 {
		lines = append(lines, fmt.Sprintf("line-%d", i))
	}
	tv.SetText(strings.Join(lines, "\n"))
	box := gtk.NewBox(gtk.OrientationVertical, 0)
	box.Append(tv.Widget())
	for _, w := range extra {
		box.Append(w)
	}
	win := gtk.NewWindow()
	win.SetDefaultSize(500, 300)
	win.SetChild(box)
	win.Present()
	t.Cleanup(win.Destroy)
	tv.Focus()
	a := tv.scroll.VAdjustment()
	if !pump(func() bool { return a.PageSize() > 0 && a.Upper() > a.PageSize()*4 }) {
		t.Fatalf("not laid out: page %v of %v", a.PageSize(), a.Upper())
	}
	return tv
}

func TestTextViewKeys(t *testing.T) {
	tv := openTextView(t)
	a := tv.scroll.VAdjustment()
	h := tv.lineHeight()
	press := func(k uint, state gdk.ModifierType) {
		t.Helper()
		if !tv.key(k, state) {
			t.Fatalf("key %d not used", k)
		}
	}
	press(gdk.KEY_Down, 0)
	if a.Value() != h {
		t.Errorf("down: at %v, a line is %v", a.Value(), h)
	}
	press(gdk.KEY_Up, 0)
	if a.Value() != 0 {
		t.Errorf("up: at %v", a.Value())
	}
	press(gdk.KEY_Page_Down, 0)
	if want := a.PageSize() - h; a.Value() != want {
		t.Errorf("page down: at %v, want %v", a.Value(), want)
	}
	press(gdk.KEY_Page_Up, 0)
	if a.Value() != 0 {
		t.Errorf("page up: at %v", a.Value())
	}
	press(gdk.KEY_End, 0)
	if want := a.Upper() - a.PageSize(); a.Value() != want {
		t.Errorf("end: at %v, want %v", a.Value(), want)
	}
	press(gdk.KEY_Down, 0) // stays at the end
	if want := a.Upper() - a.PageSize(); a.Value() != want {
		t.Errorf("down at the end: at %v, want %v", a.Value(), want)
	}
	press(gdk.KEY_Home, gdk.ControlMask)
	if a.Value() != 0 {
		t.Errorf("home: at %v", a.Value())
	}
	if tv.key(gdk.KEY_Escape, 0) || tv.key(gdk.KEY_Down, gdk.AltMask) {
		t.Error("used a key that is the window's")
	}
}

func TestTextViewSearch(t *testing.T) {
	tv := openTextView(t)
	a := tv.scroll.VAdjustment()
	tv.key(gdk.KEY_f, gdk.ControlMask)
	if !pump(tv.typing) {
		t.Fatal("the search field did not get the keyboard")
	}
	tv.entry.SetText("LINE-25")
	if got := tv.status.Text(); got != "1 of 11" {
		t.Errorf("status %q", got)
	}
	tv.key(gdk.KEY_Return, 0)
	if got := tv.status.Text(); got != "2 of 11" {
		t.Errorf("next: %q", got)
	}
	if !pump(func() bool { return a.Value() > 0 }) {
		t.Error("line 250 was not scrolled to")
	}
	tv.key(gdk.KEY_Return, gdk.ShiftMask)
	tv.key(gdk.KEY_Up, 0)
	if got := tv.status.Text(); got != "11 of 11" {
		t.Errorf("back round the start: %q", got)
	}
	tv.key(gdk.KEY_Escape, 0)
	if tv.bar.Visible() || !pump(func() bool { return !tv.typing() }) {
		t.Error("escape left the search open")
	}
	tv.key(gdk.KEY_n, 0)
	if got := tv.status.Text(); !tv.bar.Visible() || got != "1 of 11" {
		t.Errorf("n after closing: %q", got)
	}
	// One match is the current one, however it was got to.
	current := 0
	for l := range tv.lines {
		for at := range len(tv.texts[l]) {
			it := tv.lineIter(l, tv.gutter+at)
			if it.StartsTag(tv.buf.TagTable().Lookup("current")) {
				current++
			}
		}
	}
	if current != 1 {
		t.Errorf("%d current matches", current)
	}
	tv.entry.SetText("absent")
	if got := tv.status.Text(); got != "not found" {
		t.Errorf("%q", got)
	}
}

func TestTextViewMarksLines(t *testing.T) {
	tv := openTextView(t)
	tv.SetDiff("keep\ngone\nend\n", "keep\nnew\u202E\nend\n")
	start, end := tv.buf.Bounds()
	if got := tv.buf.Text(start, end, true); got != "  1 1  keep\n- 2    gone\n+   2  new\\u{202e}\n  3 3  end" {
		t.Errorf("%q", got)
	}
	has := func(name string, line, at int) bool {
		return tv.lineIter(line, at).HasTag(tv.buf.TagTable().Lookup(name))
	}
	if !has("removed", 1, 5) || has("removed", 2, 5) || !has("added", 2, 5) || has("added", 0, 5) {
		t.Error("removed and added lines are not marked")
	}
	if !has("gutter", 0, 0) || has("gutter", 0, 7) {
		t.Error("gutter")
	}
	if !has("escaped", 2, 10) || has("escaped", 2, 9) {
		t.Error("the override is not marked")
	}
}

// TestTextViewTakesNoStyleFromCSS: whatever a config's or the user's CSS says,
// on whatever selector, the view looks as it does (F14).
func TestTextViewTakesNoStyleFromCSS(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	hostile := `* { color: rgba(255,0,0,0); font-size: 1px; opacity: 0; }
textview, textview text, entry, label, scrolledwindow, box, .spot-textview, .spot-textview *, .spot-textview-bar, .spot-textview-status, .spot-textview textview text {
  color: rgba(255,0,0,0); background-color: transparent; font-size: 2px; font-family: serif; min-height: 900px; }`
	for _, prio := range []int{gtk.STYLE_PROVIDER_PRIORITY_APPLICATION, gtk.STYLE_PROVIDER_PRIORITY_USER} {
		p := gtk.NewCSSProvider()
		p.LoadFromString(hostile)
		gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), p, uint(prio))
		t.Cleanup(func() { gtk.StyleContextRemoveProviderForDisplay(gdk.DisplayGetDefault(), p) })
	}
	outside := gtk.NewLabel("outside")
	tv := openTextView(t, outside)
	tv.key(gdk.KEY_slash, 0)
	pump(tv.bar.Visible)
	// The stylesheet does reach what is not the view.
	if c := outside.Color(); c.Alpha() != 0 {
		t.Fatalf("the hostile CSS did not apply at all: %s", c)
	}
	for name, w := range map[string]*gtk.Widget{"text": &tv.view.Widget, "entry": &tv.entry.Widget, "status": &tv.status.Widget} {
		if c := w.Color(); c.String() != "rgb(232,232,232)" {
			t.Errorf("%s colour %s", name, c)
		}
		font := w.PangoContext().FontDescription()
		if font.Size() < 8*pango.SCALE || font.Family() != "monospace" {
			t.Errorf("%s font %s %d", name, font.Family(), font.Size())
		}
	}
	if h := tv.view.Height(); h >= 900 || tv.lineHeight() < 8 {
		t.Errorf("view %d high, a line %v", h, tv.lineHeight())
	}
}

func TestTextViewSearchesALongTextQuickly(t *testing.T) {
	tv := openTextView(t)
	var b strings.Builder
	for i := range 100000 {
		fmt.Fprintf(&b, "line %d of many\n", i)
	}
	tv.SetText(b.String())
	tv.key(gdk.KEY_slash, 0)
	began := time.Now()
	tv.entry.SetText("e")
	if got := tv.status.Text(); got != "1 of 10000+" {
		t.Errorf("status %q", got)
	}
	for range 50 {
		tv.step(false)
	}
	if got := tv.status.Text(); got != "51 of 10000+" {
		t.Errorf("status %q", got)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
}
