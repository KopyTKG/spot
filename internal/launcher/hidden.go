package launcher

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// An application switched off in the app center, or removed from a launcher, is
// a line in this list. Nothing is uninstalled and no .desktop file changes, and
// one installed later is shown. It is data, not configuration: it does not lie
// among the configs a setup approves.

// HiddenPath is $XDG_DATA_HOME/spot/hidden-apps: desktop ids, one a line.
func HiddenPath(env func(string) string, home string) string {
	dir := env("XDG_DATA_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".local/share")
	}
	return filepath.Join(dir, "spot", "hidden-apps")
}

func readHidden(path string) map[string]bool {
	off := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		return off
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			off[line] = true
		}
	}
	return off
}

// Manage makes the list the app center: every application, shown in the
// launcher or not.
func (r *Results) Manage() {
	r.managing, r.frec, r.open = true, nil, nil
}

// Hideable reports whether applications can be removed from this list.
func (r *Results) Hideable() bool { return r.hidden != "" }

// Shown reports whether the launcher shows the application.
func (r *Results) Shown(id string) bool { return !r.off[id] }

// SetShown switches an application on or off in the launcher.
func (r *Results) SetShown(id string, shown bool) error {
	if r.hidden == "" {
		return nil
	}
	off := readHidden(r.hidden) // another dialog may have written meanwhile
	if shown {
		delete(off, id)
	} else {
		off[id] = true
	}
	if err := os.MkdirAll(filepath.Dir(r.hidden), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(r.hidden), "hidden-apps-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already after the rename
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(off)) {
		b.WriteString(k + "\n")
	}
	_, err = f.WriteString(b.String())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), r.hidden)
	}
	if err == nil {
		r.off = off
	}
	return err
}

// Lines ranks anew for query, after what is shown has changed.
func (r *Results) Lines(query string) []string { return r.lines(query) }

// AllRemoved reports whether the list is empty because every application was
// removed from it.
func (r *Results) AllRemoved() bool {
	return !r.managing && len(r.apps) > 0 && !slices.ContainsFunc(r.apps, func(e *AppEntry) bool { return !r.off[e.ID] })
}
