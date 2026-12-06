package system

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/action"
)

func TestDiskRead(t *testing.T) {
	mounts := filepath.Join(t.TempDir(), "mounts")
	os.WriteFile(mounts, []byte(`proc /proc proc rw 0 0
/dev/nvme0n1p2 / btrfs rw,subvol=/@ 0 0
/dev/nvme0n1p2 /home btrfs rw,subvol=/@home 0 0
/dev/nvme0n1p1 /boot vfat rw 0 0
/dev/sdb1 /run/media/me/My\040Disk ext4 rw 0 0
/dev/sdc1 /mnt/x ext4 rw 0 0
/dev/sdd1 /mnt/x xfs rw 0 0
tmpfs /tmp tmpfs rw 0 0
tmpfs /run tmpfs rw 0 0
gone /gone ext4 rw 0 0
`), 0o600)
	oldM, oldS := mountsFile, statfs
	t.Cleanup(func() { mountsFile, statfs = oldM, oldS })
	mountsFile = mounts
	seen := []string{}
	statfs = func(path string, st *unix.Statfs_t) error {
		seen = append(seen, path)
		*st = unix.Statfs_t{Bsize: 4096, Frsize: 4096}
		switch path {
		case "/proc":
		case "/", "/home":
			// btrfs: each subvolume has an fsid of its own.
			st.Blocks, st.Bfree, st.Bavail, st.Fsid.Val = 1000, 400, 300, [2]int32{1, int32(len(path))}
		case "/gone":
			return errors.New("ENOENT")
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
	if len(fs) != 7 || fs[5].ID == fs[6].ID {
		t.Errorf("two tmpfs are two filesystems: %s", js)
	}
	if len(fs) < 5 {
		t.Fatalf("want /, /home, /boot, the disk with a space and the xfs over /mnt/x: %s", js)
	}
	if fs[0].Mount != "/" || fs[0].Size != 4096000 || fs[0].Used != 4096*600 || fs[0].Free != 4096*300 || fs[0].Type != "btrfs" {
		t.Errorf("/: %+v", fs[0])
	}
	if fs[0].ID != fs[1].ID || fs[0].ID == fs[2].ID {
		t.Errorf("subvolumes of one filesystem share their id, others do not: %s", js)
	}
	if fs[3].Mount != "/run/media/me/My Disk" {
		t.Errorf("the escaped space: %q", fs[3].Mount)
	}
	if fs[4].Mount != "/mnt/x" || fs[4].Type != "xfs" {
		t.Errorf("what is mounted over another: %+v", fs[4])
	}
	if _, err := action.Do(context.Background(), action.Request{Do: "disk.read"},
		action.Asker{Mod: "m", Grants: map[string]map[string]string{"disk": {}}}); err == nil {
		t.Error("without permissions.disk read")
	}
}
