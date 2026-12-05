package system

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// What xdg-open and xdg-terminal-exec read to choose the program they start,
// and what the programs they choose read to choose what they run. A mod that
// may write any of it could make open.url or terminal.open start a program of
// its own; so both are refused while one may.
//
//   - files are folders whose files directly in them are read: refused when
//     a mod may write the folder or above it, or when one of the lists in it
//     (mimeapps.list, xdg-terminals.list, their desktops' variants) is a link
//     to a file a mod may write. $XDG_CONFIG_HOME holds them; so do the
//     folders of $XDG_CONFIG_DIRS. $XDG_CACHE_HOME/xdg-terminal-exec is a file
//     that holds a whole command line (spot runs xdg-terminal-exec with its
//     cache off, still).
//   - trees are folders read with all below them: refused when a mod may
//     write in them or above them, or when what lies in them, one level
//     down, is a link to what a mod may write. Desktop entries and their
//     mimeapps.list, xdg-terminal-exec's lists, the MIME database, and the
//     configuration of the usual terminals and browsers, which can set what
//     they run and its environment.
//
// Both as the approvals and as the daemon's environment place them. Not every
// terminal or browser is known here: one whose configuration lies elsewhere,
// in a folder a mod may write, is not seen. Best effort: see Writable.
func desktopDirs() (files, trees []string) {
	for _, v := range both() {
		config, data, cache, home := v["XDG_CONFIG_HOME"], v["XDG_DATA_HOME"], v["XDG_CACHE_HOME"], v["HOME"]
		files = append(files, config, filepath.Join(cache, "xdg-terminal-exec"))
		trees = append(trees, filepath.Join(data, "applications"), filepath.Join(data, "xdg-terminal-exec"),
			filepath.Join(data, "mime"), filepath.Join(data, "konsole"))
		for _, d := range []string{"xdg-terminal-exec", "kitty", "foot", "alacritty", "wezterm", "ghostty", "xfce4", "dconf",
			"chromium", "google-chrome", "BraveSoftware", "vivaldi", "microsoft-edge", "qutebrowser"} {
			trees = append(trees, filepath.Join(config, d))
		}
		for _, d := range []string{".mozilla", ".librewolf", ".zen", ".floorp", ".waterfox"} {
			trees = append(trees, filepath.Join(home, d))
		}
	}
	files = append(files, list("XDG_CONFIG_DIRS", "/etc/xdg")...)
	for _, d := range list("XDG_DATA_DIRS", "/usr/local/share:/usr/share") {
		trees = append(trees, filepath.Join(d, "applications"), filepath.Join(d, "xdg-terminal-exec"), filepath.Join(d, "mime"))
	}
	return clean(files), clean(trees)
}

// lists are the files of a folder of files that choose the program.
var lists = []string{"*mimeapps.list", "*xdg-terminals.list"}

// list is a variable that lists folders, or its default.
func list(name, def string) []string {
	v := os.Getenv(name)
	if v == "" {
		v = def
	}
	return strings.Split(v, ":")
}

// clean keeps the full paths of dirs, cleaned, each once.
func clean(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		if filepath.IsAbs(d) && !slices.Contains(out, filepath.Clean(d)) {
			out = append(out, filepath.Clean(d))
		}
	}
	return out
}

// desktopNotReached refuses while a mod may write what chooses the program
// xdg-open or xdg-terminal-exec starts.
func desktopNotReached(folders []string) error {
	if len(folders) == 0 {
		return nil
	}
	const what = "what chooses the program started,"
	files, trees := desktopDirs()
	for _, f := range files {
		if err := notWritable(folders, what, f); err != nil {
			return err
		}
		for _, pattern := range lists {
			matches, _ := filepath.Glob(filepath.Join(f, pattern))
			for _, m := range matches {
				if err := notWritable(folders, what, m); err != nil {
					return err
				}
			}
		}
	}
	for _, t := range trees {
		if err := notReached(folders, what, t); err != nil {
			return err
		}
		entries, _ := os.ReadDir(t)
		for _, e := range entries {
			if err := notWritable(folders, what, filepath.Join(t, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
