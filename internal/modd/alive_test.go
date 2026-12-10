package modd

import (
	"os"
	"os/exec"
	"testing"
)

// A process is alive unless it is gone: one that may not be signalled is
// alive too, so its scopes are not stopped.
func TestAlive(t *testing.T) {
	if !alive(os.Getpid()) {
		t.Error("this process is not alive")
	}
	if os.Geteuid() != 0 && !alive(1) { // init: there, and not ours to signal
		t.Error("a process that may not be signalled is not alive")
	}
}

// A pid another program has taken is not a daemon's: its scopes are stale.
func TestDaemonAlive(t *testing.T) {
	if !daemonAlive(os.Getpid()) {
		t.Error("this process is not")
	}
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	if daemonAlive(cmd.Process.Pid) {
		t.Error("another program is taken for a daemon")
	}
}
