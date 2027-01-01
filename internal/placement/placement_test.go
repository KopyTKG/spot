package placement

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/KopyTKG/spot/internal/config"
)

func TestWords(t *testing.T) {
	got, err := Workspaces([]string{"web", "10", "2", "06", "2", "special:pad"})
	if want := []string{"2", "6", "10", "special:pad", "web"}; err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	if got, err := Workspaces([]string{All}); err != nil || got == nil || len(got) != 0 {
		t.Fatal("all:", got, err)
	}
	for _, bad := range [][]string{{""}, {"a b"}, {"-1"}, {"0"}, {"x\n"}, {"1", All}, {`"; x`}} {
		if got, err := Workspaces(bad); err == nil {
			t.Errorf("%q was taken: %q", bad, got)
		}
	}
	if m, err := Monitor(Any); err != nil || m != "" {
		t.Fatal(m, err)
	}
	if m, err := Monitor("DP-1"); err != nil || m != "DP-1" {
		t.Fatal(m, err)
	}
	if _, err := Monitor("a b"); err == nil {
		t.Fatal("a monitor with a space")
	}
}

// What is said stands over the config, field by field, until it is reset.
func TestPlace(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	monitor := "DP-2"
	if err := Set("/x/a.toml", Place{Workspaces: &[]string{"6"}}); err != nil {
		t.Fatal(err)
	}
	if err := Set("/x/a.toml", Place{Monitor: &monitor}); err != nil {
		t.Fatal(err)
	}
	c := &config.Config{Workspace: int64(1), Monitor: "DP-1"}
	Of("/x/a.toml").Apply(c)
	if c.Monitor != "DP-2" || !slices.Equal(c.Workspaces(), []string{"6"}) || !Of("/x/b.toml").None() {
		t.Fatal(c.Monitor, c.Workspaces())
	}
	// Every workspace is not the config's.
	if err := Set("/x/a.toml", Place{Workspaces: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	c = &config.Config{Workspace: int64(1)}
	Of("/x/a.toml").Apply(c)
	if c.Workspace != nil {
		t.Fatal(c.Workspace)
	}
	if err := Reset("/x/a.toml"); err != nil || !Of("/x/a.toml").None() {
		t.Fatal(err)
	}
}

// A file written by hand brings in no odd names, and a broken one is kept.
func TestPlaceBadFile(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if err := Set("/x/a.toml", Place{Workspaces: &[]string{"6"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(`{"/x/a.toml":{"workspaces":["a b"],"monitor":"$(x)"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := Of("/x/a.toml"); !p.None() {
		t.Fatal(p)
	}
	os.WriteFile(Path(), []byte("{"), 0o600)
	if err := Reset("/x/a.toml"); err == nil || !strings.Contains(err.Error(), "placement.json") {
		t.Fatal(err)
	}
}

func TestPlaceAtOnce(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var all sync.WaitGroup
	for i := range 40 {
		all.Go(func() {
			if err := Set("/x/"+strconv.Itoa(i), Place{Workspaces: &[]string{"1"}}); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	for i := range 40 {
		if Of("/x/" + strconv.Itoa(i)).None() {
			t.Fatal("lost:", i)
		}
	}
}
