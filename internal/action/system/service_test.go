package system

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// unit is what systemctl show says of a unit: its file in /usr/lib, running
// /usr/bin/<name>, unless the properties given say otherwise.
func unit(t *testing.T, dir, name string, props ...string) {
	t.Helper()
	p := map[string]string{
		"Id": name, "LoadState": "loaded", "ActiveState": "inactive",
		"FragmentPath": "/usr/lib/systemd/user/" + name, "WorkingDirectory": "!/",
		"ExecStart": "{ path=/usr/bin/" + name + " ; argv[]=/usr/bin/" + name + " -v ; ignore_errors=no ; start_time=[n/a] ; pid=0 }",
	}
	for _, kv := range props {
		k, v, _ := strings.Cut(kv, "=")
		p[k] = v
	}
	var b strings.Builder
	for _, k := range []string{"Id", "LoadState", "ActiveState", "FragmentPath", "DropInPaths", "WorkingDirectory", "ExecStart", "ExecStop",
		"Requires", "Wants", "BindsTo", "RequiredBy", "OnFailure", "Triggers"} {
		fmt.Fprintf(&b, "%s=%s\n", k, p[k])
	}
	// systemctl says each environment file on a line of its own.
	for _, f := range strings.Split(p["EnvironmentFiles"], ",") {
		if f != "" {
			fmt.Fprintf(&b, "EnvironmentFiles=%s (ignore_errors=yes)\n", f)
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
	m := services("hypridle.service", "hypridle.timer")
	if _, err := do(m, "service.restart", map[string]any{"unit": "hypridle.service"}); err != nil {
		t.Fatal(err)
	}
	got := ran(dir, log(), systemctl)
	if len(got) != 3 || !strings.HasSuffix(got[0], "\t--\thypridle.service") ||
		!strings.HasSuffix(got[1], "\t--\tbasic.target\tgone.service\tapp-x\\x2dy@autostart.service") ||
		got[2] != line(dir, systemctl, "--user", "--no-ask-password", "restart", "--", "hypridle.service") {
		t.Errorf("ran %q", got)
	}
	// basic.target runs already: what it wants is not started again, nor
	// looked at.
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
	if _, err := do(m, "service.start", map[string]any{"unit": "hypridle.service"}); err == nil {
		t.Error("started, what mods may write unknown")
	}
	if l := log(); l != nil {
		t.Errorf("ran %q", l)
	}
	// A config's is checked against what mods may write, when that is known.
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
	for name, c := range map[string]struct {
		verb  string
		props []string
		write string
	}{
		"its file":             {"start", []string{"FragmentPath=" + mine + "/x.service"}, mine},
		"its drop-in":          {"start", []string{"DropInPaths=/etc/x.conf " + mine + "/x.service.d/a.conf"}, mine},
		"its program":          {"start", []string{"ExecStart={ path=" + mine + "/x.sh ; argv[]=" + mine + "/x.sh ; }"}, mine},
		"its script":           {"start", []string{"ExecStart={ path=/usr/bin/bash ; argv[]=/usr/bin/bash " + mine + "/x.sh ; }"}, mine},
		"an option's file":     {"stop", []string{"ExecStop={ path=/usr/bin/x ; argv[]=/usr/bin/x --config=" + mine + "/c ; }"}, mine},
		"a library list":       {"start", []string{"ExecStart={ path=/usr/bin/env ; argv[]=/usr/bin/env LD_PRELOAD=/a.so:" + mine + "/b.so x ; }"}, mine},
		"its environment file": {"start", []string{"EnvironmentFiles=/etc/a.env," + mine + "/env"}, mine},
		"its working folder":   {"start", []string{"WorkingDirectory=!" + mine}, mine},
		"a script in its folder": {"start", []string{"WorkingDirectory=" + h,
			"ExecStart={ path=/usr/bin/bash ; argv[]=/usr/bin/bash mine ; }"}, mine},
		"another mod's grant":       {"start", []string{"FragmentPath=" + other + "/x.service"}, other},
		"the unit folder":           {"start", nil, filepath.Join(h, ".config/systemd/user")},
		"above unit folders":        {"start", nil, filepath.Join(h, ".config")},
		"its environment":           {"start", nil, filepath.Join(h, ".config/environment.d")},
		"flatpak's units":           {"start", nil, filepath.Join(h, ".local/share/flatpak")},
		"what systemd-analyze said": {"start", nil, other},
		"a unit it starts":          {"start", []string{"Requires=evil.service"}, mine},
		"a unit it starts on fail":  {"restart", []string{"OnFailure=evil.service"}, mine},
		"a unit stopped along":      {"stop", []string{"ActiveState=active", "RequiredBy=evil.service"}, mine},
	} {
		os.RemoveAll(filepath.Join(dir, "show-evil.service"))
		unit(t, dir, "x.service", c.props...)
		if strings.Contains(name, "unit") && strings.Contains(name, "along") || strings.Contains(name, "a unit it") {
			unit(t, dir, "evil.service", "ActiveState=active", "ExecStop={ path="+mine+"/stop ; argv[]="+mine+"/stop ; }",
				"ExecStart={ path="+mine+"/start ; argv[]=x ; }")
			if c.verb == "start" {
				unit(t, dir, "evil.service", "ExecStart={ path="+mine+"/start ; argv[]=x ; }")
			}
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

	// Writing elsewhere is no matter; nor is a unit that is not there.
	unit(t, dir, "x.service")
	mayWrite(t, mine)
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
