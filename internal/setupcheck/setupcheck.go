// Package setupcheck holds what spot opens and runs of a setup to its approval
// (#56, F13). It is not the writer's: the writer records, this reads.
package setupcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// What is checked of a setup when spot uses it (#56, F13): only what is about
// to be read or run, each file against its own digest in the record of the
// setup it lies in. Nothing else of a setup is read again.
//
//   - A config opens only when it, every file it includes and its CSS are as
//     approved, each in the setup it lies in, compared on the bytes that were
//     parsed; and with them that setup's setup.toml.
//   - A command starts only when the program it names, if that lies in a
//     covered folder of any setup, is as approved. What that program runs or
//     reads in turn is not checked, nor is the moment between the check and
//     the start.
//
// A file is in the setup of the nearest setup.toml above it, or of a folder
// above it that was approved as a setup and has lost its setup.toml. A setup
// with no approval, or one that does not count (F10), opens and runs nothing.
// Nothing switches any of it off (F12, F20).
//
// While editing mode of an approved setup is on (#58, F19), a file of it that
// differs from the record, or a covered file the record does not hold, is let
// through: only a record root wrote turns it on, and it is read again each
// time a file differs, so that it ends when it ends, for a dialog already
// open too. Links, files outside the covered folders and a lost setup.toml
// are refused as always, and other setups are not touched.

// Store is where the approvals of setups are: root's, for whoever runs spot,
// found from no environment variable or file of theirs (F12, F20). A variable
// so that a test can point it elsewhere.
var Store = func() approval.Store {
	return approval.Store{Records: filepath.Join(approval.RecordsRoot, strconv.Itoa(os.Getuid()))}
}

// maxFile is the largest file of a setup read, as for approving one.
const maxFile = 4 << 20

// Now is the time editing mode is held to. A variable so that a test can move
// it.
var Now = time.Now

// Refused is a config or command of a setup that its approval does not cover.
type Refused struct {
	Folder string // the setup
	Word   string // what names it to spot configs
	Why    string
	Hint   string // what to do; "" is to look at what differs
}

func (e *Refused) Error() string {
	if e.Hint != "" {
		return e.Why + "; " + e.Hint
	}
	// spot configs takes the setup's folder, or anything in it.
	return fmt.Sprintf("%s; `spot configs diff %s` shows why", e.Why, approval.Line(e.Folder))
}

// Sum is the digest a setup record keeps of b.
func Sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// setup is one setup as the check found it: its approval, or why it has none
// that counts.
type setup struct {
	folder string
	rec    *approval.SetupRecord
	err    error
	toml   string // the digest of its setup.toml when it was found
	store  approval.Store
	check  *Check
}

// editing reports whether editing mode of the setup is on now: asked of the
// record each time, never kept.
func (x *setup) editing() bool {
	if x.rec == nil {
		return false
	}
	until, on := x.store.Editing(x.folder, Now())
	if on {
		x.check.edited(until)
	}
	return on
}

func (x *setup) refuse(format string, args ...any) error {
	w := &approval.Setup{Folder: x.folder, Hash: Sum([]byte(x.folder))}
	if x.rec != nil && len(x.rec.Hash) >= 8 {
		w.Hash = x.rec.Hash
	}
	return &Refused{Folder: x.folder, Word: w.Word(), Why: fmt.Sprintf("setup %s: ", approval.Line(x.folder)) + fmt.Sprintf(format, args...)}
}

// Check holds what spot reads and runs to the approvals of the setups it lies
// in. One is made for each config opened, and found setups are kept for as
// long as it lives: the check of each command is then one file.
type Check struct {
	store  approval.Store
	emu    sync.Mutex
	until  time.Time // the latest end of an editing mode a file was let through by
	mu     sync.Mutex
	in     map[string]string // folder: the setup it lies in, "" none
	setups map[string]*setup // by folder
}

// New is a check against the approvals in s.
func New(s approval.Store) *Check {
	return &Check{store: s, in: map[string]string{}, setups: map[string]*setup{}}
}

// Open is the check of the config at path, which the caller holds to it with
// File once it is read. A config that is not a plain file (spot <(generate))
// is in no setup; one that lies in a setup opens nothing.
func Open(s approval.Store, config string) (*Check, error) {
	c := New(s)
	if st, err := os.Stat(config); err == nil && st.Mode().IsRegular() {
		return c, nil
	}
	// Where it is, by the folder it is in: it may be no file at all.
	dir, err := filepath.EvalSymlinks(filepath.Dir(config))
	if err != nil {
		return c, nil // nothing to read there, nor to open
	}
	if x := c.setupOf(filepath.Join(dir, filepath.Base(config))); x != nil {
		return nil, x.refuse("%s is not a plain file", approval.Line(config))
	}
	return c, nil
}

// setupOf is the setup the real path p lies in, nil for none; its approval
// read and its setup.toml compared with it the first time.
func (c *Check) setupOf(p string) *setup {
	c.mu.Lock()
	defer c.mu.Unlock()
	var walked []string
	folder := ""
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		if f, ok := c.in[dir]; ok {
			folder = f
			break
		}
		walked = append(walked, dir)
		if x := c.found(dir); x != nil {
			folder = dir
			c.setups[dir] = x
			break
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	for _, d := range walked {
		c.in[d] = folder
	}
	if folder == "" {
		return nil
	}
	return c.setups[folder]
}

// found is the setup whose folder is dir, nil when dir is none.
func (c *Check) found(dir string) *setup {
	if x, ok := c.setups[dir]; ok {
		return x
	}
	conf := filepath.Join(dir, approval.SetupFile)
	st, err := os.Lstat(conf)
	x := &setup{folder: dir, store: c.store, check: c}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Taking setup.toml away does not take the check away (F12).
		switch r, err := c.store.SetupRecord(dir); {
		case err != nil:
			x.err = x.refuse("%v", err)
		case r != nil:
			x.err = x.refuse("it was approved as a setup, and has no %s now", approval.SetupFile)
		default:
			return nil
		}
		return x
	case err != nil:
		x.err = x.refuse("%s: %v", approval.SetupFile, err)
		return x
	case !st.Mode().IsRegular():
		x.err = x.refuse("%s is not a plain file", approval.Line(conf))
		return x
	}
	r, err := c.store.SetupRecord(dir)
	switch {
	case err != nil:
		x.err = x.refuse("%v", err)
		return x
	case r == nil:
		// A stray setup.toml makes a setup too: said so, and how to undo it.
		e := x.refuse("it has not been approved").(*Refused)
		e.Hint = fmt.Sprintf("%s makes this a setup; approve it with `spot configs allow %s`, or remove that file if it is not one",
			approval.Line(conf), approval.Line(dir))
		x.err = e
		return x
	}
	x.rec = r
	b, err := readNoLink(conf)
	if err != nil {
		x.err = x.refuse("%s: %v", approval.SetupFile, err)
	}
	// Compared each time the setup is used: editing mode may end meanwhile.
	x.toml = Sum(b)
	return x
}

// folders refuses a setup whose covered folder is now a link, or lies behind
// one: what is in it would not be where the record says.
func (x *setup) folders() error {
	for _, cv := range x.rec.Covers {
		p := filepath.Join(x.folder, cv)
		real, err := filepath.EvalSymlinks(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue // nothing in it to run
		case err != nil || real != p:
			return x.refuse("%s is no longer a folder of its own", approval.Line(cv))
		}
	}
	return nil
}

// rel is where path lies in the setup, "" outside it.
func (x *setup) rel(path string) string {
	r, err := filepath.Rel(x.folder, path)
	if err != nil || !filepath.IsLocal(r) {
		return ""
	}
	return r
}

func (x *setup) covered(rel string) bool {
	if x.rec == nil {
		return false
	}
	for _, cv := range x.rec.Covers {
		if strings.HasPrefix(rel, cv+"/") {
			return true
		}
	}
	return false
}

func (x *setup) compare(rel, sum string) error {
	want, ok := x.rec.Digests[rel]
	switch {
	case ok && want == sum:
		return nil
	case (ok || x.covered(rel) || rel == approval.SetupFile) && x.editing():
		return nil
	case ok:
		return x.refuse("%s has changed since it was approved", approval.Line(rel))
	case x.covered(rel) || rel == approval.SetupFile:
		return x.refuse("%s is new since it was approved", approval.Line(rel))
	}
	return x.refuse("%s is not in a folder setup.toml covers", approval.Line(rel))
}

// usable is the setup p lies in, and why nothing of it may be used; nil, nil
// for none.
func (c *Check) usable(p string) (*setup, error) {
	x := c.setupOf(p)
	switch {
	case x == nil:
		return nil, nil
	case x.err != nil:
		return x, x.err
	}
	if err := x.compare(approval.SetupFile, x.toml); err != nil {
		return x, err
	}
	return x, x.folders()
}

func (c *Check) edited(until time.Time) {
	c.emu.Lock()
	defer c.emu.Unlock()
	if until.After(c.until) {
		c.until = until
	}
}

// Editing is when editing mode ends, and whether it is on, for the config at
// path: on when the config lies in a setup in editing mode, or when any file
// checked so far, of whatever setup, was let through only by an editing mode
// (an include of another setup, its stylesheet). A dialog says so (#58).
func (c *Check) Editing(path string) (time.Time, bool) {
	c.emu.Lock()
	until := c.until
	c.emu.Unlock()
	if real, err := c.locate(path); err == nil && real != "" {
		if x := c.setupOf(real); x != nil && x.rec != nil {
			if own, on := c.store.Editing(x.folder, Now()); on && own.After(until) {
				until = own
			}
		}
	}
	return until, !until.IsZero() && Now().Before(until)
}

// EditingLine is what every dialog and menu of a setup in editing mode says.
func EditingLine(until time.Time) string {
	return "Editing mode is on until " + until.Format("15:04") + ": files of this setup that changed load without approval"
}

// locate is the file path leads to, its folders and links followed. Every
// link on the way that lies in a setup must be usable, and none may lie in a
// covered folder: no record holds one, so it is not as approved, wherever it
// leads. A path that leads nowhere gives "".
func (c *Check) locate(path string) (string, error) {
	for range 40 {
		// Not filepath.Dir, which cleans: a/../b is b only when a is no link.
		i := strings.LastIndex(path, "/")
		if i < 0 {
			return "", nil // a full path is asked for
		}
		dir, err := filepath.EvalSymlinks(path[:i] + "/")
		if err != nil {
			return "", nil
		}
		p := filepath.Join(dir, path[i+1:])
		st, err := os.Lstat(p)
		if err != nil {
			return "", nil
		}
		if st.Mode()&fs.ModeSymlink == 0 {
			return p, nil
		}
		x, err := c.usable(p)
		if err != nil {
			return "", err
		}
		if x != nil && x.covered(x.rel(p)) {
			return "", x.refuse("%s is a link, which no covered folder may hold", approval.Line(x.rel(p)))
		}
		to, err := os.Readlink(p)
		if err != nil {
			return "", nil
		}
		if !filepath.IsAbs(to) {
			to = dir + "/" + to
		}
		path = to
	}
	return "", fmt.Errorf("%s: too many links", approval.Line(path))
}

// File checks a file spot has read to open a config: sum is the digest of the
// bytes it parsed. A file in a setup must be in its record; one in no setup is
// not checked.
func (c *Check) File(path, sum string) error {
	real, err := c.locate(path)
	if err != nil || real == "" {
		return err
	}
	x, err := c.usable(real)
	if x == nil || err != nil {
		return err
	}
	return x.compare(x.rel(real), sum)
}

// Command checks the program line starts, when it lies in a covered folder of
// a setup: that one file is read and compared with its digest. A line that
// does not start with a plain word, or names a program in no setup or outside
// the covered folders of an approved one, is not checked. Behind wrappers
// spot follows (internal/wrap), the program they start is checked, and each
// wrapper as well.
func (c *Check) Command(line string, env []string, dir string) error {
	// A covered folder swapped for a link would hide where a program lies.
	c.mu.Lock()
	var known []*setup
	for _, x := range c.setups {
		if x.err == nil {
			known = append(known, x)
		}
	}
	c.mu.Unlock()
	for _, x := range known {
		if err := x.folders(); err != nil {
			return err
		}
	}
	// Behind a wrapper spot follows (uwsm-app -- x), the program it starts;
	// and the wrapper itself, as any first word.
	for _, path := range shell.Programs(line, env, dir) {
		if err := c.program(path); err != nil {
			return err
		}
	}
	return nil
}

// program checks the file at path, a command's program, where it lies in a
// covered folder of a setup.
func (c *Check) program(path string) error {
	real, err := c.locate(path)
	if err != nil || real == "" {
		return err
	}
	x, err := c.usable(real)
	if x == nil || err != nil {
		return err
	}
	rel := x.rel(real)
	if !x.covered(rel) {
		return nil
	}
	b, err := readNoLink(real)
	if err != nil {
		return x.refuse("%s: %v", approval.Line(rel), err)
	}
	return x.compare(rel, Sum(b))
}

// readNoLink reads a plain file of a setup, not through a link.
func readNoLink(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("not a plain file")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(b) > maxFile {
		err = fmt.Errorf("larger than %d MB", maxFile>>20)
	}
	return b, err
}
