package launcher

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// What the launcher shows is the user's own choice, made in one of two ways
// (#104): everything but what was switched off, or only what was picked. Each
// way has its list, kept while the other is in use. Nothing is uninstalled and
// no .desktop file changes. It is data, not configuration: it does not lie among
// the configs a setup approves.
//
// In $XDG_DATA_HOME/spot, desktop ids one a line:
//
//	hidden-apps  switched off, or removed from a launcher
//	picked-apps  picked
//	seen-apps    what the app center has shown, to mark what is new since
//	apps-mode    "picked" when only those are shown
//
// and what the app browser adds (browse.go).

// HiddenPath is $XDG_DATA_HOME/spot/hidden-apps: desktop ids, one a line.
func HiddenPath(env func(string) string, home string) string {
	dir := env("XDG_DATA_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".local/share")
	}
	return filepath.Join(dir, "spot", "hidden-apps")
}

// beside is a list that lies with hidden-apps.
func (r *Results) beside(name string) string { return filepath.Join(filepath.Dir(r.hidden), name) }

const (
	pickedList = "picked-apps"
	seenList   = "seen-apps"
	modeFile   = "apps-mode"
	modePicked = "picked"
)

// readList is the ids of a list; a file that is not there is an empty one.
func readList(path string) map[string]bool {
	off := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		return off
	}
	for _, line := range strings.Split(string(data), "\n") {
		// A comment is "#" and a space: a desktop id may itself start with
		// either, as its file's name does.
		line = strings.TrimRight(line, " \t\r")
		if line != "" && line != "#" && !strings.HasPrefix(line, "# ") && !strings.HasPrefix(line, "#\t") {
			off[line] = true
		}
	}
	return off
}

// readChoice reads how the user chooses, and both lists.
func (r *Results) readChoice() {
	r.off = readList(r.hidden)
	r.picked = readList(r.beside(pickedList))
	r.pickOnly = readList(r.beside(modeFile))[modePicked]
	r.readBrowsed()
}

// Manage makes the list the app center: every application, shown in the
// launcher or not. Where only picked ones are, those installed since it was
// last open are marked new.
func (r *Results) Manage() {
	r.managing, r.frec, r.open = true, nil, nil
	if !r.pickOnly {
		return
	}
	seen := readList(r.beside(seenList))
	if len(seen) > 0 {
		for _, e := range r.apps {
			if !seen[e.ID] {
				r.fresh[e.ID] = true
			}
		}
	}
	// Not to hand it on as an error: all it costs is a mark shown once more.
	_ = r.see(seen)
}

// see adds every application there is to those seen.
func (r *Results) see(seen map[string]bool) error {
	for _, e := range r.apps {
		seen[e.ID] = true
	}
	return writeList(r.beside(seenList), seen)
}

// IsNew reports whether the app center shows the application for the first time.
func (r *Results) IsNew(id string) bool { return r.fresh[id] }

// PickOnly reports whether the launcher shows only what was picked.
func (r *Results) PickOnly() bool { return r.pickOnly }

// NonePicked reports whether only picked applications would be shown, and none
// is picked: the launcher then shows them all.
func (r *Results) NonePicked() bool { return r.pickOnly && len(r.picked) == 0 }

// Reread reads the user's choice anew and reports whether another has changed
// it since: another dialog, the app center in another window, or an editor.
func (r *Results) Reread() bool {
	if r.hidden == "" {
		return false
	}
	off, picked, only, pinned, moved := r.off, r.picked, r.pickOnly, r.pinned, r.moved
	r.readChoice()
	return only != r.pickOnly || !maps.Equal(off, r.off) || !maps.Equal(picked, r.picked) ||
		!maps.Equal(pinned, r.pinned) || !maps.Equal(moved, r.moved)
}

// Removable reports whether a launcher can offer to remove an application.
// Where only picked ones are shown there must be another left: with nothing
// picked every application is shown, and removing would do nothing, or bring
// them all back.
func (r *Results) Removable() bool { return r.Hideable() && (!r.pickOnly || len(r.picked) > 1) }

// NoneInstalled reports whether applications are picked and not one of them is
// there, so that the launcher is empty.
func (r *Results) NoneInstalled() bool {
	return r.pickOnly && len(r.picked) > 0 && !slices.ContainsFunc(r.apps, func(e *AppEntry) bool { return r.picked[e.ID] })
}

// SetPickOnly changes which of the two ways the user chooses by. Both lists
// stay as they are.
func (r *Results) SetPickOnly(only bool) error {
	if r.hidden == "" {
		return nil
	}
	r.readChoice()
	if only == r.pickOnly {
		return nil
	}
	mode := map[string]bool{}
	if only {
		// What is here now is not news.
		if err := r.see(readList(r.beside(seenList))); err != nil {
			return err
		}
		mode[modePicked] = true
	}
	if err := writeList(r.beside(modeFile), mode); err != nil {
		return err
	}
	clear(r.fresh)
	r.readChoice()
	return nil
}

// Hideable reports whether applications can be removed from this list.
func (r *Results) Hideable() bool { return r.hidden != "" }

// Shown reports whether the launcher shows the application.
func (r *Results) Shown(id string) bool {
	if r.pickOnly {
		return len(r.picked) == 0 || r.picked[id]
	}
	return !r.off[id]
}

// On reports whether the application's switch in the app center is on.
func (r *Results) On(id string) bool {
	if r.pickOnly {
		return r.picked[id]
	}
	return !r.off[id]
}

// SetShown switches an application on or off in the launcher.
func (r *Results) SetShown(id string, shown bool) error {
	if r.hidden == "" {
		return nil
	}
	r.readChoice() // another dialog may have written meanwhile
	path, list, in := r.hidden, r.off, !shown
	if r.pickOnly {
		path, list, in = r.beside(pickedList), r.picked, shown
	}
	had := list[id]
	if in {
		list[id] = true
	} else {
		delete(list, id)
	}
	err := writeList(path, list)
	if err == nil && shown && r.pickOnly && r.off[id] {
		err = r.editList("hidden-apps", id, false)
		return err
	}
	if err == nil && !shown && r.pinned[id] {
		return r.editList(pinnedList, id, false)
	}
	if err != nil { // what is shown is what is written
		if had {
			list[id] = true
		} else {
			delete(list, id)
		}
	}
	return err
}

// writeList writes a list whole or not at all.
func writeList(path string, list map[string]bool) error {
	// Said of the list, not of the file it is written by way of.
	failed := func(err error) error {
		var at *fs.PathError
		var over *os.LinkError
		switch {
		case errors.As(err, &at):
			err = at.Err
		case errors.As(err, &over):
			err = over.Err
		}
		return fmt.Errorf("%s could not be saved: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return failed(err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp")
	if err != nil {
		return failed(err)
	}
	defer os.Remove(f.Name()) // gone already after the rename
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(list)) {
		b.WriteString(k + "\n")
	}
	_, err = f.WriteString(b.String())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return failed(err)
	}
	return nil
}

// Lines ranks anew for query, after what is shown has changed.
func (r *Results) Lines(query string) []string { return r.lines(query) }

// AllRemoved reports whether the list is empty because the user's choice leaves
// no application to show.
func (r *Results) AllRemoved() bool {
	return !r.managing && len(r.apps) > 0 && !slices.ContainsFunc(r.apps, func(e *AppEntry) bool { return r.Shown(e.ID) })
}
