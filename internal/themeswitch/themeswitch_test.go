package themeswitch

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KopyTKG/spot/internal/theme"
)

// A switch from what draws does not wait for the hook; the command line does
// (#102). One test: daemon.toml is read once in a process.
func TestStartDoesNotWaitForTheHook(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	ran := filepath.Join(dir, "ran")
	toml := "theme_hook = 'sleep 1; echo \"$SPOT_THEME\" >> " + ran + "'\n"
	if err := os.MkdirAll(filepath.Join(dir, "spot"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spot", "daemon.toml"), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	said := func() string {
		b, _ := os.ReadFile(ran)
		return string(b)
	}

	start := time.Now()
	if err := Start("paper"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 500*time.Millisecond || theme.Current() != "paper" || said() != "" {
		t.Fatalf("Start took %v, theme %q, hook %q", took, theme.Current(), said())
	}
	for end := time.Now().Add(5 * time.Second); said() == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the hook did not run")
		}
	}
	if err := To("ember"); err != nil {
		t.Fatal(err)
	}
	if got := said(); got != "paper\nember\n" {
		t.Errorf("hook said %q", got)
	}
}
