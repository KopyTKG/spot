package approval

// Who may read a record (#66). A record is root's, and only root writes it;
// the user reads it, so that the daemon running as them can. A record holds
// files in full, a setup's every covered file: no one else may read it.
//
// The writer gives the user alone read access with a POSIX ACL: 0600 or 0700,
// and user:<uid>:r-- or r-x. Where the filesystem has no ACLs, the user's
// primary group may read, and only when no one else is in it. A record that
// others can read, by its mode, its ACL or a group, does not count.
//
// No cgo and no os/exec: the writer is static (F16). The ACL is written and
// read as the kernel's extended attribute.

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// aclName is the extended attribute holding a file's access ACL.
const aclName = "system.posix_acl_access"

// The tags of an ACL entry, and its version, as in linux/posix_acl_xattr.h.
const (
	aclVersion  = 2
	aclUserObj  = 0x01
	aclUser     = 0x02
	aclGroupObj = 0x04
	aclGroup    = 0x08
	aclMask     = 0x10
	aclOther    = 0x20
	aclNoID     = 0xffffffff
)

type aclEntry struct {
	tag, perm uint16
	id        uint32
}

// privateACL is the ACL of a record, or of a folder of records: root may do
// as root does, the user may read, no one else anything.
func privateACL(uid int, dir bool) []byte {
	own, read := uint16(6), uint16(4)
	if dir {
		own, read = 7, 5
	}
	entries := []aclEntry{
		{aclUserObj, own, aclNoID},
		{aclUser, read, uint32(uid)},
		{aclGroupObj, 0, aclNoID},
		{aclMask, read, aclNoID},
		{aclOther, 0, aclNoID},
	}
	b := binary.LittleEndian.AppendUint32(nil, aclVersion)
	for _, e := range entries {
		b = binary.LittleEndian.AppendUint16(b, e.tag)
		b = binary.LittleEndian.AppendUint16(b, e.perm)
		b = binary.LittleEndian.AppendUint32(b, e.id)
	}
	return b
}

func parseACL(b []byte) ([]aclEntry, error) {
	if len(b) < 4 || (len(b)-4)%8 != 0 || binary.LittleEndian.Uint32(b) != aclVersion {
		return nil, errors.New("an ACL spot cannot read")
	}
	var out []aclEntry
	for b = b[4:]; len(b) > 0; b = b[8:] {
		out = append(out, aclEntry{binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint16(b[2:]), binary.LittleEndian.Uint32(b[4:])})
	}
	return out, nil
}

// readACL is path's ACL, nil where it has none beyond its mode.
func readACL(path string) ([]aclEntry, error) {
	buf := make([]byte, 1024)
	for {
		n, err := syscall.Getxattr(path, aclName, buf)
		switch {
		case errors.Is(err, syscall.ENODATA), errors.Is(err, syscall.EOPNOTSUPP):
			return nil, nil
		case errors.Is(err, syscall.ERANGE) && len(buf) < 1<<16:
			buf = make([]byte, 2*len(buf))
			continue
		case err != nil:
			return nil, fmt.Errorf("%s: reading its ACL: %w", path, err)
		}
		return parseACL(buf[:n])
	}
}

// hasACLs reports whether the filesystem of dir keeps ACLs.
var hasACLs = func(dir string) bool {
	_, err := syscall.Getxattr(dir, aclName, nil)
	return !noACL(err)
}

// noACL reports whether err says the filesystem keeps no ACLs.
func noACL(err error) bool {
	return errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOTSUP)
}

// own makes path, which is no link, readable by the store's user alone: by an
// ACL, or where there are none by a group that is theirs alone.
func (s Store) own(path string, dir bool) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if st.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a link", path)
	}
	mode := fs.FileMode(0o600)
	if dir {
		mode = 0o700
	}
	// The ACL alone sets the mode: a chmod first would shut the user out of
	// a folder that has it until the ACL is written again.
	err = setACL(path, privateACL(s.owner(), dir))
	if err == nil || !noACL(err) {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	// No ACLs here: the user's own group, if it is theirs alone.
	gid := s.Group
	if gid == 0 {
		gid = int(st.Sys().(*syscall.Stat_t).Gid)
	}
	if others := groupOthers(gid, s.owner()); len(others) > 0 {
		return fmt.Errorf("%s has no ACLs, and your group %d is shared with %s: a record readable by your group would be readable by them. "+
			"Keep /var/lib/spot on a filesystem with ACLs, or give yourself a group of your own", filepath.Dir(path), gid, strings.Join(others, ", "))
	}
	if s.Group != 0 {
		if err := os.Lchown(path, -1, s.Group); err != nil {
			return err
		}
	}
	return os.Chmod(path, mode|mode&0o500>>3)
}

// private refuses path, and every folder from it up to the store's own, when
// anyone but root and the store's user can read it (#66). For a folder, read
// is listing it.
func (s Store) private(path string) error {
	for p := path; ; p = filepath.Dir(p) {
		if err := readable(p, s.owner()); err != nil {
			return err
		}
		if p == s.Records || p == filepath.Dir(p) || !strings.HasPrefix(p, s.Records+"/") {
			return nil
		}
	}
}

func readable(path string, uid int) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%s: cannot tell who may read it", path)
	}
	if st.Mode()&0o004 != 0 {
		return fmt.Errorf("%s can be read by everyone (mode %o)", path, st.Mode().Perm())
	}
	acl, err := readACL(path)
	if err != nil {
		return err
	}
	if acl == nil {
		if st.Mode()&0o040 != 0 {
			return sharedGroup(path, int(sys.Gid), uid)
		}
		return nil
	}
	mask := uint16(7)
	for _, e := range acl {
		if e.tag == aclMask {
			mask = e.perm
		}
	}
	for _, e := range acl {
		if e.perm&mask&4 == 0 {
			continue
		}
		switch e.tag {
		case aclUser:
			if int(e.id) != uid && e.id != 0 {
				return fmt.Errorf("%s can be read by user %d, by its ACL", path, e.id)
			}
		case aclGroupObj:
			if err := sharedGroup(path, int(sys.Gid), uid); err != nil {
				return err
			}
		case aclGroup:
			if err := sharedGroup(path, int(e.id), uid); err != nil {
				return err
			}
		}
	}
	return nil
}

func sharedGroup(path string, gid, uid int) error {
	if others := groupOthers(gid, uid); len(others) > 0 {
		return fmt.Errorf("%s can be read by group %d, which %s are in too", path, gid, strings.Join(others, ", "))
	}
	return nil
}

// setACL writes path's access ACL; another in tests, of a filesystem without.
var setACL = func(path string, acl []byte) error { return syscall.Setxattr(path, aclName, acl, 0) }

// etc is where passwd and group are read; another folder only in tests.
var etc = "/etc"

// groupOthers is who besides root and the user uid is in the group gid: as a
// member in group, or by it being their primary group in passwd. A group
// not in group is not known to be anyone's alone: "unknown" is said.
func groupOthers(gid, uid int) []string {
	me, primary := "", map[string]int{}
	eachLine(filepath.Join(etc, "passwd"), func(f []string) {
		if len(f) < 4 {
			return
		}
		u, err1 := strconv.Atoi(f[2])
		g, err2 := strconv.Atoi(f[3])
		if err1 != nil || err2 != nil {
			return
		}
		if u == uid {
			me = f[0]
		}
		if u != 0 && g == gid {
			primary[f[0]] = u
		}
	})
	var others []string
	found := false
	eachLine(filepath.Join(etc, "group"), func(f []string) {
		if len(f) < 4 || f[2] != strconv.Itoa(gid) {
			return
		}
		found = true
		for _, m := range strings.Split(f[3], ",") {
			if m = strings.TrimSpace(m); m != "" && m != me && m != "root" {
				others = append(others, m)
			}
		}
	})
	for name, u := range primary {
		if u != uid && !slices.Contains(others, name) {
			others = append(others, name)
		}
	}
	slices.Sort(others)
	if !found {
		others = append(others, "whoever the system's other user databases put there")
	}
	return others
}

func eachLine(path string, f func([]string)) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		if line := sc.Text(); line != "" && !strings.HasPrefix(line, "#") {
			f(strings.Split(line, ":"))
		}
	}
}
