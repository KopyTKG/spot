// Package disabled is the list of widgets and mods switched off (#100). It is
// spot's own state and no configuration: it does not lie among the files a setup
// approves, so flipping a switch blocks nothing. Being listed only ever takes
// away: what is enabled again still has to be approved.
package disabled

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// The kinds of what can be switched off. A widget is named by the resolved path
// of its config, a mod by its name.
const (
	Widget = "widget"
	Mod    = "mod"
)

// Path is $XDG_DATA_HOME/spot/disabled: "<kind> <name>", one a line.
func Path() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "spot", "disabled")
}

// Resolve is how a widget's config is named in the list.
func Resolve(cfgPath string) string {
	if real, err := filepath.EvalSymlinks(cfgPath); err == nil {
		return real
	}
	return cfgPath
}

func read(path string) (map[string]bool, error) {
	off := map[string]bool{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return off, nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			off[line] = true
		}
	}
	return off, err
}

// entry is the list's line for it. A file name may hold a line break, which is
// then written quoted: a widget is a full path and a mod's name is plain, so
// neither is taken for the other.
func entry(kind, name string) string {
	if strings.Contains(name, "\n") {
		name = strconv.Quote(name)
	}
	return kind + " " + name
}

// Is reports whether the widget or mod is switched off.
func Is(kind, name string) bool {
	if kind == Widget {
		name = Resolve(name)
	}
	off, _ := read(Path())
	return off[entry(kind, name)]
}

// Set switches it off, or on again.
func Set(kind, name string, off bool) error {
	path := Path()
	if path == "" {
		return errors.New("no home directory to keep the list in")
	}
	if kind == Widget {
		name = Resolve(name)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Read and written by one at a time, or one change undoes another.
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close() // unlocks
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	list, err := read(path)
	if err != nil {
		return err
	}
	if off {
		list[entry(kind, name)] = true
	} else {
		delete(list, entry(kind, name))
	}
	f, err := os.CreateTemp(filepath.Dir(path), "disabled-*.tmp")
	if err != nil {
		return err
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
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
