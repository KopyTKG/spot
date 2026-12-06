package root

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/action/system"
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
		{"v": "@args", "p": int64(22), "c": "-a"},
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

// An address and ports are checked when asked for, and again as the words
// are built: what passes is their canonical text, never an option or a
// second word.
func TestAddressesAndPortsAreCheckedTwice(t *testing.T) {
	r, err := mod.RootEntry{"name": "add", "reason": "add a rule",
		"command": []any{"/usr/bin/ufw", "allow", "from", "{from}", "to", "{to}", "port", "{port}", "--net={to}/{port}"},
		"from":    "ip", "to": "ip", "port": "ports"}.Root()
	if err != nil {
		t.Fatal(err)
	}
	a := action.Asker{Mod: "firewall", Grants: map[string]map[string]string{"root": {r.Key(): "add a rule"}}}
	check := func(from, to, port any) (map[string]any, error) {
		c, err := action.Check(action.Request{Do: "root.run", Args: map[string]any{"name": "add", "from": from, "to": to, "port": port}}, a)
		return c.Values, err
	}
	for _, c := range []struct{ from, to, port, want string }{
		{"192.168.1.5/24", "10.0.0.1", "22", "192.168.1.5/24 to 10.0.0.1 port 22 --net=10.0.0.1/22"},
		{"0.0.0.0/0", "::", "80,443", "0.0.0.0/0 to :: port 80,443 --net=::/80,443"},
		{"2001:DB8:0::1", "::/0", "8000:8100,22", "2001:db8::1 to ::/0 port 8000:8100,22 --net=::/0/8000:8100,22"},
	} {
		v, err := check(c.from, c.to, c.port)
		if err != nil {
			t.Errorf("%v: %v", c, err)
			continue
		}
		got, err := Argv(r, v)
		if want := "/usr/bin/ufw allow from " + c.want; err != nil || strings.Join(got, " ") != want || len(got) != 9 {
			t.Errorf("%q %v, want %q", got, err, want)
		}
	}
	for _, bad := range []struct{ from, to, port any }{
		{"any", "1.2.3.4", "22"},
		{"-1.2.3.4", "1.2.3.4", "22"},
		{"--help", "1.2.3.4", "22"},
		{"fe80::1%eth0", "1.2.3.4", "22"},
		{"1.2.3.4/33", "1.2.3.4", "22"},
		{"01.2.3.4", "1.2.3.4", "22"},
		{"::ffff:1.2.3.4", "1.2.3.4", "22"},
		{"1.2.3.4 5.6.7.8", "1.2.3.4", "22"},
		{"1.2.3.4;reboot", "1.2.3.4", "22"},
		{"$(reboot)", "1.2.3.4", "22"},
		{1234, "1.2.3.4", "22"},
		{"1.2.3.4", "1.2.3.4", 22},
		{"1.2.3.4", "1.2.3.4", "0"},
		{"1.2.3.4", "1.2.3.4", "-22"},
		{"1.2.3.4", "1.2.3.4", "+22"},
		{"1.2.3.4", "1.2.3.4", "022"},
		{"1.2.3.4", "1.2.3.4", " 22"},
		{"1.2.3.4", "1.2.3.4", "80,,443"},
		{"1.2.3.4", "1.2.3.4", "100:50"},
		{"1.2.3.4", "1.2.3.4", "22 --force"},
		{"1.2.3.4", "1.2.3.4", "22\n"},
	} {
		if v, err := check(bad.from, bad.to, bad.port); err == nil {
			t.Errorf("%v: passed as %v", bad, v)
		}
		// Argv refuses it too, given as if it had passed.
		if got, err := Argv(r, map[string]any{"from": bad.from, "to": bad.to, "port": bad.port}); err == nil {
			t.Errorf("%v: built %q", bad, got)
		}
	}
}

// fakeRoot is a folder where the escalator and the root program are, owned
// as root's would be: by whoever runs the test. Mods may write mine.
func fakeRoot(t *testing.T, escalator string) (d string, lines chan string) {
	d = t.TempDir()
	os.Chmod(d, 0o700)
	mine := t.TempDir()
	was, wasBy, wasAudit, wasWritable, wasEnded := escalate.Escalator, escalate.By, Audit, system.Writable, Ended
	t.Cleanup(func() {
		// A command's last audit line comes just before it lets the next
		// one run: the next test waits until it has.
		busy.Lock()
		busy.Unlock()
		escalate.Escalator, escalate.By, Audit, system.Writable, Ended = was, wasBy, wasAudit, wasWritable, wasEnded
	})
	escalate.Escalator, escalate.By = d+"/escalate", rootonly.Check{Owner: os.Getuid(), Top: d}
	system.Writable = func() ([]string, error) { return []string{mine}, nil }
	os.WriteFile(escalate.Escalator, []byte(escalator), 0o755)
	os.WriteFile(d+"/ufw", []byte("#!/bin/sh\nexit 0\n"), 0o755)
	lines = make(chan string, 16)
	Audit = func(mod, kind, what string) { lines <- mod + " " + kind + " " + what }
	Ended = nil
	return d, lines
}

func next(t *testing.T, lines chan string) string {
	t.Helper()
	select {
	case l := <-lines:
		return l
	case <-time.After(10 * time.Second):
		t.Fatal("no audit line")
	}
	return ""
}

var del = action.Request{Do: "root.run", Args: map[string]any{"name": "delete", "port": 22, "proto": "tcp"}}

func TestTheEscalatorGetsTheCommandAsSeparateWords(t *testing.T) {
	argsAt := t.TempDir() + "/args"
	d, lines := fakeRoot(t, "#!/bin/sh\nfor a in \"$@\"; do printf '[%s]\\n' \"$a\"; done > "+argsAt+"\nexit 3\n")
	ended := make(chan End, 1)
	Ended = func(mod string, e End) {
		if mod == "firewall" {
			ended <- e
		}
	}
	_, a := ufw(t, d+"/ufw")
	id, err := action.Do(context.Background(), del, a)
	if err != nil {
		t.Fatal(err)
	}
	n := strconv.FormatInt(id.(int64), 10)
	if l := next(t, lines); l != "firewall root started ("+n+"): "+d+"/ufw delete allow 22/tcp" {
		t.Errorf("%q", l)
	}
	if l := next(t, lines); !strings.HasPrefix(l, "firewall root ended ("+n+"), status 3 ") || !strings.HasSuffix(l, ": "+d+"/ufw delete allow 22/tcp") {
		t.Errorf("%q", l)
	}
	got, _ := os.ReadFile(argsAt)
	if want := "[firewall]\n[delete a rule]\n[--]\n[" + d + "/ufw]\n[delete]\n[allow]\n[22/tcp]\n"; string(got) != want {
		t.Errorf("%q, want %q", got, want)
	}
	// The mod is told, by the id it was given.
	select {
	case e := <-ended:
		if e != (End{ID: id.(int64), Name: "delete", Status: 3, How: "ended"}) || e.OK() ||
			!slices.Equal(e.Args(), []string{n, "delete", "3", "false", "ended"}) {
			t.Errorf("%+v %q", e, e.Args())
		}
	case <-time.After(5 * time.Second):
		t.Error("the mod was not told")
	}
}

func TestOneRootCommandAtATime(t *testing.T) {
	d, lines := fakeRoot(t, "")
	gate := t.TempDir() + "/go"
	os.WriteFile(escalate.Escalator, []byte("#!/bin/sh\nwhile [ ! -e "+gate+" ]; do sleep 0.01; done\n"), 0o755)
	_, a := ufw(t, d+"/ufw")
	if _, err := action.Do(context.Background(), del, a); err != nil {
		t.Fatal(err)
	}
	next(t, lines)
	_, err := action.Do(context.Background(), del, a)
	if err == nil || !strings.Contains(err.Error(), "another root command") {
		t.Errorf("a second at once: %v", err)
	}
	if l := next(t, lines); !strings.HasPrefix(l, "firewall root not run: "+d+"/ufw delete allow 22/tcp: another") {
		t.Errorf("%q", l)
	}
	os.WriteFile(gate, nil, 0o600)
	if l := next(t, lines); !strings.Contains(l, "status 0") {
		t.Errorf("%q", l)
	}
	if _, err := action.Do(context.Background(), del, a); err != nil {
		t.Errorf("after it: %v", err)
	}
	next(t, lines)
	next(t, lines)
}

// What it leaves behind holding its output does not keep the next one out;
// one that takes too long is killed, with all it started.
func TestARootCommandEnds(t *testing.T) {
	wasDelay, wasLimit := waitDelay, Limit
	t.Cleanup(func() { waitDelay, Limit = wasDelay, wasLimit })
	waitDelay, Limit = 200*time.Millisecond, 10*time.Second
	left := t.TempDir() + "/left"
	d, lines := fakeRoot(t, "#!/bin/sh\n(sleep 30; touch "+left+") &\nexit 0\n")
	_, a := ufw(t, d+"/ufw")
	start := time.Now()
	if _, err := action.Do(context.Background(), del, a); err != nil {
		t.Fatal(err)
	}
	next(t, lines)
	if l := next(t, lines); !strings.Contains(l, "status 0") || time.Since(start) > 5*time.Second {
		t.Errorf("%q after %v", l, time.Since(start))
	}

	Limit = 300 * time.Millisecond
	ended := make(chan End, 1)
	Ended = func(_ string, e End) { ended <- e }
	os.WriteFile(escalate.Escalator, []byte("#!/bin/sh\n(sleep 30; touch "+left+") &\nsleep 30\n"), 0o755)
	if _, err := action.Do(context.Background(), del, a); err != nil {
		t.Fatal(err)
	}
	next(t, lines)
	if l := next(t, lines); !strings.Contains(l, "took too long") {
		t.Errorf("%q", l)
	}
	if e := <-ended; e.How != "timeout" || e.Status != -1 || e.OK() {
		t.Errorf("%+v", e)
	}
	// The next may run at once.
	os.WriteFile(escalate.Escalator, []byte("#!/bin/sh\n"), 0o755)
	if _, err := action.Do(context.Background(), del, a); err != nil {
		t.Errorf("after one that took too long: %v", err)
	}
	next(t, lines)
	next(t, lines)
}

func TestNothingRunsThatCannotBeTrusted(t *testing.T) {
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
		"what mods write unknown": {func(d string) { system.Writable = nil }, "cannot be told"},
	} {
		d, lines := fakeRoot(t, "#!/bin/sh\ntouch \"$0.ran\"\n")
		c.spoil(d)
		_, a := ufw(t, d+"/ufw")
		_, err := action.Do(context.Background(), del, a)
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
	// A word naming a file a mod may write, as named or through a link.
	d, lines := fakeRoot(t, "#!/bin/sh\ntouch \"$0.ran\"\n")
	mine, _ := system.Writable()
	os.Symlink(mine[0], d+"/link")
	for _, word := range []string{mine[0] + "/rules", "--file=" + mine[0] + "/rules", d + "/link/rules"} {
		key := entry(t, mod.RootEntry{"name": "load", "reason": "r", "command": []any{d + "/ufw", word}})
		a := action.Asker{Mod: "firewall", Grants: map[string]map[string]string{"root": {key: "r"}}}
		_, err := action.Do(context.Background(), action.Request{Do: "root.run", Args: map[string]any{"name": "load"}}, a)
		if err == nil || !strings.Contains(err.Error(), "which a mod may write") {
			t.Errorf("%s: %v", word, err)
		}
		next(t, lines)
	}
	if _, err := os.Stat(escalate.Escalator + ".ran"); err == nil {
		t.Error("the escalator ran")
	}
	// Without an audit log, nothing.
	Audit = nil
	_, a := ufw(t, d+"/ufw")
	if _, err := action.Do(context.Background(), del, a); err == nil {
		t.Error("ran unrecorded")
	}
}
