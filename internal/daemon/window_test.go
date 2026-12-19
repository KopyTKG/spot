package daemon

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Asking for an open window again reaches that window, and only that one; what
// one that was killed left behind is in nobody's way.
func TestAWindowIsAskedAgain(t *testing.T) {
	run, err := os.MkdirTemp("", "spw") // short: a socket path is at most 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(run)
	t.Setenv("XDG_RUNTIME_DIR", run)
	dir := t.TempDir()
	a, b, link := filepath.Join(dir, "a.toml"), filepath.Join(dir, "b.toml"), filepath.Join(dir, "link.toml")
	os.WriteFile(a, nil, 0o600)
	os.Symlink(a, link)
	if CloseWindow(a) {
		t.Error("there is no window")
	}
	// Killed: its socket stays and nobody answers.
	l, err := net.Listen("unix", windowSocket(a))
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	if CloseWindow(a) {
		t.Error("a window that was killed answered")
	}
	asked := make(chan bool, 4)
	stop, first := onWindowAsked(a, func() { asked <- true })
	if !first {
		t.Fatal("what a killed window left is in the way")
	}
	if _, first := onWindowAsked(a, func() {}); first {
		t.Error("two windows at the same moment")
	}
	if !CloseWindow(link) || CloseWindow(b) {
		t.Error("the wrong window was asked")
	}
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the window did not hear")
	}
	if len(asked) > 0 {
		t.Error("looking whether it is there closed it")
	}
	stop()
	if CloseWindow(a) {
		t.Error("a closed window answered")
	}
}
