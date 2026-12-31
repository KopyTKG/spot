package disabled

import "testing"

func TestSet(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if Is(Mod, "a") {
		t.Fatal("off before anything was said")
	}
	for _, step := range []struct {
		kind, name string
		off        bool
	}{{Mod, "a", true}, {Widget, "/x/w.toml", true}, {Mod, "a", false}} {
		if err := Set(step.kind, step.name, step.off); err != nil {
			t.Fatal(err)
		}
	}
	if Is(Mod, "a") || !Is(Widget, "/x/w.toml") || Is(Mod, "/x/w.toml") {
		t.Fatal("the list is not what was said")
	}
}
