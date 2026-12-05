package mod

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAnIPHoleTakesAnAddressOrANetwork(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.5":      "192.168.1.5",
		"0.0.0.0":          "0.0.0.0",
		"255.255.255.255":  "255.255.255.255",
		"10.0.0.0/8":       "10.0.0.0/8",
		"0.0.0.0/0":        "0.0.0.0/0",
		"192.168.1.5/24":   "192.168.1.5/24", // kept as given, not masked
		"1.2.3.4/32":       "1.2.3.4/32",
		"::":               "::",
		"::1":              "::1",
		"::/0":             "::/0",
		"2001:db8::1":      "2001:db8::1",
		"2001:DB8::1":      "2001:db8::1",
		"2001:0db8:0:0::1": "2001:db8::1",
		"2001:db8::/32":    "2001:db8::/32",
		"fe80::1/64":       "fe80::1/64",
		"2001:db8::1/128":  "2001:db8::1/128",
	} {
		if got, err := IPValue(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{
		"", "any", "localhost", "example.com", "fe80::1%eth0", "fe80::1%eth0/64", "1.2.3.4/33", "::/129",
		"1.2.3.4/024", "1.2.3.4/-1", "1.2.3.4/+8", "1.2.3.4/", "/8", "01.2.3.4", "1.2.3", "1.2.3.4.5",
		"256.1.1.1", "-1.2.3.4", "--help", " 1.2.3.4", "1.2.3.4 ", "1.2.3.4\n", "1.2.3.4,5.6.7.8",
		"::ffff:1.2.3.4", "::ffff:1.2.3.4/120", "1.2.3.4:22", "[::1]", "0x7f.0.0.1", "127.1",
		strings.Repeat("1", 65), "1.2.3.4/8/8", "１.2.3.4",
	} {
		if got, err := IPValue(bad); err == nil {
			t.Errorf("%q: passed as %q", bad, got)
		}
	}
}

func TestAPortsHoleTakesPortsRangesAndLists(t *testing.T) {
	for _, good := range []string{
		"22", "1", "65535", "8000:8100", "1:65535", "80,443", "80,443,8000:8100",
		"1,2,3,4,5,6,7,8,9,10,11,12,13,14,15", "1:2,3:4,5:6,7:8,9:10,11:12,13", // 15 ports, a range as two
	} {
		if got, err := PortsValue(good); err != nil || got != good {
			t.Errorf("%q: %q %v", good, got, err)
		}
	}
	for _, bad := range []string{
		"", "0", "65536", "99999", "100000", "100:50", "1:1", ":22", "22:", "1:2:3", ",", "80,", ",80", "80,,443",
		"1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16", "1:2,3:4,5:6,7:8,9:10,11:12,13:14,15:16", "1:2,3:4,5:6,7:8,9:10,11:12,13:14,15,16",
		" 22", "22 ", "+22", "-22", "022", "00", "0:22", "22/tcp", "80, 443", "80;443", "ssh", "22.0", "1e3",
		"80,80", "any", "２２",
	} {
		if got, err := PortsValue(bad); err == nil {
			t.Errorf("%q: passed as %q", bad, got)
		}
	}
}

// Both are types of a hole, whole words or within one, and are read back
// from the key and the record exactly.
func TestIPAndPortsHolesAreKeptAsWritten(t *testing.T) {
	m, err := parseManifest([]byte(`
[[permissions.root]]
name    = "add"
command = ["/usr/bin/ufw", "{action}", "from", "{from}", "to", "{to}", "port", "{port}", "--x={to}"]
action  = ["allow", "deny"]
from    = "ip"
to      = "ip"
port    = "ports"
reason  = "add a rule"
`))
	if err != nil {
		t.Fatal(err)
	}
	r := m.Permissions.Roots()[0]
	want := []Hole{{Name: "action", Choices: []string{"allow", "deny"}}, {Name: "from", Type: HoleIP}, {Name: "port", Type: HolePorts}, {Name: "to", Type: HoleIP}}
	if !reflect.DeepEqual(r.Holes, want) {
		t.Fatalf("%#v", r.Holes)
	}
	const key = "add: /usr/bin/ufw {action} from {from} to {to} port {port} --x={to}  (action: [allow|deny]; from: ip; port: ports; to: ip)"
	if r.Key() != key || m.Permissions.Kinds()["root"][key] != "add a rule" {
		t.Errorf("%s\n%q", r.Key(), m.Permissions.Kinds())
	}
	back, err := ParseKey(key)
	r.Reason = ""
	if err != nil || !reflect.DeepEqual(back, r) {
		t.Errorf("%v %#v", err, back)
	}
	b, _ := json.Marshal(m.Permissions)
	var rec Permissions
	if err := json.Unmarshal(b, &rec); err != nil || rec.Roots()[0].Key() != key {
		t.Errorf("%s: %v", b, err)
	}
	// A list holding "ip" is a list, not the type.
	l, err := RootEntry{"name": "a", "reason": "r", "command": []any{"/bin/x", "{p}"}, "p": []any{"ip"}}.Root()
	if back, err2 := ParseKey(l.Key()); err != nil || err2 != nil || back.Holes[0].Type != "" {
		t.Errorf("%s: %#v %v %v", l.Key(), back, err, err2)
	}
	for _, bad := range []string{"IP", "ipv4", "port,ports", "Ports"} {
		if _, err := (RootEntry{"name": "a", "reason": "r", "command": []any{"/bin/x", "{p}"}, "p": bad}).Root(); err == nil {
			t.Errorf("%q: a type", bad)
		}
	}
}
