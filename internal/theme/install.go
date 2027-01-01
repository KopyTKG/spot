package theme

// A theme of the user's own is used only once it is installed (#102): copied,
// after their password, into a folder only root can write, by root's writer of
// approvals. Their own copy is then no more than what may be installed next.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/KopyTKG/spot/internal/rootonly"
)

// Where the installed themes are, and whose they must be. Variables for the
// tests alone: nothing in a file, a variable or a flag changes them.
var (
	Folder = "/etc/spot/themes"
	Trust  rootonly.Check // zero: root's, all the way up
)

// The files of a theme, and there are no others: what is shown is all there is.
const (
	Colours = "theme.toml"
	Style   = "theme.css"
)

// mostFile is the largest of a theme's files.
const mostFile = 256 << 10

// Source is a theme as read from a folder, once: what is shown, hashed and
// installed are these bytes.
type Source struct {
	Name  string
	Data  []byte // theme.toml
	Style []byte // theme.css, nil without one
	Hash  string
}

var plain = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidName reports whether a theme of the user's own may have the name: plain,
// and none that spot keeps for itself.
func ValidName(name string) bool {
	if !plain.MatchString(name) || name == None || name == "remove" {
		return false
	}
	_, err := shipped.ReadFile("themes/" + name + "/" + Colours)
	return err != nil
}

// outside is what lets a stylesheet read another file: then what was approved
// could still be changed from outside. A backslash can spell either unseen.
func outside(css []byte) error {
	low := strings.ToLower(string(css))
	for _, no := range []string{"url(", "@import", `\`} {
		if strings.Contains(low, no) {
			return fmt.Errorf("%s has %s: a theme is whole in its own two files", Style, no)
		}
	}
	return nil
}

func source(name string, data, css []byte) (*Source, error) {
	if _, err := Parse(name, data, css); err != nil {
		return nil, err
	}
	if err := outside(css); err != nil {
		return nil, fmt.Errorf("theme %s: %w", name, err)
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d\n%s%d\n%s", len(data), data, len(css), css)
	return &Source{Name: name, Data: data, Style: css, Hash: hex.EncodeToString(h.Sum(nil))}, nil
}

// readFile reads a plain file of a bounded size, never waiting on a pipe.
func readFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a plain file", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, mostFile+1))
	if err == nil && len(b) > mostFile {
		err = fmt.Errorf("%s is too large for a theme", path)
	}
	return b, err
}

// Read is the theme in dir/name, the user's own copy. fs.ErrNotExist when there
// is none.
func Read(dir, name string) (*Source, error) {
	if !ValidName(name) {
		return nil, fmt.Errorf("%q cannot be a theme's name: small letters, digits and -, and none of spot's own", name)
	}
	folder := filepath.Join(dir, name)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if n := e.Name(); n != Colours && n != Style {
			return nil, fmt.Errorf("theme %s: %q is no file of a theme: only %s and %s", name, n, Colours, Style)
		}
		// What a link leads to is no part of the theme, and would be copied
		// where every user reads it.
		if e.Type()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("theme %s: %s is a link: a theme's files are files of its own", name, e.Name())
		}
	}
	data, err := readFile(filepath.Join(folder, Colours))
	if errors.Is(err, fs.ErrNotExist) {
		// Not fs.ErrNotExist: the theme is there, and is not whole.
		return nil, fmt.Errorf("theme %s: there is no %s", name, Colours)
	}
	if err != nil {
		return nil, fmt.Errorf("theme %s: %w", name, err)
	}
	css, err := readFile(filepath.Join(folder, Style))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("theme %s: %w", name, err)
	}
	return source(name, data, css)
}

// Installed is the installed theme of that name, refused unless it is root's
// alone.
func Installed(name string) (*Source, error) {
	var files [2][]byte
	for i, file := range []string{Colours, Style} {
		path := filepath.Join(Folder, name, file)
		err := Trust.File(path)
		if i == 1 && errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return nil, err
		}
		if files[i], err = readFile(path); err != nil {
			return nil, err
		}
	}
	return source(name, files[0], files[1])
}

func folders(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() && ValidName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

// InstalledNames are the names in the installed folder.
func InstalledNames() []string { return folders(Folder) }

// OwnNames are the names of the themes in dir, the user's own.
func OwnNames(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if st, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && st.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

// Install writes s into the installed folder, whole or not at all. It is for
// root's writer: nothing else can write there.
func Install(s *Source) error {
	if err := os.MkdirAll(Folder, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(Folder, ".new-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // gone already after the rename
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	write := func(name string, b []byte) error {
		path := filepath.Join(tmp, name)
		if err := os.WriteFile(path, b, 0o644); err != nil {
			return err
		}
		return os.Chmod(path, 0o644)
	}
	if err := write(Colours, s.Data); err != nil {
		return err
	}
	if s.Style != nil {
		if err := write(Style, s.Style); err != nil {
			return err
		}
	}
	to := filepath.Join(Folder, s.Name)
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	// Written, and no use unless it counts.
	if _, err := Installed(s.Name); err != nil {
		return fmt.Errorf("the theme was written but will not count: %w", err)
	}
	return nil
}

// Remove takes an installed theme out, and reports whether there was one. It is
// for root's writer.
func Remove(name string) (bool, error) {
	if !ValidName(name) {
		return false, fmt.Errorf("%q is not a theme that can be removed", name)
	}
	path := filepath.Join(Folder, name)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return true, os.RemoveAll(path)
}
