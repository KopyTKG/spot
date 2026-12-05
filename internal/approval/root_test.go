package approval

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/mod"
)

const firewall = `
[[permissions.root]]
name    = "delete"
command = ["/usr/bin/ufw", "delete", "allow", "{port}/{proto}"]
port    = "port"
proto   = ["tcp", "udp"]
reason  = "delete a rule"
`

// A root command is shown in full, with what each hole may be, is dangerous,
// and is typed to approve (#37). The record keeps it.
func TestARootCommandIsReviewedInFull(t *testing.T) {
	h := newHome(t)
	h.write("mods/firewall/init.lua", "return 1\n")
	h.write("mods/firewall/mod.toml", firewall)
	m, err := h.Read("firewall")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	items := Review(&out, m, nil)
	for _, want := range []string{
		"root    delete, run as root:\n                 /usr/bin/ufw delete allow {port}/{proto}\n",
		"{port}: a port, 1 to 65535\n",
		"{proto}: one of tcp, udp\n",
		"!! DANGER: runs this command AS ROOT, after your password each time",
		`the author says: "delete a rule"`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, &out)
		}
	}
	if words := Words(m, items); !slices.Equal(words, []string{"root"}) {
		t.Errorf("words: %v", words)
	}
	h.approve("firewall")
	_, _, old, err := h.State("firewall")
	if err != nil || len(old.Permissions.Roots()) != 1 || old.Permissions.Roots()[0].Command[3] != "{port}/{proto}" {
		t.Fatalf("the record: %v %+v", err, old)
	}

	// Any change to the command is a new one, typed again; the old is gone.
	for name, changed := range map[string]string{
		"a word":    strings.Replace(firewall, `"delete", "allow"`, `"delete", "deny"`, 1),
		"a type":    strings.Replace(firewall, `port    = "port"`, `port    = "int"`, 1),
		"a value":   strings.Replace(firewall, `["tcp", "udp"]`, `["tcp", "udp", "any"]`, 1),
		"a program": strings.Replace(firewall, `/usr/bin/ufw`, `/usr/bin/iptables`, 1),
	} {
		h.write("mods/firewall/mod.toml", changed)
		_, m2, old, err := h.State("firewall")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		it := Review(&out, m2, old)
		if !it[0].New || it[0].Kind != "root" || !slices.Contains(Words(m2, it), "root") {
			t.Errorf("%s: %+v", name, it)
		}
		if !strings.Contains(out.String(), "1 NEW") || !strings.Contains(out.String(), `no longer asked for: root "delete: /usr/bin/ufw delete allow {port}/{proto}  (port: port; proto: [tcp|udp])"`) {
			t.Errorf("%s:\n%s", name, &out)
		}
		if a := Asks(m2, old); !strings.Contains(a, "root delete: ") {
			t.Errorf("%s: %s", name, a)
		}
	}
	// A new reason alone is said, not typed again.
	h.write("mods/firewall/mod.toml", strings.Replace(firewall, "delete a rule", "remove a rule", 1))
	_, m3, old, _ := h.State("firewall")
	out.Reset()
	it := Review(&out, m3, old)
	if it[0].New || !strings.Contains(out.String(), "the reason given has changed for: root") {
		t.Errorf("a reason:\n%s", &out)
	}
}

// An address and ports hole say what they take; the record keeps them.
func TestAddressAndPortsHolesAreReviewed(t *testing.T) {
	h := newHome(t)
	h.write("mods/firewall/init.lua", "return 1\n")
	h.write("mods/firewall/mod.toml", `
[[permissions.root]]
name    = "add"
command = ["/usr/bin/ufw", "allow", "from", "{from}", "to", "any", "port", "{port}"]
from    = "ip"
port    = "ports"
reason  = "add a rule"
`)
	m, err := h.Read("firewall")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	Review(&out, m, nil)
	for _, want := range []string{
		"/usr/bin/ufw allow from {from} to any port {port}\n",
		"{from}: an IP address or network, IPv4 or IPv6 (192.168.1.5, 2001:db8::1, 10.0.0.0/8)\n",
		"{port}: ports: a port, a range first:last or a list split by commas (22, 8000:8100, 80,443), at most 15 ports\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, &out)
		}
	}
	h.approve("firewall")
	_, m2, old, err := h.State("firewall")
	if err != nil || len(old.Permissions.Roots()) != 1 || old.Permissions.Roots()[0].Holes[0].Type != mod.HoleIP {
		t.Fatalf("the record: %v %+v", err, old)
	}
	out.Reset()
	if it := Review(&out, m2, old); len(it) != 1 || it[0].New {
		t.Errorf("approved, still new: %+v\n%s", it, &out)
	}
}

// What makes a root command run more than it shows is said too.
func TestARootCommandThatRunsMoreSaysSo(t *testing.T) {
	key := func(words ...string) string {
		list := make([]any, len(words))
		for i, w := range words {
			list[i] = w
		}
		r, err := mod.RootEntry{"name": "x", "reason": "r", "command": list}.Root()
		if err != nil {
			t.Fatal(err)
		}
		return r.Key()
	}
	for _, c := range []struct {
		key, says string
	}{
		{key("/usr/bin/bash", "/usr/lib/fw/apply"), "bash runs whatever it is given"},
		{key("/usr/bin/env", "ufw", "reload"), "env runs whatever"},
		{key("/usr/bin/python3.12", "/usr/lib/fw.py"), "python3.12 runs whatever"},
		{key("/usr/bin/sudo", "-u", "nobody", "id"), "sudo runs whatever"},
		{key("/usr/bin/find", "/var/log", "-name", "x", "-exec", "rm", ";"), "find with -exec"},
		{key("/usr/bin/foo", "-e", "print"), "a word -c or -e"},
		{key("/usr/bin/ufw", "--rules=/home/u/rules"), "it names /home/u/rules, which you can write"},
		{key("/usr/bin/cp", "/tmp/x", "/etc/x"), "it names /tmp/x"},
	} {
		if d := danger("root", c.key); !strings.Contains(d, "ALSO: ") || !strings.Contains(d, c.says) {
			t.Errorf("%s: %s", c.key, d)
		}
	}
	if d := danger("root", key("/usr/bin/ufw", "delete", "allow", "22/tcp")); strings.Contains(d, "ALSO") || !strings.Contains(d, "AS ROOT") {
		t.Errorf("plain: %s", d)
	}
}
