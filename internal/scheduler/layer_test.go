package scheduler

import (
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// A dialog shown on top of another takes that one's layer unless it names its
// own: a --sub dialog or one opened from a menu must not drop under the
// fullscreen window what it covers is above (#75).
func TestLayerOfDialogsOnTop(t *testing.T) {
	s, _, _ := newTestScheduler()
	with := func(j *Job, layer string) *Job { j.Cfg = &config.Config{Layer: layer}; return j }
	menu := with(mkJob("menu"), "overlay")
	s.Enqueue(menu)
	plain := with(mkJob("plain"), "")
	if menu.Layer() != "overlay" || plain.Layer() != "" {
		t.Fatalf("%q %q", menu.Layer(), plain.Layer())
	}
	opened := with(mkJob("opened"), "")
	if !s.Nest(menu, opened) || opened.Layer() != "overlay" {
		t.Errorf("opened from it: %q", opened.Layer())
	}
	covering := with(mkJob("covering", sub), "")
	s.Enqueue(covering)
	if covering.Layer() != "overlay" {
		t.Errorf("--sub over it: %q", covering.Layer())
	}
	own := with(mkJob("own", sub), "top")
	s.Enqueue(own)
	if own.Layer() != "top" {
		t.Errorf("its own: %q", own.Layer())
	}
	// Queued behind it, a dialog is shown after it, not on top of it.
	s.Enqueue(plain)
	if plain.Layer() != "" {
		t.Errorf("queued: %q", plain.Layer())
	}
}
