package provider

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// TestRemoveNeverCrossesAMount runs itself again in a user and mount namespace
// of its own, where it may mount: a tmpfs, and a folder outside bound in, under
// the folder removal starts from. Nothing of them may go.
func TestRemoveNeverCrossesAMount(t *testing.T) {
	if os.Getenv("SPOT_MOUNT_PROBE") == "" {
		unshare, err := exec.LookPath("unshare")
		if err != nil {
			t.Skip("no unshare")
		}
		if exec.Command(unshare, "-rm", "true").Run() != nil {
			t.Skip("no user namespaces here")
		}
		c := exec.Command(unshare, "-rm", os.Args[0], "-test.run=^TestRemoveNeverCrossesAMount$", "-test.v")
		c.Env = append(os.Environ(), "SPOT_MOUNT_PROBE=1", "TMPDIR="+t.TempDir())
		out, err := c.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	d := t.TempDir()
	for _, sub := range []string{"w/mnt", "w/bind", "w/sub/b", "w/sub/c", "outside"} {
		os.MkdirAll(filepath.Join(d, sub), 0o700)
	}
	os.WriteFile(d+"/outside/secret", []byte("s"), 0o600)
	os.WriteFile(d+"/w/sub/c/f", []byte("f"), 0o600)
	t.Cleanup(func() {
		for _, at := range []string{"w/mnt", "w/bind", "w/sub/b"} {
			unix.Unmount(filepath.Join(d, at), unix.MNT_DETACH)
		}
	})
	if err := unix.Mount("tmpfs", d+"/w/mnt", "tmpfs", 0, ""); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(d+"/w/mnt/on-tmpfs", []byte("t"), 0o600)
	for _, at := range []string{"w/bind", "w/sub/b"} {
		if err := unix.Mount(d+"/outside", filepath.Join(d, at), "", unix.MS_BIND, ""); err != nil {
			t.Fatal(err)
		}
	}
	w, err := os.Open(d + "/w")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, name := range []string{"mnt", "bind", "sub"} {
		rm := remover{ctx: context.Background()}
		if err := rm.at(int(w.Fd()), name, 0); err == nil || !strings.Contains(err.Error(), "a mount is inside") {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
	for _, f := range []string{"outside/secret", "w/mnt/on-tmpfs"} {
		if _, err := os.Stat(filepath.Join(d, f)); err != nil {
			t.Errorf("%s went: %v", f, err)
		}
	}
}
