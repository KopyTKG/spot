//go:build gui

package ui

import (
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/askpass"
)

// The password popup of a root command (#37), built on the test's own display:
// the prompt in full above one password field, which has the keyboard.
func TestThePasswordPopupShowsWhatRunsAsRoot(t *testing.T) {
	prompt := "firewall asks for root, to: delete a rule\n\nIt will run, as root:\n  /usr/bin/ufw delete allow 22/tcp\n\nYour password, if you asked for this:"
	d, ended := guiDialog(t, string(askpass.Config(prompt)), nil, nil)
	label, ok := widgetByClass(d.root, "spot-label").(*gtk.Label)
	if !ok || label.Text() != prompt {
		t.Fatalf("the prompt: %v %q", ok, label.Text())
	}
	var entries int
	var walk func(gtk.Widgetter)
	walk = func(w gtk.Widgetter) {
		if _, ok := w.(*gtk.PasswordEntry); ok {
			entries++
		}
		for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
			walk(c)
		}
	}
	walk(d.root)
	if entries != 1 || len(*ended) != 0 {
		t.Errorf("%d password fields, ended %v", entries, *ended)
	}
	if !label.Wrap() || label.MaxWidthChars() <= 0 {
		t.Error("a long prompt would be wider than the screen")
	}
}

// What the user's stylesheet says does not reach the popup: no colour, size
// or hiding of what runs as root (#37, as F14 for the manager).
func TestThePasswordPopupTakesNoStyleFromTheUser(t *testing.T) {
	user := gtk.NewCSSProvider()
	user.LoadFromString("* { color: #ff0000; } label { color: #ff0000; opacity: 0; font-size: 1px; }")
	gtk.Init()
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), user, uint(gtk.STYLE_PROVIDER_PRIORITY_USER))
	defer gtk.StyleContextRemoveProviderForDisplay(gdk.DisplayGetDefault(), user)
	color := func(guard bool) string {
		d, _ := guiDialog(t, string(askpass.Config("It will run, as root:\n  /usr/bin/ufw reload")), nil, nil)
		win := gtk.NewWindow()
		if guard {
			guardBuiltIn()
			win.AddCSSClass("spot-guarded")
		}
		win.SetChild(d.root)
		label := widgetByClass(d.root, "spot-label").(*gtk.Label)
		return label.Color().String()
	}
	if got := color(false); got != "rgb(255,0,0)" {
		t.Fatalf("the user's stylesheet is not seen here: %s", got)
	}
	if got := color(true); got != "rgb(232,232,232)" {
		t.Errorf("the popup took the user's colour: %s", got)
	}
}
