package ui

import (
	"slices"
	"testing"
)

func TestStripPlace(t *testing.T) {
	all := func() []member {
		return []member{
			{Name: "b", PID: 2, Order: 1, Thick: 200, Long: 50},
			{Name: "a", PID: 1, Order: 1, Thick: 100, Long: 30},
			{Name: "z", PID: 3, Thick: 120, Long: 10},
			{Name: "e", PID: 4, Order: 2, Thick: 90, Long: 70, End: true},
		}
	}
	for _, c := range []struct {
		pid, offset int
		end, first  bool
	}{{3, 0, false, true}, {1, 10, false, false}, {2, 40, false, false}, {4, 0, true, false}} {
		offset, thick, first := stripPlace(all(), member{PID: c.pid, End: c.end})
		if offset != c.offset || thick != 200 || first != c.first {
			t.Errorf("pid %d: offset %d, thick %d, first %v", c.pid, offset, thick, first)
		}
	}
}

func TestCovered(t *testing.T) {
	at := area{10, 10, 100, 100}
	for _, c := range []struct {
		by   []area
		want bool
	}{
		{nil, false},
		{[]area{{0, 0, 200, 200}}, true},
		{[]area{{0, 0, 60, 200}, {60, 0, 100, 200}}, true},
		{[]area{{0, 0, 60, 200}, {65, 0, 100, 200}}, false}, // a gap
		{[]area{{0, 0, 200, 50}, {0, 50, 50, 100}, {50, 50, 100, 100}}, true},
		{[]area{{0, 0, 109, 200}}, false},
	} {
		if got := covered(at, c.by); got != c.want {
			t.Errorf("%v: %v", c.by, got)
		}
	}
}

func TestShownSpaces(t *testing.T) {
	hypr, err := hyprlandSpaces([]byte(`[{"name":"DP-1","activeWorkspace":{"id":6,"name":"6"},"specialWorkspace":{"id":0,"name":""}}]`))
	if err != nil || !slices.Equal(hypr["DP-1"], []string{"6", "6"}) {
		t.Fatal(hypr, err)
	}
	sway, err := swaySpaces([]byte(`[{"name":"DP-1","current_workspace":"6:web"},{"name":"DP-2","current_workspace":null}]`))
	if err != nil || !slices.Equal(sway["DP-1"], []string{"6:web", "6"}) || sway["DP-2"] != nil {
		t.Fatal(sway, err)
	}
	s := &spaces{now: sway}
	if !s.shows("DP-1", []string{"1", "6"}) || s.shows("DP-2", []string{"6"}) || !(&spaces{}).shows("DP-1", []string{"6"}) {
		t.Fatal("shows")
	}
}

// A special workspace has a name and no id.
func TestSpecialWorkspaceCovers(t *testing.T) {
	monitors := []byte(`[{"name":"DP-1","activeWorkspace":{"id":6},"specialWorkspace":{"name":"special:x"}}]`)
	clients := []byte(`[{"mapped":true,"at":[0,0],"size":[100,100],"fullscreen":2,"workspace":{"name":"special:x"}}]`)
	if got := windowRects(monitors, clients, "DP-1"); len(got) != 1 {
		t.Fatal("not over the monitor:", got)
	}
	if !widgetHidden(monitors, clients, "DP-1") {
		t.Fatal("a fullscreen one does not hide")
	}
}
