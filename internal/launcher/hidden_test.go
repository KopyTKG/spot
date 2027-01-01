package launcher

import (
	"slices"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func TestHidden(t *testing.T) {
	data := t.TempDir()
	env := func(k string) string {
		if k == "XDG_DATA_HOME" {
			return data
		}
		return ""
	}
	list := func(c *config.AppsConfig) *Results {
		r := NewResults(c, nil, env, data)
		r.apps = []*AppEntry{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta"}}
		return r
	}
	off := false
	c := &config.AppsConfig{Frecency: &off}
	r := list(c)
	if err := r.SetShown("a", false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		r    *Results
		want []string
	}{
		{"launcher", list(c), []string{"Beta"}},
		{"open with", list(&config.AppsConfig{Rank: "mime", Frecency: &off}), []string{"Alpha", "Beta"}},
		{"hideable = false", list(&config.AppsConfig{Hideable: &off, Frecency: &off}), []string{"Alpha", "Beta"}},
	} {
		if got := tc.r.Lines(""); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	m := list(c)
	m.Manage()
	if got := m.Lines(""); len(got) != 2 || m.Shown("a") {
		t.Errorf("app center: %q, a shown %v", got, m.Shown("a"))
	}
	if err := m.SetShown("a", true); err != nil {
		t.Fatal(err)
	}
	if got := list(c).Lines(""); len(got) != 2 {
		t.Errorf("switched on again: %q", got)
	}
}

// Picking shows only what is picked, keeps the other list, and marks in the app
// center what was installed since it was last open (#104).
func TestPicked(t *testing.T) {
	data := t.TempDir()
	env := func(k string) string {
		if k == "XDG_DATA_HOME" {
			return data
		}
		return ""
	}
	off := false
	c := &config.AppsConfig{Frecency: &off}
	apps := []*AppEntry{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta"}, {ID: "c", Name: "Gamma"}}
	list := func(c *config.AppsConfig) *Results {
		r := NewResults(c, nil, env, data)
		r.apps = apps
		return r
	}
	center := func() *Results {
		r := list(c)
		r.Manage()
		return r
	}
	want := func(what string, r *Results, query string, names ...string) {
		t.Helper()
		if got := r.Lines(query); !slices.Equal(got, names) {
			t.Errorf("%s: %q, want %q", what, got, names)
		}
	}

	m := center()
	if err := m.SetShown("c", false); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPickOnly(true); err != nil {
		t.Fatal(err)
	}
	if !m.NonePicked() || m.On("a") || !m.Shown("a") {
		t.Error("nothing picked:", m.NonePicked(), m.On("a"), m.Shown("a"))
	}
	want("nothing picked changes nothing", list(c), "", "Alpha", "Beta", "Gamma")
	if err := m.SetShown("b", true); err != nil {
		t.Fatal(err)
	}
	want("picked only", list(c), "", "Beta")
	want("a search finds no other", list(c), "alpha")
	want("open with", list(&config.AppsConfig{Rank: "mime", Frecency: &off}), "", "Alpha", "Beta", "Gamma")

	apps = append(apps, &AppEntry{ID: "z", Name: "Zeta"})
	m = center()
	want("new first", m, "", "Zeta", "Alpha", "Beta", "Gamma")
	if !m.IsNew("z") || m.IsNew("a") || m.On("z") {
		t.Error("new:", m.IsNew("z"), m.IsNew("a"), m.On("z"))
	}
	if center().IsNew("z") {
		t.Error("new a second time")
	}

	m = center()
	if err := m.SetPickOnly(false); err != nil {
		t.Fatal(err)
	}
	want("switched back", list(c), "", "Alpha", "Beta", "Zeta")
	if err := m.SetPickOnly(true); err != nil {
		t.Fatal(err)
	}
	want("both lists kept", list(c), "", "Beta")
	if list(c).Removable() {
		t.Error("the last picked one can be removed")
	}
	w := list(c)
	if w.Reread() {
		t.Error("read anew, and changed by no one")
	}
	if err := center().SetShown("a", true); err != nil {
		t.Fatal(err)
	}
	if !w.Reread() || !w.Removable() || w.NoneInstalled() {
		t.Error("what another picked:", w.Removable(), w.NoneInstalled())
	}
	if err := center().SetShown("a", false); err != nil {
		t.Fatal(err)
	}
	apps = []*AppEntry{{ID: "#hash", Name: "Hash"}, {ID: " lead", Name: "Lead"}}
	m = center()
	for _, e := range apps {
		if err := m.SetShown(e.ID, true); err != nil {
			t.Fatal(err)
		}
		if !list(c).On(e.ID) {
			t.Errorf("%q is not kept", e.ID)
		}
		if center().IsNew(e.ID) {
			t.Errorf("%q is new again", e.ID)
		}
	}
	apps = []*AppEntry{{ID: "a", Name: "Alpha"}} // the picked ones are uninstalled
	if r := list(c); !r.AllRemoved() || !r.NoneInstalled() {
		t.Error("nothing to show is not said")
	}
}
