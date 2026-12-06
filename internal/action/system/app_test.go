package system

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// app.launch starts only a listed entry, found where desktop entries are, by
// uwsm-app when there is one and gio else; never while a mod may write it or
// what chooses what starts (#69).
func TestAppLaunchStartsTheListedEntryOnly(t *testing.T) {
	h := home(t)
	dir, log := fakes(t)
	sys := filepath.Join(h, "sys")
	t.Setenv("XDG_DATA_DIRS", sys)
	entry := func(root, id string) string {
		p := filepath.Join(root, "applications", id)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("[Desktop Entry]\nType=Application\nName=X\nExec=x\n"), 0o644)
		return p
	}
	sysFirefox := entry(sys, "firefox.desktop")
	os.Link(filepath.Join(dir, wpctl), filepath.Join(dir, gio)) // the fake programs are one script
	m := mod(map[string]map[string]string{"app": {"firefox.desktop": "open the browser", "gone.desktop": "x", "firefox": "no suffix"}})

	for _, c := range []struct {
		from action.Asker
		args map[string]any
		want string
	}{
		{m, map[string]any{"app": "chromium.desktop"}, "chromium.desktop"},      // not listed
		{m, map[string]any{"app": "firefox"}, "ends in .desktop"},               // listed, not an entry's id
		{m, map[string]any{"app": "gone.desktop"}, "no desktop entry"},          // listed, nowhere
		{m, map[string]any{"app": "../../x.desktop"}, "app"},                    // no name
		{m, map[string]any{}, "app"},                                            // nothing
		{mod(nil), map[string]any{"app": "firefox.desktop"}, "firefox.desktop"}, // no grant
	} {
		if _, err := do(c.from, "app.launch", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	// Not while a mod may write the entry, the folders of entries, or what
	// chooses what xdg-open starts.
	for _, w := range []string{sys, filepath.Join(h, ".local/share/applications"), filepath.Join(h, ".config")} {
		mayWrite(t, w)
		if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("a mod may write %s: %v", w, err)
		}
	}
	Writable = nil
	if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err == nil {
		t.Error("started, what mods may write unknown")
	}
	if l := log(); l != nil {
		t.Fatalf("ran %q", l)
	}

	// No uwsm-app: gio launches the file.
	mayWrite(t, filepath.Join(h, "elsewhere"))
	if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err != nil {
		t.Fatal(err)
	}
	if got, want := waitFor(t, log, 1), []string{line(dir, gio, "launch", sysFirefox)}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	// Yours comes before the system's; uwsm-app starts it by its id.
	entry(filepath.Join(h, ".local/share"), "firefox.desktop")
	os.Link(filepath.Join(dir, wpctl), filepath.Join(dir, uwsmApp))
	if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err != nil {
		t.Fatal(err)
	}
	if got := waitFor(t, log, 2); got[1] != line(dir, uwsmApp, "--", "firefox.desktop") {
		t.Errorf("ran %q", got)
	}
	// A config needs no grant, but is refused while a mod may write it too.
	if _, err := do(action.Asker{Config: true}, "app.launch", map[string]any{"app": "firefox.desktop"}); err != nil {
		t.Errorf("a config: %v", err)
	}
	waitFor(t, log, 3) // started, before the folder it logs to goes
	mayWrite(t, sys)
	if _, err := do(action.Asker{Config: true}, "app.launch", map[string]any{"app": "firefox.desktop"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("a config, a mod may write the entry: %v", err)
	}
}
