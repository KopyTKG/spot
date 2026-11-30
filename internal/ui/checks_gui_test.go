//go:build gui

package ui

import (
	"os"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func openChecks(t *testing.T, toml string) (*openMenu, *gtk.SearchEntry) {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Items {
		if cfg.Items[i].Stdin {
			cfg.Items[i].Options = []string{"alpha", "beta", "gamma", "delta"}
		}
	}
	d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
	m := &openMenu{t: t, d: d}
	d.finish = func(r result) { m.ended = append(m.ended, r) }
	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](d.root, &s)
	return m, s[0]
}

func summary(m *openMenu) string {
	var labels []*gtk.Label
	find[*gtk.Label](m.d.root, &labels)
	for _, l := range labels {
		if l.HasCSSClass("spot-checked") && l.Visible() {
			return l.Text()
		}
	}
	return ""
}

func settle(d time.Duration) {
	end := time.Now().Add(d)
	pump(func() bool { return time.Now().After(end) })
}

const checkList = "[[items]]\ntype='list'\nid='l'\nstdin=true\ncheck=true\nmatch='smart'\n[submit]\nstdout='{l}'\n"

func TestTicksSurviveSearching(t *testing.T) {
	m, search := openChecks(t, checkList)
	press := func(k uint) bool { return m.d.onKey(k, 0, nil) }
	press(gdk.KEY_Tab) // alpha, and on to beta
	if summary(m) != "1 ticked: alpha" {
		t.Fatalf("%q", summary(m))
	}
	search.SetText("gam")
	settle(400 * time.Millisecond)
	press(gdk.KEY_Tab) // gamma, with alpha out of sight
	search.SetText("")
	settle(400 * time.Millisecond)
	if summary(m) != "2 ticked: alpha, gamma" {
		t.Errorf("%q", summary(m))
	}
	press(gdk.KEY_Down)
	press(gdk.KEY_space)
	press(gdk.KEY_space) // ticked and unticked again
	press(gdk.KEY_Return)
	if len(m.ended) != 1 || m.d.out.String() != "alpha\ngamma\n" {
		t.Errorf("%v %q", m.ended, m.d.out.String())
	}
}

func TestNothingTickedMeansTheSelectedRow(t *testing.T) {
	m, search := openChecks(t, checkList)
	m.d.onKey(gdk.KEY_Down, 0, nil)
	search.SetText("x ")
	// With something typed, Space belongs to the search.
	if m.d.onKey(gdk.KEY_space, 0, search) {
		t.Error("Space was taken from the search")
	}
	search.SetText("")
	settle(400 * time.Millisecond)
	m.d.onKey(gdk.KEY_Down, 0, nil)
	m.d.onKey(gdk.KEY_Return, 0, nil)
	if got := m.d.out.String(); got != "beta\n" || summary(m) != "" {
		t.Errorf("%q %q", got, summary(m))
	}
}

// Rows of a launcher source: ticked in one search, kept through the next, and
// all handed to activate.
func TestTickSourceRows(t *testing.T) {
	out := t.TempDir() + "/out"
	toml := "[[items]]\ntype='apps'\nid='p'\ncheck=true\n[apps]\npaths=['/nonexistent']\n[[sources]]\nname='s'\ndefault=true\nexec='printf \"%s-one\\t%s1\\n%s-two\\t%s2\\n\" {query} {query} {query} {query}'\nactivate='printf \"[%s]\" {value} > " + out + "'\n"
	m, search := openChecks(t, toml)
	type_ := func(q string) {
		search.SetText(q)
		settle(900 * time.Millisecond)
	}
	type_("aa")
	m.d.onKey(gdk.KEY_Tab, 0, nil) // aa1
	type_("bb")
	m.d.onKey(gdk.KEY_Down, 0, nil)
	m.d.onKey(gdk.KEY_Tab, 0, nil) // bb2
	if got := summary(m); got != "2 ticked: aa1, bb2" {
		t.Fatalf("%q", got)
	}
	m.d.onKey(gdk.KEY_Return, 0, nil)
	if !pump(func() bool { b, _ := os.ReadFile(out); return string(b) == "[aa1][bb2]" }) {
		b, _ := os.ReadFile(out)
		t.Errorf("activate got %q", b)
	}
}
