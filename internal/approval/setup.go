package approval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/pelletier/go-toml/v2"

	"gitlab.com/KopyTKG/spot/internal/mod"
)

// SetupFile names a setup: the folder that holds it is the setup.
const SetupFile = "setup.toml"

// What one setup may hold. A setup is configs, styles and the scripts they
// call: larger than a mod, still small enough to be read before approving.
const (
	maxSetupFiles = 2000
	maxSetupFile  = 4 << 20
	maxSetupBytes = 32 << 20
)

// Setup is a setup as read from disk, once: what is shown and hashed are these
// bytes (#34, #55).
type Setup struct {
	Folder string            // where it is, links resolved
	Covers []string          // the covered folders, as setup.toml names them
	Files  map[string][]byte // setup.toml and every covered file, by path inside Folder
	Hash   string
}

// setupToml is all that setup.toml may say. A key spot does not know is an
// error: a setup must not believe it said something that is ignored.
type setupToml struct {
	Covers []string `toml:"covers"`
}

// covered checks what setup.toml names: folders inside the setup, none of them
// the whole of it, none twice and none inside another (decided: named folders,
// not the whole repository).
func covered(list []string) ([]string, error) {
	if len(list) == 0 {
		return nil, errors.New("covers names no folder: say which folders hold its configs and scripts")
	}
	var out []string
	for _, c := range list {
		clean := filepath.Clean(c)
		switch {
		case c == "" || strings.ContainsFunc(c, func(r rune) bool { return !unicode.IsPrint(r) }):
			return nil, fmt.Errorf("covers: %q is not a folder name", c)
		case filepath.IsAbs(c):
			return nil, fmt.Errorf("covers: %s is not inside the setup: name it relative to setup.toml", Line(c))
		case clean == ".":
			return nil, errors.New("covers: the whole setup cannot be covered, name its folders")
		case clean == ".." || strings.HasPrefix(clean, "../"):
			return nil, fmt.Errorf("covers: %s is not inside the setup", Line(c))
		case clean == ".git" || strings.HasPrefix(clean, ".git/"):
			return nil, errors.New("covers: .git holds nothing spot runs")
		}
		out = append(out, clean)
	}
	slices.Sort(out)
	for i := 1; i < len(out); i++ {
		if out[i] == out[i-1] {
			return nil, fmt.Errorf("covers: %s is named twice", Line(out[i]))
		}
		if strings.HasPrefix(out[i], out[i-1]+"/") {
			return nil, fmt.Errorf("covers: %s is inside %s, which is covered already", Line(out[i]), Line(out[i-1]))
		}
	}
	return out, nil
}

// FindSetup is the folder of the setup that file belongs to: the nearest
// setup.toml above it. "" when there is none.
func FindSetup(file string) (string, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	for dir := filepath.Dir(real); ; dir = filepath.Dir(dir) {
		st, err := os.Lstat(filepath.Join(dir, SetupFile))
		switch {
		case err == nil && st.Mode().IsRegular():
			return dir, nil
		case err == nil:
			return "", fmt.Errorf("%s is not a plain file", Line(filepath.Join(dir, SetupFile)))
		case !errors.Is(err, fs.ErrNotExist):
			return "", err
		}
		if dir == filepath.Dir(dir) {
			return "", nil
		}
	}
}

// ReadSetup reads the setup in folder: setup.toml and every file of the folders
// it covers, each once. No file in it may be a link or something other than a
// plain file, and others than you or root must not be able to change any of
// it or a folder above it.
func (s Store) ReadSetup(folder string) (*Setup, error) {
	if !filepath.IsAbs(folder) {
		return nil, fmt.Errorf("%s: a setup is named by its full path", Line(folder))
	}
	dir, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, err
	}
	if err := trusted(dir, s.owner()); err != nil {
		return nil, fmt.Errorf("setup %s: %w", Line(dir), err)
	}
	conf := filepath.Join(dir, SetupFile)
	if st, err := os.Lstat(conf); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s has no %s, so it is no setup", Line(dir), SetupFile)
		}
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a plain file", Line(conf))
	}
	out := &Setup{Folder: dir, Files: map[string][]byte{}}
	total := 0
	add := func(rel string) error {
		path := filepath.Join(dir, rel)
		if err := trusted(path, s.owner()); err != nil {
			return err
		}
		if len(out.Files) >= maxSetupFiles {
			return fmt.Errorf("more than %d files", maxSetupFiles)
		}
		b, err := mod.ReadProgram(path, maxSetupFile)
		if err != nil {
			return fmt.Errorf("%s: %w", Line(rel), err)
		}
		if total += len(b); total > maxSetupBytes {
			return fmt.Errorf("more than %d MB in all", maxSetupBytes>>20)
		}
		out.Files[rel] = b
		return nil
	}
	if err := add(SetupFile); err != nil {
		return nil, fmt.Errorf("setup %s: %w", Line(dir), err)
	}
	var t setupToml
	d := toml.NewDecoder(strings.NewReader(string(out.Files[SetupFile])))
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		return nil, fmt.Errorf("%s: %s", Line(conf), Visible(err.Error()))
	}
	if out.Covers, err = covered(t.Covers); err != nil {
		return nil, fmt.Errorf("%s: %w", Line(conf), err)
	}
	for _, c := range out.Covers {
		root := filepath.Join(dir, c)
		st, err := os.Lstat(root)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("setup %s: covers %s, which is not there", Line(dir), Line(c))
		case err != nil:
			return nil, err
		case !st.IsDir():
			// A link is refused too: what it points at could be anywhere.
			return nil, fmt.Errorf("setup %s: covers %s, which is not a folder", Line(dir), Line(c))
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			if strings.ContainsFunc(rel, func(r rune) bool { return !unicode.IsPrint(r) }) {
				return fmt.Errorf("a file name with control or invisible characters: %q", rel)
			}
			switch {
			case d.IsDir() && d.Name() == ".git":
				return filepath.SkipDir
			case d.Type()&fs.ModeSymlink != 0:
				return fmt.Errorf("%s: a link in a covered folder", Line(rel))
			case d.IsDir():
				return trusted(path, s.owner())
			case !d.Type().IsRegular():
				return fmt.Errorf("%s: not a plain file", Line(rel))
			}
			return add(rel)
		})
		if err != nil {
			return nil, fmt.Errorf("setup %s: %w", Line(dir), err)
		}
	}
	out.Hash = out.hash()
	return out, nil
}

// hash covers where the setup is, what it covers and every byte of every file,
// each part written with its length so that no content passes for a name.
func (x *Setup) hash() string {
	h := sha256.New()
	part := func(fields ...string) {
		for _, f := range fields {
			fmt.Fprintf(h, "%d:%s", len(f), f)
		}
		h.Write([]byte{'\n'})
	}
	part("setup", x.Folder)
	for _, c := range x.Covers {
		part("covers", c)
	}
	for _, f := range keys(x.Files) {
		part("file", f, strconv.Itoa(len(x.Files[f])), digest(x.Files[f]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Texts is every file as approved, for showing and comparing.
func (x *Setup) Texts() map[string]string { return texts(x.Files) }

// SetupRecord is the approval of one setup.
type SetupRecord struct {
	Folder   string            `json:"folder"`
	Covers   []string          `json:"covers"`
	Hash     string            `json:"hash"`
	Approved time.Time         `json:"approved"`
	Digests  map[string]string `json:"digests"` // every file: its SHA-256
	Files    map[string]string `json:"files"`   // every file as text, for what differs later
}

// setupRecordPath is where the record of the setup in folder is: in a folder of
// setups beside the mods' records, named by a digest of the folder's path, so
// that no path can name another file.
func (s Store) setupRecordPath(folder string) string {
	return filepath.Join(s.Records, "setups", digest([]byte(folder))[:32]+".json")
}

// SetupRecord is the approval of the setup in folder, nil when there is none.
// folder is as ReadSetup found it, links resolved.
func (s Store) SetupRecord(folder string) (*SetupRecord, error) {
	path := s.setupRecordPath(folder)
	switch err := s.Trust.File(path); {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("the approval of the setup %s is not to be trusted: %w", Line(folder), err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r SetupRecord
	if len(b) > maxRecord || json.Unmarshal(b, &r) != nil || r.Folder != folder {
		return nil, fmt.Errorf("the approval of the setup %s is damaged: approve it again", Line(folder))
	}
	return &r, nil
}

// ApproveSetup records x as approved: exactly these bytes. Only the writer can,
// as only root can write where records are.
func (s Store) ApproveSetup(x *Setup) error {
	r := SetupRecord{Folder: x.Folder, Covers: x.Covers, Hash: x.Hash, Approved: time.Now(), Digests: map[string]string{}, Files: x.Texts()}
	for f, b := range x.Files {
		r.Digests[f] = digest(b)
	}
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	if len(b) > maxRecord {
		return errors.New("the setup is too large to keep a record of")
	}
	dir := filepath.Dir(s.setupRecordPath(x.Folder))
	if err := s.folders(dir); err != nil {
		return err
	}
	return s.write(s.setupRecordPath(x.Folder), b)
}

// SetupState reads the setup in folder and compares it with its approval.
func (s Store) SetupState(folder string) (State, *Setup, *SetupRecord, error) {
	x, err := s.ReadSetup(folder)
	if err != nil {
		return NotApproved, nil, nil, err
	}
	r, err := s.SetupRecord(x.Folder)
	switch {
	case err != nil:
		return NotApproved, x, nil, err
	case r == nil:
		return NotApproved, x, nil, nil
	case r.Hash != x.Hash:
		return Changed, x, r, nil
	}
	return Approved, x, r, nil
}

// SetupReview writes what there is to know before approving x: where it is,
// what it covers and every file with its size and digest. old may be nil.
func SetupReview(w io.Writer, x *Setup, old *SetupRecord) {
	w = safe{w}
	fmt.Fprintf(w, "Setup: %s\n", Line(x.Folder))
	if old != nil {
		for _, c := range old.Covers {
			if !slices.Contains(x.Covers, c) {
				fmt.Fprintf(w, "\n!! %s IS NO LONGER COVERED: what is in it now runs unchecked\n", Line(c))
			}
		}
	}
	fmt.Fprintln(w, "\nCovered folders: every file in them is checked before spot runs a config of this setup.")
	for _, c := range x.Covers {
		n := 0
		for f := range x.Files {
			if strings.HasPrefix(f, c+"/") {
				n++
			}
		}
		fmt.Fprintf(w, "  %s  (%d files)\n", Line(c), n)
	}
	fmt.Fprintln(w, "\nIt guards only what spot runs: a keybinding, a bar or a shell that starts a")
	fmt.Fprintln(w, "covered script runs it whether it changed or not.")
	fmt.Fprintf(w, "\nFiles (%d):\n", len(x.Files))
	for _, f := range keys(x.Files) {
		mark := ""
		if old != nil {
			switch d, ok := old.Digests[f]; {
			case !ok:
				mark = "  (new)"
			case d != digest(x.Files[f]):
				mark = "  (changed)"
			}
		}
		fmt.Fprintf(w, "  %s  %8d  %s%s\n", digest(x.Files[f])[:16], len(x.Files[f]), Line(f), mark)
	}
	if old != nil {
		for _, f := range keys(old.Digests) {
			if _, ok := x.Files[f]; !ok {
				fmt.Fprintf(w, "  %16s  %8s  %s  (removed)\n", "", "", Line(f))
			}
		}
	}
}

// WriteSetupDiff prints what differs from the approval r. It reports whether
// any file does.
func WriteSetupDiff(w io.Writer, x *Setup, r *SetupRecord) bool {
	return writeDiff(w, x.Texts(), r.Files)
}

// WriteSetupFiles prints every file of x.
func WriteSetupFiles(w io.Writer, x *Setup) { writeTexts(w, x.Texts()) }

// SetupPages are the files of x, one page each.
func SetupPages(x *Setup) []Page { return textPages(x.Texts()) }
