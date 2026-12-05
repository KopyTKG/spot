package root

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/mod"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// entry is an approved [[permissions.root]] of the firewall's mod.
func entry(t *testing.T, e mod.RootEntry) string {
	t.Helper()
	r, err := e.Root()
	if err != nil {
		t.Fatal(err)
	}
	return r.Key()
}

func ufw(t *testing.T, prog string) (key string, a action.Asker) {
	key = entry(t, mod.RootEntry{"name": "delete", "reason": "delete a rule",
		"command": []any{prog, "delete", "allow", "{port}/{proto}"}, "port": "port", "proto": []any{"tcp", "udp"}})
	who := entry(t, mod.RootEntry{"name": "who", "reason": "look up a user", "command": []any{prog, "--user={user}", "{n}"}, "user": "name", "n": "int"})
	return key, action.Asker{Mod: "firewall", Grants: map[string]map[string]string{"root": {key: "delete a rule", who: "look up a user"}}}
}

func TestTheHolesAreCheckedByTheirType(t *testing.T) {
	_, a := ufw(t, "/usr/bin/ufw")
	ok := func(args map[string]any) error {
		_, err := action.Check(action.Request{Do: "root.run", Args: args}, a)
		return err
	}
	for _, good := range []map[string]any{
		{"name": "delete", "port": 22.0, "proto": "tcp"},
		{"name": "delete", "port": int64(1), "proto": "udp"},
		{"name": "delete", "port": 65535, "proto": "udp"},
		{"name": "who", "user": "kopy", "n": 0},
		{"name": "who", "user": "a.b-c_d@e:f", "n": int64(mod.MaxHoleInt)},
	} {
		if err := ok(good); err != nil {
			t.Errorf("%v: %v", good, err)
		}
	}
	for _, bad := range []map[string]any{
		{"name": "delete", "port": 0.0, "proto": "tcp"},
		{"name": "delete", "port": 65536, "proto": "tcp"},
		{"name": "delete", "port": 22.5, "proto": "tcp"},
		{"name": "delete", "port": "22", "proto": "tcp"},
		{"name": "delete", "port": -22, "proto": "tcp"},
		{"name": "delete", "port": 22, "proto": "TCP"},
		{"name": "delete", "port": 22, "proto": "tcp;reboot"},
		{"name": "delete", "port": 22},
		{"name": "delete", "port": 22, "proto": "tcp", "user": "x"},
		{"name": "delete", "port": 22, "proto": "tcp", "extra": "x"},
		{"name": "reload"},
		{"name": "-delete"},
		{"port": 22, "proto": "tcp"},
		{"name": "who", "user": "-rf", "n": 1},
		{"name": "who", "user": "a b", "n": 1},
		{"name": "who", "user": "$(reboot)", "n": 1},
		{"name": "who", "user": "a;b", "n": 1},
		{"name": "who", "user": "a/b", "n": 1},
		{"name": "who", "user": "", "n": 1},
		{"name": "who", "user": "x", "n": -1},
		{"name": "who", "user": "x", "n": float64(mod.MaxHoleInt) + 1},
	} {
		if err := ok(bad); err == nil {
			t.Errorf("%v: passed", bad)
		}
	}
	// A mod without the entry, a config, a parser: none.
	for name, who := range map[string]action.Asker{
		"another mod": {Mod: "other", Grants: map[string]map[string]string{"root": {}}},
		"a config":    {Config: true},
		"a parser":    {Mod: "firewall", Parser: true, Grants: a.Grants},
	} {
		if _, err := action.Check(action.Request{Do: "root.run", Args: map[string]any{"name": "delete", "port": 22, "proto": "tcp"}}, who); err == nil {
			t.Errorf("%s: passed", name)
		}
	}
	_, err := action.Check(action.Request{Do: "root.run", Args: map[string]any{"name": "delete"}}, action.Asker{Config: true})
	if err == nil || !strings.Contains(err.Error(), "a menu entry runs its command itself") {
		t.Errorf("a config: %v", err)
	}
}

func TestTheWordsAreBuiltFromTheValues(t *testing.T) {
	r, _ := mod.RootEntry{"name": "x", "reason": "r", "command": []any{"/usr/bin/x", "--opt={v}", "{v}", "{p}/{c}", "lit;$(x)"},
		"v": "name", "p": "port", "c": []any{"-a", "b"}}.Root()
	got, err := Argv(r, map[string]any{"v": "a.b", "p": int64(22), "c": "-a"})
	if err != nil || strings.Join(got, "|") != "/usr/bin/x|--opt=a.b|a.b|22/-a|lit;$(x)" {
		t.Errorf("%q %v", got, err)
	}
	// What Check would not let through is refused here too.
	for _, bad := range []map[string]any{
		{"v": "-rf", "p": int64(22), "c": "-a"},
		{"v": "a b", "p": int64(22), "c": "-a"},
		{"v": "$(reboot)", "p": int64(22), "c": "-a"},
		{"v": "..", "p": int64(22), "c": "-a"},
		{"v": ".", "p": int64(22), "c": "-a"},
		{"v": "{p}", "p": int64(22), "c": "-a"},
		{"v": "x", "p": int64(-1), "c": "-a"},
		{"v": "x", "p": "22", "c": "-a"},
		{"v": "x", "c": "-a"},
	} {
		if got, err := Argv(r, bad); err == nil {
			t.Errorf("%v: %q", bad, got)
		}
	}
}

// fakeRoot is a folder where the escalator and the root program are, owned
// as root's would be: by whoever runs the test.
func fakeRoot(t *testing.T, escalator string) (d string, lines chan string) {
	d = t.TempDir()
	os.Chmod(d, 0o700)
	was, wasBy, wasAudit := escalate.Escalator, escalate.By, Audit
	t.Cleanup(func() { escalate.Escalator, escalate.By, Audit = was, wasBy, wasAudit })
	escalate.Escalator, escalate.By = d+"/escalate", rootonly.Check{Owner: os.Getuid(), Top: d}
	os.WriteFile(escalate.Escalator, []byte(escalator), 0o755)
	os.WriteFile(d+"/ufw", []byte("#!/bin/sh\nexit 0\n"), 0o755)
	lines = make(chan string, 16)
	Audit = func(mod, kind, what string) { lines <- mod + " " + kind + " " + what }
	return d, lines
}

func next(t *testing.T, lines chan string) string {
	t.Helper()
	select {
	case l := <-lines:
		return l
	case <-time.After(5 * time.Second):
		t.Fatal("no audit line")
	}
	return ""
}

func TestTheEscalatorGetsTheCommandAsSeparateWords(t *testing.T) {
	argsAt := t.TempDir() + "/args"
	d, lines := fakeRoot(t, "#!/bin/sh\nfor a in \"$@\"; do printf '[%s]\\n' \"$a\"; done > "+argsAt+"\nexit 3\n")
	_, a := ufw(t, d+"/ufw")
	if _, err := action.Do(context.Background(), action.Request{Do: "root.run", Args: map[string]any{"name": "delete", "port": 22, "proto": "tcp"}}, a); err != nil {
		t.Fatal(err)
	}
	if l := next(t, lines); l != "firewall root started: "+d+"/ufw delete allow 22/tcp" {
		t.Errorf("%q", l)
	}
	if l := next(t, lines); !strings.HasPrefix(l, "firewall root ended, status 3 ") || !strings.HasSuffix(l, ": "+d+"/ufw delete allow 22/tcp") {
		t.Errorf("%q", l)
	}
	got, _ := os.ReadFile(argsAt)
	if want := "[firewall]\n[delete a rule]\n[--]\n[" + d + "/ufw]\n[delete]\n[allow]\n[22/tcp]\n"; string(got) != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestOneRootCommandAtATime(t *testing.T) {
	d, lines := fakeRoot(t, "")
	gate := t.TempDir() + "/go"
	os.WriteFile(escalate.Escalator, []byte("#!/bin/sh\nwhile [ ! -e "+gate+" ]; do sleep 0.01; done\n"), 0o755)
	_, a := ufw(t, d+"/ufw")
	req := action.Request{Do: "root.run", Args: map[string]any{"name": "delete", "port": 22, "proto": "tcp"}}
	if _, err := action.Do(context.Background(), req, a); err != nil {
		t.Fatal(err)
	}
	next(t, lines)
	_, err := action.Do(context.Background(), req, a)
	if err == nil || !strings.Contains(err.Error(), "another root command") {
		t.Errorf("a second at once: %v", err)
	}
	if l := next(t, lines); !strings.HasPrefix(l, "firewall root not run: "+d+"/ufw delete allow 22/tcp: another") {
		t.Errorf("%q", l)
	}
	os.WriteFile(gate, nil, 0o600)
	if l := next(t, lines); !strings.HasPrefix(l, "firewall root ended, status 0") {
		t.Errorf("%q", l)
	}
	if _, err := action.Do(context.Background(), req, a); err != nil {
		t.Errorf("after it: %v", err)
	}
	next(t, lines)
	next(t, lines)
}

func TestNothingRunsThatCannotBeTrusted(t *testing.T) {
	req := action.Request{Do: "root.run", Args: map[string]any{"name": "delete", "port": 22, "proto": "tcp"}}
	for name, c := range map[string]struct {
		spoil func(d string)
		says  string
	}{
		"no escalator":            {func(d string) { os.Remove(escalate.Escalator) }, "sudo install"},
		"an escalator others own": {func(d string) { os.Chmod(escalate.Escalator, 0o777) }, "is not used"},
		"a program others change": {func(d string) { os.Chmod(d+"/ufw", 0o777) }, "not root's alone"},
		"no program":              {func(d string) { os.Remove(d + "/ufw") }, "no program"},
		"a program through a link": {func(d string) {
			o := t.TempDir()
			os.Chmod(o, 0o777)
			os.WriteFile(o+"/real", []byte("#!/bin/sh\n"), 0o755)
			os.Remove(d + "/ufw")
			os.Symlink(o+"/real", d+"/ufw")
		}, "not root's alone"},
	} {
		d, lines := fakeRoot(t, "#!/bin/sh\ntouch \"$0.ran\"\n")
		c.spoil(d)
		_, a := ufw(t, d+"/ufw")
		_, err := action.Do(context.Background(), req, a)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		if l := next(t, lines); !strings.HasPrefix(l, "firewall root not run: ") {
			t.Errorf("%s: %q", name, l)
		}
		if _, err := os.Stat(escalate.Escalator + ".ran"); err == nil {
			t.Errorf("%s: the escalator ran", name)
		}
	}
	// Without an audit log, nothing.
	d, _ := fakeRoot(t, "#!/bin/sh\ntouch \"$0.ran\"\n")
	Audit = nil
	_, a := ufw(t, d+"/ufw")
	if _, err := action.Do(context.Background(), req, a); err == nil {
		t.Error("ran unrecorded")
	}
}
