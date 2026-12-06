package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// disk: the filesystems mounted, and how full each is, as df shows them. The
// mounts are read from /proc/self/mountinfo, the numbers from statfs: no program
// runs, nothing is read of what the filesystems hold. A mod has no statfs of
// its own (#70).
func init() {
	action.Register(action.Spec{
		Do: "disk.read", Kind: "disk", Grant: "read", Read: true,
		About: "the filesystems mounted, as df shows them: mount, device, type, size, used, free (bytes) and id (one per filesystem: a btrfs's subvolumes share it)",
	}, func(ctx context.Context, _ action.Checked) (any, error) {
		return filesystems(ctx)
	})
}

// mountsFile is where the mounts are read: tests have another.
var mountsFile = "/proc/self/mountinfo"

// statfs and mountID are the kernel's: tests have others. mountID is the id of
// the mount a path is on, as a lookup of it finds it now.
var (
	statfs  = unix.Statfs
	mountID = func(path string) (uint64, error) {
		var x unix.Statx_t
		err := unix.Statx(unix.AT_FDCWD, path, unix.AT_NO_AUTOMOUNT|unix.AT_SYMLINK_NOFOLLOW, unix.STATX_MNT_ID, &x)
		return x.Mnt_id, err
	}
)

// statfsTime is how long one mount may take to answer: a hung network mount
// or FUSE daemon blocks a lookup in the kernel, where nothing can stop it.
var statfsTime = 500 * time.Millisecond

// skipped are types that must not be looked at: an automount point mounts
// what it stands for when it is (df leaves it out too).
var skipped = map[string]bool{"autofs": true}

// hung are the mounts that have not answered yet: not asked again while they
// have not, so that each call does not leave one more thread stuck.
var hung sync.Map

type mounted struct {
	id                 uint64
	mount, device, typ string
}

// look is the mount's numbers, if it is the one a lookup of its path finds
// (not one hidden by another mounted over it or over a folder above it) and
// it answers in time.
func look(ctx context.Context, m mounted) (unix.Statfs_t, bool) {
	if _, stuck := hung.Load(m.mount); stuck {
		return unix.Statfs_t{}, false
	}
	type result struct {
		st unix.Statfs_t
		ok bool
	}
	done := make(chan result, 1)
	hung.Store(m.mount, true)
	go func() {
		defer hung.Delete(m.mount)
		var st unix.Statfs_t
		id, err := mountID(m.mount)
		ok := err == nil && id == m.id && statfs(m.mount, &st) == nil
		done <- result{st, ok}
	}()
	t := time.NewTimer(statfsTime)
	defer t.Stop()
	select {
	case r := <-done:
		return r.st, r.ok
	case <-t.C:
	case <-ctx.Done():
	}
	return unix.Statfs_t{}, false
}

// mounts are the lines of mountinfo: "ID PARENT MAJ:MIN ROOT MOUNT OPTIONS
// [OPTIONAL...] - TYPE SOURCE SUPEROPTIONS".
func mounts() ([]mounted, error) {
	b, err := os.ReadFile(mountsFile)
	if err != nil {
		return nil, errors.New("the mounts cannot be read: " + err.Error())
	}
	var out []mounted
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		dash := slices.Index(f, "-")
		if len(f) < 6 || dash < 6 || dash+2 >= len(f) {
			continue
		}
		id, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		out = append(out, mounted{id: id, mount: unmangle(f[4]), typ: f[dash+1], device: unmangle(f[dash+2])})
	}
	return out, nil
}

func filesystems(ctx context.Context) ([]any, error) {
	ms, err := mounts()
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, m := range ms {
		if skipped[m.typ] {
			continue
		}
		st, ok := look(ctx, m)
		if !ok || st.Blocks == 0 {
			continue // hidden, gone, not answering, or holding nothing: proc, sysfs, cgroup and the like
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

// unmangle reads the octal escapes the kernel writes for a space, a tab, a
// new line and a backslash.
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
