package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// app: start an application by its desktop entry, as the launcher does, for
// "focus it if it is open, else start it" (#69). [permissions.app] lists the
// entries by their id, "chromium.desktop"; the mod names one, nothing else.
// What runs is what the entry's Exec says, outside the sandbox: dangerous. It
// is refused while a mod may write the entry, or any folder of desktop entries
// or what else chooses what starts (desktopNotReached): else a mod could put
// an entry of its own in the place of the one approved. A config's menu entry
// may name it too, with no permission, and is refused the same way.
//
// The entry is started through uwsm-app, which gives it a scope of its own as
// any app of the session, when it is installed; else by glib's gio launch.
func init() {
	action.Register(action.Spec{
		Do: "app.launch", Kind: "app", Target: "app", Params: []action.Param{
			{Name: "app", Type: action.Name, About: "a desktop entry's id as listed: \"chromium.desktop\""},
		},
		Static: func(v map[string]any) error {
			if id, _ := v["app"].(string); !strings.HasSuffix(id, ".desktop") || id == ".desktop" {
				return fmt.Errorf("%q: a desktop entry's id ends in .desktop", id)
			}
			return nil
		},
		Dangerous: "starts this app as its desktop entry says, outside the sandbox",
		About:     "start an app by its desktop entry, as the launcher does",
	}, func(_ context.Context, c action.Checked) (any, error) {
		id := c.Values["app"].(string)
		path, err := desktopEntry(id)
		if err != nil {
			return nil, err
		}
		// A config's too: any approved mod could plant what it starts.
		folders, err := writable(c.Asker)
		if err != nil {
			return nil, fmt.Errorf("app.launch %s: %w", id, err)
		}
		if err := notWritable(folders, "the desktop entry", path); err != nil {
			return nil, fmt.Errorf("app.launch %s: %w", id, err)
		}
		if err := desktopNotReached(folders); err != nil {
			return nil, fmt.Errorf("app.launch %s: %w", id, err)
		}
		if _, err := os.Stat(filepath.Join(binDir, uwsmApp)); err == nil {
			return nil, start(uwsmApp, "uwsm", "--", id)
		}
		return nil, start(gio, "glib2", "launch", path)
	})
}

// desktopEntry is the file of a desktop entry's id: the first of the folders
// of desktop entries that has it, yours before the system's, as the launcher
// and uwsm find it. An entry in a folder below (kde/foo.desktop, id
// kde-foo.desktop) is not looked for.
func desktopEntry(id string) (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(os.Getenv("HOME"), ".local/share")
	}
	dirs := append([]string{data}, list("XDG_DATA_DIRS", "/usr/local/share:/usr/share")...)
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			continue
		}
		p := filepath.Join(d, "applications", id)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", errors.New("app.launch: there is no desktop entry " + id)
}
