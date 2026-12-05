package approval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A write that reaches spot's own folders would be approved and then never
// load: it is refused before anything is typed, as spot's own folders are
// where the store says, and where the daemon's environment does (#36).
func TestAGrantThatCanNeverWorkIsNotApprovable(t *testing.T) {
	h := newHome(t)
	other := filepath.Join(h.Home, "elsewhere")
	for _, d := range []string{".config/spot", ".local/state/spot/x", "elsewhere/spot", "notes"} {
		if err := os.MkdirAll(filepath.Join(h.Home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		write  string
		getenv func(string) string
		want   string
	}{
		{"~/.config/spot", nil, "/.config/spot, which no mod may write"},
		{"~/.config", nil, "/.config/spot, which no mod may write"},
		{"~/.local/state/spot/x", nil, "/.local/state/spot, which no mod may write"},
		{other + "/spot", func(n string) string {
			if n == "XDG_CONFIG_HOME" {
				return other
			}
			return ""
		}, "elsewhere/spot, which no mod may write"},
		{"~/notes", nil, ""},
	} {
		h.write("mods/w/init.lua", "return {}\n")
		h.write("mods/w/mod.toml", "[permissions.write]\n\""+c.write+"\"='keep'\n")
		m, err := h.Read("w")
		if err != nil {
			t.Fatal(err)
		}
		err = h.Grantable(m, c.getenv, nil)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("write %s: %v, want %q", c.write, err, c.want)
		}
	}
}
