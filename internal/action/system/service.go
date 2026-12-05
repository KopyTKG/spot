package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modperm"
)

// service: start, stop, restart and the state of a user unit, each named in
// [permissions.service]. Through /usr/bin/systemctl --user, the unit one word
// after "--": spot has no D-Bus client of its own.
//
// The trap: a unit runs what its file says. Starting, stopping or restarting
// one is refused when a mod could have changed what runs: when its file, a
// drop-in of it or a program one of its Exec lines names lies in a folder the
// mod may write, or when the mod may write where systemd looks for user units
// and their drop-ins at all (a new drop-in there changes the unit at the next
// reload). Reading the state is not.
func init() {
	unit := action.Param{Name: "unit", Type: action.Name, About: "the unit, as listed in [permissions.service]"}
	for _, verb := range []string{"start", "stop", "restart"} {
		action.Register(action.Spec{
			Do: "service." + verb, Kind: "service", Target: "unit", Params: []action.Param{unit},
			About: verb + " a user unit; refused when the mod could change what it runs",
		}, func(ctx context.Context, c action.Checked) (any, error) {
			return nil, serviceDo(ctx, c.Asker, verb, c.Values["unit"].(string))
		})
	}
	action.Register(action.Spec{
		Do: "service.state", Kind: "service", Target: "unit", Params: []action.Param{unit}, Read: true,
		About: `the unit's active state: "active", "inactive", "failed", "activating", "deactivating" or "reloading"`,
	}, func(ctx context.Context, c action.Checked) (any, error) {
		p, err := show(ctx, c.Values["unit"].(string))
		if err != nil {
			return nil, err
		}
		return p["ActiveState"], nil
	})
}

// serviceTimeout is how long a start or stop is waited on.
const serviceTimeout = 30 * time.Second

// execProps are the properties that name what a unit runs.
var execProps = []string{"ExecCondition", "ExecStartPre", "ExecStart", "ExecStartPost", "ExecReload", "ExecStop", "ExecStopPost"}

// execPath is a program in systemctl's rendering of an Exec line:
// "{ path=/usr/bin/x ; argv[]=… }".
var execPath = regexp.MustCompile(`(?:^|[{ ])path=([^ ;]+)`)

func show(ctx context.Context, unit string) (map[string]string, error) {
	props := append([]string{"LoadState", "ActiveState", "FragmentPath", "DropInPaths"}, execProps...)
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	var out, errOut bounded
	out.max, errOut.max = 1<<20, 4<<10
	c := command(ctx, systemctl, "--user", "show", "--property="+strings.Join(props, ","), "--", unit)
	c.Stdout, c.Stderr = &out, &errOut
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("systemctl --user show %s: %w%s", unit, notInstalled(err, systemctl, "systemd"), said(errOut.b))
	}
	p := map[string]string{}
	for _, line := range strings.Split(string(out.b), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			p[k] = v
		}
	}
	if p["LoadState"] != "loaded" {
		return nil, fmt.Errorf("user unit %s is %s", unit, or(p["LoadState"], "not known"))
	}
	return p, nil
}

func serviceDo(ctx context.Context, a action.Asker, verb, unit string) error {
	p, err := show(ctx, unit)
	if err != nil {
		return err
	}
	if err := unitNotWritable(a, p); err != nil {
		return fmt.Errorf("%s %s: %w", verb, unit, err)
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	var errOut bounded
	errOut.max = 4 << 10
	c := command(ctx, systemctl, "--user", "--no-ask-password", verb, "--", unit)
	c.Stderr = &errOut
	if err := c.Run(); err != nil {
		return fmt.Errorf("systemctl --user %s %s: %w%s", verb, unit, err, said(errOut.b))
	}
	return nil
}

// unitDirs are where systemd looks for user units, their drop-ins and their
// environment: a mod that may write any of them, or a folder above one, can
// change what a unit runs.
func unitDirs() []string {
	v := modperm.Vars(os.Getenv)
	var dirs []string
	for _, d := range []string{"$XDG_CONFIG_HOME/systemd", "$XDG_CONFIG_HOME/environment.d", "$HOME/.config/systemd",
		"$XDG_DATA_HOME/systemd", "$HOME/.local/share/systemd", "$XDG_RUNTIME_DIR/systemd"} {
		if p, err := modperm.Expand(d, v); err == nil {
			dirs = append(dirs, p)
		}
	}
	return dirs
}

// unitNotWritable refuses a unit whose file, drop-ins or programs the asker
// could change.
func unitNotWritable(a action.Asker, p map[string]string) error {
	folders, err := writable(a)
	if err != nil || len(folders) == 0 {
		return err
	}
	for _, dir := range unitDirs() {
		for _, w := range folders {
			if within(dir, w) || within(w, dir) {
				return fmt.Errorf("mod %s may write %s, where systemd reads user units", a.Mod, w)
			}
		}
	}
	files := map[string]string{}
	if f := p["FragmentPath"]; f != "" {
		files[f] = "its file"
	}
	for _, f := range strings.Fields(p["DropInPaths"]) {
		files[f] = "its drop-in"
	}
	for _, prop := range execProps {
		for _, m := range execPath.FindAllStringSubmatch(p[prop], -1) {
			files[m[1]] = "the program of its " + prop
		}
	}
	for f, what := range files {
		if !filepath.IsAbs(f) {
			return fmt.Errorf("%s %q is not a full path", what, f)
		}
		if err := notWritable(a, folders, what, f); err != nil {
			return err
		}
	}
	return nil
}

// said is what a program wrote to stderr, on one line, for an error.
func said(b []byte) string {
	s := strings.Join(strings.Fields(strings.ToValidUTF8(string(b), "?")), " ")
	if s == "" {
		return ""
	}
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "..."
	}
	return ": " + s
}

func or(s, other string) string {
	if s == "" {
		return other
	}
	return s
}
