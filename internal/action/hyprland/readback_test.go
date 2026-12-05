package hyprland

import (
	"context"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// A Hyprland that does not answer is an error of its own, within the
// action's budget whatever the caller's time, and sooner when the caller's
// is: a mod's function is not stopped for it (#36).
func TestAHungHyprlandIsNotAnswering(t *testing.T) {
	f := newFake(t)
	f.hang = true
	for _, c := range []struct {
		caller time.Duration
		most   time.Duration
	}{{5*time.Second - 250*time.Millisecond, budget + time.Second}, {300 * time.Millisecond, time.Second}} {
		ctx, cancel := context.WithTimeout(context.Background(), c.caller)
		start := time.Now()
		_, err := action.Do(ctx, action.Request{Do: "hyprland.read.look"}, action.Asker{Config: true})
		took := time.Since(start)
		cancel()
		if err == nil || err.Error() != "hyprland: not answering" {
			t.Errorf("%v", err)
		}
		if took > c.most {
			t.Errorf("caller's time %v: took %v", c.caller, took)
		}
	}
	// A caller that gives up ends it at once, and says so.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	if _, err := action.Do(ctx, action.Request{Do: "hyprland.read.monitors"}, action.Asker{Config: true}); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("%v", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("cancelled: took %v", took)
	}
}

// A monitor change Hyprland answered ok to but did not apply is an error
// saying so; one it applied returns what the monitor is now, and a toggle
// moves from that (#36).
func TestMonitorChangesAreReadBack(t *testing.T) {
	old := settle
	settle = 100 * time.Millisecond
	t.Cleanup(func() { settle = old })

	f := newFake(t)
	f.replies["j/monitors all"] = strings.Replace(monitorsJSON, `"width":1920,"height":1080`, `"width":943,"height":1147`, 1)
	f.keep = true
	for _, c := range []struct {
		args A
		want string
	}{
		{A{"monitor": "DP-1", "set": 1.5}, "Hyprland did not apply scale 1.5 (it is 1; 1.5 does not fit 943x1147) to DP-1"},
		{A{"monitor": "DP-1", "toggle": L{1.0, 2.0}}, "Hyprland did not apply scale 2 (it is 1; 2 does not fit 943x1147) to DP-1"},
	} {
		if _, err := do("hyprland.monitor.scale", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "transform": 1.0, "position": L{0.0, 1600.0}}); err == nil ||
		!strings.Contains(err.Error(), "Hyprland did not apply position 0x1600 (it is 1920x0), transform 1 (it is 0) to DP-1") {
		t.Errorf("%v", err)
	}

	f = newFake(t)
	v, err := do("hyprland.monitor.scale", A{"monitor": "DP-1", "set": 1.5})
	if err != nil || v != 1.5 {
		t.Errorf("%v %v", v, err)
	}
	for _, want := range []float64{1, 2, 1} {
		if v, err := do("hyprland.monitor.scale", A{"monitor": "DP-1", "toggle": L{1.0, 2.0}}); err != nil || v != want {
			t.Errorf("%v %v, want %v", v, err, want)
		}
	}
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "transform": 1.0, "position": L{0.0, 1600.0}}); err != nil {
		t.Error(err)
	}
}

// Where in Lua a Hyprland error arose is not said: only what it says.
func TestLuaLocationsAreNotSaid(t *testing.T) {
	for reply, want := range map[string]string{
		"warning: =[C]:-1: Window is fullscreen":           "hyprland: warning: Window is fullscreen",
		`error: [string "hl.config({ x })"]:1: no field x`: "hyprland: error: no field x",
		"hyprland.lua:12: bad":                             "hyprland: bad",
		"plain words: 3: kept":                             "hyprland: plain words: 3: kept",
	} {
		if err := done(reply, nil); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %q", reply, err, want)
		}
	}
}

// A window address too long says so.
func TestAWindowAddressTooLong(t *testing.T) {
	newFake(t)
	if _, err := do("hyprland.window.close", A{"window": "0x" + strings.Repeat("a", 17)}); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Error(err)
	}
}

// A window's opaque is read as getprop says it, 1 or true, 0 or false; an
// answer that is neither is an error, and nothing is changed. An older
// Hyprland's fullscreen, true or false, is read as a mode (#67).
func TestOpaqueIsReadBack(t *testing.T) {
	f := newFake(t)
	f.replies["/getprop address:0x5647c577c110 opaque"] = "true"
	if v, err := do("hyprland.window.opaque", A{"state": "toggle"}); err != nil || v != "off" {
		t.Errorf("%v %v", v, err)
	}
	f = newFake(t)
	f.replies["/getprop address:0x5647c577c110 opaque"] = "prop not found"
	if _, err := do("hyprland.window.opaque", A{"state": "toggle"}); err == nil || !strings.Contains(err.Error(), "prop not found") {
		t.Error(err)
	}
	if got := changes(f.got()); len(got) != 1 || !strings.HasPrefix(got[0], "/getprop") {
		t.Errorf("sent %q", got)
	}
	f = newFake(t)
	f.replies["j/clients"] = `[{"address":"0x1","fullscreen":true},{"address":"0x2","fullscreen":false}]`
	v, err := do("hyprland.read.clients", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cs := v.([]any); cs[0].(map[string]any)["fullscreen"] != int64(2) || cs[1].(map[string]any)["fullscreen"] != int64(0) {
		t.Errorf("%v", v)
	}
}
