// Package theme is the looks spot can be switched between (#102): a theme is ten
// named colours and CSS of its own. The one in use is the user's choice, kept as
// spot's own state and read by everything that draws. No GTK.
package theme

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

//go:embed base.css themes
var shipped embed.FS

// Names are the colours every theme gives, in the order they are said.
var Names = []string{"bg", "surface", "raised", "line", "text", "muted", "accent", "ok", "warn", "err"}

// None is the choice of no theme: each config looks as its own style says.
const None = "none"

// Theme is one look.
type Theme struct {
	Name        string            `json:"name" toml:"-"`
	Description string            `json:"description,omitempty" toml:"description"`
	Colors      map[string]string `json:"colors" toml:"colors"`
	Shipped     bool              `json:"shipped" toml:"-"`
	css         string
}

// A colour is written as #rrggbb, so that it is one to anything that reads it.
var colour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Parse reads a theme from its two files.
func Parse(name string, data, css []byte) (Theme, error) {
	t := Theme{Name: name, css: string(css)}
	if err := toml.Unmarshal(data, &t); err != nil {
		return t, fmt.Errorf("theme %s: %w", name, err)
	}
	for _, n := range Names {
		if !colour.MatchString(t.Colors[n]) {
			return t, fmt.Errorf("theme %s: colour %s must be #rrggbb", name, n)
		}
	}
	return t, nil
}

// Load is the theme of that name: one spot brings, or one installed.
func Load(name string) (Theme, error) {
	none := fmt.Errorf("there is no theme %q", name)
	if name == "" || name != filepath.Base(name) {
		return Theme{}, none
	}
	data, err := shipped.ReadFile("themes/" + name + "/theme.toml")
	if err != nil {
		if !ValidName(name) {
			return Theme{}, none
		}
		src, err := Installed(name)
		if errors.Is(err, fs.ErrNotExist) {
			return Theme{}, none
		}
		if err != nil {
			return Theme{}, fmt.Errorf("theme %s: %w", name, err)
		}
		return Parse(name, src.Data, src.Style)
	}
	css, err := shipped.ReadFile("themes/" + name + "/theme.css")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Theme{}, err
	}
	th, err := Parse(name, data, css)
	th.Shipped = true
	return th, err
}

// All are the themes that can be switched to, by name.
func All() []Theme {
	entries, _ := shipped.ReadDir("themes")
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	names = append(names, InstalledNames()...)
	slices.Sort(names)
	var out []Theme
	for _, name := range slices.Compact(names) {
		if t, err := Load(name); err == nil {
			out = append(out, t)
		}
	}
	return out
}

// CSS is the whole stylesheet of the theme: its colours by name, what all themes
// share, then its own.
func (t Theme) CSS() string {
	var b strings.Builder
	for _, n := range Names {
		fmt.Fprintf(&b, "@define-color %s %s;\n", n, t.Colors[n])
	}
	base, _ := shipped.ReadFile("base.css")
	b.Write(base)
	b.WriteString(t.css)
	return b.String()
}

// Path is $XDG_DATA_HOME/spot/theme, the name of the one in use. It is no file
// of a setup, so switching blocks nothing.
func Path() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "spot", "theme")
}

// Current is the name of the theme in use, None when none is.
func Current() string {
	data, err := os.ReadFile(Path())
	if name := strings.TrimSpace(string(data)); err == nil && name != "" {
		return name
	}
	return None
}

// Applied is the theme that is drawn with: Current, or None when that one
// cannot be used any more.
func Applied() string {
	name := Current()
	if name == None {
		return None
	}
	if _, err := Load(name); err != nil {
		return None
	}
	return name
}

// Used, when set, is told that this process has switched: what draws in it
// changes at once, not at its next look.
var Used func()

// Use makes name the theme in use: None, or one there is.
func Use(name string) error {
	path := Path()
	if path == "" {
		return errors.New("no home directory to keep the choice in")
	}
	if name == None {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		told()
		return nil
	}
	if _, err := Load(name); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Whole or not at all: it is read while it is written.
	f, err := os.CreateTemp(filepath.Dir(path), "theme-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already after the rename
	_, err = f.WriteString(name + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	told()
	return nil
}

func told() {
	if Used != nil {
		Used()
	}
}
