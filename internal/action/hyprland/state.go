package hyprland

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// What Hyprland 0.57 says, as far as spot reads it.

type monitor struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Width       int64    `json:"width"`
	Height      int64    `json:"height"`
	RefreshRate float64  `json:"refreshRate"`
	X           int64    `json:"x"`
	Y           int64    `json:"y"`
	Scale       float64  `json:"scale"`
	Transform   int64    `json:"transform"`
	Focused     bool     `json:"focused"`
	DPMS        bool     `json:"dpmsStatus"`
	VRR         bool     `json:"vrr"`
	Disabled    bool     `json:"disabled"`
	MirrorOf    string   `json:"mirrorOf"`
	Modes       []string `json:"availableModes"`
}

// mode is the monitor's mode as hl.monitor takes it: 2560x1600@60.00.
func (m monitor) mode() string {
	return fmt.Sprintf("%dx%d@%.2f", m.Width, m.Height, m.RefreshRate)
}

// modes are the modes it can take, as hl.monitor takes them.
func (m monitor) modes() []string {
	out := make([]string, 0, len(m.Modes))
	for _, s := range m.Modes {
		out = append(out, strings.TrimSuffix(s, "Hz"))
	}
	return out
}

// logical is its size in layout pixels: what a window on it is measured in.
func (m monitor) logical() (w, h int64) {
	s := m.Scale
	if s <= 0 {
		s = 1
	}
	w, h = int64(math.Round(float64(m.Width)/s)), int64(math.Round(float64(m.Height)/s))
	if m.Transform%2 == 1 {
		w, h = h, w
	}
	return w, h
}

type window struct {
	Address   string  `json:"address"`
	Class     string  `json:"class"`
	Title     string  `json:"title"`
	Floating  bool    `json:"floating"`
	Pinned    bool    `json:"pinned"`
	Monitor   int64   `json:"monitor"`
	At        []int64 `json:"at"`
	Size      []int64 `json:"size"`
	Workspace struct {
		ID int64 `json:"id"`
	} `json:"workspace"`
	Fullscreen fullscreen `json:"fullscreen"`
}

// fullscreen is a window's fullscreen mode: 0 none, 1 maximized, 2
// fullscreen, 3 both, as Hyprland 0.57 says it; an older Hyprland's true is 2.
type fullscreen int64

func (f *fullscreen) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch v := v.(type) {
	case bool:
		*f = 0
		if v {
			*f = 2
		}
	case float64:
		*f = fullscreen(v)
	}
	return nil
}

type workspace struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Monitor string `json:"monitor"`
	Layout  string `json:"tiledLayout"`
}

type devices struct {
	Mice []struct {
		Name string `json:"name"`
	} `json:"mice"`
	Keyboards []struct {
		Name   string `json:"name"`
		Layout string `json:"layout"`
		Index  int64  `json:"active_layout_index"`
		Keymap string `json:"active_keymap"`
		Main   bool   `json:"main"`
	} `json:"keyboards"`
}

// read sends a read request and decodes its JSON reply.
func read(ctx context.Context, what string, into any) error {
	reply, err := request(ctx, "j/"+what)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(reply), into); err != nil {
		return fmt.Errorf("hyprland: %s: %s", what, shown(strings.TrimSpace(reply)))
	}
	return nil
}

func monitors(ctx context.Context) ([]monitor, error) {
	var ms []monitor
	return ms, read(ctx, "monitors all", &ms)
}

// activeWindow is the focused window; its Address is "" when there is none.
func activeWindow(ctx context.Context) (window, error) {
	var w window
	return w, read(ctx, "activewindow", &w)
}

func clients(ctx context.Context) ([]window, error) {
	var ws []window
	return ws, read(ctx, "clients", &ws)
}

// option reads a config option: its first number, as getoption says it
// ("css": "5 5 5 5" for gaps, "float" or "int" for others).
func option(ctx context.Context, name string) (float64, error) {
	var o struct {
		Int   *float64 `json:"int"`
		Float *float64 `json:"float"`
		CSS   *string  `json:"css"`
	}
	if err := read(ctx, "getoption "+name, &o); err != nil {
		return 0, err
	}
	switch {
	case o.Int != nil:
		return *o.Int, nil
	case o.Float != nil:
		return *o.Float, nil
	case o.CSS != nil:
		if f := strings.Fields(*o.CSS); len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				return v, nil
			}
		}
	}
	return 0, fmt.Errorf("hyprland: %s has no number", name)
}

// pick is the monitor named, or the focused one when name is "". A name is
// only one Hyprland just said.
func pick(ms []monitor, name string) (monitor, error) {
	for _, m := range ms {
		if name == "" && m.Focused || name != "" && m.Name == name {
			return m, checkName(m.Name)
		}
	}
	if name == "" {
		return monitor{}, errors.New("hyprland: no focused monitor")
	}
	return monitor{}, fmt.Errorf("hyprland: no monitor %q", name)
}

var (
	addressRe  = regexp.MustCompile(`^0x[0-9a-f]{1,16}$`)
	hexAddress = regexp.MustCompile(`^0x[0-9a-f]+$`)
)

// target is the window an action is for: the one at address, as j/clients
// says it now, or the active window when address is "".
func target(ctx context.Context, address string) (window, error) {
	if address == "" {
		w, err := activeWindow(ctx)
		if err != nil {
			return window{}, err
		}
		if w.Address == "" {
			return window{}, errors.New("hyprland: no active window")
		}
		if !addressRe.MatchString(w.Address) {
			return window{}, errors.New("hyprland: the active window has an address spot cannot use")
		}
		return w, nil
	}
	if !addressRe.MatchString(address) {
		if hexAddress.MatchString(address) {
			return window{}, fmt.Errorf("hyprland: a window's address is at most 16 hex digits after 0x; %s is too long", address)
		}
		return window{}, errors.New("hyprland: a window's address is 0x and hex")
	}
	ws, err := clients(ctx)
	if err != nil {
		return window{}, err
	}
	for _, w := range ws {
		if w.Address == address {
			return w, nil
		}
	}
	return window{}, fmt.Errorf("hyprland: no window %s", address)
}

// checkName is the last check of a name before it is put between the quotes
// of a Lua string: plain characters only, so it cannot end the string.
func checkName(s string) error {
	if err := action.NameError(s); err != nil {
		return fmt.Errorf("hyprland: %q: %w", shown(s), err)
	}
	return nil
}

// str is a Lua string of a name checked by checkName.
func str(s string) string {
	if !action.PlainName(s) {
		panic("hyprland: unchecked name " + strconv.Quote(s))
	}
	return `"` + s + `"`
}

// num is a number as spot writes it: never an exponent, never NaN.
func num(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		panic("hyprland: not a number")
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func integer(i int64) string { return strconv.FormatInt(i, 10) }
