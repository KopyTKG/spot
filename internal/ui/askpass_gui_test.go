//go:build gui

package ui

import (
	"testing"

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
}
