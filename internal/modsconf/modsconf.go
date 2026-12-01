// Package modsconf reads mods.toml. It is apart from the rest of the
// configuration so that the writer of approvals links no more than it needs.
package modsconf

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"

	"github.com/pelletier/go-toml/v2"
)

const maxFile = 1 << 20

type modsFile struct {
	Mods    []string                  `toml:"mods"`     // providers to run, each also approved
	ModsDir string                    `toml:"mods_dir"` // default: mods beside this file
	Mod     map[string]map[string]any `toml:"mod"`      // [mod.<name>]: settings, spot.config
}

// File is mods.toml as it is read, for the schema.
func File() any { return modsFile{} }

// Mods is what mods.toml says.
type Mods struct {
	Dir      string
	Enabled  []string
	Settings map[string]map[string]any
}

var wrongKind = regexp.MustCompile(`cannot decode TOML (\w+) into (?:struct field )?\S*?\.?(\w+) of type`)

// read never waits: a pipe where the file should be is refused.
func read(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a plain file", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(b) > maxFile {
		err = fmt.Errorf("%s: larger than %d bytes", path, maxFile)
	}
	return b, err
}

// Read reads mods.toml from the spot configuration in dir, and from no
// environment variable.
func Read(dir string) (Mods, error) {
	m := Mods{Dir: filepath.Join(dir, "mods")}
	path := filepath.Join(dir, "mods.toml")
	data, err := read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	var f modsFile
	d := toml.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		var unknown *toml.StrictMissingError
		if errors.As(err, &unknown) {
			var keys []string
			for _, e := range unknown.Errors {
				keys = append(keys, strings.Join(e.Key(), "."))
			}
			err = fmt.Errorf("unknown key %s (it takes mods, mods_dir and [mod.<name>])", strings.Join(keys, ", "))
		} else if w := wrongKind.FindStringSubmatch(err.Error()); w != nil {
			err = fmt.Errorf("%s: a TOML %s will not do here (mods is a list, mod is a table [mod.<name>])", strings.ToLower(w[2]), w[1])
		}
		return m, fmt.Errorf("%s: %w", path, err)
	}
	m.Enabled, m.Settings = f.Mods, f.Mod
	switch {
	case f.ModsDir == "":
	case filepath.IsAbs(f.ModsDir):
		m.Dir = filepath.Clean(f.ModsDir)
	default:
		m.Dir = filepath.Join(dir, f.ModsDir)
	}
	// It is shown as where a mod was read: a newline in it could write lines
	// that look like spot's own.
	if strings.ContainsFunc(f.ModsDir, func(r rune) bool { return !unicode.IsPrint(r) }) {
		m.Dir = filepath.Join(dir, "mods")
		return m, fmt.Errorf("%s: mods_dir %q has control or invisible characters", path, f.ModsDir)
	}
	return m, nil
}

// Dir is where mods are, for the spot configuration in dir.
func Dir(dir string) (string, error) {
	m, err := Read(dir)
	return m.Dir, err
}
