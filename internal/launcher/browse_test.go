package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KopyTKG/spot/internal/config"
)

// The browser puts every application in one category, and keeps what the user
// says of them (#107).
func TestBrowse(t *testing.T) {
	data := t.TempDir()
	apps := filepath.Join(data, "applications")
	os.MkdirAll(apps, 0o700)
	for name, cats := range map[string]string{
		"Alpha": "Network;WebBrowser;", "Beta": "Network;Game;", "Gamma": "", "Delta": "Utility;System;",
	} {
		os.WriteFile(filepath.Join(apps, name+".desktop"),
			[]byte("[Desktop Entry]\nType=Application\nName="+name+"\nExec=true\nCategories="+cats+"\n"), 0o600)
	}
	env := func(k string) string {
		if k == "XDG_DATA_HOME" {
			return data
		}
		return ""
	}
	off := false
	open := func() *Results {
		return NewResults(&config.AppsConfig{Paths: []string{apps}, Frecency: &off, MaxResults: 2}, nil, env, data)
	}
	groups := func(r *Results) string {
		var out []string
		for _, g := range r.Groups() {
			var names []string
			for _, e := range g.Apps {
				names = append(names, e.Name)
			}
			out = append(out, g.Name+":"+strings.Join(names, ","))
		}
		return strings.Join(out, " ")
	}
	lines := func(r *Results) string { return strings.Join(r.StartLines(), " ") }
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	r := open()
	check("from the .desktop files", groups(r), "Games:Beta Internet:Alpha System:Delta Other:Gamma")
	must(r.MoveTo(r.EntryByID("Gamma"), "Games"))
	check("moved", groups(open()), "Games:Beta,Gamma Internet:Alpha System:Delta")
	must(r.MoveTo(r.EntryByID("Gamma"), "Other"))
	check("moved back is not kept", strings.TrimSpace(read(t, data, "app-categories")), "")

	// Pinned ones lead the launcher, past max_results too.
	must(r.SetPinned("Gamma", true))
	check("pinned", lines(open()), "Gamma Alpha")
	must(r.SetShown("Gamma", false))
	check("removed from the launcher unpins", read(t, data, "pinned-apps"), "")

	must(r.SetShown("Gamma", true))
	must(r.Hide("Alpha"))
	check("hidden from the browser", groups(open()), "Games:Beta System:Delta Other:Gamma")
	check("and the launcher", lines(open()), "Beta Delta")

	// Where only picked ones are shown, the browser still has all but the
	// hidden, and switching one on takes the hiding back.
	must(r.SetPickOnly(true))
	check("picking, browser", groups(open()), "Games:Beta System:Delta Other:Gamma")
	must(r.SetPinned("Alpha", true))
	check("pinning picks", strings.TrimSpace(read(t, data, "picked-apps")), "Alpha")
	check("and unhides", strings.TrimSpace(read(t, data, "hidden-apps")), "")
	check("launcher", lines(open()), "Alpha")
}

func read(t *testing.T, data, name string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(data, "spot", name))
	return string(b)
}
