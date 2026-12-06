package system

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/action"
)

func TestDiskRead(t *testing.T) {
	info := filepath.Join(t.TempDir(), "mountinfo")
	// The ids a lookup of each path finds now: /mnt/x has two mounts, the
	// second on top; /srv/old is under a mount made later on /srv.
	found := map[string]uint64{"/proc": 20, "/": 21, "/home": 22, "/boot": 23, "/run/media/me/My Disk": 24,
		"/mnt/x": 26, "/scratch": 28, "/tmp": 29, "/srv": 32, "/srv/old": 32, "/gone": 27, "/net": 33}
	os.WriteFile(info, []byte(`20 1 0:5 / /proc rw - proc proc rw
24 21 8:17 / /run/media/me/My\040Disk rw shared:5 - ext4 /dev/sdb1 rw
21 1 0:30 /@ / rw shared:1 - btrfs /dev/nvme0n1p2 rw
22 21 0:30 /@home /home rw shared:2 - btrfs /dev/nvme0n1p2 rw
23 21 259:1 / /boot rw - vfat /dev/nvme0n1p1 rw
25 21 8:33 / /mnt/x rw - ext4 /dev/sdc1 rw
26 25 8:49 / /mnt/x rw - xfs /dev/sdd1 rw
27 21 8:1 / /gone rw - ext4 gone rw
28 21 0:40 / /scratch rw - tmpfs tmpfs rw
29 21 0:41 / /tmp rw - tmpfs tmpfs rw
30 21 0:42 / /efi rw - autofs systemd-1 rw
31 21 8:65 / /srv/old rw - ext4 /dev/sde1 rw
32 21 8:81 / /srv rw - ext4 /dev/sdf1 rw
33 21 0:50 / /net rw - nfs server:/x rw
malformed line
`), 0o600)
	oldM, oldS, oldID, oldT := mountsFile, statfs, mountID, statfsTime
	t.Cleanup(func() { mountsFile, statfs, mountID, statfsTime = oldM, oldS, oldID, oldT })
	mountsFile, statfsTime = info, 50*time.Millisecond
	mountID = func(path string) (uint64, error) {
		switch path {
		case "/efi":
			t.Error("an automount point was looked at")
		case "/gone":
			return 0, errors.New("ENOENT")
		case "/net":
			select {} // a hung network mount
		}
		return found[path], nil
	}
	statfs = func(path string, st *unix.Statfs_t) error {
		*st = unix.Statfs_t{Bsize: 4096, Frsize: 4096}
		switch path {
		case "/proc":
		case "/", "/home":
			// btrfs: each subvolume has an fsid of its own.
			st.Blocks, st.Bfree, st.Bavail, st.Fsid.Val = 1000, 400, 300, [2]int32{1, int32(len(path))}
		default:
			st.Blocks, st.Bfree, st.Bavail, st.Fsid.Val = 100, 50, 50, [2]int32{int32(len(path)), int32(path[1])}
		}
		return nil
	}
	got, err := action.Do(context.Background(), action.Request{Do: "disk.read"},
		action.Asker{Mod: "m", Grants: map[string]map[string]string{"disk": {"read": "why"}}})
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(got)
	var fs []struct {
		Mount, Device, Type, ID string
		Size, Used, Free        float64
	}
	json.Unmarshal(js, &fs)
	var mounts []string
	for _, f := range fs {
		mounts = append(mounts, f.Mount)
	}
	want := []string{"/run/media/me/My Disk", "/", "/home", "/boot", "/mnt/x", "/scratch", "/tmp", "/srv"}
	if len(mounts) != len(want) {
		t.Fatalf("mounts %q, want %q", mounts, want)
	}
	for i := range want {
		if mounts[i] != want[i] {
			t.Fatalf("mounts %q, want %q", mounts, want)
		}
	}
	if fs[1].Size != 4096000 || fs[1].Used != 4096*600 || fs[1].Free != 4096*300 || fs[1].Type != "btrfs" {
		t.Errorf("/: %+v", fs[1])
	}
	if fs[1].ID != fs[2].ID || fs[1].ID == fs[3].ID {
		t.Errorf("subvolumes of one filesystem share their id, others do not: %s", js)
	}
	if fs[4].Type != "xfs" {
		t.Errorf("what is mounted over another: %+v", fs[4])
	}
	if fs[5].ID == fs[6].ID {
		t.Errorf("two tmpfs are two filesystems: %s", js)
	}
	if _, err := action.Do(context.Background(), action.Request{Do: "disk.read"},
		action.Asker{Mod: "m", Grants: map[string]map[string]string{"disk": {}}}); err == nil {
		t.Error("without permissions.disk read")
	}
}

func TestUnmangle(t *testing.T) {
	for in, want := range map[string]string{`a\040b`: "a b", `a\011b`: "a\tb", `a\012b`: "a\nb", `a\134b`: `a\b`, `a\09`: `a\09`, `a\`: `a\`, `\999`: `\999`} {
		if got := unmangle(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
