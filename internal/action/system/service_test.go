package system

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// unit is what systemctl show and busctl say of a unit: its file in /usr/lib,
// running /usr/bin/<name> -v, unless the properties given say otherwise. An
// Exec property is its words, split at tabs when there is one, else at spaces.
func unit(t *testing.T, dir, name string, props ...string) {
	t.Helper()
	p := map[string]string{
		"Id": name, "LoadState": "loaded", "ActiveState": "inactive",
		"FragmentPath": "/usr/lib/systemd/user/" + name, "WorkingDirectory": "!/",
		"ExecStart": "/usr/bin/" + name + " -v",
	}
	for _, kv := range props {
		k, v, _ := strings.Cut(kv, "=")
		p[k] = v
	}
	var b strings.Builder
	for k, v := range p {
		switch {
		case strings.HasPrefix(k, "Exec") && k != "ExecSearchPath":
			if v == "" {
				continue
			}
			sep := " "
			if strings.Contains(v, "\t") {
				sep = "\t"
			}
			argv := strings.Split(v, sep)
			data, _ := json.Marshal(map[string]any{"type": "a(sasbttttuii)", "data": [][]any{{argv[0], argv, false, 0, 0, 0, 0, 0, 0, 0}}})
			if err := os.WriteFile(filepath.Join(dir, "bus-"+busLabel(name)+"-"+k), append(data, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
		case k == "EnvironmentFiles":
			// systemctl says each environment file on a line of its own.
			for _, f := range strings.Split(v, ",") {
				fmt.Fprintf(&b, "EnvironmentFiles=%s (ignore_errors=yes)\n", f)
			}
		default:
			fmt.Fprintf(&b, "%s=%s\n", k, v)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "show-"+name), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func services(units ...string) action.Asker {
	listed := map[string]string{}
	for _, u := range units {
		listed[u] = "why"
	}
	return mod(map[string]map[string]string{"service": listed})
}

func TestServiceStartsOnlyAListedServiceWithItsNameOneWord(t *testing.T) {
	h := home(t)
	dir, log := fakes(t)
	mayWrite(t, filepath.Join(h, "mine"))
	unit(t, dir, "hypridle.service", "Requires=basic.target", `Wants=gone.service "app-x\\x2dy@autostart.service"`)
	unit(t, dir, "basic.target", "ActiveState=active", "Wants=sockets.target", "ExecStart=")
	m := services("hypridle.service", "hypridle.timer", "spot.service", "spot-mods.service")
	if _, err := do(m, "service.restart", map[string]any{"unit": "hypridle.service"}); err != nil {
		t.Fatal(err)
	}
	got := ran(dir, log(), systemctl)
	if len(got) != 4 || !strings.HasSuffix(got[0], "\t--\thypridle.service") ||
		!strings.HasSuffix(got[1], "\t--\tbasic.target\tgone.service\tapp-x\\x2dy@autostart.service") ||
		got[2] != line(dir, systemctl, "--user", "show-environment") ||
		got[3] != line(dir, systemctl, "--user", "--no-ask-password", "restart", "--", "hypridle.service") {
		t.Errorf("ran %q", got)
	}
	// What it runs is read exactly, from D-Bus.
	if got := ran(dir, log(), busctl); !slices.Contains(got, line(dir, busctl, "--user", "-j", "get-property", "org.freedesktop.systemd1",
		"/org/freedesktop/systemd1/unit/hypridle_2eservice", "org.freedesktop.systemd1.Service",
		"ExecCondition", "ExecStartPre", "ExecStart", "ExecStartPost", "ExecReload", "ExecStop", "ExecStopPost")) {
		t.Errorf("busctl ran %q", got)
	}
	if v, err := do(m, "service.state", map[string]any{"unit": "hypridle.service"}); err != nil || v != "inactive" {
		t.Errorf("state %v %v", v, err)
	}
	// A timer, a socket or a target is all about starting others: only its
	// state is read.
	unit(t, dir, "hypridle.timer")
	if _, err := do(m, "service.start", map[string]any{"unit": "hypridle.timer"}); err == nil {
		t.Error("a timer started")
	}
	if _, err := do(m, "service.state", map[string]any{"unit": "hypridle.timer"}); err != nil {
		t.Error(err)
	}
	// spot's own are not a mod's to start or stop, asked or pulled in.
	unit(t, dir, "spot.service")
	unit(t, dir, "spot-mods.service")
	for _, u := range []string{"spot.service", "spot-mods.service"} {
		if _, err := do(m, "service.stop", map[string]any{"unit": u}); err == nil || !strings.Contains(err.Error(), "spot's own") {
			t.Errorf("%s: %v", u, err)
		}
	}
	unit(t, dir, "hypridle.service", "Wants=spot-mods.service")
	if _, err := do(m, "service.start", map[string]any{"unit": "hypridle.service"}); err == nil || !strings.Contains(err.Error(), "spot's own") {
		t.Errorf("pulls in spot's: %v", err)
	}
}

func TestHostileServiceRequestsRunNothing(t *testing.T) {
	home(t)
	dir, log := fakes(t)
	unit(t, dir, "hypridle.service")
	m := services("hypridle.service", "--user", "a b")
	for _, args := range []map[string]any{
		{"unit": "sshd.service"}, {"unit": "--user"}, {"unit": "a b"}, {"unit": "hypridle.service;reboot"},
		{"unit": "hypridle.service\n"}, {"unit": []any{"hypridle.service"}}, {"unit": "hypridle.service", "mode": "x"}, {},
	} {
		if _, err := do(m, "service.start", args); err == nil {
			t.Errorf("%q: started", args)
		}
	}
	if _, err := do(m, "service.kill", map[string]any{"unit": "hypridle.service"}); err == nil {
		t.Error("service.kill")
	}
	Writable = nil
	for _, from := range []action.Asker{m, {Config: true}} {
		if _, err := do(from, "service.start", map[string]any{"unit": "hypridle.service"}); err == nil {
			t.Errorf("%v: started, what mods may write unknown", from)
		}
	}
	if l := log(); l != nil {
		t.Errorf("ran %q", l)
	}
	// A config's is checked against what mods may write, when that is known.
	mayWrite(t)
	if _, err := do(action.Asker{Config: true}, "service.start", map[string]any{"unit": "hypridle.service"}); err != nil {
		t.Error(err)
	}
}

// A unit runs what its files say: one whose files, or what it runs, or a unit
// it starts or stops along, a mod could change, is not started or stopped,
// whichever mod may write it. Its state may still be read.
func TestAUnitAModCouldChangeIsRefused(t *testing.T) {
	h := home(t)
	dir, log := fakes(t)
	mine := filepath.Join(h, "mine")
	other := filepath.Join(h, "other")
	os.MkdirAll(mine, 0o755)
	os.WriteFile(filepath.Join(dir, "unit-paths"), []byte("/etc/systemd/user\n"+other+"/units\n"), 0o644)
	envFile := filepath.Join(t.TempDir(), "x.env")
	os.WriteFile(envFile, []byte("# the session's\nexport PATH=/usr/bin:"+mine+"\n"), 0o644)
	// evil.service is run, or stopped, along with x.service, and runs what is
	// mine.
	evilStarts := []string{"ExecStart=" + mine + "/start"}
	evilStops := []string{"ActiveState=active", "ExecStop=" + mine + "/stop"}
	for name, c := range map[string]struct {
		verb  string
		props []string
		evil  []string
		write string
	}{
		"its file":                 {"start", []string{"FragmentPath=" + mine + "/x.service"}, nil, mine},
		"its drop-in":              {"start", []string{"DropInPaths=/etc/x.conf " + mine + "/x.service.d/a.conf"}, nil, mine},
		"its program":              {"start", []string{"ExecStart=" + mine + "/x.sh"}, nil, mine},
		"its script":               {"start", []string{"ExecStart=/usr/bin/bash " + mine + "/x.sh"}, nil, mine},
		"a word with a space":      {"start", []string{"ExecStart=/usr/bin/bash\t" + mine + "/my dir/x.sh"}, nil, mine},
		"a word after a ;":         {"start", []string{"ExecStartPre=/usr/bin/x a;b ; " + mine + "/y"}, nil, mine},
		"an option's file":         {"stop", []string{"ExecStop=/usr/bin/x --config=" + mine + "/c"}, nil, mine},
		"a library list":           {"start", []string{"ExecStart=/usr/bin/env LD_PRELOAD=/a.so:" + mine + "/b.so x"}, nil, mine},
		"its environment file":     {"start", []string{"EnvironmentFiles=/etc/a.env," + mine + "/env"}, nil, mine},
		"its working folder":       {"start", []string{"WorkingDirectory=!" + mine}, nil, mine},
		"a script in its folder":   {"start", []string{"WorkingDirectory=" + h, "ExecStart=/usr/bin/bash mine"}, nil, mine},
		"its PATH":                 {"start", []string{`Environment=A=1 "PATH=/usr/bin:` + mine + `"`}, nil, mine},
		"its LD_PRELOAD":           {"restart", []string{"Environment=LD_PRELOAD=" + mine + "/x.so"}, nil, mine},
		"its ExecSearchPath":       {"start", []string{"ExecSearchPath=/usr/bin:" + mine}, nil, mine},
		"its env file's PATH":      {"start", []string{"EnvironmentFiles=" + envFile}, nil, mine},
		"another mod's grant":      {"start", []string{"FragmentPath=" + other + "/x.service"}, nil, other},
		"the unit folder":          {"start", nil, nil, filepath.Join(h, ".config/systemd/user")},
		"above unit folders":       {"start", nil, nil, filepath.Join(h, ".config")},
		"its environment":          {"start", nil, nil, filepath.Join(h, ".config/environment.d")},
		"flatpak's units":          {"start", nil, nil, filepath.Join(h, ".local/share/flatpak")},
		"systemd-analyze's":        {"start", nil, nil, other},
		"a unit it starts":         {"start", []string{"Requires=evil.service"}, evilStarts, mine},
		"a unit it starts on fail": {"restart", []string{"OnFailure=evil.service"}, evilStarts, mine},
		"a unit stopped along":     {"stop", []string{"ActiveState=active", "RequiredBy=evil.service"}, evilStops, mine},
		"a conflict it stops":      {"start", []string{"Conflicts=evil.service"}, evilStops, mine},
		"a unit no longer needed":  {"stop", []string{"ActiveState=active", "Requires=evil.service"}, append(evilStops, "StopWhenUnneeded=yes"), mine},
	} {
		for _, f := range []string{"show-evil.service", "show-x.service"} {
			os.Remove(filepath.Join(dir, f))
		}
		bus, _ := filepath.Glob(filepath.Join(dir, "bus-*"))
		for _, f := range bus {
			os.Remove(f)
		}
		unit(t, dir, "x.service", c.props...)
		if c.evil != nil {
			unit(t, dir, "evil.service", c.evil...)
		}
		mayWrite(t, c.write)
		before := len(log())
		_, err := do(services("x.service"), "service."+c.verb, map[string]any{"unit": "x.service"})
		if err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("%s: %v", name, err)
		}
		for _, l := range log()[before:] {
			if strings.Contains(l, "\t"+c.verb+"\t") {
				t.Errorf("%s: ran %q", name, l)
			}
		}
		if _, err := do(services("x.service"), "service.state", map[string]any{"unit": "x.service"}); err != nil {
			t.Errorf("%s: state: %v", name, err)
		}
	}

	// What the last case left (its units' exec lines) must not reach what
	// follows: the cases run in no set order.
	leftovers, _ := filepath.Glob(filepath.Join(dir, "bus-*"))
	for _, f := range append(leftovers, filepath.Join(dir, "show-evil.service")) {
		os.Remove(f)
	}

	// The user manager's PATH: every unit's programs find others there. Not
	// for a stop, which starts nothing.
	mayWrite(t, mine)
	unit(t, dir, "x.service", "ActiveState=active")
	os.WriteFile(filepath.Join(dir, "environment"), []byte("HOME="+h+"\nPATH="+mine+":/usr/bin\n"), 0o644)
	if _, err := do(services("x.service"), "service.restart", map[string]any{"unit": "x.service"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("the manager's PATH: %v", err)
	}
	if _, err := do(services("x.service"), "service.stop", map[string]any{"unit": "x.service"}); err != nil {
		t.Errorf("a stop: %v", err)
	}
	os.Remove(filepath.Join(dir, "environment"))

	// A conflict or a unit no longer needed that does not run is not looked
	// at; nor is writing elsewhere; a unit that is not there is refused.
	unit(t, dir, "x.service", "Conflicts=evil.service")
	unit(t, dir, "evil.service", "ExecStop="+mine+"/stop")
	if _, err := do(services("x.service"), "service.start", map[string]any{"unit": "x.service"}); err != nil {
		t.Error(err)
	}
	unit(t, dir, "x.service")
	if _, err := do(services("x.service"), "service.stop", map[string]any{"unit": "x.service"}); err != nil {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(dir, "show-x.service"), []byte("LoadState=not-found\n"), 0o644)
	if _, err := do(services("x.service"), "service.stop", map[string]any{"unit": "x.service"}); err == nil {
		t.Error("a unit not found was stopped")
	}
}

// What a unit pulls in is followed only so far: past it, refused.
func TestAUnitThatPullsInTooMuchIsRefused(t *testing.T) {
	home(t)
	dir, log := fakes(t)
	var many []string
	for i := range maxUnits + 1 {
		many = append(many, fmt.Sprintf("u%d.service", i))
	}
	unit(t, dir, "x.service", "Wants="+strings.Join(many, " "))
	if _, err := do(services("x.service"), "service.start", map[string]any{"unit": "x.service"}); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("started: %v", err)
	}
	if slices.ContainsFunc(log(), func(l string) bool { return strings.Contains(l, "\tstart\t") }) {
		t.Errorf("ran %q", log())
	}
}

func TestBusLabel(t *testing.T) {
	for in, want := range map[string]string{"hypridle.service": "hypridle_2eservice", `app-x\x2dy@a.service`: "app_2dx_5cx2dy_40a_2eservice", "": "_"} {
		if got := busLabel(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A StopWhenUnneeded unit stops only once nothing running needs it: restarting
// the bar, part of graphical-session.target (which spot.service is part of
// too), leaves the target to the session that binds it. With nothing else
// needing it, it would stop, and spot.service with it: refused.
func TestAUnitStillNeededStays(t *testing.T) {
	home(t)
	dir, log := fakes(t)
	m := services("waybar.service")
	unit(t, dir, "waybar.service", "ActiveState=active", "Requisite=graphical-session.target")
	unit(t, dir, "spot.service", "ActiveState=active")
	unit(t, dir, "session.target", "ActiveState=active", "ExecStart=")
	target := []string{"ActiveState=active", "StopWhenUnneeded=yes", "ExecStart=",
		"ConsistsOf=waybar.service spot.service", "RequisiteOf=waybar.service"}
	unit(t, dir, "graphical-session.target", append(target, "BoundBy=session.target")...)
	before := len(log())
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err != nil {
		t.Fatalf("the session still needs the target: %v", err)
	}
	ran := false
	for _, l := range log()[before:] {
		ran = ran || strings.Contains(l, "\trestart\t")
	}
	if !ran {
		t.Error("not restarted")
	}
	// The needer is there but not running: nothing needs the target.
	unit(t, dir, "session.target", "ActiveState=inactive", "ExecStart=")
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err == nil || !strings.Contains(err.Error(), "spot's own") {
		t.Errorf("a needer not running: %v", err)
	}
	// Nothing else needs it.
	unit(t, dir, "graphical-session.target", target...)
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err == nil || !strings.Contains(err.Error(), "spot's own") {
		t.Errorf("no needer: %v", err)
	}
	// Needed only by what this stops too: it stops.
	unit(t, dir, "waybar.service", "ActiveState=active", "Requisite=graphical-session.target", "RequiredBy=other.service")
	unit(t, dir, "other.service", "ActiveState=active", "Requires=graphical-session.target")
	unit(t, dir, "graphical-session.target", append(target, "RequiredBy=other.service")...)
	if _, err := do(m, "service.stop", map[string]any{"unit": "waybar.service"}); err == nil || !strings.Contains(err.Error(), "spot's own") {
		t.Errorf("needed only by what stops along: %v", err)
	}
}

// What the review of the still-needed rule found: each is refused, as before it.
func TestAUnitNeededOnlyByWhatStopsStops(t *testing.T) {
	home(t)
	dir, _ := fakes(t)
	target := []string{"ActiveState=active", "StopWhenUnneeded=yes", "ExecStart=", "ConsistsOf=spot.service"}
	unit(t, dir, "spot.service", "ActiveState=active")
	refused := func(what string, m action.Asker, verb, u string) {
		t.Helper()
		if _, err := do(m, "service."+verb, map[string]any{"unit": u}); err == nil || !strings.Contains(err.Error(), "spot's own") {
			t.Errorf("%s: %v", what, err)
		}
	}
	allowed := func(what string, m action.Asker, verb, u string) {
		t.Helper()
		if _, err := do(m, "service."+verb, map[string]any{"unit": u}); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	m := services("waybar.service", "bar-alias.service")

	// A needer still starting that the stop stops along: it needs nothing after.
	unit(t, dir, "waybar.service", "ActiveState=active", "RequiredBy=other.service", "Requires=t.target")
	unit(t, dir, "other.service", "ActiveState=activating", "Requires=t.target")
	unit(t, dir, "t.target", append(target, "RequiredBy=waybar.service other.service")...)
	refused("a starting needer stopped along", m, "stop", "waybar.service")

	// A needer still starting, not stopped: its start may fail, so it does not count.
	unit(t, dir, "waybar.service", "ActiveState=active", "Requires=t.target")
	unit(t, dir, "t.target", append(target, "RequiredBy=waybar.service other.service")...)
	refused("a starting needer", m, "stop", "waybar.service")
	unit(t, dir, "other.service", "ActiveState=active", "Requires=t.target")
	allowed("a running needer", m, "stop", "waybar.service")
	unit(t, dir, "other.service", "LoadState=not-found", "ActiveState=active")
	refused("a needer not loaded", m, "stop", "waybar.service")

	// Asked by an alias: other units list the unit by its Id.
	unit(t, dir, "bar-alias.service", "Id=waybar.service", "ActiveState=active", "Requires=t.target")
	unit(t, dir, "t.target", append(target, "RequiredBy=waybar.service")...)
	refused("stopped by an alias", m, "stop", "bar-alias.service")

	// Reloading now, stopped once that ends.
	unit(t, dir, "t.target", "ActiveState=reloading", "StopWhenUnneeded=yes", "ExecStart=", "ConsistsOf=spot.service", "RequiredBy=waybar.service")
	refused("a reloading unit", m, "stop", "waybar.service")

	// Judged again as more stops: t1 is needed by t2, until t2 is found unneeded.
	unit(t, dir, "waybar.service", "ActiveState=active", "Wants=t1.target t2.target")
	unit(t, dir, "t2.target", "ActiveState=active", "StopWhenUnneeded=yes", "ExecStart=", "WantedBy=waybar.service", "Wants=t1.target")
	unit(t, dir, "t1.target", append(target, "WantedBy=waybar.service t2.target")...)
	refused("judged again", m, "stop", "waybar.service")
}

// A program named without a folder (waybar.service reloads with `kill`) is
// found as systemd finds it, never on anyone's PATH, and that file checked.
func TestAProgramNamedWithoutAFolder(t *testing.T) {
	h := home(t)
	dir, log := fakes(t)
	mine := filepath.Join(h, "mine")
	os.MkdirAll(mine, 0o755)
	os.WriteFile(filepath.Join(mine, "kill"), []byte("#!/bin/sh\n"), 0o755)
	sys := t.TempDir()
	os.WriteFile(filepath.Join(sys, "kill"), []byte("#!/bin/sh\n"), 0o755)
	old := systemdSearch
	systemdSearch = []string{filepath.Join(sys, "none"), sys}
	t.Cleanup(func() { systemdSearch = old })
	mayWrite(t, mine)
	m := services("waybar.service")
	unit(t, dir, "waybar.service", "ActiveState=active", "ExecReload=kill -SIGUSR2 $MAINPID")
	before := len(log())
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err != nil {
		t.Fatalf("kill in systemd's own folders: %v", err)
	}
	ran := false
	for _, l := range log()[before:] {
		ran = ran || strings.Contains(l, "\trestart\t")
	}
	if !ran {
		t.Error("not restarted")
	}
	// The user's PATH is not where systemd looks: a kill there changes nothing.
	t.Setenv("PATH", mine+":"+os.Getenv("PATH"))
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err != nil {
		t.Errorf("a kill on PATH: %v", err)
	}
	// Its ExecSearchPath is: one in a folder a mod may write is refused.
	unit(t, dir, "waybar.service", "ActiveState=active", "ExecReload=kill -SIGUSR2 $MAINPID", "ExecSearchPath="+mine+":"+sys)
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("found where a mod may write: %v", err)
	}
	// Found nowhere, or a name with a folder in it: refused.
	for _, prog := range []string{"nosuchprogram", "bin/kill"} {
		unit(t, dir, "waybar.service", "ActiveState=active", "ExecReload="+prog+" -x")
		if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err == nil {
			t.Errorf("%s: allowed", prog)
		}
	}
	if got, _, err := systemdFinds("kill", ""); err != nil || len(got) != 1 || got[0] != filepath.Join(sys, "kill") {
		t.Errorf("found %q, %v", got, err)
	}

	// systemctl says an ExecSearchPath with spaces between its folders.
	unit(t, dir, "waybar.service", "ActiveState=active", "ExecReload=kill -SIGUSR2 $MAINPID", "ExecSearchPath="+filepath.Join(sys, "none")+" "+sys)
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err != nil {
		t.Errorf("an ExecSearchPath of two folders: %v", err)
	}
	unit(t, dir, "waybar.service", "ActiveState=active", "ExecReload=kill -SIGUSR2 $MAINPID", "ExecSearchPath="+mine+" "+sys)
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("two folders, one a mod may write: %v", err)
	}

	// A folder systemd looks in before the one it finds kill in, that a mod
	// may write: a kill put there later would run. Refused, kill there or not.
	unit(t, dir, "waybar.service", "ActiveState=active", "ExecReload=kill -SIGUSR2 $MAINPID")
	empty := filepath.Join(h, "empty")
	os.MkdirAll(empty, 0o755)
	mayWrite(t, empty)
	systemdSearch = []string{empty, sys}
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("an earlier folder a mod may write: %v", err)
	}
	// Every file of the name is checked, not only the one systemd would run.
	mayWrite(t, mine)
	systemdSearch = []string{sys, mine}
	if _, err := do(m, "service.restart", map[string]any{"unit": "waybar.service"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("a later file a mod may write: %v", err)
	}
	// A file systemd cannot run is not found: not one to run.
	os.Chmod(filepath.Join(sys, "kill"), 0o644)
	systemdSearch = []string{sys}
	if _, _, err := systemdFinds("kill", ""); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("not executable: %v", err)
	}
}
