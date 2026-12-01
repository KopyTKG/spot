// Package rootonly says whether only root can have put a file where it is and
// made it say what it says. Approval records and the escalator count only then
// (F10, F15).
package rootonly

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Check is whose a file must be, and how far up that is asked. The zero value
// is the rule spot goes by: root's, all the way to /. Anything else is for tests.
type Check struct {
	Owner int
	Top   string // the last folder asked about; "" is /
}

// File accepts a plain file that, with every folder above it, belongs to the
// owner and cannot be written by anyone else. No part of the path may be a
// link, and a folder anyone may write is refused even when it is sticky: others
// could have put the next part there first. A file that is not there is an
// error that is fs.ErrNotExist.
func (c Check) File(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("%q: not a full, plain path", path)
	}
	top := c.Top
	if top == "" {
		top = "/"
	}
	for p := path; ; p = filepath.Dir(p) {
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		switch {
		case !ok:
			return fmt.Errorf("%s: cannot tell who owns it", p)
		case st.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s is a link", p)
		case p == path && !st.Mode().IsRegular():
			return fmt.Errorf("%s is not a plain file", p)
		case p != path && !st.IsDir():
			return fmt.Errorf("%s is not a folder", p)
		case int(sys.Uid) != c.Owner:
			return fmt.Errorf("%s belongs to user %d, not to %d", p, sys.Uid, c.Owner)
		case st.Mode()&0o022 != 0:
			return fmt.Errorf("%s can be changed by others (mode %o)", p, st.Mode().Perm())
		}
		if p == top {
			return nil
		}
		if p == filepath.Dir(p) {
			return errors.New(path + " is not below " + top)
		}
	}
}

// Program is File for something that is to be run.
func (c Check) Program(path string) error {
	if err := c.File(path); err != nil {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if st.Mode()&0o111 == 0 {
		return fmt.Errorf("%s cannot be run: it has no execute permission", path)
	}
	if st.Mode()&(fs.ModeSetuid|fs.ModeSetgid) != 0 {
		return fmt.Errorf("%s is set-uid or set-gid, which it must not be", path)
	}
	return nil
}
