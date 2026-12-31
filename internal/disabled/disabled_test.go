package disabled

import (
	"strconv"
	"sync"
	"testing"
)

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

// Many switching at once lose nothing, and a name with a line break is one name.
func TestSetAtOnce(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var all sync.WaitGroup
	for i := range 40 {
		all.Go(func() {
			if err := Set(Mod, strconv.Itoa(i), true); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	for i := range 40 {
		if !Is(Mod, strconv.Itoa(i)) {
			t.Fatal("lost:", i)
		}
	}
	name := "/x/two\nlines.toml"
	if err := Set(Widget, name, true); err != nil || !Is(Widget, name) || Is(Widget, "/x/two") || !Is(Mod, "0") {
		t.Fatal("a name with a line break:", err)
	}
}
