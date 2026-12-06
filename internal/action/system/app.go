package system

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// app: start an application by its desktop entry, as the launcher does, for
// "focus it if it is open, else start it" (#69). [permissions.app] lists the
// entries by their id, "chromium.desktop"; the mod names one, nothing else.
// What runs is what the entry's Exec says, outside the sandbox: dangerous.
//
// It is refused while a mod may write what decides what runs: else a mod
// could put a program of its own in the place of the one approved. That is
// the entry file itself; the program its Exec names, and any file a word of
// it names, as terminal.open checks a command, a bare program along every
// folder of PATH up to where it is found; its TryExec and Path; the folders
// of desktop entries and what else chooses programs (desktopNotReached); and
// where the session bus and systemd find what an entry activated by D-Bus
// runs. A config's menu entry may name it too, with no permission, and is
// refused the same way: any approved mod could plant what it starts.
//
// The file checked is the file started: uwsm-app gets its full path (uwsm's
// own lookup by id reads other folders, with the service manager's
// environment), and with no uwsm, glib's gio launch does.
func init() {
	action.Register(action.Spec{
		Do: "app.launch", Kind: "app", Target: "app", Params: []action.Param{
			{Name: "app", Type: action.Name, About: "a desktop entry's id as listed: \"chromium.desktop\""},
		},
		Static: func(v map[string]any) error {
			if id, _ := v["app"].(string); !appID.MatchString(id) {
				return fmt.Errorf("%q: a desktop entry's id is letters, digits, _ . and -, ending in .desktop", id)
			}
			return nil
		},
		Dangerous: "starts this app as its desktop entry says, outside the sandbox",
		About:     "start an app by its desktop entry, as the launcher does",
	}, func(ctx context.Context, c action.Checked) (any, error) {
		id := c.Values["app"].(string)
		path, err := appLaunchable(ctx, c.Asker, id)
		if err != nil {
			return nil, fmt.Errorf("app.launch %s: %w", id, err)
		}
		if _, err := os.Stat(filepath.Join(binDir, uwsmApp)); err == nil {
			return nil, start(uwsmApp, "uwsm", "--", path)
		}
		return nil, start(gio, "glib2", "launch", path)
	})
}

// appID is a desktop entry's id as uwsm takes one: no : (an action), no /.
var appID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\.desktop$`)

// appLaunchable is the file of entry id, once nothing a mod may write
// decides what it runs.
func appLaunchable(ctx context.Context, a action.Asker, id string) (string, error) {
	path, e, err := desktopEntry(id)
	if err != nil {
		return "", err
	}
	folders, err := writable(a)
	if err != nil {
		return "", err
	}
	for _, hop := range linkHops(path) {
		if err := notWritable(folders, "the desktop entry", hop); err != nil {
			return "", err
		}
	}
	if err := desktopNotReached(folders); err != nil {
		return "", err
	}
	for _, v := range both() {
		if err := notReached(folders, "what D-Bus activates,", filepath.Join(v["XDG_DATA_HOME"], "dbus-1/services")); err != nil {
			return "", err
		}
	}
	for _, d := range list("XDG_DATA_DIRS", "/usr/local/share:/usr/share") {
		if filepath.IsAbs(d) {
			if err := notReached(folders, "what D-Bus activates,", filepath.Join(d, "dbus-1/services")); err != nil {
				return "", err
			}
		}
	}
	if err := unitDirsNotReached(ctx, folders); err != nil {
		return "", err
	}
	words, err := execWords(e["Exec"])
	if err != nil {
		return "", err
	}
	prog, err := execProgram(folders, words[0])
	if err != nil {
		return "", err
	}
	if err := notWritable(folders, "the program", prog); err != nil {
		return "", err
	}
	if t := e["TryExec"]; strings.HasPrefix(t, "/") {
		if err := notWritable(folders, "its TryExec", t); err != nil {
			return "", err
		}
	}
	dir := e["Path"]
	if dir != "" {
		if err := notWritable(folders, "the folder it runs in,", dir); err != nil {
			return "", err
		}
	}
	for _, w := range words[1:] {
		abs, rel := pathsIn(w)
		if dir != "" {
			for _, r := range rel {
				abs = append(abs, filepath.Join(dir, r))
			}
		}
		for _, p := range abs {
			if err := notWritable(folders, "the file", p); err != nil {
				return "", err
			}
		}
	}
	return path, nil
}

// linkHops are path and each link it leads through: a mod that may write a
// link in the middle of a chain may point it elsewhere, though neither end is
// its.
func linkHops(path string) []string {
	hops := []string{path}
	for range 40 {
		to, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		path = to
		hops = append(hops, path)
	}
	return hops
}

// desktopEntry is the file of a desktop entry's id, and its [Desktop Entry]
// keys: the first of the folders of desktop entries that has it, yours before
// the system's. An entry in a folder below (kde/foo.desktop, id
// kde-foo.desktop) is not looked for; one that is Hidden is deleted, and one
// that is not an application has nothing to start.
func desktopEntry(id string) (string, map[string]string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(os.Getenv("HOME"), ".local/share")
	}
	for _, d := range append([]string{data}, list("XDG_DATA_DIRS", "/usr/local/share:/usr/share")...) {
		if !filepath.IsAbs(d) {
			continue
		}
		p := filepath.Join(d, "applications", id)
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		e, err := entryKeys(p)
		if err != nil {
			return "", nil, err
		}
		switch {
		case e["Hidden"] == "true":
			return "", nil, errors.New("its desktop entry " + p + " is Hidden: deleted")
		case e["Type"] != "Application" || e["Exec"] == "":
			return "", nil, errors.New("its desktop entry " + p + " starts no application")
		}
		return p, e, nil
	}
	return "", nil, errors.New("there is no desktop entry " + id)
}

// entryKeys are the unlocalised keys of a desktop file's [Desktop Entry].
func entryKeys(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	keys := map[string]string{}
	in := false
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		switch {
		case line == "" || line[0] == '#':
		case line[0] == '[':
			in = line == "[Desktop Entry]"
		case in:
			if k, v, ok := strings.Cut(line, "="); ok && !strings.Contains(k, "[") {
				if k = strings.TrimSpace(k); keys[k] == "" {
					keys[k] = strings.TrimSpace(v)
				}
			}
		}
	}
	return keys, s.Err()
}

// execWords are the words of an Exec line, as the specification splits them:
// spaces outside double quotes, \" \` \$ \\ inside them; field codes (%f,
// %U, …) left out.
func execWords(exec string) ([]string, error) {
	var words []string
	var w strings.Builder
	have, quoted := false, false
	r := []rune(exec)
	for i := 0; i < len(r); i++ {
		switch c := r[i]; {
		case quoted && c == '\\' && i+1 < len(r):
			i++
			w.WriteRune(r[i])
		case c == '"':
			quoted, have = !quoted, true
		case !quoted && (c == ' ' || c == '\t'):
			if have {
				words = append(words, w.String())
			}
			w.Reset()
			have = false
		case c == '%' && i+1 < len(r):
			i++
			if r[i] == '%' {
				w.WriteRune('%')
				have = true
			}
		default:
			w.WriteRune(c)
			have = true
		}
	}
	if quoted {
		return nil, errors.New("its Exec has a quote not closed")
	}
	if have {
		words = append(words, w.String())
	}
	if len(words) == 0 {
		return nil, errors.New("its Exec is empty")
	}
	return words, nil
}

// execProgram is the program an Exec names: a full path as it is; a bare
// name the first along PATH, refused when a folder before it there, or its
// own, is one a mod may write (it could put one of the name ahead).
func execProgram(folders []string, word string) (string, error) {
	if strings.HasPrefix(word, "/") {
		return word, nil
	}
	if strings.ContainsRune(word, '/') {
		return "", fmt.Errorf("its program %q is a relative path", word)
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(d) {
			continue
		}
		if err := notWritable(folders, "a folder of PATH,", filepath.Join(d, word)); err != nil {
			return "", err
		}
		p := filepath.Join(d, word)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("its program %s is not on PATH", word)
}
