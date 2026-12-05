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
	"strings"
	"syscall"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// What is checked of a setup when spot uses it (#56, F13): only what is about
// to be read or run, each file against its own digest in the record. Nothing
// else of the setup is read again.
//
//   - A config opens only when setup.toml, the config, every file it includes
//     and its CSS are as approved, compared on the bytes that were parsed.
//   - A command starts only when the program it names, if that lies in a
//     covered folder, is as approved. What that program runs or reads in turn
//     is not checked, nor is the moment between the check and the start.
//
// A config with no setup.toml above it is in no setup and is not checked.
// Nothing switches any of it off (F12, F20).

// Check is the approval of the setup a config belongs to, as it was found when
// the config was opened.
type Check struct {
	rec *approval.SetupRecord
}

// maxFile is the largest file of a setup read, as for approving one.
const maxFile = 4 << 20

// Refused is a config or command of a setup that its approval does not cover.
type Refused struct {
	Folder string // the setup
	Word   string // what names it to spot configs
	Why    string
}

func (e *Refused) Error() string {
	// spot configs takes the setup's folder, or anything in it.
	return fmt.Sprintf("%s; `spot configs diff %s` shows why", e.Why, approval.Line(e.Folder))
}

// Sum is the digest a setup record keeps of b.
func Sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (c *Check) refuse(format string, args ...any) error {
	x := &approval.Setup{Folder: c.rec.Folder, Hash: c.rec.Hash}
	if len(x.Hash) < 8 {
		x.Hash = Sum([]byte(x.Folder))
	}
	return &Refused{Folder: c.rec.Folder, Word: x.Word(), Why: fmt.Sprintf("setup %s: ", approval.Line(c.rec.Folder)) + fmt.Sprintf(format, args...)}
}

// refuseSetup is a setup that cannot be checked at all.
func refuseSetup(folder, format string, args ...any) error {
	return (&Check{rec: &approval.SetupRecord{Folder: folder}}).refuse(format, args...)
}

// Open finds the setup config belongs to, its approval in s, and checks its
// setup.toml. nil, nil is a config in no setup. A setup with no approval, or
// one that does not count (F10), opens nothing.
func Open(s approval.Store, config string) (*Check, error) {
	if st, err := os.Stat(config); err != nil || !st.Mode().IsRegular() {
		return nil, nil // no file (spot <(generate)): in no setup
	}
	folder, err := approval.FindSetup(config)
	if err != nil {
		return nil, err
	}
	if folder == "" {
		return nil, formerSetup(s, config)
	}
	r, err := s.SetupRecord(folder)
	switch {
	case err != nil:
		return nil, refuseSetup(folder, "%v", err)
	case r == nil:
		return nil, refuseSetup(folder, "it has not been approved")
	}
	c := &Check{rec: r}
	if err := c.folders(); err != nil {
		return nil, err
	}
	b, err := readNoLink(filepath.Join(folder, approval.SetupFile))
	if err != nil {
		return nil, c.refuse("%s: %v", approval.SetupFile, err)
	}
	if err := c.File(filepath.Join(folder, approval.SetupFile), Sum(b)); err != nil {
		return nil, err
	}
	return c, nil
}

// formerSetup refuses a config below a folder that was approved as a setup but
// has no setup.toml now: removing it must not turn the check off (F12).
func formerSetup(s approval.Store, config string) error {
	real, err := filepath.EvalSymlinks(config)
	if err != nil {
		return nil
	}
	for dir := filepath.Dir(real); ; dir = filepath.Dir(dir) {
		switch r, err := s.SetupRecord(dir); {
		case err != nil:
			return refuseSetup(dir, "%v", err)
		case r != nil:
			return refuseSetup(dir, "it was approved as a setup, and has no %s now", approval.SetupFile)
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}

// folders refuses a setup whose covered folder is now a link, or lies behind
// one: what is in it would not be where the record says.
func (c *Check) folders() error {
	for _, cv := range c.rec.Covers {
		p := filepath.Join(c.rec.Folder, cv)
		real, err := filepath.EvalSymlinks(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue // nothing in it to run
		case err != nil || real != p:
			return c.refuse("%s is no longer a folder of its own", approval.Line(cv))
		}
	}
	return nil
}

// rel is where path lies in the setup, "" outside it.
func (c *Check) rel(path string) string {
	r, err := filepath.Rel(c.rec.Folder, path)
	if err != nil || !filepath.IsLocal(r) {
		return ""
	}
	return r
}

func (c *Check) covered(rel string) bool {
	for _, cv := range c.rec.Covers {
		if strings.HasPrefix(rel, cv+"/") {
			return true
		}
	}
	return false
}

// locate is the file path leads to, its folders and links followed. A link
// met in a covered folder is refused: no record holds one, so it is not as
// approved, wherever it leads. A path that leads nowhere gives "".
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
		if rel := c.rel(p); c.covered(rel) {
			return "", c.refuse("%s is a link, which no covered folder may hold", approval.Line(rel))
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
// bytes it parsed. Every file inside the setup must be in its record; one
// outside it, such as a stylesheet named by its full path, is not checked.
func (c *Check) File(path, sum string) error {
	real, err := c.locate(path)
	if err != nil || real == "" {
		return err
	}
	rel := c.rel(real)
	if rel == "" {
		return nil
	}
	return c.compare(rel, sum)
}

func (c *Check) compare(rel, sum string) error {
	want, ok := c.rec.Digests[rel]
	switch {
	case ok && want == sum:
		return nil
	case ok:
		return c.refuse("%s has changed since it was approved", approval.Line(rel))
	case c.covered(rel) || rel == approval.SetupFile:
		return c.refuse("%s is new since it was approved", approval.Line(rel))
	}
	return c.refuse("%s is not in a folder setup.toml covers", approval.Line(rel))
}

// Command checks the program line starts, when it lies in a covered folder:
// that one file is read and compared with its digest. A line that does not
// start with a plain word, or names a program elsewhere, is not checked.
func (c *Check) Command(line string, env []string, dir string) error {
	if err := c.folders(); err != nil {
		return err
	}
	path, ok := shell.Program(line, env, dir)
	if !ok {
		return nil
	}
	real, err := c.locate(path)
	if err != nil || real == "" {
		return err
	}
	rel := c.rel(real)
	if !c.covered(rel) {
		return nil
	}
	b, err := readNoLink(real)
	if err != nil {
		return c.refuse("%s: %v", approval.Line(rel), err)
	}
	return c.compare(rel, Sum(b))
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
