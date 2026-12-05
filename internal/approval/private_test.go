package approval

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// fakeEtc puts passwd and group where groupOthers reads them.
func fakeEtc(t *testing.T, passwd, group string) {
	t.Helper()
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "passwd"), []byte(passwd), 0o644)
	os.WriteFile(filepath.Join(d, "group"), []byte(group), 0o644)
	was := etc
	etc = d
	t.Cleanup(func() { etc = was })
}

func hasACL(t *testing.T, path string) []aclEntry {
	t.Helper()
	acl, err := readACL(path)
	if err != nil {
		t.Fatal(err)
	}
	return acl
}

// A record and its folder are readable by their user alone, by an ACL (#66).
func TestARecordIsReadableByItsUserAlone(t *testing.T) {
	h := newHome(t)
	h.approve("m")
	uid := uint32(os.Getuid())
	for path, read := range map[string]uint16{h.Records: 5, h.Records + "/m.json": 4} {
		acl := hasACL(t, path)
		if acl == nil {
			t.Skip("no ACLs where the tests run")
		}
		var user, group, mask, other = -1, -1, -1, -1
		for _, e := range acl {
			switch e.tag {
			case aclUser:
				if e.id == uid {
					user = int(e.perm)
				} else {
					t.Errorf("%s: user %d in the ACL", path, e.id)
				}
			case aclGroupObj:
				group = int(e.perm)
			case aclGroup:
				t.Errorf("%s: group %d in the ACL", path, e.id)
			case aclMask:
				mask = int(e.perm)
			case aclOther:
				other = int(e.perm)
			}
		}
		if user != int(read) || group != 0 || mask != int(read) || other != 0 {
			t.Errorf("%s: user %d group %d mask %d other %d", path, user, group, mask, other)
		}
	}
	if h.state("m") != Approved {
		t.Error("its own record does not count")
	}
}

// A record others can read does not count, by its mode, its ACL or a group
// shared with them; approving again fixes it.
func TestARecordOthersCanReadDoesNotCount(t *testing.T) {
	uid, gid := os.Getuid(), os.Getgid()
	me := "me" + strconv.Itoa(uid)
	for name, c := range map[string]struct {
		passwd, group string
		change        func(path string) error
		why           string
	}{
		"everyone": {change: func(p string) error { return os.Chmod(p, 0o644) }, why: "read by everyone"},
		"another user by the ACL": {change: func(p string) error {
			acl := privateACL(uid, false) // user_obj, user:uid, then user:uid+1:r--
			other := binary.LittleEndian.AppendUint32([]byte{aclUser, 0, 4, 0}, uint32(uid+1))
			return setACL(p, append(acl[:20:20], append(other, acl[20:]...)...))
		}, why: "user " + strconv.Itoa(uid+1)},
		"a shared group": {
			passwd: me + ":x:" + strconv.Itoa(uid) + ":" + strconv.Itoa(gid) + "::/:/bin/sh\nbob:x:4242:" + strconv.Itoa(gid) + "::/:/bin/sh\n",
			group:  "users:x:" + strconv.Itoa(gid) + ":\n",
			change: func(p string) error { syscall.Removexattr(p, aclName); return os.Chmod(p, 0o640) },
			why:    "which bob are in too",
		},
		"a member of its group": {
			passwd: me + ":x:" + strconv.Itoa(uid) + ":" + strconv.Itoa(gid) + "::/:/bin/sh\n",
			group:  "g:x:" + strconv.Itoa(gid) + ":" + me + ",alice\n",
			change: func(p string) error { syscall.Removexattr(p, aclName); return os.Chmod(p, 0o640) },
			why:    "alice",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if c.passwd != "" {
				fakeEtc(t, c.passwd, c.group)
			}
			h := newHome(t)
			h.approve("m")
			if hasACL(t, h.Records) == nil {
				t.Skip("no ACLs where the tests run")
			}
			if err := c.change(h.Records + "/m.json"); err != nil {
				t.Fatal(err)
			}
			_, err := h.Record("m")
			if err == nil || !strings.Contains(err.Error(), c.why) || !strings.Contains(err.Error(), "approve it again") {
				t.Fatalf("%v", err)
			}
			h.approve("m")
			if h.state("m") != Approved {
				t.Error("approving again did not fix it")
			}
		})
	}
}

// The folder of records counts too: listing it is reading it.
func TestAFolderOthersCanListDoesNotCount(t *testing.T) {
	h := newHome(t)
	h.approve("m")
	if hasACL(t, h.Records) == nil {
		t.Skip("no ACLs where the tests run")
	}
	os.Chmod(h.Records, 0o755)
	if _, err := h.Record("m"); err == nil || !strings.Contains(err.Error(), h.Records+" can be read by everyone") {
		t.Fatalf("%v", err)
	}
}

// Where there are no ACLs, the user's group may read: only when it is theirs
// alone. Otherwise nothing is written that would not count.
func TestWithoutACLsAGroupOfOnesOwn(t *testing.T) {
	was := setACL
	setACL = func(string, []byte) error { return syscall.EOPNOTSUPP }
	t.Cleanup(func() { setACL = was })
	uid, gid := strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid())
	me := "me" + uid

	fakeEtc(t, me+":x:"+uid+":"+gid+"::/:/bin/sh\n", "mine:x:"+gid+":\n")
	h := newHome(t)
	h.approve("m")
	for path, want := range map[string]os.FileMode{h.Records: 0o750, h.Records + "/m.json": 0o640} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %v", path, st.Mode().Perm())
		}
	}
	if h.state("m") != Approved {
		t.Error("a record of one's own group does not count")
	}

	fakeEtc(t, me+":x:"+uid+":"+gid+"::/:/bin/sh\n", "users:x:"+gid+":"+me+",carol\n")
	h = newHome(t)
	m, err := h.Read("m")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Approve(m); err == nil || !strings.Contains(err.Error(), "shared with carol") {
		t.Errorf("approved: %v", err)
	}
	// Said before anything is typed, where the filesystem has no ACLs.
	h.Group = os.Getgid()
	os.Chmod(h.Home, 0o755)
	os.Chmod(filepath.Dir(h.Home), 0o755)
	wasHas := hasACLs
	hasACLs = func(string) bool { return false }
	t.Cleanup(func() { hasACLs = wasHas })
	if err := h.Usable(); err == nil || !strings.Contains(err.Error(), "carol") {
		t.Errorf("not said first: %v", err)
	}
	hasACLs = func(string) bool { return true }
	if err := h.Usable(); err != nil {
		t.Errorf("with ACLs: %v", err)
	}
}

// A group no file of the system's names is not known to be anyone's alone.
func TestAnUnknownGroupIsShared(t *testing.T) {
	fakeEtc(t, "", "")
	if others := groupOthers(4321, 1000); len(others) == 0 {
		t.Error("taken as alone")
	}
	if others := groupOthers(0, 1000); len(others) == 0 {
		t.Error("root's group, unlisted, taken as alone")
	}
	fakeEtc(t, "", "root:x:0:root\n")
	if others := groupOthers(0, 1000); len(others) != 0 {
		t.Errorf("root's group: %v", others)
	}
}
