//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func stepperEntry(t *testing.T, k *keyed) *gtk.Entry {
	t.Helper()
	e, ok := widgetByClass(k.d.root, "spot-stepper-value").(*gtk.Entry)
	if !ok {
		t.Fatal("no stepper")
	}
	return e
}

// A stepper steps by its keys and buttons within its bounds, takes a typed
// number with or without its format's words, and refuses one out of bounds.
func TestAStepperSteps(t *testing.T) {
	k := inWindow(t, `
[[items]]
type    = "stepper"
id      = "wait"
min     = 10
max     = 60
step    = 5
default = 30
format  = "{value} s"

[submit]
format = "json"
`, t.TempDir())
	e := stepperEntry(t, k)
	shown := "30 s"
	value := func() string { // the number taken, which the text shows unless it is being typed
		if !e.HasCSSClass("spot-invalid") {
			shown = e.Text()
		}
		return strings.TrimSuffix(shown, " s")
	}
	if e.Text() != "30 s" || value() != "30" {
		t.Fatalf("starts at %q, %q", e.Text(), value())
	}
	e.GrabFocus()
	press := func(key uint) { k.d.onKey(key, 0, k.win.Focus()) }
	press(gdk.KEY_plus)
	press(gdk.KEY_KP_Add)
	if value() != "40" || e.Text() != "40 s" {
		t.Errorf("+ twice: %q, %q", value(), e.Text())
	}
	press(gdk.KEY_minus)
	if value() != "35" {
		t.Errorf("−: %q", value())
	}
	press(gdk.KEY_Page_Up)
	if value() != "60" {
		t.Errorf("Page Up stops at max: %q", value())
	}
	widgetByClass(k.d.root, "spot-stepper-down").(*gtk.Button).Emit("clicked")
	if value() != "55" {
		t.Errorf("the − button: %q", value())
	}
	// In this order: what follows expects the 20 typed last.
	for _, typed := range [][2]string{{"12 s", "12"}, {" 20 ", "20"}} {
		text, want := typed[0], typed[1]
		e.SetText(text)
		k.win.SetFocus(nil) // the keyboard leaving takes it
		settleLoop()
		if value() != want || e.Text() != want+" s" {
			t.Errorf("typed %q: %q, %q", text, value(), e.Text())
		}
		e.GrabFocus()
	}
	for _, text := range []string{"5", "90 s", "soon"} {
		e.SetText(text)
		if k.d.onKey(gdk.KEY_Return, 0, k.win.Focus()); value() != "20" || !e.HasCSSClass("spot-invalid") {
			t.Errorf("typed %q: %q, marked %v", text, value(), e.HasCSSClass("spot-invalid"))
		}
	}
	if k.ended != 0 {
		t.Error("Enter on a wrong number ended the dialog")
	}
	// The keyboard leaving puts the number back.
	k.win.SetFocus(nil)
	settleLoop()
	if e.Text() != "20 s" || e.HasCSSClass("spot-invalid") {
		t.Errorf("after leaving: %q", e.Text())
	}
	// Enter on a typed number takes it and submits, as in a form.
	e.GrabFocus()
	e.SetText("25")
	press(gdk.KEY_Return)
	if k.ended != 1 || e.Text() != "25 s" || !strings.Contains(k.d.out.String(), `"wait":"25"`) {
		t.Errorf("Enter: ended %d, %q, printed %q", k.ended, e.Text(), k.d.out.String())
	}
}

// A live stepper reads its number and applies a new one once a run of steps
// stops, with the number in $SPOT_VALUE.
func TestALiveStepperApplies(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "n")
	log := filepath.Join(dir, "log")
	os.WriteFile(file, []byte("7\n"), 0o600)
	k := inWindow(t, `
[[items]]
type      = "stepper"
id        = "n"
min       = -5
state     = "cat '`+file+`'"
on_change = "echo \"$SPOT_VALUE\" > '`+file+`'; echo x >> '`+log+`'"
`, dir)
	e := stepperEntry(t, k)
	if !pump(func() bool { return e.Text() == "7" }) {
		t.Fatalf("read %q", e.Text())
	}
	e.GrabFocus()
	for range 3 {
		k.d.onKey(gdk.KEY_minus, 0, k.win.Focus())
	}
	if !pump(func() bool { b, _ := os.ReadFile(file); return string(b) == "4\n" }) {
		b, _ := os.ReadFile(file)
		t.Fatalf("applied %q", b)
	}
	settle(400 * time.Millisecond)
	if b, _ := os.ReadFile(log); strings.Count(string(b), "x") != 1 {
		t.Errorf("on_change ran %d times for three steps", strings.Count(string(b), "x"))
	}
	// Once something is typed, − is a sign, not a step.
	e.SetText("")
	if k.d.onKey(gdk.KEY_minus, 0, k.win.Focus()) {
		t.Error("− was taken while typing")
	}
	e.SetText("-3")
	k.d.onKey(gdk.KEY_Return, 0, k.win.Focus())
	if !pump(func() bool { b, _ := os.ReadFile(file); return string(b) == "-3\n" }) {
		t.Error("a typed number was not applied")
	}
	if k.ended != 0 {
		t.Error("Enter on a typed number of a live stepper ended the dialog")
	}
}

// The stepper in the demo reads and applies its number, and Down goes on past it.
func TestTheStepperDemo(t *testing.T) {
	k := demo(t, "controls.toml")
	e := stepperEntry(t, k)
	if !pump(func() bool { return e.Text() == "10 min" }) {
		t.Fatalf("shows %q", e.Text())
	}
	e.GrabFocus()
	k.d.onKey(gdk.KEY_plus, 0, k.win.Focus())
	if e.Text() != "11 min" {
		t.Errorf("+: %q", e.Text())
	}
	if k.walk(gdk.KEY_Down, 1)[0] != "button" {
		t.Errorf("Down stayed at %s", k.at())
	}
}
