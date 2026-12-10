package main

import (
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// What a mod left running is gone when killAll returns: programs that
// detached themselves, and a loop that keeps starting new ones.
func TestKillAllLeavesNothing(t *testing.T) {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		t.Skip(err)
	}
	for _, script := range []string{
		"(sleep 31.9 &); (sleep 31.9 &)", // orphans, adopted by this process
		"while :; do sleep 31.9 & done",  // keeps starting more
	} {
		cmd := exec.Command("sh", "-c", script)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		go cmd.Wait()
		time.Sleep(200 * time.Millisecond)
		if len(descendants()) == 0 {
			t.Fatalf("%s: nothing to kill", script)
		}
		killAll()
		if left := descendants(); len(left) != 0 {
			t.Errorf("%s: left %v", script, left)
		}
	}
}
