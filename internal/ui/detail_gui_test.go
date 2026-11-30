//go:build gui

package ui

import (
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// A row with details is its name: for the value, the ticks and the summary. The
// detail is searched too.
func TestDetailRows(t *testing.T) {
	const list = "[[items]]\ntype='list'\nid='l'\ncheck=true\ndetails=true\nstdin=true\nmatch='smart'\n[submit]\nstdout='{l}'\n"
	m, _ := actionDialog(t, list, "linux\tthe default", "linux-lts\tlong-term support", "plain")
	var searches []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &searches)
	m.key(gdk.KEY_Tab, 0) // linux, and on
	searches[0].SetText("long-term")
	settle(400 * time.Millisecond)
	m.key(gdk.KEY_Tab, 0)
	if got := summary(m); got != "2 ticked: linux, linux-lts" {
		t.Errorf("summary %q", got)
	}
	var names []string
	var labels []*gtk.Label
	find[*gtk.Label](m.d.root, &labels)
	for _, l := range labels {
		if l.HasCSSClass("spot-app-name") && l.Mapped() {
			names = append(names, l.Text())
		}
	}
	if len(names) != 1 || names[0] != "linux-lts" {
		t.Errorf("names on screen %q", names)
	}
	m.key(gdk.KEY_Return, 0)
	if got := m.d.out.String(); got != "linux\nlinux-lts\n" {
		t.Errorf("value %q", got)
	}
}
