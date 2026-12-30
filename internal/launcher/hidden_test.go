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
