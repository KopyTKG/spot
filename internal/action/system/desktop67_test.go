package system

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// notify.mode reads mako's modes, turns one on or off, or the other way, and
// says the modes after; with another notification daemon, or none, it says
// so and runs no makoctl (#67).
func TestNotifyModeIsMakos(t *testing.T) {
	dir, log := fakes(t)
	m := mod(map[string]map[string]string{"notify": {"mode": "do not disturb"}})
	for _, c := range []struct {
		args map[string]any
		want []any
	}{
		{nil, []any{"default"}},
		{map[string]any{"toggle": "do-not-disturb"}, []any{"default", "do-not-disturb"}},
		{map[string]any{"toggle": "do-not-disturb"}, []any{"default"}},
		{map[string]any{"add": "away"}, []any{"default", "away"}},
		{map[string]any{"remove": "away"}, []any{"default"}},
	} {
		v, err := do(m, "notify.mode", c.args)
		if err != nil || !reflect.DeepEqual(v, c.want) {
			t.Errorf("%v: %v %v, want %v", c.args, v, err, c.want)
		}
	}
	if got := ran(dir, log(), makoctl); !slices.Contains(got, line(dir, makoctl, "mode", "-a", "do-not-disturb")) ||
		!slices.Contains(got, line(dir, makoctl, "mode", "-r", "do-not-disturb")) {
		t.Errorf("ran %q", got)
	}
	for _, c := range []struct {
		from action.Asker
		args map[string]any
		want string
	}{
		{m, map[string]any{"add": "a", "remove": "b"}, "at most one of them"},
		{m, map[string]any{"toggle": "-a"}, "does not start with -"},
		{m, map[string]any{"toggle": "a b"}, "plain name"},
		{m, map[string]any{"set": "a"}, "no parameter"},
		{mod(map[string]map[string]string{"notify": {"send": "x"}}), nil, "no permissions.notify mode"},
	} {
		if _, err := do(c.from, "notify.mode", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	before := len(ran(dir, log(), makoctl))
	os.WriteFile(filepath.Join(dir, "server"), []byte(`{"type":"ssss","data":["dunst","dunst","1.11","1.2"]}`), 0o600)
	if _, err := do(m, "notify.mode", map[string]any{"toggle": "do-not-disturb"}); err == nil || !strings.Contains(err.Error(), "the notification daemon is dunst, not mako") {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(dir, "noserver"), nil, 0o600)
	if _, err := do(m, "notify.mode", nil); err == nil || !strings.Contains(err.Error(), "no notification daemon answers") {
		t.Error(err)
	}
	if got := ran(dir, log(), makoctl); len(got) != before {
		t.Errorf("ran makoctl with another daemon: %q", got[before:])
	}
	// A menu entry may toggle it too.
	os.Remove(filepath.Join(dir, "noserver"))
	os.Remove(filepath.Join(dir, "server"))
	if v, err := do(action.Asker{Config: true}, "notify.mode", map[string]any{"toggle": "do-not-disturb"}); err != nil || !reflect.DeepEqual(v, []any{"default", "do-not-disturb"}) {
		t.Errorf("%v %v", v, err)
	}
}

// pwDumpJSON is pw-dump's, cut to what is read: two sinks, a source, and
// the default metadata.
const pwDumpJSON = `[
{"id": 0, "type": "PipeWire:Interface:Core", "info": {"props": {}}},
{"id": 40, "type": "PipeWire:Interface:Metadata", "props": {"metadata.name": "default"}, "metadata": [
  {"subject": 0, "key": "default.configured.audio.sink", "type": "Spa:String:JSON", "value": {"name": "bluez_output.x"}},
  {"subject": 0, "key": "default.audio.sink", "type": "Spa:String:JSON", "value": {"name": "alsa_output.pci-0000_05_00.6.analog-stereo"}},
  {"subject": 0, "key": "default.audio.source", "type": "Spa:String:JSON", "value": {"name": "alsa_input.x"}}]},
{"id": 31, "type": "PipeWire:Interface:Metadata", "props": {"metadata.name": "settings"}, "metadata": [{"subject": 0, "key": "default.audio.sink", "value": {"name": "not.this"}}]},
{"id": 77, "type": "PipeWire:Interface:Node", "info": {"props": {"media.class": "Audio/Sink", "node.name": "usb.headset", "node.nick": "Headset"}}},
{"id": 56, "type": "PipeWire:Interface:Node", "info": {"props": {"media.class": "Audio/Sink", "node.name": "alsa_output.pci-0000_05_00.6.analog-stereo", "node.description": "Ryzen HD Audio Controller Analog Stereo"}}},
{"id": 57, "type": "PipeWire:Interface:Node", "info": {"props": {"media.class": "Audio/Source", "node.name": "alsa_input.x", "node.description": "Mic"}}}
]`

// The outputs are PipeWire's sinks as pw-dump says them, by id; the default
// is set by an id pw-dump said is a sink, with wpctl (#67).
func TestAudioOutputs(t *testing.T) {
	dir, log := fakes(t)
	r := mod(map[string]map[string]string{"audio": {"read": "show it"}})
	o := mod(map[string]map[string]string{"audio": {"output": "switch it"}})
	if _, err := do(r, "audio.read.outputs", nil); err == nil || !strings.Contains(err.Error(), "PipeWire does not answer") || !strings.Contains(err.Error(), "Host is down") {
		t.Errorf("no PipeWire: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "pw.json"), []byte(pwDumpJSON), 0o600)
	v, err := do(r, "audio.read.outputs", nil)
	want := []any{
		map[string]any{"id": int64(56), "name": "alsa_output.pci-0000_05_00.6.analog-stereo", "description": "Ryzen HD Audio Controller Analog Stereo", "default": true},
		map[string]any{"id": int64(77), "name": "usb.headset", "description": "Headset", "default": false},
	}
	if err != nil || !reflect.DeepEqual(v, want) {
		t.Errorf("%v %v", v, err)
	}
	for _, c := range []struct {
		args map[string]any
		id   string
	}{
		{map[string]any{"step": "next"}, "77"},
		{map[string]any{"step": "prev"}, "77"},
		{map[string]any{"id": 56}, "56"},
		{map[string]any{"name": "usb.headset"}, "77"},
	} {
		before := len(log())
		v, err := do(o, "audio.output.default", c.args)
		if err != nil || v.(map[string]any)["default"] != true || fmt.Sprint(v.(map[string]any)["id"]) != c.id {
			t.Errorf("%v: %v %v", c.args, v, err)
		}
		if got := log()[before:]; !slices.Equal(got, []string{line(dir, pwDump), line(dir, wpctl, "set-default", c.id)}) {
			t.Errorf("%v: ran %q", c.args, got)
		}
	}
	before := len(log())
	for _, c := range []struct {
		from action.Asker
		args map[string]any
		want string
	}{
		{o, map[string]any{"id": 57}, "there is no audio output 57"},
		{o, map[string]any{"name": "alsa_input.x"}, "there is no audio output alsa_input.x"},
		{o, nil, "give id, name or step, one of them"},
		{o, map[string]any{"id": 56, "step": "next"}, "one of them"},
		{o, map[string]any{"id": -1}, "from 0"},
		{o, map[string]any{"name": "$(id)"}, "plain name"},
		{r, map[string]any{"step": "next"}, "no permissions.audio output"},
	} {
		if _, err := do(c.from, "audio.output.default", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	if got := ran(dir, log()[before:], wpctl); len(got) != 0 {
		t.Errorf("ran %q", got)
	}
	// An older PipeWire says the default as a string of JSON.
	os.WriteFile(filepath.Join(dir, "pw.json"), []byte(strings.Replace(pwDumpJSON,
		`"value": {"name": "alsa_output.pci-0000_05_00.6.analog-stereo"}`, `"value": "{\"name\": \"usb.headset\"}"`, 1)), 0o600)
	v, _ = do(r, "audio.read.outputs", nil)
	if l := v.([]any); l[1].(map[string]any)["default"] != true || l[0].(map[string]any)["default"] != false {
		t.Errorf("%v", v)
	}
	// None is the default: the next is the first.
	os.WriteFile(filepath.Join(dir, "pw.json"), []byte(strings.Replace(pwDumpJSON, `"key": "default.audio.sink"`, `"key": "x"`, 1)), 0o600)
	if v, err := do(o, "audio.output.default", map[string]any{"step": "next"}); err != nil || v.(map[string]any)["id"] != int64(56) {
		t.Errorf("%v %v", v, err)
	}
	// Without PipeWire's tools.
	os.Remove(filepath.Join(dir, pwDump))
	if _, err := do(r, "audio.read.outputs", nil); err == nil || !strings.Contains(err.Error(), "is not installed (package pipewire)") {
		t.Error(err)
	}
}

// sysfs makes /sys/class of its own with these devices: name and
// "brightness max", by subsystem.
func sysfs(t *testing.T, devices map[string]map[string]string) {
	t.Helper()
	d := t.TempDir()
	for sub, ds := range devices {
		for name, v := range ds {
			b, m, _ := strings.Cut(v, " ")
			os.MkdirAll(filepath.Join(d, sub, name), 0o755)
			os.WriteFile(filepath.Join(d, sub, name, "brightness"), []byte(b+"\n"), 0o644)
			os.WriteFile(filepath.Join(d, sub, name, "max_brightness"), []byte(m+"\n"), 0o644)
		}
	}
	was := sysClass
	sysClass = d
	t.Cleanup(func() { sysClass = was })
}

// Brightness is read from sysfs and set through logind's SetBrightness,
// for the device an entry names; spot writes nothing to sysfs (#67).
func TestBrightness(t *testing.T) {
	dir, log := fakes(t)
	sysfs(t, map[string]map[string]string{
		"backlight": {"intel_backlight": "500 1000"},
		"leds":      {"tpacpi::kbd_backlight": "1 2", "input3::capslock": "0 1", "bad name": "0 1"},
	})
	v, err := do(mod(map[string]map[string]string{"brightness": {"read": "show it"}}), "brightness.read", nil)
	want := []any{
		map[string]any{"name": "intel_backlight", "subsystem": "backlight", "brightness": int64(500), "max": int64(1000)},
		map[string]any{"name": "input3::capslock", "subsystem": "leds", "brightness": int64(0), "max": int64(1)},
		map[string]any{"name": "tpacpi::kbd_backlight", "subsystem": "leds", "brightness": int64(1), "max": int64(2)},
	}
	if err != nil || !reflect.DeepEqual(v, want) {
		t.Errorf("%v %v", v, err)
	}
	m := mod(map[string]map[string]string{"brightness": {"kbd_backlight": "keyboard", "intel_backlight": "screen", "backlight": "x", "read": "x"}})
	set := func(device, value string) string {
		return line(dir, busctl, "--system", "call", "org.freedesktop.login1", "/org/freedesktop/login1/session/auto",
			"org.freedesktop.login1.Session", "SetBrightness", "ssu", device, value)
	}
	for _, c := range []struct {
		args    map[string]any
		sent    string
		percent int64
	}{
		{map[string]any{"device": "kbd_backlight", "step": "up"}, set("leds\ttpacpi::kbd_backlight", "2"), 100},
		{map[string]any{"device": "kbd_backlight", "step": "down"}, set("leds\ttpacpi::kbd_backlight", "0"), 0},
		{map[string]any{"device": "kbd_backlight", "step": "cycle"}, set("leds\ttpacpi::kbd_backlight", "2"), 100},
		{map[string]any{"device": "intel_backlight", "step": "up"}, set("backlight\tintel_backlight", "600"), 60},
		{map[string]any{"device": "intel_backlight", "step": "down", "steps": 20}, set("backlight\tintel_backlight", "450"), 45},
		{map[string]any{"device": "intel_backlight", "percent": 33.3}, set("backlight\tintel_backlight", "333"), 33},
		{map[string]any{"device": "intel_backlight", "set": 1000}, set("backlight\tintel_backlight", "1000"), 100},
	} {
		before := len(log())
		v, err := do(m, "brightness.set", c.args)
		if err != nil || v.(map[string]any)["percent"] != c.percent {
			t.Errorf("%v: %v %v", c.args, v, err)
		}
		if got := log()[before:]; !slices.Equal(got, []string{c.sent}) {
			t.Errorf("%v: ran %q, want %q", c.args, got, c.sent)
		}
	}
	// At the max, cycle is off.
	sysfs(t, map[string]map[string]string{"leds": {"tpacpi::kbd_backlight": "2 2"}})
	if v, err := do(m, "brightness.set", map[string]any{"device": "kbd_backlight", "step": "cycle"}); err != nil || v.(map[string]any)["brightness"] != int64(0) {
		t.Errorf("%v %v", v, err)
	}
	sysfs(t, map[string]map[string]string{
		"backlight": {"intel_backlight": "500 1000"},
		"leds":      {"tpacpi::kbd_backlight": "1 2", "asus::kbd_backlight": "0 3"},
	})
	before := len(log())
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"device": "kbd_backlight", "step": "up"}, "kbd_backlight is 2 devices (asus::kbd_backlight, tpacpi::kbd_backlight): an entry must name one"},
		{map[string]any{"device": "backlight", "step": "up"}, "there is no backlight or LED backlight"},
		{map[string]any{"device": "intel_backlight", "set": 1001}, "1001 is above its max, 1000"},
		{map[string]any{"device": "screen", "set": 1}, `no permissions.brightness "screen"`},
		{map[string]any{"device": "read", "set": 1}, `"read" grants brightness.read`},
		{map[string]any{"device": "intel_backlight"}, "give set, percent or step, one of them"},
		{map[string]any{"device": "intel_backlight", "set": 1, "step": "up"}, "one of them"},
		{map[string]any{"device": "intel_backlight", "set": 1, "steps": 5}, "steps goes with step"},
		{map[string]any{"device": "intel_backlight", "percent": 101}, "from 0 to 100"},
		{map[string]any{"device": "intel_backlight", "set": -1}, "from 0"},
		{map[string]any{"device": "../x", "set": 1}, "plain name"},
	} {
		if _, err := do(m, "brightness.set", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	if _, err := do(mod(map[string]map[string]string{"brightness": {"kbd_backlight": "x"}}), "brightness.read", nil); err == nil {
		t.Error("read without read")
	}
	if got := log()[before:]; len(got) != 0 {
		t.Errorf("ran %q", got)
	}
	// An entry that is a full name names that one.
	m = mod(map[string]map[string]string{"brightness": {"asus::kbd_backlight": "keyboard"}})
	if v, err := do(m, "brightness.set", map[string]any{"device": "asus::kbd_backlight", "step": "cycle"}); err != nil || v.(map[string]any)["device"] != "asus::kbd_backlight" {
		t.Errorf("%v %v", v, err)
	}
}
