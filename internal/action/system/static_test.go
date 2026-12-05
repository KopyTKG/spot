package system

import (
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// What a config cannot do, or a request that can never work, is refused by
// Check: a config that names it does not open, and a mod that asks is
// refused, with the same words (#36).
func TestWhatIsKnownBeforeAnythingRunsIsChecked(t *testing.T) {
	m := mod(map[string]map[string]string{"service": {"x.timer": "", "spot.service": ""}, "terminal": {"htop": ""}})
	for _, c := range []struct {
		do     string
		args   map[string]any
		config bool
		want   string
	}{
		{"service.start", map[string]any{"unit": "x.timer"}, true, "service.start: x.timer: only a .service is started, stopped or restarted"},
		{"service.stop", map[string]any{"unit": "x.timer"}, false, "service.stop: x.timer: only a .service is started, stopped or restarted"},
		{"service.restart", map[string]any{"unit": "spot.service"}, true, "service.restart: spot.service: it is spot's own"},
		{"terminal.open", map[string]any{"program": "htop"}, true, "terminal.open: it is for mods"},
		{"brightness.set", map[string]any{"device": "read", "set": 1}, true, `brightness.set: "read" grants brightness.read, and names no device`},
		{"brightness.set", map[string]any{"device": "kbd_backlight", "percent": 5, "steps": 2}, true, "brightness.set: steps goes with step"},
		{"notify.mode", map[string]any{"add": "a", "toggle": "a"}, true, "notify.mode: give add, remove or toggle, at most one of them"},
		{"audio.output.default", map[string]any{}, true, "audio.output.default: give id, name or step, one of them"},
	} {
		from := m
		if c.config {
			from = action.Asker{Config: true}
		}
		if _, err := action.Check(action.Request{Do: c.do, Args: c.args}, from); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: %v, want %q", c.do, c.args, err, c.want)
		}
	}
	// Reading a unit's state is never refused for its name.
	if _, err := action.Check(action.Request{Do: "service.state", Args: map[string]any{"unit": "x.timer"}}, m); err != nil {
		t.Error(err)
	}
}
