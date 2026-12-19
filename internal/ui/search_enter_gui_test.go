//go:build gui

package ui

import (
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
)

// Enter right after typing takes the first row of what is typed, not of what
// was there before: GTK tells of a search only 150 ms after the last key.
func TestEnterRightAfterTyping(t *testing.T) {
	for _, match := range []string{"", "match='smart'\n"} {
		m, search := openChecks(t, "[[items]]\ntype='list'\nid='l'\nstdin=true\n"+match+"[submit]\nstdout='{l}'\n")
		search.SetText("gam")
		m.d.onKey(gdk.KEY_Return, 0, nil)
		if got := m.d.out.String(); got != "gamma\n" {
			t.Errorf("%q: picked %q", match, got)
		}
	}
}

// Down right after typing moves among the rows found, and GTK telling of the
// search later does not move it back.
func TestDownRightAfterTyping(t *testing.T) {
	m, search := openChecks(t, "[[items]]\ntype='list'\nid='l'\nstdin=true\n[submit]\nstdout='{l}'\n")
	search.SetText("ta") // beta, delta
	m.d.onKey(gdk.KEY_Down, 0, nil)
	settle(400 * time.Millisecond)
	m.d.onKey(gdk.KEY_Return, 0, nil)
	if got := m.d.out.String(); got != "delta\n" {
		t.Errorf("picked %q", got)
	}
}
