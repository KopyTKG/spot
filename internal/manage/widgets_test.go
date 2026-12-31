package manage

import (
	"os"
	"path/filepath"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/disabled"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
	"gitlab.com/KopyTKG/spot/internal/widgetrun"
)

func TestWidgets(t *testing.T) {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(v, filepath.Join(d, v))
		os.MkdirAll(filepath.Join(d, v), 0o700)
	}
	config := filepath.Join(d, "XDG_CONFIG_HOME", "spot")
	s := approval.Store{Mods: d + "/mods", Records: d + "/approvals", Home: d, Config: config, Dir: d + "/state",
		Trust: rootonly.Check{Owner: os.Getuid(), Top: d}}
	write := func(rel, text string) {
		path := filepath.Join(config, rel)
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	item := "[[items]]\ntype = 'text'\nlabel = 'x'\n"
	write("clock.toml", "layer = 'bottom'\n"+item)
	write("side/bar.toml", "placement = 'reserve'\nanchor = 'left'\nworkspace = [1, 'web']\n"+item)
	write("menu.toml", item)

	all, err := Widgets(s)
	if err != nil || len(all) != 2 || all[0].Name != "bar" || all[1].Name != "clock" {
		t.Fatalf("%+v %v", all, err)
	}
	if w := all[0]; w.State != widgetrun.Off || !w.Enabled || w.Blocked || w.Placement != "reserve" || len(w.Workspaces) != 2 {
		t.Errorf("%+v", w)
	}

	disabled.Set(disabled.Widget, all[0].Path, true)
	widgetrun.Say(all[1].Path, widgetrun.Status{State: widgetrun.Failed, Reason: "why"})
	write("setup.toml", "covers = ['side']\n")
	all, err = Widgets(s)
	if err != nil {
		t.Fatal(err)
	}
	if all[0].Enabled || !all[0].Blocked || len(all[0].BlockedBy) != 1 {
		t.Errorf("%+v", all[0])
	}
	if all[1].State != widgetrun.Failed || all[1].Reason != "why" {
		t.Errorf("%+v", all[1])
	}
}
