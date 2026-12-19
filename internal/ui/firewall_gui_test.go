//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// The dialogs of the firewall example show what its mod gives and ask it for
// what its requests take.
func TestTheFirewallDialogs(t *testing.T) {
	toml := func(name string) string {
		b, err := os.ReadFile(filepath.Join("../../examples/mods/firewall", name))
		if err != nil {
			t.Fatal(err)
		}
		if w := config.UnknownKeys(b); len(w) != 0 {
			t.Errorf("%s: %v", name, w)
		}
		return string(b)
	}
	m := &fakeMods{values: map[string]string{"firewall.on": "true", "firewall.policy": `"in dropped, out allowed"`,
		"firewall.rules": `[{"label":"r","key":"allow in tcp any any 22","cells":["allow","in","22","tcp","any","ssh"]}]`}}
	d, _ := jobDialog(t, toml("firewall.toml"), m)
	waitFor(t, "the state", func() bool {
		sw := gtk.BaseWidget(widgetByClass(d.root, "spot-switch-switch"))
		return sw.HasCSSClass("spot-on") && infoShown(d) == "in dropped, out allowed"
	})
	if lines, _, _ := listLines(t, d); len(lines) != 1 || !strings.Contains(lines[0], "ssh") {
		t.Errorf("rules %q", lines)
	}
	if errorShown(d) != "" {
		t.Errorf("said %q", errorShown(d))
	}

	d, ended := jobDialog(t, toml("allow.toml"), m)
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 0 {
		t.Error("submitted without a port")
	}
	var fields []*gtk.Entry
	find[*gtk.Entry](d.root, &fields)
	fields[0].SetText("8000:8100")
	fields[1].SetText("192.0.2.0/24")
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the request", func() bool { return len(*ended) == 1 })
	if m.made() != "firewall.allow(8000:8100,tcp,192.0.2.0/24)" {
		t.Errorf("made %q", m.made())
	}
}
