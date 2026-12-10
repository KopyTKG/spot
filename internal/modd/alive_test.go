package modd

import (
	"os"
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
