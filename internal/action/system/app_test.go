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
// uwsm-app when there is one and gio else, giving either the file it checked;
// never while a mod may write the entry, what it runs, or what chooses what
// starts (#69).
func TestAppLaunchStartsTheListedEntryOnly(t *testing.T) {
	h := home(t)
	dir, log := fakes(t)
	os.Link(filepath.Join(dir, wpctl), filepath.Join(dir, gio)) // the fake programs are one script
	sys := filepath.Join(h, "sys")
	t.Setenv("XDG_DATA_DIRS", sys)
	t.Setenv("PATH", dir)
	entry := func(root, id, body string) string {
		p := filepath.Join(root, "applications", id)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("[Desktop Entry]\nType=Application\nName=X\n"+body), 0o644)
		return p
	}
	sysFirefox := entry(sys, "firefox.desktop", "Exec=htop --new-window %u\n")
	entry(sys, "hidden.desktop", "Exec=htop\nHidden=true\n")
	entry(sys, "link.desktop", "Exec=\"/usr/bin/env\" A=/x htop\n")
	m := mod(map[string]map[string]string{"app": {"firefox.desktop": "open the browser", "gone.desktop": "x", "firefox": "no suffix",
		"hidden.desktop": "x", "x.desktop:new": "action", "link.desktop": "x"}})

	for _, c := range []struct {
		from action.Asker
		args map[string]any
		want string
	}{
		{m, map[string]any{"app": "chromium.desktop"}, "chromium.desktop"},
		{m, map[string]any{"app": "firefox"}, "ending in .desktop"},
		{m, map[string]any{"app": "x.desktop:new"}, "ending in .desktop"},
		{m, map[string]any{"app": "gone.desktop"}, "no desktop entry"},
		{m, map[string]any{"app": "hidden.desktop"}, "Hidden"},
		{m, map[string]any{"app": "../../x.desktop"}, "plain"},
		{m, map[string]any{}, "app is needed"},
		{mod(nil), map[string]any{"app": "firefox.desktop"}, "firefox.desktop"},
	} {
		if _, err := do(c.from, "app.launch", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	// Not while a mod may write the entry, the program, a file it names,
	// the folders of entries, what D-Bus activates, or what chooses what
	// xdg-open starts.
	mine := filepath.Join(h, "mine")
	os.MkdirAll(mine, 0o755)
	os.Symlink(sysFirefox, filepath.Join(mine, "firefox.desktop"))
	os.MkdirAll(filepath.Join(h, ".local/share/applications"), 0o755)
	userLink := filepath.Join(h, ".local/share/applications/firefox.desktop")
	os.Symlink(filepath.Join(mine, "firefox.desktop"), userLink) // the entry: a link to what a mod may write
	mayWrite(t, mine)
	if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err == nil || !strings.Contains(err.Error(), "desktop entry") {
		t.Errorf("a linked entry a mod may write: %v", err)
	}
	os.Remove(userLink)
	for w, app := range map[string]string{
		sys: "firefox.desktop", dir: "firefox.desktop", "/x": "link.desktop",
		filepath.Join(h, ".local/share/applications"): "firefox.desktop", filepath.Join(h, ".config"): "firefox.desktop",
		filepath.Join(h, ".local/share/dbus-1"): "firefox.desktop",
	} {
		mayWrite(t, w)
		if _, err := do(m, "app.launch", map[string]any{"app": app}); err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("%s, a mod may write %s: %v", app, w, err)
		}
	}
	Writable = nil
	if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err == nil {
		t.Error("started, what mods may write unknown")
	}
	started := func() []string { return slices.Concat(ran(dir, log(), gio), ran(dir, log(), uwsmApp)) }
	if l := started(); l != nil {
		t.Fatalf("ran %q", l)
	}

	// No uwsm-app: gio launches the file.
	mayWrite(t, filepath.Join(h, "elsewhere"))
	if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err != nil {
		t.Fatal(err)
	}
	if got, want := waitFor(t, started, 1), []string{line(dir, gio, "launch", sysFirefox)}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	// Yours comes before the system's; uwsm-app gets the file checked.
	own := entry(filepath.Join(h, ".local/share"), "firefox.desktop", "Exec=htop\n")
	os.Link(filepath.Join(dir, wpctl), filepath.Join(dir, uwsmApp))
	if _, err := do(m, "app.launch", map[string]any{"app": "firefox.desktop"}); err != nil {
		t.Fatal(err)
	}
	if got := waitFor(t, started, 2); got[1] != line(dir, uwsmApp, "--", own) {
		t.Errorf("ran %q", got)
	}
	// A config needs no grant, but is refused while a mod may write it too.
	if _, err := do(action.Asker{Config: true}, "app.launch", map[string]any{"app": "firefox.desktop"}); err != nil {
		t.Errorf("a config: %v", err)
	}
	waitFor(t, started, 3) // started, before the folder it logs to goes
	mayWrite(t, filepath.Join(h, ".local/share/applications"))
	if _, err := do(action.Asker{Config: true}, "app.launch", map[string]any{"app": "firefox.desktop"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("a config, a mod may write the entry: %v", err)
	}
}

func TestExecWords(t *testing.T) {
	for exec, want := range map[string][]string{
		`firefox %u`:                        {"firefox"},
		`"/opt/My App/run" --x "a \"b\" c"`: {"/opt/My App/run", "--x", `a "b" c`},
		`env A=1  prog 100%%`:               {"env", "A=1", "prog", "100%"},
		`  `:                                nil,
		`"open`:                             nil,
	} {
		got, err := execWords(exec)
		if want == nil != (err != nil) || !slices.Equal(got, want) {
			t.Errorf("%q: %q %v, want %q", exec, got, err, want)
		}
	}
}
