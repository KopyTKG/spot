package ui

import (
	"testing"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
)

// The layer: the dialog's own, else the daemon's, else top; a dialog of its own
// process is always above the daemon's (#75).
func TestLayerOf(t *testing.T) {
	top, over := gtk4layershell.LayerShellLayerTop, gtk4layershell.LayerShellLayerOverlay
	job := func(layer string) *scheduler.Job { return &scheduler.Job{Cfg: &config.Config{Layer: layer}} }
	for _, c := range []struct {
		daemon, own string
		raised      bool
		want        gtk4layershell.Layer
	}{
		{"", "", false, top},
		{"overlay", "", false, over},
		{"overlay", "top", false, top},
		{"", "overlay", false, over},
		{"top", "top", true, over},
	} {
		s := &Shell{layer: c.daemon, raised: c.raised}
		if got := s.layerOf(job(c.own)); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
