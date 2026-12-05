package system

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// brightness: the devices of /sys/class/backlight (a screen) and
// /sys/class/leds (a keyboard's light, and others), and the brightness of one
// that [permissions.brightness] names. What is there, and how bright, is read
// from sysfs; it is set through logind (`SetBrightness` of the session, over
// D-Bus with busctl), which lets the user of the session do it without root.
// spot writes nothing to sysfs.
//
// An entry names a device by its name, or by the function at the end of an
// LED's name: "kbd_backlight" is a device called kbd_backlight, or one whose
// name ends in ":kbd_backlight" (tpacpi::kbd_backlight, as LEDs are named
// device:colour:function). It must name exactly one device. "read" is no
// device: it grants brightness.read.
func init() {
	action.Register(action.Spec{
		Do: "brightness.read", Kind: "brightness", Grant: "read", Read: true,
		About: "every backlight and LED: name, subsystem (backlight or leds), brightness, max",
	}, func(_ context.Context, _ action.Checked) (any, error) {
		ds, err := lights()
		if err != nil {
			return nil, err
		}
		out := []any{}
		for _, d := range ds {
			out = append(out, map[string]any{"name": d.Name, "subsystem": d.Subsystem, "brightness": d.Brightness, "max": d.Max})
		}
		return out, nil
	})
	action.Register(action.Spec{
		Do: "brightness.set", Kind: "brightness", Target: "device",
		OneOf: [][]string{{"set", "percent", "step"}}, Static: brightnessStatic, Params: []action.Param{
			{Name: "device", Type: action.Name, About: "the device as listed in [permissions.brightness]: its name, or the function at the end of an LED's name (kbd_backlight)"},
			{Name: "set", Type: action.Int, Min: 0, Max: math.MaxInt32, Optional: true, About: "the brightness, at most the device's max"},
			{Name: "percent", Type: action.Number, Min: 0, Max: 100, Optional: true, About: "the brightness as a percentage of its max"},
			{Name: "step", Type: action.Choice, Choices: []string{"up", "down", "cycle"}, Optional: true, About: "one step up or down; cycle is up, and off after the max"},
			{Name: "steps", Type: action.Int, Min: 1, Max: 100, Optional: true, About: "with step: how many steps from off to the max; 10 if not given"},
		},
		About: "set the brightness of a backlight or LED through logind; the device, its brightness, max and percent after",
	}, func(ctx context.Context, c action.Checked) (any, error) {
		return setBrightness(ctx, c.Values)
	})
}

// sysClass is where devices are read: tests have another.
var sysClass = "/sys/class"

// subsystems are the classes of sysfs whose devices logind sets.
var subsystems = []string{"backlight", "leds"}

const brightnessTimeout = 3 * time.Second

// brightnessLock makes a step one read and one change.
var brightnessLock sync.Mutex

type light struct {
	Name, Subsystem string
	Brightness, Max int64
}

// lights are the devices there are, by subsystem and name. One whose name is
// not plain, or whose numbers cannot be read, is left out.
func lights() ([]light, error) {
	var out []light
	for _, sub := range subsystems {
		entries, err := os.ReadDir(filepath.Join(sysClass, sub))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !action.PlainName(e.Name()) {
				continue
			}
			dir := filepath.Join(sysClass, sub, e.Name())
			b, err1 := readNumber(filepath.Join(dir, "brightness"))
			m, err2 := readNumber(filepath.Join(dir, "max_brightness"))
			if err1 != nil || err2 != nil {
				continue
			}
			out = append(out, light{Name: e.Name(), Subsystem: sub, Brightness: b, Max: m})
		}
	}
	return out, nil
}

func readNumber(path string) (int64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
}

// lightOf is whether an entry names a device: its name, or the function at
// the end of an LED's.
func lightOf(entry, device string) bool {
	return device == entry || strings.HasSuffix(device, ":"+entry)
}

// brightnessStatic is what is known before anything is read: "read" is no
// device, and steps go with step.
func brightnessStatic(v map[string]any) error {
	if v["device"] == "read" {
		return errors.New(`"read" grants brightness.read, and names no device`)
	}
	if _, ok := v["steps"]; ok && v["step"] == nil {
		return errors.New("steps goes with step")
	}
	return nil
}

func setBrightness(ctx context.Context, v map[string]any) (any, error) {
	brightnessLock.Lock()
	defer brightnessLock.Unlock()
	entry := v["device"].(string)
	all, err := lights()
	if err != nil {
		return nil, err
	}
	var found []light
	for _, l := range all {
		if lightOf(entry, l.Name) {
			found = append(found, l)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("there is no backlight or LED %s", entry)
	case 1:
	default:
		var names []string
		for _, l := range found {
			names = append(names, l.Name)
		}
		return nil, fmt.Errorf("%s is %d devices (%s): an entry must name one", entry, len(found), strings.Join(names, ", "))
	}
	d := found[0]
	if d.Max <= 0 {
		return nil, fmt.Errorf("%s has no brightness to set", d.Name)
	}
	next := d.Brightness
	switch {
	case v["set"] != nil:
		if next = v["set"].(int64); next > d.Max {
			return nil, fmt.Errorf("%s: %d is above its max, %d", d.Name, next, d.Max)
		}
	case v["percent"] != nil:
		next = int64(math.Round(v["percent"].(float64) * float64(d.Max) / 100))
	default:
		steps := int64(10)
		if s, ok := v["steps"].(int64); ok {
			steps = s
		}
		size := max(d.Max/steps, 1)
		switch v["step"] {
		case "up":
			next = min(d.Brightness+size, d.Max)
		case "down":
			next = max(d.Brightness-size, 0)
		case "cycle":
			next = min(d.Brightness+size, d.Max)
			if d.Brightness >= d.Max {
				next = 0
			}
		}
	}
	next = min(max(next, 0), d.Max)
	ctx, cancel := context.WithTimeout(ctx, brightnessTimeout)
	defer cancel()
	var errOut bounded
	errOut.max = 4 << 10
	c := command(ctx, busctl, "--system", "call", "org.freedesktop.login1", "/org/freedesktop/login1/session/auto",
		"org.freedesktop.login1.Session", "SetBrightness", "ssu", d.Subsystem, d.Name, strconv.FormatInt(next, 10))
	c.Stderr = &errOut
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("logind did not set the brightness of %s (busctl: %v)%s", d.Name, notInstalled(err, busctl, "systemd"), said(errOut.b))
	}
	return map[string]any{"device": d.Name, "brightness": next, "max": d.Max, "percent": int64(math.Round(float64(next) * 100 / float64(d.Max)))}, nil
}
