package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// notify.mode: mako's modes, as `makoctl mode` keeps them: read them, or
// turn one on, off, or the other way (do-not-disturb). With another
// notification daemon there are no modes: an error says which one runs. The
// mode is a plain name, one word of makoctl's.
//
// The trap, said at approval: a mode can hide every notification, spot's own
// among them.
func init() {
	mode := func(name, about string) action.Param {
		return action.Param{Name: name, Type: action.Name, Optional: true, About: about}
	}
	action.Register(action.Spec{
		Do: "notify.mode", Kind: "notify", Grant: "mode", Params: []action.Param{
			mode("add", "a mode to turn on"),
			mode("remove", "a mode to turn off"),
			mode("toggle", "a mode to turn on if it is off, off if it is on"),
		},
		Static: atMostOne("add", "remove", "toggle"),
		About:  "mako's modes (do-not-disturb): with nothing given read them, or turn one on, off or the other way; the modes in effect after",
	}, func(ctx context.Context, c action.Checked) (any, error) {
		return modeDo(ctx, c.Values)
	})
}

// atMostOne refuses values that give more than one of names.
func atMostOne(names ...string) func(map[string]any) error {
	return func(v map[string]any) error {
		n := 0
		for _, name := range names {
			if _, ok := v[name]; ok {
				n++
			}
		}
		if n > 1 {
			return fmt.Errorf("give %s, at most one of them", strings.Join(names[:len(names)-1], ", ")+" or "+names[len(names)-1])
		}
		return nil
	}
}

const modeTimeout = 3 * time.Second

// modeLock makes a toggle one read and one change.
var modeLock sync.Mutex

func modeDo(ctx context.Context, v map[string]any) (any, error) {
	modeLock.Lock()
	defer modeLock.Unlock()
	ctx, cancel := context.WithTimeout(ctx, modeTimeout)
	defer cancel()
	if err := mako(ctx); err != nil {
		return nil, err
	}
	now, err := modes(ctx)
	if err != nil {
		return nil, err
	}
	var flag, name string
	switch {
	case v["add"] != nil:
		flag, name = "-a", v["add"].(string)
	case v["remove"] != nil:
		flag, name = "-r", v["remove"].(string)
	case v["toggle"] != nil:
		name = v["toggle"].(string)
		flag = "-a"
		if slices.Contains(now, name) {
			flag = "-r"
		}
	}
	if flag != "" {
		var errOut bounded
		errOut.max = 4 << 10
		c := command(ctx, makoctl, "mode", flag, name)
		c.Stderr = &errOut
		if err := c.Run(); err != nil {
			return nil, fmt.Errorf("makoctl mode %s %s: %w%s", flag, name, err, said(errOut.b))
		}
		if now, err = modes(ctx); err != nil {
			return nil, err
		}
	}
	out := []any{}
	for _, m := range now {
		out = append(out, m)
	}
	return out, nil
}

// modes are the modes mako has on, one a line of `makoctl mode`.
func modes(ctx context.Context) ([]string, error) {
	out, errOut := bounded{max: 64 << 10}, bounded{max: 4 << 10}
	c := command(ctx, makoctl, "mode")
	c.Stdout, c.Stderr = &out, &errOut
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("makoctl mode: %w%s", notInstalled(err, makoctl, "mako"), said(errOut.b))
	}
	if out.over {
		return nil, errors.New("makoctl mode: said too much")
	}
	var all []string
	for _, l := range strings.Split(string(out.b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			all = append(all, l)
		}
	}
	return all, nil
}

// mako refuses another notification daemon, or none: modes are mako's. The
// one that runs is asked its name, as notify-send's server is.
func mako(ctx context.Context) error {
	out, errOut := bounded{max: 64 << 10}, bounded{max: 4 << 10}
	c := command(ctx, busctl, "--user", "-j", "call", "org.freedesktop.Notifications", "/org/freedesktop/Notifications",
		"org.freedesktop.Notifications", "GetServerInformation")
	c.Stdout, c.Stderr = &out, &errOut
	if err := c.Run(); err != nil {
		if missing(err) {
			return notInstalled(err, busctl, "systemd")
		}
		return fmt.Errorf("no notification daemon answers: notify.mode is mako's modes, and needs mako running%s", said(errOut.b))
	}
	var info struct {
		Data []string `json:"data"`
	}
	if json.Unmarshal(out.b, &info) != nil || len(info.Data) == 0 || info.Data[0] == "" {
		return errors.New("the notification daemon did not say its name")
	}
	if name := info.Data[0]; name != "mako" {
		return fmt.Errorf("the notification daemon is %s, not mako: notify.mode is mako's modes", strings.TrimPrefix(said([]byte(name)), ": "))
	}
	return nil
}
