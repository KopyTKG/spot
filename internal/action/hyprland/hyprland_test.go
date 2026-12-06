package hyprland

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// Fixtures, shaped as Hyprland 0.57.2 says them (j/monitors all and the rest
// were read from a running instance).
const (
	monitorsJSON = `[{"id":0,"name":"eDP-1","width":2560,"height":1600,"refreshRate":60.00100,"x":0,"y":0,"scale":1.3333334,"transform":0,"focused":true,"dpmsStatus":true,"vrr":false,"disabled":false,"mirrorOf":"none","availableModes":["2560x1600@60.00Hz","1920x1200@60.00Hz"]},
{"id":1,"name":"DP-1","width":1920,"height":1080,"refreshRate":60.0,"x":1920,"y":0,"scale":1,"transform":0,"focused":false,"dpmsStatus":true,"vrr":false,"disabled":false,"mirrorOf":"none","availableModes":["1920x1080@60.00Hz","1280x720@60.00Hz"]}]`
	activeJSON  = `{"address":"0x5647c577c110","class":"kitty","title":"a title","floating":false,"pinned":false,"monitor":0,"at":[11,42],"size":[1898,1147],"workspace":{"id":1}}`
	clientsJSON = `[` + activeJSON + `,{"address":"0xabc","class":"chromium","title":"t","floating":true,"pinned":true,"monitor":1,"at":[2000,10],"size":[800,600],"workspace":{"id":2},"fullscreen":1}]`
	bindsJSON   = `[{"locked":true,"mouse":false,"release":false,"repeat":true,"modmask":0,"submap":"","key":"XF86AudioRaiseVolume","keycode":0,"description":"Volume up","dispatcher":"HL.Dispatcher(exec_cmd)","arg":"7"},
{"locked":false,"mouse":false,"release":false,"repeat":false,"modmask":65,"submap":"","key":"Q","keycode":0,"description":"Close","dispatcher":"HL.Dispatcher(close)","arg":"9"},
{"locked":false,"mouse":true,"release":false,"repeat":false,"modmask":76,"submap":"resize","key":"mouse:272","keycode":0,"description":"","dispatcher":"movewindow","arg":""},
{"locked":false,"mouse":false,"release":false,"repeat":false,"modmask":64,"submap":"","key":"R","keycode":0,"description":"","dispatcher":"function: 0x5566b5fe3530","arg":""},
{"locked":false,"mouse":false,"release":false,"repeat":false,"modmask":64,"submap":"","key":"T","keycode":0,"description":"","dispatcher":"exec, kitty --hold secret","arg":""}]`
	devicesJSON = `{"mice":[{"address":"0x1","name":"06cb0001:00-06cb:ce78-mouse"},{"address":"0x2","name":"06cb0001:00-06cb:ce78-touchpad"}],
"keyboards":[{"address":"0x3","name":"at-translated-set-2-keyboard","layout":"us,cz","active_layout_index":0,"active_keymap":"English (US)","main":false},
{"address":"0x4","name":"hl-virtual-keyboard-fcitx5","layout":"us,cz","active_layout_index":0,"active_keymap":"English (US)","main":true}]}`
)

func replies() map[string]string {
	return map[string]string{
		"j/monitors all":                          monitorsJSON,
		"j/activewindow":                          activeJSON,
		"j/clients":                               clientsJSON,
		"j/activeworkspace":                       `{"id":1,"name":"1","monitor":"eDP-1","tiledLayout":"dwindle"}`,
		"j/workspaces":                            `[{"id":1,"name":"1","monitor":"eDP-1","tiledLayout":"dwindle"},{"id":2,"name":"2","monitor":"DP-1","tiledLayout":"scrolling"}]`,
		"j/devices":                               devicesJSON,
		"j/binds":                                 bindsJSON,
		"j/getoption general:gaps_in":             `{"option": "general:gaps_in", "css": "5 5 5 5", "set": true }`,
		"j/getoption general:gaps_out":            `{"option": "general:gaps_out", "css": "10 10 10 10", "set": true }`,
		"j/getoption decoration:active_opacity":   `{"option": "decoration:active_opacity", "float": 1.000000, "set": true }`,
		"j/getoption decoration:inactive_opacity": `{"option": "decoration:inactive_opacity", "float": 0.850000, "set": true }`,
		"/getprop address:0x5647c577c110 opaque":  "false",
		"/getprop address:0xabc opaque":           "1",
		"sunset:identity get":                     "false",
		"sunset:temperature":                      "6000",
	}
}

// fake is a Hyprland (and a hyprsunset) that records every byte sent to it.
// A monitor rule it is sent changes the monitor as Hyprland would, unless
// keep is set: a Hyprland that answers ok and applies nothing.
type fake struct {
	mu      sync.Mutex
	sent    []string
	replies map[string]string
	keep    bool
	hang    bool // accept, read, and never answer
	held    []net.Conn
}

var ruleField = regexp.MustCompile(`(output|mode|position|scale|transform|disabled|mirror) = ("[^"]*"|[^ ,]+)`)

// apply changes j/monitors all as Hyprland applies a monitor rule. f.mu is held.
func (f *fake) apply(msg string) {
	if f.keep || !strings.HasPrefix(msg, "/eval hl.monitor(") {
		return
	}
	var ms []map[string]any
	if err := json.Unmarshal([]byte(f.replies["j/monitors all"]), &ms); err != nil {
		panic(err)
	}
	rule := map[string]string{}
	for _, m := range ruleField.FindAllStringSubmatch(msg, -1) {
		rule[m[1]] = strings.Trim(m[2], `"`)
	}
	for _, m := range ms {
		if m["name"] != rule["output"] {
			continue
		}
		if v, ok := rule["disabled"]; ok {
			m["disabled"] = v == "true"
		}
		if v, ok := rule["mirror"]; ok {
			m["mirrorOf"] = v
			if v == "" {
				m["mirrorOf"] = "none"
			}
		}
		if v, ok := rule["scale"]; ok {
			m["scale"], _ = strconv.ParseFloat(v, 64)
		}
		if v, ok := rule["transform"]; ok {
			m["transform"], _ = strconv.Atoi(v)
		}
		if v, ok := rule["position"]; ok && v != "auto" {
			x, y, _ := strings.Cut(v, "x")
			m["x"], _ = strconv.Atoi(x)
			m["y"], _ = strconv.Atoi(y)
		}
		if v, ok := rule["mode"]; ok && v != "preferred" {
			size, rate, _ := strings.Cut(v, "@")
			w, h, _ := strings.Cut(size, "x")
			m["width"], _ = strconv.Atoi(w)
			m["height"], _ = strconv.Atoi(h)
			m["refreshRate"], _ = strconv.ParseFloat(rate, 64)
		}
	}
	b, _ := json.Marshal(ms)
	f.replies["j/monitors all"] = string(b)
}

func newFake(t *testing.T) *fake {
	t.Helper()
	dir, err := os.MkdirTemp("", "hy") // short: a socket path is at most 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fake{replies: replies()}
	for name, tag := range map[string]string{requestSocket: "", sunsetSocket: "sunset:"} {
		l, err := net.Listen("unix", filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				buf := make([]byte, 1<<16)
				n, _ := c.Read(buf)
				msg := tag + string(buf[:n])
				f.mu.Lock()
				f.sent = append(f.sent, msg)
				reply, ok := f.replies[msg]
				f.apply(msg)
				hang := f.hang
				f.mu.Unlock()
				if hang {
					f.mu.Lock()
					f.held = append(f.held, c) // left open, unanswered
					f.mu.Unlock()
					continue
				}
				if !ok {
					reply = "ok"
					if strings.HasPrefix(msg, "j/") {
						reply = "unknown request"
					}
				}
				c.Write([]byte(reply))
				if tag == "sunset:" {
					// As the real one: it answers and keeps the connection open.
					f.mu.Lock()
					f.held = append(f.held, c)
					f.mu.Unlock()
					continue
				}
				c.Close()
			}
		}()
	}
	old := socketDir
	socketDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { socketDir = old })
	lock <- struct{}{}
	clear(touchpadOff)
	<-lock
	return f
}

func (f *fake) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

// changes are the requests that change something: all but reads.
func changes(sent []string) []string {
	var out []string
	for _, s := range sent {
		if !strings.HasPrefix(s, "j/") && s != "sunset:identity get" && s != "sunset:temperature" {
			out = append(out, s)
		}
	}
	return out
}

func do(name string, args map[string]any) (any, error) {
	return action.Do(context.Background(), action.Request{Do: name, Args: args}, action.Asker{Config: true})
}

type A = map[string]any
type L = []any

const active = `"address:0x5647c577c110"`

var cases = []struct {
	name string
	do   string
	args A
	sent []string // every request, in order, reads included
	err  string
}{
	{"monitors", "hyprland.read.monitors", nil, []string{"j/monitors all"}, ""},
	{"window", "hyprland.read.window", nil, []string{"j/activewindow"}, ""},
	{"clients", "hyprland.read.clients", nil, []string{"j/clients"}, ""},
	{"workspaces", "hyprland.read.workspaces", nil, []string{"j/workspaces", "j/activeworkspace"}, ""},
	{"devices", "hyprland.read.devices", nil, []string{"j/devices"}, ""},
	{"look", "hyprland.read.look", nil, []string{"j/getoption general:gaps_in", "j/getoption general:gaps_out", "j/getoption decoration:active_opacity", "j/getoption decoration:inactive_opacity", "sunset:identity get", "sunset:temperature"}, ""},

	{"float toggle", "hyprland.window.float", A{"state": "toggle"}, []string{"j/activewindow",
		`/dispatch hl.dsp.window.float({ window = ` + active + `, action = "enable" })`}, ""},
	{"float off by address", "hyprland.window.float", A{"window": "0xabc", "state": "toggle"}, []string{"j/clients",
		`/dispatch hl.dsp.window.float({ window = "address:0xabc", action = "disable" })`}, ""},
	{"pin on", "hyprland.window.pin", A{"state": "on"}, []string{"j/activewindow",
		`/dispatch hl.dsp.window.pin({ window = ` + active + `, action = "enable" })`}, ""},
	{"pin what is pinned", "hyprland.window.pin", A{"window": "0xabc", "state": "on"}, []string{"j/clients"}, ""},
	{"size", "hyprland.window.size", A{"width": 1300.0, "height": 900.0}, []string{"j/activewindow", "j/monitors all",
		`/dispatch hl.dsp.window.resize({ window = ` + active + `, x = 1300, y = 900 })`}, ""},
	{"size larger than the monitor", "hyprland.window.size", A{"width": 1921.0, "height": 900.0}, []string{"j/activewindow", "j/monitors all"}, "larger than monitor eDP-1 (1920x1200)"},
	{"move on the second monitor", "hyprland.window.move", A{"window": "0xabc", "x": 100.0, "y": 50.0}, []string{"j/clients", "j/monitors all",
		`/dispatch hl.dsp.window.move({ window = "address:0xabc", x = 2020, y = 50 })`}, ""},
	{"move off the monitor", "hyprland.window.move", A{"window": "0xabc", "x": 1920.0, "y": 50.0}, []string{"j/clients", "j/monitors all"}, "outside monitor DP-1"},
	{"close", "hyprland.window.close", nil, []string{"j/activewindow", `/dispatch hl.dsp.window.close({ window = ` + active + ` })`}, ""},
	{"close by address", "hyprland.window.close", A{"window": "0xabc"}, []string{"j/clients", `/dispatch hl.dsp.window.close({ window = "address:0xabc" })`}, ""},
	{"opaque toggle", "hyprland.window.opaque", A{"state": "toggle"}, []string{"j/activewindow", "/getprop address:0x5647c577c110 opaque",
		`/dispatch hl.dsp.window.set_prop({ window = ` + active + `, prop = "opaque", value = "1" })`}, ""},
	{"opaque toggle by address", "hyprland.window.opaque", A{"window": "0xabc", "state": "toggle"}, []string{"j/clients", "/getprop address:0xabc opaque",
		`/dispatch hl.dsp.window.set_prop({ window = "address:0xabc", prop = "opaque", value = "0" })`}, ""},
	{"opaque on", "hyprland.window.opaque", A{"state": "on"}, []string{"j/activewindow",
		`/dispatch hl.dsp.window.set_prop({ window = ` + active + `, prop = "opaque", value = "1" })`}, ""},
	{"opaque of a window not there", "hyprland.window.opaque", A{"window": "0xdead", "state": "off"}, []string{"j/clients"}, "no window 0xdead"},
	{"close a window not there", "hyprland.window.close", A{"window": "0xdead"}, []string{"j/clients"}, "no window 0xdead"},
	{"focus", "hyprland.window.focus", A{"window": "0xabc"}, []string{"j/clients", `/dispatch hl.dsp.focus({ window = "address:0xabc" })`}, ""},
	{"focus nothing given", "hyprland.window.focus", nil, nil, "window"},
	{"focus a window not there", "hyprland.window.focus", A{"window": "0xdead"}, []string{"j/clients"}, "no window 0xdead"},
	{"workspace by id", "hyprland.workspace.focus", A{"id": 3.0}, []string{`/dispatch hl.dsp.focus({ workspace = 3 })`}, ""},
	{"workspace by name", "hyprland.workspace.focus", A{"name": "web"}, []string{`/dispatch hl.dsp.focus({ workspace = "name:web" })`}, ""},
	{"workspace next", "hyprland.workspace.focus", A{"step": "next"}, []string{`/dispatch hl.dsp.focus({ workspace = "e+1" })`}, ""},
	{"workspace prev", "hyprland.workspace.focus", A{"step": "prev"}, []string{`/dispatch hl.dsp.focus({ workspace = "e-1" })`}, ""},
	{"workspace none", "hyprland.workspace.focus", nil, nil, "one of them"},
	{"workspace two", "hyprland.workspace.focus", A{"id": 1.0, "step": "next"}, nil, "one of them"},
	{"workspace zero", "hyprland.workspace.focus", A{"id": 0.0}, nil, "id"},
	{"workspace a hostile name", "hyprland.workspace.focus", A{"name": `x" }) hl.exec("y`}, nil, "name"},
	{"binds", "hyprland.read.binds", nil, []string{"j/binds"}, ""},

	{"scale set", "hyprland.monitor.scale", A{"set": 1.25}, []string{"j/monitors all",
		`/eval hl.monitor({ output = "eDP-1", mode = "2560x1600@60.00", position = "0x0", scale = 1.25, transform = 0 })`, "j/monitors all"}, ""},
	{"scale next", "hyprland.monitor.scale", A{"toggle": L{1.0, 1.33, 2.0}}, []string{"j/monitors all",
		`/eval hl.monitor({ output = "eDP-1", mode = "2560x1600@60.00", position = "0x0", scale = 2, transform = 0 })`, "j/monitors all"}, ""},
	{"scale of another", "hyprland.monitor.scale", A{"monitor": "DP-1", "toggle": L{1.0, 1.5}}, []string{"j/monitors all",
		`/eval hl.monitor({ output = "DP-1", mode = "1920x1080@60.00", position = "1920x0", scale = 1.5, transform = 0 })`, "j/monitors all"}, ""},
	{"scale both", "hyprland.monitor.scale", A{"set": 1.0, "toggle": L{1.0, 2.0}}, nil, "give set or toggle, one of them"},
	{"dpms toggle", "hyprland.monitor.dpms", A{"monitor": "DP-1", "state": "toggle"}, []string{"j/monitors all",
		`/dispatch hl.dsp.dpms({ monitor = "DP-1", action = "disable" })`}, ""},
	{"dpms on", "hyprland.monitor.dpms", A{"state": "on"}, []string{"j/monitors all",
		`/dispatch hl.dsp.dpms({ monitor = "eDP-1", action = "enable" })`}, ""},
	{"set", "hyprland.monitor.set", A{"monitor": "DP-1", "mode": "1280x720@60.00", "position": L{2560.0, -100.0}, "vrr": 1.0, "transform": 1.0}, []string{"j/monitors all",
		`/eval hl.monitor({ output = "DP-1", mode = "1280x720@60.00", position = "2560x-100", scale = 1, transform = 1, vrr = 1 })`, "j/monitors all"}, ""},
	{"set mirror", "hyprland.monitor.set", A{"monitor": "DP-1", "mirror": "eDP-1"}, []string{"j/monitors all",
		`/eval hl.monitor({ output = "DP-1", mode = "1920x1080@60.00", position = "1920x0", scale = 1, transform = 0, mirror = "eDP-1" })`, "j/monitors all"}, ""},
	{"set preferred", "hyprland.monitor.set", A{"mode": "preferred", "scale": 1.6}, []string{"j/monitors all",
		`/eval hl.monitor({ output = "eDP-1", mode = "preferred", position = "0x0", scale = 1.6, transform = 0 })`, "j/monitors all"}, ""},
	{"set disabled", "hyprland.monitor.set", A{"monitor": "DP-1", "disabled": true}, []string{"j/monitors all",
		`/eval hl.monitor({ output = "DP-1", disabled = true })`, "j/monitors all"}, ""},
	{"disabled goes alone", "hyprland.monitor.set", A{"monitor": "DP-1", "disabled": true, "scale": 1.0}, []string{"j/monitors all"}, "alone"},
	{"a mode it has not", "hyprland.monitor.set", A{"monitor": "DP-1", "mode": "2560x1600@60.00"}, []string{"j/monitors all"}, "no mode"},
	{"mirror itself", "hyprland.monitor.set", A{"mirror": "eDP-1"}, []string{"j/monitors all"}, "itself"},
	{"mirror an unknown", "hyprland.monitor.set", A{"mirror": "HDMI-A-1"}, []string{"j/monitors all"}, "no monitor"},

	{"gaps set", "hyprland.look.gaps", A{"set": L{3.0, 6.0}}, []string{
		`/eval hl.config({ general = { gaps_in = 3, gaps_out = 6 } })`}, ""},
	{"gaps toggle", "hyprland.look.gaps", A{"toggle": L{L{5.0, 10.0}, L{0.0, 0.0}}}, []string{"j/getoption general:gaps_in", "j/getoption general:gaps_out",
		`/eval hl.config({ general = { gaps_in = 0, gaps_out = 0 } })`}, ""},
	{"gaps toggle from elsewhere", "hyprland.look.gaps", A{"toggle": L{L{0.0, 0.0}, L{2.0, 4.0}}}, []string{"j/getoption general:gaps_in", "j/getoption general:gaps_out",
		`/eval hl.config({ general = { gaps_in = 0, gaps_out = 0 } })`}, ""},
	{"gaps in too wide", "hyprland.look.gaps", A{"set": L{51.0, 0.0}}, nil, "set: in must be from 0 to 50"},
	{"gaps out too wide", "hyprland.look.gaps", A{"set": L{0.0, 101.0}}, nil, "set: out must be from 0 to 100"},
	{"gaps in too wide in a toggle", "hyprland.look.gaps", A{"toggle": L{L{0.0, 0.0}, L{60.0, 10.0}}}, nil, "toggle: alternative 2: in must be from 0 to 50"},
	{"gaps neither", "hyprland.look.gaps", nil, nil, "one of them"},
	{"opacity set", "hyprland.look.opacity", A{"set": L{1.0, 0.9}}, []string{
		`/eval hl.config({ decoration = { active_opacity = 1, inactive_opacity = 0.9 } })`}, ""},
	{"opacity toggle", "hyprland.look.opacity", A{"toggle": L{L{1.0, 0.85}, L{1.0, 1.0}}}, []string{"j/getoption decoration:active_opacity", "j/getoption decoration:inactive_opacity",
		`/eval hl.config({ decoration = { active_opacity = 1, inactive_opacity = 1 } })`}, ""},
	{"opacity zero", "hyprland.look.opacity", A{"set": L{0.0, 1.0}}, nil, "from 0.1 to 1"},
	{"layout toggle", "hyprland.look.layout", A{"toggle": L{"dwindle", "scrolling"}}, []string{"j/activeworkspace",
		`/eval hl.workspace_rule({ workspace = "1", layout = "scrolling" })`}, ""},
	{"layout set", "hyprland.look.layout", A{"set": "master"}, []string{"j/activeworkspace",
		`/eval hl.workspace_rule({ workspace = "1", layout = "master" })`}, ""},
	{"layout unknown", "hyprland.look.layout", A{"set": "hy3"}, nil, "one of"},
	{"nightlight set", "hyprland.look.nightlight", A{"set": 4000.0}, []string{"sunset:temperature 4000"}, ""},
	{"nightlight off", "hyprland.look.nightlight", A{"set": 0.0}, []string{"sunset:identity"}, ""},
	{"nightlight toggle", "hyprland.look.nightlight", A{"toggle": L{6000.0, 4000.0}}, []string{"sunset:identity get", "sunset:temperature", "sunset:temperature 4000"}, ""},
	{"nightlight too warm", "hyprland.look.nightlight", A{"set": 999.0}, nil, "from 1000 to 20000"},
	{"nightlight too cold", "hyprland.look.nightlight", A{"set": 20001.0}, nil, "from 0 to 20000"},

	{"touchpad toggle", "hyprland.input.touchpad", A{"state": "toggle"}, []string{"j/devices",
		`/eval hl.device({ name = "06cb0001:00-06cb:ce78-touchpad", enabled = false })`}, ""},
	{"touchpad on", "hyprland.input.touchpad", A{"device": "06cb0001:00-06cb:ce78-touchpad", "state": "on"}, []string{"j/devices",
		`/eval hl.device({ name = "06cb0001:00-06cb:ce78-touchpad", enabled = true })`}, ""},
	{"a mouse is no touchpad", "hyprland.input.touchpad", A{"device": "06cb0001:00-06cb:ce78-mouse", "state": "off"}, []string{"j/devices"}, "no touchpad"},
	{"layout next", "hyprland.input.layout", A{"step": "next"}, []string{"j/devices", "/switchxkblayout all next"}, ""},
	{"layout prev of one", "hyprland.input.layout", A{"keyboard": "at-translated-set-2-keyboard", "step": "prev"}, []string{"j/devices", "/switchxkblayout at-translated-set-2-keyboard prev"}, ""},
	{"layout index", "hyprland.input.layout", A{"index": 1.0}, []string{"j/devices", "/switchxkblayout all 1"}, ""},
	{"layout index too high", "hyprland.input.layout", A{"index": 2.0}, []string{"j/devices"}, "has 2 layouts"},
	{"layout of no keyboard", "hyprland.input.layout", A{"keyboard": "all", "step": "next"}, []string{"j/devices"}, "no keyboard"},
	{"layout both", "hyprland.input.layout", A{"step": "next", "index": 0.0}, nil, "one of them"},

	{"reload", "hyprland.reload", nil, []string{"/reload"}, ""},
}

// Every action sends exactly its fixed requests, and nothing else.
func TestEachActionSendsExactlyItsRequest(t *testing.T) {
	covered := map[string]bool{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			_, err := do(c.do, c.args)
			if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Fatalf("error %v, want %q", err, c.err)
			}
			if got := f.got(); !reflect.DeepEqual(got, c.sent) && !(len(got) == 0 && len(c.sent) == 0) {
				t.Errorf("sent\n  %q\nwant\n  %q", got, c.sent)
			}
		})
		covered[c.do] = true
	}
	for _, s := range action.All() {
		if s.Kind == Kind && !covered[s.Do] {
			t.Errorf("%s has no case", s.Do)
		}
	}
}

// What a read returns, from what Hyprland said.
func TestReadsReturnWhatHyprlandSaid(t *testing.T) {
	newFake(t)
	v, err := do("hyprland.read.monitors", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := v.([]any)[1].(map[string]any)
	if m["name"] != "DP-1" || m["mode"] != "1920x1080@60.00" || !reflect.DeepEqual(m["modes"], L{"1920x1080@60.00", "1280x720@60.00"}) ||
		!reflect.DeepEqual(m["position"], L{int64(1920), int64(0)}) || m["enabled"] != true || m["mirror"] != "" {
		t.Errorf("%v", m)
	}
	v, _ = do("hyprland.read.window", nil)
	if w := v.(map[string]any); w["address"] != "0x5647c577c110" || w["title"] != "a title" || w["floating"] != false {
		t.Errorf("%v", w)
	}
	v, _ = do("hyprland.read.clients", nil)
	if cs := v.([]any); len(cs) != 2 || !reflect.DeepEqual(cs[1], map[string]any{"address": "0xabc", "class": "chromium", "title": "t", "workspace": int64(2),
		"floating": true, "pinned": true, "fullscreen": int64(1)}) || cs[0].(map[string]any)["fullscreen"] != int64(0) || cs[0].(map[string]any)["title"] != "a title" {
		t.Errorf("%v", v)
	}
	v, _ = do("hyprland.read.look", nil)
	if l := v.(map[string]any); !reflect.DeepEqual(l["gaps"], L{5.0, 10.0}) || !reflect.DeepEqual(l["opacity"], L{1.0, 0.85}) || l["nightlight"] != int64(6000) {
		t.Errorf("%v", l)
	}
	v, _ = do("hyprland.read.devices", nil)
	d := v.(map[string]any)
	if tp := d["touchpads"].([]any); len(tp) != 1 || tp[0].(map[string]any)["name"] != "06cb0001:00-06cb:ce78-touchpad" {
		t.Errorf("%v", d)
	}
	if kb := d["keyboards"].([]any)[1].(map[string]any); kb["main"] != true || !reflect.DeepEqual(kb["layouts"], L{"us", "cz"}) {
		t.Errorf("%v", kb)
	}
	v, _ = do("hyprland.read.binds", nil)
	if bs := v.([]any); len(bs) != 5 || bs[3].(map[string]any)["dispatcher"] != "" || bs[4].(map[string]any)["dispatcher"] != "" ||
		!reflect.DeepEqual(bs[0], map[string]any{"keys": "XF86AudioRaiseVolume", "description": "Volume up", "dispatcher": "exec_cmd", "submap": "", "repeat": true, "locked": true, "release": false, "mouse": false}) ||
		bs[1].(map[string]any)["keys"] != "SUPER + SHIFT + Q" || bs[1].(map[string]any)["dispatcher"] != "close" ||
		bs[2].(map[string]any)["keys"] != "SUPER + CTRL + ALT + mouse:272" || bs[2].(map[string]any)["submap"] != "resize" || bs[2].(map[string]any)["mouse"] != true {
		t.Errorf("%v", v)
	}
	v, _ = do("hyprland.read.workspaces", nil)
	if ws := v.([]any); ws[0].(map[string]any)["active"] != true || ws[1].(map[string]any)["layout"] != "scrolling" {
		t.Errorf("%v", ws)
	}
	f := newFake(t)
	f.replies["j/workspaces"] = `[{"id":1,"name":"1"},{"id":null,"name":"web"},{"id":null,"name":"mail"}]`
	f.replies["j/activeworkspace"] = `{"id":null,"name":"mail"}`
	v, _ = do("hyprland.read.workspaces", nil)
	if ws := v.([]any); ws[1].(map[string]any)["active"] != false || ws[2].(map[string]any)["active"] != true {
		t.Errorf("named workspaces: %v", ws)
	}
}

// Hyprland has no getter for a touchpad: a toggle moves from what spot did.
func TestTouchpadToggleRemembers(t *testing.T) {
	f := newFake(t)
	for _, want := range []string{"off", "on", "off"} {
		if v, err := do("hyprland.input.touchpad", A{"state": "toggle"}); err != nil || v != want {
			t.Fatalf("%v %v, want %s", v, err, want)
		}
	}
	if got := changes(f.got()); len(got) != 3 || !strings.HasSuffix(got[1], "enabled = true })") {
		t.Errorf("%q", got)
	}
	v, _ := do("hyprland.read.devices", nil)
	if tp := v.(map[string]any)["touchpads"].([]any)[0].(map[string]any); tp["enabled"] != false {
		t.Errorf("%v", tp)
	}
}

// A name a mod or a config gives that is not plain is refused before
// anything is sent; a plain one Hyprland did not say is refused before
// anything is changed.
func TestHostileValuesAreRefused(t *testing.T) {
	hostile := []string{
		"eDP-1 x", `eDP-1"`, "eDP-1'", "eDP-1;", "eDP-1\n", "eDP-1\x00", `"); os.execute("id") --`,
		`]] os.execute("id") --[[`, "-eDP-1", "--all", "eDP-1\\", "$(id)", "`id`", "eDP-1, disabled = true",
		"é", "", strings.Repeat("a", action.NameMax+1), "address:0x1 x", "0x1;",
	}
	params := map[string][]struct {
		do   string
		args A
	}{
		"window":   {{"hyprland.window.close", A{}}, {"hyprland.window.float", A{"state": "on"}}, {"hyprland.window.size", A{"width": 1.0, "height": 1.0}}, {"hyprland.window.opaque", A{"state": "toggle"}}},
		"monitor":  {{"hyprland.monitor.dpms", A{"state": "on"}}, {"hyprland.monitor.scale", A{"set": 1.0}}, {"hyprland.monitor.set", A{}}},
		"mode":     {{"hyprland.monitor.set", A{}}},
		"mirror":   {{"hyprland.monitor.set", A{}}},
		"device":   {{"hyprland.input.touchpad", A{"state": "on"}}},
		"keyboard": {{"hyprland.input.layout", A{"step": "next"}}},
	}
	for param, uses := range params {
		for _, u := range uses {
			for _, h := range hostile {
				f := newFake(t)
				args := A{param: h}
				for k, v := range u.args {
					args[k] = v
				}
				if _, err := do(u.do, args); err == nil {
					t.Errorf("%s %s=%q: done", u.do, param, h)
				}
				if got := f.got(); len(got) != 0 {
					t.Errorf("%s %s=%q: sent %q", u.do, param, h, got)
				}
			}
			// Plain, but not one Hyprland said: read, and nothing changed.
			for _, unknown := range []string{"DP-9", "0x1", "eDP-1@60.00", "evil:0x5647c577c110", "all"} {
				f := newFake(t)
				args := A{param: unknown}
				for k, v := range u.args {
					args[k] = v
				}
				if _, err := do(u.do, args); err == nil {
					t.Errorf("%s %s=%q: done", u.do, param, unknown)
				}
				if got := changes(f.got()); len(got) != 0 {
					t.Errorf("%s %s=%q: sent %q", u.do, param, unknown, got)
				}
			}
		}
	}
	// A value of the wrong type, or another parameter, is refused before
	// anything is sent.
	for _, c := range []struct {
		do   string
		args A
	}{
		{"hyprland.look.gaps", A{"set": "5 10"}},
		{"hyprland.look.gaps", A{"set": L{"5", "10"}}},
		{"hyprland.look.gaps", A{"set": L{5.5, 10.0}}},
		{"hyprland.look.opacity", A{"set": L{"0.5); os.execute('id'", 1.0}}},
		{"hyprland.look.layout", A{"set": "dwindle\" })"}},
		{"hyprland.monitor.scale", A{"set": "1.25"}},
		{"hyprland.monitor.set", A{"position": L{"auto", 0.0}}},
		{"hyprland.window.float", A{"state": "toggle; reload"}},
		{"hyprland.look.gaps", A{"set": L{1.0, 1.0}, "lua": "os.execute('id')"}},
		{"hyprland.reload", A{"config": "x"}},
	} {
		f := newFake(t)
		if _, err := do(c.do, c.args); err == nil {
			t.Errorf("%s %v: done", c.do, c.args)
		}
		if got := f.got(); len(got) != 0 {
			t.Errorf("%s %v: sent %q", c.do, c.args, got)
		}
	}
}

// A name Hyprland itself says is used only when it is plain: a monitor or
// a window address that would end a Lua string is never put in one.
func TestHostileNamesFromHyprlandAreNotUsed(t *testing.T) {
	f := newFake(t)
	f.replies["j/monitors all"] = strings.ReplaceAll(monitorsJSON, `"eDP-1"`, `"eDP-1\", disabled = true, x = \""`)
	f.replies["j/activewindow"] = strings.ReplaceAll(activeJSON, `"0x5647c577c110"`, `"0x1\")os.execute(\"id"`)
	for _, c := range []struct {
		do   string
		args A
	}{
		{"hyprland.monitor.scale", A{"set": 1.0}},
		{"hyprland.monitor.dpms", A{"state": "off"}},
		{"hyprland.window.close", nil},
		{"hyprland.window.pin", A{"state": "on"}},
		{"hyprland.window.opaque", A{"state": "toggle"}},
	} {
		if _, err := do(c.do, c.args); err == nil {
			t.Errorf("%s: done", c.do)
		}
	}
	if got := changes(f.got()); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// The last guard: only requests spot makes, of plain bytes, reach a socket.
func TestOnlySpotsRequestsAreSent(t *testing.T) {
	f := newFake(t)
	for _, msg := range []string{
		"/eval os.execute('id')", "/dispatch hl.dsp.exec_cmd(\"id\")", "/keyword exec id", "[[BATCH]]j/monitors; dispatch x",
		"j/monitors all; /eval x", "/reload\n/eval x", "/eval hl.config({}) \\", "j/version", "/eval hl.config({ x = `id` })",
	} {
		if _, err := request(context.Background(), msg); err == nil {
			t.Errorf("sent %q", msg)
		}
	}
	for _, msg := range []string{"temperature 4000; identity", "gamma 50", "reset temperature"} {
		if _, err := sunset(context.Background(), msg); err == nil {
			t.Errorf("sent %q to hyprsunset", msg)
		}
	}
	if got := f.got(); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// No Hyprland action takes text: every value is a number, a choice, or a
// name found in what Hyprland said.
func TestNoHyprlandActionTakesText(t *testing.T) {
	grants := []string{"read", "window", "monitor", "look", "input"}
	n := 0
	for _, s := range action.All() {
		if s.Kind != Kind {
			continue
		}
		n++
		if !slices.Contains(grants, s.Grant) || s.Target != "" || s.Dangerous != "" {
			t.Errorf("%s: grant %q target %q", s.Do, s.Grant, s.Target)
		}
		if s.Read != (s.Grant == "read") {
			t.Errorf("%s: Read %v", s.Do, s.Read)
		}
		for _, p := range s.Params {
			if p.Type == action.Text {
				t.Errorf("%s: %s is text", s.Do, p.Name)
			}
		}
	}
	if n != len(specs()) || n < 19 {
		t.Errorf("%d hyprland actions registered", n)
	}
}

// Outside a Hyprland session, or with a signature that would leave the
// directory, nothing is sent anywhere.
func TestSocketDirIsChecked(t *testing.T) {
	for _, c := range []struct{ rt, sig string }{
		{"", "abc"}, {"run/user/1000", "abc"}, {"/run/user/1000", ""}, {"/run/user/1000", "../x"}, {"/run/user/1000", "a/b"}, {"/run/user/1000", "a b"},
	} {
		t.Setenv("XDG_RUNTIME_DIR", c.rt)
		t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", c.sig)
		if d, err := socketDir(); err == nil {
			t.Errorf("%q %q: %s", c.rt, c.sig, d)
		}
	}
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "11cbc6c577b84ffb1edf4df3fc5b6128c3ae6947_1796476455_1726156416")
	if d, err := socketDir(); err != nil || d != "/run/user/1000/hypr/11cbc6c577b84ffb1edf4df3fc5b6128c3ae6947_1796476455_1726156416" {
		t.Errorf("%s %v", d, err)
	}
}

// A socket that is not one is not talked to.
func TestNotASocket(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, requestSocket), nil, 0o600)
	old := socketDir
	socketDir = func() (string, error) { return dir, nil }
	defer func() { socketDir = old }()
	if _, err := request(context.Background(), "j/devices"); err == nil || !strings.Contains(err.Error(), "not a socket") {
		t.Error(err)
	}
	if _, err := do("hyprland.look.nightlight", A{"set": 4000.0}); err == nil || !strings.Contains(err.Error(), "hyprsunset is not running") {
		t.Error(err)
	}
}

// SPOT_HYPRLAND_LIVE=1: the reads, against the running Hyprland. Reads only.
func TestLiveReads(t *testing.T) {
	if os.Getenv("SPOT_HYPRLAND_LIVE") != "1" {
		t.Skip("SPOT_HYPRLAND_LIVE=1 to read the running Hyprland")
	}
	for _, s := range action.All() {
		if s.Kind == Kind && s.Read {
			v, err := do(s.Do, nil)
			if err != nil {
				t.Errorf("%s: %v", s.Do, err)
			}
			t.Logf("%s: %v", s.Do, v)
		}
	}
}

// A monitor left of the origin, and one that mirrors another (Hyprland gives
// mirrorOf as an id), keep their place and their mirror (#36 review).
func TestANegativePositionAndAMirrorById(t *testing.T) {
	f := newFake(t)
	f.replies["j/monitors all"] = strings.Replace(strings.Replace(monitorsJSON, `"x":1920`, `"x":-1920`, 1), `"mirrorOf":"none","availableModes":["1920x1080`, `"mirrorOf":"0","availableModes":["1920x1080`, 1)
	if _, err := do("hyprland.monitor.scale", A{"monitor": "DP-1", "set": 1.5}); err != nil {
		t.Fatal(err)
	}
	want := `/eval hl.monitor({ output = "DP-1", mode = "1920x1080@60.00", position = "-1920x0", scale = 1.5, transform = 0, mirror = "eDP-1" })`
	if got := changes(f.got()); len(got) != 1 || got[0] != want {
		t.Errorf("sent %q", got)
	}
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "position": L{-1920.0, -5.0}}); err != nil {
		t.Fatal(err)
	}
	if got := changes(f.got()); len(got) == 0 || !strings.Contains(got[len(got)-1], `position = "-1920x-5"`) {
		t.Errorf("sent %q", got)
	}
}

// A monitor that is off is set up and turned on: Hyprland keeps it off until
// a rule says disabled = false.
func TestAMonitorThatIsOffIsTurnedOn(t *testing.T) {
	f := newFake(t)
	f.replies["j/monitors all"] = strings.Replace(monitorsJSON, `"disabled":false,"mirrorOf":"none","availableModes":["1920x1080`, `"disabled":true,"mirrorOf":"none","availableModes":["1920x1080`, 1)
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "position": L{2560.0, 0.0}}); err != nil {
		t.Fatal(err)
	}
	want := `/eval hl.monitor({ output = "DP-1", mode = "preferred", position = "2560x0", scale = 1, transform = 0, disabled = false })`
	if got := changes(f.got()); len(got) != 1 || got[0] != want {
		t.Errorf("sent %q", got)
	}
	// A Hyprland that keeps it off is an error saying so.
	f.mu.Lock()
	f.replies["j/monitors all"] = strings.Replace(monitorsJSON, `"disabled":false,"mirrorOf":"none","availableModes":["1920x1080`, `"disabled":true,"mirrorOf":"none","availableModes":["1920x1080`, 1)
	f.keep = true
	f.mu.Unlock()
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "scale": 1.0}); err == nil || !strings.Contains(err.Error(), "it is off") {
		t.Errorf("%v", err)
	}
	// monitor.scale still refuses a monitor that is off: it never turns one on.
	f.mu.Lock()
	f.replies["j/monitors all"] = strings.Replace(monitorsJSON, `"disabled":false,"mirrorOf":"none","availableModes":["1920x1080`, `"disabled":true,"mirrorOf":"none","availableModes":["1920x1080`, 1)
	f.keep = false
	f.mu.Unlock()
	before := len(changes(f.got()))
	if _, err := do("hyprland.monitor.scale", A{"monitor": "DP-1", "set": 1.5}); err == nil || !strings.Contains(err.Error(), "is off") {
		t.Errorf("%v", err)
	}
	if got := changes(f.got()); len(got) != before {
		t.Errorf("sent %q", got[before:])
	}
}

// mirror = "none" stops mirroring: Hyprland keeps a mirror a rule does not
// clear, so the rule says mirror = "", and it is read back.
func TestMirrorNoneStopsMirroring(t *testing.T) {
	f := newFake(t)
	f.replies["j/monitors all"] = strings.Replace(monitorsJSON, `"mirrorOf":"none","availableModes":["1920x1080`, `"mirrorOf":"0","availableModes":["1920x1080`, 1)
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "mirror": "none", "position": L{2560.0, 0.0}}); err != nil {
		t.Fatal(err)
	}
	want := `/eval hl.monitor({ output = "DP-1", mode = "1920x1080@60.00", position = "2560x0", scale = 1, transform = 0, mirror = "" })`
	if got := changes(f.got()); len(got) != 1 || got[0] != want {
		t.Errorf("sent %q", got)
	}
	v, _ := do("hyprland.read.monitors", nil)
	if m := v.([]any)[1].(map[string]any); m["mirror"] != "" {
		t.Errorf("still mirrors: %v", m)
	}
	// Not mirroring already: nothing is sent.
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "mirror": "none"}); err != nil {
		t.Error(err)
	}
	if got := changes(f.got()); len(got) != 1 {
		t.Errorf("sent %q", got[1:])
	}
	// A Hyprland that answers ok and keeps the mirror is an error saying so.
	f.replies["j/monitors all"] = strings.Replace(monitorsJSON, `"mirrorOf":"none","availableModes":["1920x1080`, `"mirrorOf":"0","availableModes":["1920x1080`, 1)
	f.keep = true
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "mirror": "none"}); err == nil || !strings.Contains(err.Error(), "no mirror (it mirrors eDP-1)") {
		t.Errorf("%v", err)
	}
}

// hyprsunset answers and does not close: its reply is taken as it comes, not
// after the action's whole budget as a Hyprland that does not answer.
func TestHyprsunsetIsNotWaitedOnPastItsReply(t *testing.T) {
	newFake(t)
	start := time.Now()
	if _, err := action.Do(context.Background(), action.Request{Do: "hyprland.look.nightlight", Args: map[string]any{"set": 4000.0}}, action.Asker{Config: true}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("took %v", took)
	}
}

// The nightlight is left out of the look when hyprsunset is not running, and
// is 0 when it is at identity.
func TestLookNightlight(t *testing.T) {
	f := newFake(t)
	f.mu.Lock()
	f.replies["sunset:identity get"] = "true"
	f.mu.Unlock()
	v, err := action.Do(context.Background(), action.Request{Do: "hyprland.read.look"}, action.Asker{Config: true})
	if err != nil || v.(map[string]any)["nightlight"] != int64(0) {
		t.Fatalf("identity: %v %v", v, err)
	}
	dir, _ := socketDir()
	os.Remove(filepath.Join(dir, sunsetSocket))
	v, err = action.Do(context.Background(), action.Request{Do: "hyprland.read.look"}, action.Asker{Config: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.(map[string]any)["nightlight"]; ok {
		t.Errorf("not running: %v", v)
	}
}

// A socket a killed hyprsunset left behind is a hyprsunset that is not running.
func TestHyprsunsetLeftItsSocket(t *testing.T) {
	newFake(t)
	dir, _ := socketDir()
	path := filepath.Join(dir, sunsetSocket)
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	v, err := action.Do(context.Background(), action.Request{Do: "hyprland.read.look"}, action.Asker{Config: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.(map[string]any)["nightlight"]; ok {
		t.Errorf("%v", v)
	}
	_, err = action.Do(context.Background(), action.Request{Do: "hyprland.look.nightlight", Args: map[string]any{"set": 4000.0}}, action.Asker{Config: true})
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("%v", err)
	}
}

// Hyprland reports mirrorOf "none" for a monitor that mirrors nothing: a
// monitor called that (a headless output) is not taken to be mirrored, and a
// change that asks nothing of the mirror sends none.
func TestAMonitorCalledNoneIsNotAMirror(t *testing.T) {
	f := newFake(t)
	f.replies["j/monitors all"] = strings.Replace(monitorsJSON, `"name":"eDP-1"`, `"name":"none"`, 1)
	v, err := do("hyprland.read.monitors", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range v.([]any) {
		if m := m.(map[string]any); m["mirror"] != "" {
			t.Errorf("mirrors: %v", m)
		}
	}
	if _, err := do("hyprland.monitor.set", A{"monitor": "DP-1", "position": L{2560.0, 0.0}}); err != nil {
		t.Fatal(err)
	}
	if got := changes(f.got()); len(got) != 1 || strings.Contains(got[0], "mirror") {
		t.Errorf("sent %q", got)
	}
}
