package modd

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action/root"
	"gitlab.com/KopyTKG/spot/internal/action/system"
	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// The firewall example through its real host, with ufw's files in a folder of
// the test and an escalator that only writes down what it is given: its values,
// the exact command of each change, and that the values follow one.
func TestTheFirewallExample(t *testing.T) {
	f := newFixture(t)
	d := t.TempDir()
	os.Chmod(d, 0o700)
	was, wasBy, wasAudit, wasEnded, wasWritable := escalate.Escalator, escalate.By, root.Audit, root.Ended, system.Writable
	t.Cleanup(func() {
		escalate.Escalator, escalate.By, root.Audit, root.Ended, system.Writable = was, wasBy, wasAudit, wasEnded, wasWritable
	})
	escalate.Escalator, escalate.By = d+"/escalate", rootonly.Check{Owner: os.Getuid(), Top: d}
	// As ufw does, "disable" writes its state file.
	os.WriteFile(escalate.Escalator, []byte("#!/bin/sh\nshift 3\nshift\necho \"$@\" >> "+d+"/ran\n[ \"$1\" = disable ] && echo ENABLED=no > "+f.home+"/etc/ufw.conf\nexit 0\n"), 0o755)
	os.WriteFile(d+"/ufw", []byte("#!/bin/sh\n"), 0o755)

	here := strings.NewReplacer("/etc/ufw/", f.home+"/etc/", "/etc/default/ufw", f.home+"/etc/defaults", "/usr/bin/ufw", d+"/ufw")
	for _, file := range []string{"ufw/mod.toml", "ufw/init.lua", "firewall/mod.toml", "firewall/init.lua"} {
		b, err := os.ReadFile("../../examples/mods/" + file)
		if err != nil {
			t.Fatal(err)
		}
		f.write("mods/"+file, here.Replace(string(b)))
	}
	f.write("etc/ufw.conf", "# ufw\nENABLED=yes\n")
	f.write("etc/defaults", "DEFAULT_INPUT_POLICY=\"DROP\"\nDEFAULT_OUTPUT_POLICY=\"ACCEPT\"\n")
	f.write("etc/user.rules", "*filter\n### tuple ### allow tcp 22 0.0.0.0/0 any 192.0.2.0/24 in comment=737368\n### tuple ### allow udp 5353 0.0.0.0/0 any 0.0.0.0/0 in\n### tuple ### allow tcp 80 0.0.0.0/0 any 0.0.0.0/0 in_eth0\nCOMMIT\n")
	f.write("etc/user6.rules", "*filter\n### tuple ### allow udp 5353 ::/0 any ::/0 in\nCOMMIT\n")
	f.write("mods.toml", "mods=['firewall']\n")
	for _, name := range []string{"ufw", "firewall"} {
		m, err := f.store.Read(name)
		if err == nil {
			err = f.store.Approve(m)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	SetActions(f.store)

	value := func(name string) string {
		t.Helper()
		b, warning, err := f.Get("firewall." + name)
		if err != nil || warning != "" {
			t.Fatalf("%s: %v %s", name, err, warning)
		}
		return string(b)
	}
	if on, policy := value("on"), value("policy"); on != "true" || policy != `"in dropped, out allowed"` {
		t.Errorf("on %s, policy %s", on, policy)
	}
	rows, err := config.Rows(json.RawMessage(value("rules")))
	if err != nil || len(rows) != 3 {
		t.Fatalf("%v %v", rows, err)
	}
	if got := strings.Join(rows[0].Cells, "|"); got != "allow|in|22|tcp|192.0.2.0/24|ssh" {
		t.Errorf("cells %q", got)
	}

	ran := ""
	change := func(want, request string, args ...string) {
		t.Helper()
		// One root command at a time: the one before may still be ending.
		var err error
		for range 300 {
			if _, err = f.Call("firewall."+request, args); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("%s: %v", request, err)
		}
		ran += want + "\n"
		for range 300 {
			if b, _ := os.ReadFile(d + "/ran"); string(b) == ran {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		b, _ := os.ReadFile(d + "/ran")
		t.Errorf("%s ran\n%swant\n%s", request, b, ran)
	}
	change("delete allow in proto tcp from 192.0.2.0/24 to any port 22", "delete", rows[0].Key)
	change("delete allow in proto udp from any to any port 5353", "delete", rows[1].Key)
	change("allow in proto tcp from any to any port 80,443", "allow", "80,443", "tcp", "")
	change("allow in proto udp from 192.0.2.7 to any port 53", "allow", "53", "udp", "192.0.2.7")
	for _, bad := range [][]string{{"delete", rows[2].Key}, {"delete", "allow in tcp any any 1"}, {"power", "maybe"}, {"allow", "22; reboot", "tcp"}, {"allow", "22", "tcp", "-x"}} {
		if _, err := f.Call("firewall."+bad[0], bad[1:]); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}

	w, err := f.Watch("firewall.on")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Unwatch(w)
	change("disable", "power", "off")
	for range 300 {
		if value("on") == "false" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the value does not follow the change")
}
