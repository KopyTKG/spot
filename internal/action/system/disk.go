package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// disk: the filesystems mounted, and how full each is, as df shows them. The
// mounts are read from /proc/self/mounts, the numbers from statfs: no program
// runs, nothing is read of what the filesystems hold. A mod has no statfs of
// its own (#70).
func init() {
	action.Register(action.Spec{
		Do: "disk.read", Kind: "disk", Grant: "read", Read: true,
		About: "the filesystems mounted, as df shows them: mount, device, type, size, used, free (bytes) and id (one per filesystem: a btrfs's subvolumes share it)",
	}, func(_ context.Context, _ action.Checked) (any, error) {
		return filesystems()
	})
}

// mountsFile is where the mounts are read: tests have another.
var mountsFile = "/proc/self/mounts"

// statfs is the kernel's: tests have another.
var statfs = unix.Statfs

func filesystems() ([]any, error) {
	b, err := os.ReadFile(mountsFile)
	if err != nil {
		return nil, errors.New("the mounts cannot be read: " + err.Error())
	}
	type fs struct{ mount, device, typ string }
	var order []string
	by := map[string]fs{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		m := fs{device: unmangle(f[0]), mount: unmangle(f[1]), typ: f[2]}
		// What is mounted over another hides it: the last one counts.
		if _, ok := by[m.mount]; !ok {
			order = append(order, m.mount)
		}
		by[m.mount] = m
	}
	out := []any{}
	for _, mount := range order {
		m := by[mount]
		var st unix.Statfs_t
		if statfs(m.mount, &st) != nil || st.Blocks == 0 {
			continue // what is gone, or holds nothing: proc, sysfs, cgroup and the like
		}
		bs := uint64(st.Bsize)
		if st.Frsize > 0 {
			bs = uint64(st.Frsize)
		}
		size, free, avail := st.Blocks*bs, st.Bfree*bs, st.Bavail*bs
		// One filesystem, one id: its block device when it has one (a
		// btrfs's subvolumes each have an fsid of their own), else the fsid.
		id := fmt.Sprintf("%08x%08x", uint32(st.Fsid.Val[0]), uint32(st.Fsid.Val[1]))
		if strings.HasPrefix(m.device, "/") {
			id = m.device
		}
		out = append(out, map[string]any{
			"mount": m.mount, "device": m.device, "type": m.typ,
			"size": float64(size), "used": float64(size - free), "free": float64(avail),
			"id": id,
		})
	}
	return out, nil
}

// unmangle reads the octal escapes /proc/self/mounts writes for a space, a
// tab, a new line and a backslash.
func unmangle(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
