package ui

import (
	"slices"
	"testing"

	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/placement"
)

// From every workspace a switch picks that one; the last one off is every one.
func TestToggled(t *testing.T) {
	for _, c := range []struct {
		on   []string
		one  string
		want []string
	}{
		{nil, "6", []string{"6"}},
		{[]string{"6"}, "2", []string{"2", "6"}},
		{[]string{"2", "web"}, "10", []string{"2", "10", "web"}},
		{[]string{"6"}, "6", []string{}},
	} {
		if got := toggled(c.on, c.one); !slices.Equal(got, c.want) || got == nil {
			t.Errorf("toggled(%q, %q) = %#v, want %q", c.on, c.one, got, c.want)
		}
	}
}

// A switch put back is nothing to save, and as the config says is only a change
// where the widget is placed.
func TestStaged(t *testing.T) {
	w := manage.Widget{Placed: true, Monitor: "DP-1", Workspaces: []string{"2", "6"}, ConfigWorkspaces: []string{"1"}}
	back, monitor := []string{"6", "2"}, "DP-1"
	if _, s := (staged{change: placement.Place{Workspaces: &back, Monitor: &monitor}}).over(w); s.dirty() {
		t.Fatal("what is so already:", s)
	}
	view, s := staged{reset: true}.over(w)
	if !s.dirty() || view.Monitor != "" || !slices.Equal(view.Workspaces, []string{"1"}) {
		t.Fatal("as the config says:", view, s)
	}
	view, s = staged{reset: true, change: placement.Place{Monitor: &monitor}}.over(w)
	if !s.dirty() || view.Monitor != "DP-1" || s.change.Monitor == nil {
		t.Fatal("reset, then a monitor:", view, s)
	}
	w.Placed = false
	if _, s := (staged{reset: true}).over(w); s.dirty() {
		t.Fatal("nothing to take back")
	}
}
