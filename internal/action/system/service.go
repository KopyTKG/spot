package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modperm"
)

// service: start, stop and restart a user service, and the state of any user
// unit, each named in [permissions.service]. Through /usr/bin/systemctl
// --user, the unit one word after "--": spot has no D-Bus client of its own.
//
// The trap: a unit runs what its files say, and starts and stops others.
// Only a .service is started, stopped or restarted (a timer, socket, path or
// target is all about starting others), and only when no mod could change
// what that does: spot follows the units it pulls in, or stops along with it,
// and refuses when, for any of them, a mod may write
//   - its file, a drop-in, an environment file or its working folder;
//   - a program of one of its Exec lines, or a file one of their words names;
//   - or any folder systemd reads user units, drop-ins and their environment
//     from, or a folder above one (a new drop-in changes a unit at the next
//     reload).
//
// Reading the state is never refused.
func init() {
	unit := action.Param{Name: "unit", Type: action.Name, About: "the unit, as listed in [permissions.service]"}
	for _, verb := range []string{"start", "stop", "restart"} {
		action.Register(action.Spec{
			Do: "service." + verb, Kind: "service", Target: "unit", Params: []action.Param{unit},
			About: verb + " a user .service; refused when a mod could change what it, or a unit it pulls in or stops, runs",
		}, func(ctx context.Context, c action.Checked) (any, error) {
			return nil, serviceDo(ctx, c.Asker, verb, c.Values["unit"].(string))
		})
	}
	action.Register(action.Spec{
		Do: "service.state", Kind: "service", Target: "unit", Params: []action.Param{unit}, Read: true,
		About: `the unit's active state: "active", "inactive", "failed", "activating", "deactivating" or "reloading"`,
	}, func(ctx context.Context, c action.Checked) (any, error) {
		u := c.Values["unit"].(string)
		p, err := show(ctx, u)
		if err != nil {
			return nil, err
		}
		if p[0]["LoadState"] != "loaded" {
			return nil, fmt.Errorf("user unit %s is %s", u, or(p[0]["LoadState"], "not known"))
		}
		return p[0]["ActiveState"], nil
	})
}

// serviceTimeout is how long a start or stop is waited on.
const serviceTimeout = 30 * time.Second

// maxUnits is how many units one start, stop or restart may touch, its own
// and those it pulls in or stops along: past it, it is refused.
const maxUnits = 64

// execProps are the properties that name what a unit runs.
var execProps = []string{"ExecCondition", "ExecStartPre", "ExecStart", "ExecStartPost", "ExecReload", "ExecStopPre", "ExecStop", "ExecStopPost"}

// Units a unit starts when it starts, and that start when it ends; units
// that stop when it stops. Only what is not running already is started; only
// what runs is stopped.
var (
	startsProps = []string{"Requires", "Requisite", "Wants", "BindsTo", "Upholds", "Triggers", "PropagatesReloadTo"}
	thenProps   = []string{"OnFailure", "OnSuccess"}
	stopsProps  = []string{"RequiredBy", "BoundBy", "ConsistsOf", "PropagatesStopTo", "UpheldBy"}
)

// execPath and execArgv are a program and its words in systemctl's
// rendering of an Exec line: "{ path=/usr/bin/x ; argv[]=/usr/bin/x -a ; … }".
var (
	execPath = regexp.MustCompile(`(?:^|[{ ])path=([^ ;]+)`)
	execArgv = regexp.MustCompile(`argv\[\]=([^;]*)`)
)

// show is what systemctl says of each unit, in turn.
func show(ctx context.Context, units ...string) ([]map[string]string, error) {
	props := []string{"Id", "LoadState", "ActiveState", "FragmentPath", "DropInPaths", "EnvironmentFiles", "WorkingDirectory"}
	props = append(append(append(append(props, execProps...), startsProps...), thenProps...), stopsProps...)
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	var out, errOut bounded
	out.max, errOut.max = 4<<20, 4<<10
	c := command(ctx, systemctl, append([]string{"--user", "show", "--property=" + strings.Join(props, ","), "--"}, units...)...)
	c.Stdout, c.Stderr = &out, &errOut
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("systemctl --user show: %w%s", notInstalled(err, systemctl, "systemd"), said(errOut.b))
	}
	if out.over {
		return nil, errors.New("systemctl --user show: said too much")
	}
	var blocks []map[string]string
	for _, block := range strings.Split(strings.TrimRight(string(out.b), "\n"), "\n\n") {
		p := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				if p[k] != "" {
					v = p[k] + "\n" + v // EnvironmentFiles=, once for each
				}
				p[k] = v
			}
		}
		blocks = append(blocks, p)
	}
	if len(blocks) != len(units) {
		return nil, fmt.Errorf("systemctl --user show: %d units said, %d asked", len(blocks), len(units))
	}
	return blocks, nil
}

// unitList are the units a property names: words, quoted when escaped.
func unitList(v string) []string {
	var out []string
	for _, w := range strings.Fields(v) {
		if strings.HasPrefix(w, `"`) {
			u, err := strconv.Unquote(w)
			if err != nil {
				continue
			}
			w = u
		}
		if w != "" && !strings.HasPrefix(w, "-") {
			out = append(out, w)
		}
	}
	return out
}

// touched are the units verb on unit starts or stops: unit first, then those
// it pulls in or stops along, each once, until none is new.
func touched(ctx context.Context, verb, unit string) ([]map[string]string, error) {
	start, stop := verb != "stop", verb != "start"
	seen := map[string]bool{unit: true}
	var all []map[string]string
	for next := []string{unit}; len(next) > 0; {
		blocks, err := show(ctx, next...)
		if err != nil {
			return nil, err
		}
		next = nil
		for i, p := range blocks {
			own := len(all) == 0 && i == 0
			if own && p["LoadState"] != "loaded" {
				return nil, fmt.Errorf("user unit %s is %s", unit, or(p["LoadState"], "not known"))
			}
			if p["LoadState"] != "loaded" {
				continue // no file: nothing of it runs
			}
			all = append(all, p)
			active := p["ActiveState"] == "active" || p["ActiveState"] == "reloading"
			var props []string
			if start && (own || !active) {
				props = append(props, startsProps...)
			}
			if stop && (own || active) {
				props = append(props, stopsProps...)
			}
			props = append(props, thenProps...)
			for _, prop := range props {
				for _, u := range unitList(p[prop]) {
					if !seen[u] {
						seen[u] = true
						next = append(next, u)
					}
				}
			}
		}
		if len(seen) > maxUnits {
			return nil, fmt.Errorf("%s %s touches more than %d units: what they run cannot all be checked", verb, unit, maxUnits)
		}
	}
	return all, nil
}

func serviceDo(ctx context.Context, a action.Asker, verb, unit string) error {
	if !strings.HasSuffix(unit, ".service") {
		return fmt.Errorf("%s %s: only a .service is started, stopped or restarted", verb, unit)
	}
	folders, err := writable(a)
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb, unit, err)
	}
	units, err := touched(ctx, verb, unit)
	if err != nil {
		return err
	}
	if err := unitDirsNotReached(ctx, folders); err != nil {
		return fmt.Errorf("%s %s: %w", verb, unit, err)
	}
	for _, p := range units {
		if err := unitNotWritable(folders, p); err != nil {
			return fmt.Errorf("%s %s: %s: %w", verb, unit, p["Id"], err)
		}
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
// environment: as systemd-analyze says, and the usual ones besides.
func unitDirs(ctx context.Context) []string {
	v := modperm.Vars(os.Getenv)
	var dirs []string
	for _, d := range []string{"$XDG_CONFIG_HOME/systemd", "$XDG_CONFIG_HOME/environment.d", "$HOME/.config/systemd",
		"$XDG_DATA_HOME/systemd", "$HOME/.local/share/systemd", "$XDG_DATA_HOME/flatpak/exports/share/systemd",
		"$XDG_RUNTIME_DIR/systemd"} {
		if p, err := modperm.Expand(d, v); err == nil {
			dirs = append(dirs, p)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	out := bounded{max: 64 << 10}
	c := command(ctx, systemdAnalyze, "--user", "unit-paths")
	c.Stdout = &out
	if c.Run() == nil {
		for _, l := range strings.Split(string(out.b), "\n") {
			if l = strings.TrimSpace(l); filepath.IsAbs(l) {
				dirs = append(dirs, filepath.Clean(l))
			}
		}
	}
	return dirs
}

// unitDirsNotReached refuses while a mod may write in or above a folder
// systemd reads user units from.
func unitDirsNotReached(ctx context.Context, folders []string) error {
	if len(folders) == 0 {
		return nil
	}
	for _, dir := range unitDirs(ctx) {
		if err := notReached(folders, "the folder of user units", dir); err != nil {
			return err
		}
	}
	return nil
}

// unitNotWritable refuses a unit whose files, or what it runs, a mod could
// change.
func unitNotWritable(folders []string, p map[string]string) error {
	if len(folders) == 0 {
		return nil
	}
	home := modperm.Vars(os.Getenv)["HOME"]
	dir := home // a user unit's working folder, unless it says
	if w := strings.TrimLeft(p["WorkingDirectory"], "-!+"); w == "~" {
		dir = home
	} else if filepath.IsAbs(w) {
		dir = w
	}
	files := [][2]string{{"its working folder", dir}}
	if f := p["FragmentPath"]; f != "" {
		files = append(files, [2]string{"its file", f})
	}
	for _, f := range strings.Fields(p["DropInPaths"]) {
		files = append(files, [2]string{"its drop-in", f})
	}
	for _, l := range strings.Split(p["EnvironmentFiles"], "\n") {
		if f, _, _ := strings.Cut(l, " (ignore_errors="); f != "" {
			files = append(files, [2]string{"its environment file", strings.TrimPrefix(f, "-")})
		}
	}
	for _, prop := range execProps {
		for _, m := range execPath.FindAllStringSubmatch(p[prop], -1) {
			files = append(files, [2]string{"the program of its " + prop, m[1]})
		}
		for _, m := range execArgv.FindAllStringSubmatch(p[prop], -1) {
			for _, w := range strings.Fields(m[1]) {
				abs, rel := pathsIn(w)
				if !strings.Contains(w, "/") && !strings.Contains(w, "=") {
					rel = append(rel, w) // a file in its working folder
				}
				for _, f := range abs {
					files = append(files, [2]string{"a file its " + prop + " names", f})
				}
				for _, f := range rel {
					files = append(files, [2]string{"a file its " + prop + " names", filepath.Join(dir, f)})
				}
			}
		}
	}
	for _, f := range files {
		if !filepath.IsAbs(f[1]) {
			return fmt.Errorf("%s %q is not a full path", f[0], f[1])
		}
		if err := notWritable(folders, f[0], f[1]); err != nil {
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
