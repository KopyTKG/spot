package mod

import (
	"reflect"
	"strings"
	"testing"
)

// output = true is part of the entry as approved: its Key says it, so that
// turning it on or off is a new permission, and ParseKey reads it back. It is
// true or false, and no hole (#67).
func TestARootCommandsOutputIsInItsKey(t *testing.T) {
	m, err := parseManifest([]byte(`
[[permissions.root]]
name    = "sockets"
command = ["/usr/bin/ss", "-H", "-tunap"]
output  = true
reason  = "show every socket's process"

[[permissions.root]]
name    = "port"
command = ["/usr/bin/ss", "-H", "sport", "{port}"]
port    = "port"
output  = true
reason  = "who listens there"

[[permissions.root]]
name    = "quiet"
command = ["/usr/bin/ss"]
output  = false
reason  = "r"
`))
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"sockets: /usr/bin/ss -H -tunap  (output to the mod)", "port: /usr/bin/ss -H sport {port}  (port: port)  (output to the mod)", "quiet: /usr/bin/ss"}
	for i, r := range m.Permissions.Roots() {
		if r.Key() != keys[i] || r.Output != (i < 2) {
			t.Errorf("%q %v, want %q", r.Key(), r.Output, keys[i])
		}
		back, err := ParseKey(r.Key())
		r.Reason = ""
		if err != nil || !reflect.DeepEqual(back, r) {
			t.Errorf("%s: %v %#v", r.Key(), err, back)
		}
	}
	for _, bad := range []string{
		"sockets: /usr/bin/ss  (output to the mod)  (port: port)",
		"sockets: /usr/bin/ss  (output to the mod)  (output to the mod)",
	} {
		if r, err := ParseKey(bad); err == nil {
			t.Errorf("%q: read as %#v", bad, r)
		}
	}
	for toml, says := range map[string]string{
		`output = "yes"`: "output: true or false",
		`output = 1`:     "output: true or false",
	} {
		_, err := parseManifest([]byte("[[permissions.root]]\nname = \"a\"\ncommand = [\"/x\"]\nreason = \"r\"\n" + toml + "\n"))
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", toml, err)
		}
	}
	// {output} is no hole.
	_, err = parseManifest([]byte("[[permissions.root]]\nname = \"a\"\ncommand = [\"/x\", \"{output}\"]\nreason = \"r\"\noutput = true\n"))
	if err == nil || !strings.Contains(err.Error(), "{output} is used") {
		t.Errorf("{output}: %v", err)
	}
}
