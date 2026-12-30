package ui

import (
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func TestReleases(t *testing.T) {
	monitor, dialog := rect{0, 0, 100, 100}, rect{40, 40, 20, 20}
	for _, c := range []struct {
		released bool
		x, y     float64
		want     bool
	}{
		{false, 10, 10, false}, // beside the dialog, same monitor: kept
		{false, 150, 10, true}, // another monitor: let go
		{true, 10, 10, true},   // back, but not over the dialog
		{true, 50, 50, false},  // over it: taken again
	} {
		if got := releases(c.released, c.x, c.y, monitor, dialog); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestWantsRelease(t *testing.T) {
	yes, no := true, false
	password := []config.Item{{Type: "password"}}
	for i, c := range []struct {
		cfg  config.Config
		def  bool
		want bool
	}{
		{config.Config{}, false, false},
		{config.Config{}, true, true},
		{config.Config{Release: &yes}, false, true},
		{config.Config{Release: &no}, true, false},
		{config.Config{Release: &yes, Keyboard: "on-demand"}, false, false},
		{config.Config{Release: &yes, Items: password}, false, false},
	} {
		if got := wantsRelease(&c.cfg, c.def); got != c.want {
			t.Errorf("%d: %v", i, got)
		}
	}
}

func TestReserved(t *testing.T) {
	reply := []byte(`[{"name":"A","reserved":[0,30,0,0]},{"name":"B","reserved":[50,20,7,200]}]`)
	if l, top := reserved(reply, "B"); l != 50 || top != 20 {
		t.Errorf("B: %g %g", l, top)
	}
	if l, top := reserved(reply, "C"); l != 0 || top != 0 {
		t.Errorf("C: %g %g", l, top)
	}
}
