package approval

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

const sockets = `
[[permissions.root]]
name    = "sockets"
command = ["/usr/bin/ss", "-H", "-tunap"]
output  = true
reason  = "show every socket's process"
`

// An entry whose output is handed to the mod says so, in the command and in
// its danger; turning output on or off is a new permission, typed again
// (#67).
func TestARootCommandsOutputIsReviewed(t *testing.T) {
	h := newHome(t)
	h.write("mods/sockets/init.lua", "return 1\n")
	h.write("mods/sockets/mod.toml", sockets)
	m, err := h.Read("sockets")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	Review(&out, m, nil)
	for _, want := range []string{
		"sockets, run as root:\n                 /usr/bin/ss -H -tunap\n                 ITS OUTPUT IS HANDED TO THE MOD: what it prints, text, at most 1 MiB\n",
		"ALSO: what it prints is handed to the mod: what root can read with it, the mod can see",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, &out)
		}
	}
	h.approve("sockets")
	for name, changed := range map[string]string{
		"off":      strings.Replace(sockets, "output  = true", "output  = false", 1),
		"left out": strings.Replace(sockets, "output  = true\n", "", 1),
	} {
		h.write("mods/sockets/mod.toml", changed)
		_, m2, old, err := h.State("sockets")
		if err != nil {
			t.Fatal(err)
		}
		out.Reset()
		it := Review(&out, m2, old)
		if !it[0].New || !slices.Contains(Words(m2, it), "root") || strings.Contains(out.String(), "HANDED") ||
			!strings.Contains(out.String(), `no longer asked for: root "sockets: /usr/bin/ss -H -tunap  (output to the mod)"`) {
			t.Errorf("%s:\n%s", name, &out)
		}
	}
	// And on again, from an entry approved without it.
	h.write("mods/sockets/mod.toml", strings.Replace(sockets, "output  = true\n", "", 1))
	h.approve("sockets")
	h.write("mods/sockets/mod.toml", sockets)
	_, m3, old, _ := h.State("sockets")
	out.Reset()
	if it := Review(&out, m3, old); !it[0].New || !strings.Contains(out.String(), "NEW  root    sockets, run as root:") {
		t.Errorf("on again:\n%s", &out)
	}
}
