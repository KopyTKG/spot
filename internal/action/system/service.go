package system

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modperm"
)

// service: start, stop and restart a user service, and the state of any user
// unit, each named in [permissions.service]. Through /usr/bin/systemctl
// --user, the unit one word after "--"; what a unit runs is read exactly, word
// by word, with /usr/bin/busctl.
//
// The trap: a unit runs what its files say, and starts and stops others.
// Only a .service is started, stopped or restarted (a timer, socket, path or
// target is all about starting others), never one of spot's own, and only when
// no mod could change what that does: spot follows the units it starts, stops
// along (a conflict, a unit no longer needed), or that start when it ends, and
// refuses when, for any of them, a mod may write
//   - its file, a drop-in, an environment file or its working folder;
//   - a program of one of its Exec lines, or a file one of their words names;
//   - a folder of the PATH its programs find others on (the user manager's,
//     its environment files' and its own), or of LD_PRELOAD and
//     LD_LIBRARY_PATH;
//   - or any folder systemd reads user units, drop-ins and their environment
//     from, or a folder above one (a new drop-in changes a unit at the next
//     reload).
//
// Best effort, as all of Writable is. Reading the state is never refused.
func init() {
	unit := action.Param{Name: "unit", Type: action.Name, About: "the unit, as listed in [permissions.service]"}
	for _, verb := range []string{"start", "stop", "restart"} {
		action.Register(action.Spec{
			Do: "service." + verb, Kind: "service", Target: "unit", Params: []action.Param{unit},
			Static: func(v map[string]any) error { return serviceUnit(v["unit"].(string)) },
			About:  verb + " a user .service; refused when a mod could change what it, or a unit it pulls in or stops, runs",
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

// Units a unit starts when it starts, and that it stops (conflicts); units
// that start when it ends; units that stop when it stops. Only what is not
// running already is started; only what runs is stopped.
var (
	startsProps   = []string{"Requires", "Requisite", "Wants", "BindsTo", "Upholds", "Triggers", "PropagatesReloadTo"}
	conflictProps = []string{"Conflicts", "ConflictedBy"}
	thenProps     = []string{"OnFailure", "OnSuccess"}
	stopsProps    = []string{"RequiredBy", "BoundBy", "ConsistsOf", "PropagatesStopTo", "UpheldBy"}
	// The units that keep a StopWhenUnneeded unit needed while one of them
	// runs: those that Require, Requisite, Want, BindsTo or Upholds it.
	neededByProps = []string{"RequiredBy", "RequisiteOf", "WantedBy", "BoundBy", "UpheldBy"}
)

// execProps are the Exec lines of a unit, by its type: the D-Bus interface
// that has them, and their names.
var execProps = map[string][]string{
	"service": {"Service", "ExecCondition", "ExecStartPre", "ExecStart", "ExecStartPost", "ExecReload", "ExecStop", "ExecStopPost"},
	"socket":  {"Socket", "ExecStartPre", "ExecStartPost", "ExecStopPre", "ExecStopPost"},
	"mount":   {"Mount", "ExecMount", "ExecUnmount", "ExecRemount"},
	"swap":    {"Swap", "ExecActivate", "ExecDeactivate"},
}

// show is what systemctl says of each unit, in turn.
func show(ctx context.Context, units ...string) ([]map[string]string, error) {
	props := []string{"Id", "LoadState", "ActiveState", "StopWhenUnneeded", "FragmentPath", "DropInPaths",
		"EnvironmentFiles", "Environment", "ExecSearchPath", "WorkingDirectory"}
	for _, l := range [][]string{startsProps, conflictProps, thenProps, stopsProps, neededByProps} {
		props = append(props, l...)
	}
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

// words are what a property lists: words, quoted when escaped.
func words(v string) []string {
	var out []string
	for _, w := range strings.Fields(v) {
		if strings.HasPrefix(w, `"`) {
			u, err := strconv.Unquote(w)
			if err != nil {
				continue
			}
			w = u
		}
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// spotsUnit is whether a unit is spot's own: spot.service, spot-….
func spotsUnit(u string) bool {
	if i := strings.LastIndexByte(u, '.'); i > 0 {
		u = u[:i]
	}
	return spots(u)
}

// How a unit is touched: started, stopped, or stopped if it is no longer
// needed (StopWhenUnneeded) once what needed it stops.
type touch int

const (
	starting touch = iota
	stopping
	unneeded
)

// touched are the units verb on unit starts or stops: unit first, then those
// it pulls in or stops along, each once, until none is new.
func touched(ctx context.Context, verb, unit string) ([]map[string]string, error) {
	type item struct {
		name string
		how  touch
	}
	var next []item
	if verb != "stop" {
		next = append(next, item{unit, starting})
	}
	if verb != "start" {
		next = append(next, item{unit, stopping})
	}
	seen := map[item]bool{}
	names := map[string]bool{unit: true}
	for _, i := range next {
		seen[i] = true
	}
	added := map[string]bool{}
	var all []map[string]string
	// stopped: what this stops; waiting: units that stop when no longer
	// needed, until it is known whether something still running needs them.
	stopped := map[string]bool{}
	waiting := map[string]map[string]string{}
	for len(next) > 0 || len(waiting) > 0 {
		if len(next) == 0 {
			now, err := unneededNow(ctx, waiting, stopped)
			if err != nil {
				return nil, err
			}
			if len(now) == 0 {
				break // what waits is still needed: it stays
			}
			for _, u := range now {
				i := item{u, stopping}
				seen[i] = true
				next = append(next, i)
			}
			continue
		}
		var asked []string
		for _, i := range next {
			if !slices.Contains(asked, i.name) {
				asked = append(asked, i.name)
			}
		}
		blocks, err := show(ctx, asked...)
		if err != nil {
			return nil, err
		}
		of := map[string]map[string]string{}
		for n, name := range asked {
			of[name] = blocks[n]
		}
		this := next
		next = nil
		add := func(props []string, p map[string]string, how touch) {
			for _, prop := range props {
				for _, u := range words(p[prop]) {
					if i := (item{u, how}); !seen[i] && !strings.HasPrefix(u, "-") {
						seen[i], names[u] = true, true
						next = append(next, i)
					}
				}
			}
		}
		for _, i := range this {
			p := of[i.name]
			own := i.name == unit
			if own && p["LoadState"] != "loaded" {
				return nil, fmt.Errorf("user unit %s is %s", unit, or(p["LoadState"], "not known"))
			}
			if p["LoadState"] != "loaded" {
				continue // no file: nothing of it runs
			}
			active := p["ActiveState"] == "active" || p["ActiveState"] == "reloading"
			how := i.how
			if how == unneeded {
				// Any state but stopped: one reloading or starting is stopped
				// once that ends, if nothing needs it then.
				st := p["ActiveState"]
				if p["StopWhenUnneeded"] == "yes" && st != "inactive" && st != "failed" && !stopped[i.name] {
					waiting[i.name] = p
				}
				continue
			}
			if how == stopping {
				// Whatever its state: one starting now is stopped too, and
				// needs nothing after. By the name asked and by its Id, which
				// other units' lists use (an alias is asked by another name).
				for _, n := range []string{i.name, p["Id"]} {
					if n != "" {
						stopped[n] = true
						delete(waiting, n)
					}
				}
			}
			if !own && (how == starting && active || how == stopping && !active) {
				continue // nothing changes for it
			}
			if spotsUnit(i.name) || spotsUnit(p["Id"]) {
				return nil, fmt.Errorf("%s %s would touch %s, which is spot's own", verb, unit, i.name)
			}
			if !added[i.name] {
				added[i.name] = true
				all = append(all, p)
			}
			if how == starting {
				add(startsProps, p, starting)
				add(conflictProps, p, stopping)
			} else {
				add(stopsProps, p, stopping)
				add(startsProps, p, unneeded)
			}
			add(thenProps, p, starting)
		}
		if len(names) > maxUnits {
			return nil, fmt.Errorf("%s %s touches more than %d units: what they run cannot all be checked", verb, unit, maxUnits)
		}
	}
	return all, nil
}

// unneededNow are the units of waiting that nothing needs any more once what
// is in stopped has stopped: those no running unit (other than one stopping)
// Requires, Wants, BindsTo or Upholds. They are taken out of waiting. A unit
// needed by one that is not loaded, or not running, is not needed by it.
func unneededNow(ctx context.Context, waiting map[string]map[string]string, stopped map[string]bool) ([]string, error) {
	var ask []string
	needers := map[string][]string{}
	for name, p := range waiting {
		for _, prop := range neededByProps {
			for _, u := range words(p[prop]) {
				if !stopped[u] && !strings.HasPrefix(u, "-") {
					needers[name] = append(needers[name], u)
					if !slices.Contains(ask, u) {
						ask = append(ask, u)
					}
				}
			}
		}
	}
	running := map[string]bool{}
	if len(ask) > 0 {
		blocks, err := show(ctx, ask...)
		if err != nil {
			return nil, err
		}
		for n, u := range ask {
			// Running now: not one still starting, whose start may fail
			// and let go of what it needed after this check.
			if st := blocks[n]["ActiveState"]; blocks[n]["LoadState"] == "loaded" && (st == "active" || st == "reloading") {
				running[u] = true
			}
		}
	}
	var out []string
	for name := range waiting {
		if !slices.ContainsFunc(needers[name], func(u string) bool { return running[u] }) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	for _, name := range out {
		delete(waiting, name)
	}
	return out, nil
}

// serviceUnit is what is known of a unit by its name alone: a .service, not
// one of spot's. Checked as a config opens and as a mod asks; again as done.
func serviceUnit(unit string) error {
	if !strings.HasSuffix(unit, ".service") {
		return fmt.Errorf("%s: only a .service is started, stopped or restarted", unit)
	}
	if spotsUnit(unit) {
		return fmt.Errorf("%s: it is spot's own", unit)
	}
	return nil
}

// serviceMu makes service actions one at a time: what one checks (which unit
// still needs another) must not be changed by another until it is done. Two
// stops at once, of the only two units needing a third, would each see the
// other still running.
var serviceMu sync.Mutex

func serviceDo(ctx context.Context, a action.Asker, verb, unit string) error {
	if err := serviceUnit(unit); err != nil {
		return fmt.Errorf("%s %w", verb, err)
	}
	serviceMu.Lock()
	defer serviceMu.Unlock()
	folders, err := writable(a)
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb, unit, err)
	}
	units, err := touched(ctx, verb, unit)
	if err != nil {
		return err
	}
	if len(folders) > 0 {
		if err := unitDirsNotReached(ctx, folders); err != nil {
			return fmt.Errorf("%s %s: %w", verb, unit, err)
		}
		if verb != "stop" {
			if err := managerPathsNotWritable(ctx, folders); err != nil {
				return fmt.Errorf("%s %s: %w", verb, unit, err)
			}
		}
		for _, p := range units {
			if err := unitNotWritable(ctx, folders, p); err != nil {
				return fmt.Errorf("%s %s: %s: %w", verb, unit, p["Id"], err)
			}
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
	var dirs []string
	for _, v := range both() {
		for _, d := range []string{"$XDG_CONFIG_HOME/systemd", "$XDG_CONFIG_HOME/environment.d", "$HOME/.config/systemd",
			"$XDG_DATA_HOME/systemd", "$HOME/.local/share/systemd", "$XDG_DATA_HOME/flatpak/exports/share/systemd",
			"$XDG_RUNTIME_DIR/systemd"} {
			if p, err := modperm.Expand(d, v); err == nil {
				dirs = append(dirs, p)
			}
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
	for _, dir := range unitDirs(ctx) {
		if err := notReached(folders, "the folder of user units", dir); err != nil {
			return err
		}
	}
	return nil
}

// searchVars are the variables whose folders a unit's programs find others,
// and libraries, in.
var searchVars = []string{"PATH", "LD_LIBRARY_PATH", "LD_PRELOAD"}

// searchNotWritable refuses a variable of env (NAME=value lines or words)
// that lists a folder a mod may write, or one relative to where it runs.
func searchNotWritable(folders []string, where string, env []string) error {
	for _, kv := range env {
		name, v, ok := strings.Cut(kv, "=")
		if !ok || !slices.Contains(searchVars, name) {
			continue
		}
		v = strings.Trim(v, `"'`)
		for _, d := range strings.FieldsFunc(v, func(r rune) bool { return r == ':' || r == ' ' }) {
			if !filepath.IsAbs(d) {
				return fmt.Errorf("%s of %s lists %q, which is not a full path", name, where, d)
			}
			if err := notWritable(folders, name+" of "+where+": the folder", d); err != nil {
				return err
			}
		}
		if strings.HasPrefix(v, ":") || strings.HasSuffix(v, ":") || strings.Contains(v, "::") {
			return fmt.Errorf("%s of %s lists the folder it runs in", name, where)
		}
	}
	return nil
}

// managerPathsNotWritable refuses while the user manager's environment
// lists a folder a mod may write: every unit's programs find others there.
func managerPathsNotWritable(ctx context.Context, folders []string) error {
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	out := bounded{max: 1 << 20}
	c := command(ctx, systemctl, "--user", "show-environment")
	c.Stdout = &out
	if err := c.Run(); err != nil || out.over {
		return fmt.Errorf("the user manager's environment cannot be read (%v): what its units find cannot be checked", err)
	}
	return searchNotWritable(folders, "the user manager", strings.Split(string(out.b), "\n"))
}

// execs are the programs and words of a unit's Exec lines, exactly as systemd
// holds them, from its D-Bus properties.
func execs(ctx context.Context, unit string) ([][]string, error) {
	kind := unit[strings.LastIndexByte(unit, '.')+1:]
	props, ok := execProps[kind]
	if !ok {
		return nil, nil // a target, timer, path, slice, scope or device runs nothing itself
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	out := bounded{max: 4 << 20}
	c := command(ctx, busctl, append([]string{"--user", "-j", "get-property", "org.freedesktop.systemd1",
		"/org/freedesktop/systemd1/unit/" + busLabel(unit), "org.freedesktop.systemd1." + props[0]}, props[1:]...)...)
	c.Stdout = &out
	if err := c.Run(); err != nil || out.over {
		return nil, fmt.Errorf("what %s runs cannot be read (busctl: %v)", unit, notInstalled(err, busctl, "systemd"))
	}
	var all [][]string
	d := json.NewDecoder(bytes.NewReader(out.b))
	for n := 1; n < len(props); n++ {
		var v struct {
			Data [][]json.RawMessage `json:"data"`
		}
		if err := d.Decode(&v); err != nil {
			return nil, fmt.Errorf("what %s runs cannot be read: %w", unit, err)
		}
		for _, line := range v.Data {
			var path string
			var argv []string
			if len(line) < 2 || json.Unmarshal(line[0], &path) != nil || json.Unmarshal(line[1], &argv) != nil {
				return nil, fmt.Errorf("what %s runs cannot be read", unit)
			}
			all = append(all, append([]string{path}, argv...))
		}
	}
	return all, nil
}

// systemdSearch holds every folder systemd may find a program a unit names
// without a folder (`kill`) in, when the unit sets no ExecSearchPath: its
// built-in list (`systemd-path search-binaries-default`; on Arch
// /usr/local/bin:/usr/bin), and the sbin and /bin folders other builds add.
// Never anyone's PATH. A variable for tests.
var systemdSearch = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// systemdFinds is where systemd may find prog, as a unit names it: prog
// itself when it is a full path. Else, as systemd looks only when it runs it,
// every folder it may look in (the unit's ExecSearchPath, or systemdSearch)
// and every file of that name in them: all are checked, so neither which list
// systemd was built with nor a file put in an earlier folder later changes
// what runs. An error when none is a file systemd could run.
func systemdFinds(prog, searchPath string) (files, dirs []string, err error) {
	if filepath.IsAbs(prog) {
		return []string{prog}, nil, nil
	}
	if prog == "" || strings.ContainsRune(prog, '/') {
		return nil, nil, fmt.Errorf("the program it runs %q is neither a full path nor a name", prog)
	}
	all := systemdSearch
	if searchPath != "" {
		// systemctl says it with spaces between the folders; a colon is taken too.
		all = strings.FieldsFunc(searchPath, func(r rune) bool { return r == ':' || r == ' ' || r == '\t' })
	}
	runnable := false
	for _, d := range all {
		if !filepath.IsAbs(d) {
			continue // skipped by systemd; refused on its own, as the ExecSearchPath it is in
		}
		dirs = append(dirs, d)
		f := filepath.Join(d, prog)
		if _, err := os.Lstat(f); err != nil {
			continue
		}
		files = append(files, f)
		if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() && unix.Access(f, unix.X_OK) == nil {
			runnable = true
		}
	}
	if !runnable {
		return nil, nil, fmt.Errorf("the program it runs %q is not found where systemd looks (%s)", prog, strings.Join(all, ":"))
	}
	return files, dirs, nil
}

// busLabel is a unit's name as a D-Bus object path holds it: letters and
// digits, the rest as _ and two hex digits.
func busLabel(s string) string {
	if s == "" {
		return "_"
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "_%02x", c)
		}
	}
	return b.String()
}

// unitNotWritable refuses a unit whose files, or what it runs, a mod could
// change.
func unitNotWritable(ctx context.Context, folders []string, p map[string]string) error {
	home := modperm.Vars(Getenv)["HOME"]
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
	var envFiles []string
	for _, l := range strings.Split(p["EnvironmentFiles"], "\n") {
		if f, _, _ := strings.Cut(l, " (ignore_errors="); f != "" {
			f = strings.TrimPrefix(f, "-")
			files = append(files, [2]string{"its environment file", f})
			envFiles = append(envFiles, f)
		}
	}
	lines, err := execs(ctx, p["Id"])
	if err != nil {
		return err
	}
	for _, line := range lines {
		progs, dirs, err := systemdFinds(line[0], p["ExecSearchPath"])
		if err != nil {
			return err
		}
		for _, f := range progs {
			files = append(files, [2]string{"the program it runs", f})
		}
		for _, d := range dirs {
			if err := notReached(folders, "a folder systemd looks for the program it runs in", d); err != nil {
				return err
			}
		}
		for _, w := range line[1:] {
			abs, rel := pathsIn(w)
			if !strings.Contains(w, "/") && !strings.Contains(w, "=") {
				rel = append(rel, w) // a file in its working folder
			}
			for _, f := range abs {
				files = append(files, [2]string{"a file a word of what it runs names", f})
			}
			for _, f := range rel {
				files = append(files, [2]string{"a file a word of what it runs names", filepath.Join(dir, f)})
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
	// Where its programs find others.
	if err := searchNotWritable(folders, "its Environment", words(p["Environment"])); err != nil {
		return err
	}
	if s := p["ExecSearchPath"]; s != "" {
		if err := searchNotWritable(folders, "its ExecSearchPath", []string{"PATH=" + s}); err != nil {
			return err
		}
	}
	for _, f := range envFiles {
		if err := searchNotWritable(folders, f, envFile(f)); err != nil {
			return err
		}
	}
	return nil
}

// envFile are the NAME=value lines of an environment file, when it can be
// read; one that cannot is not used by systemd either, or is checked above.
func envFile(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		l := strings.TrimSpace(s.Text())
		l = strings.TrimPrefix(l, "export ")
		if l != "" && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, ";") {
			out = append(out, l)
		}
	}
	return out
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
