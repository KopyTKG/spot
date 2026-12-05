package approval

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A poll interrupted by one of the runtime's signals is polled again: the
// rest of a split key still counts (TestKeysOneByteAtATime failed so).
func TestAnInterruptedPollIsPolledAgain(t *testing.T) {
	calls := 0
	got := pollIn(func(ms int) (int, error) {
		calls++
		if calls < 3 {
			return -1, unix.EINTR
		}
		return 1, nil
	}, 100*time.Millisecond)
	if !got || calls != 3 {
		t.Errorf("%v after %d polls", got, calls)
	}
	// Nothing within the time is nothing; another error is nothing too.
	if pollIn(func(int) (int, error) { return 0, nil }, 10*time.Millisecond) {
		t.Error("nothing came, and it said more")
	}
	if pollIn(func(int) (int, error) { return -1, unix.EBADF }, 10*time.Millisecond) {
		t.Error("an error, and it said more")
	}
	// Interrupted for ever: it ends with its time.
	start := time.Now()
	if pollIn(func(int) (int, error) { time.Sleep(time.Millisecond); return -1, unix.EINTR }, 20*time.Millisecond) || time.Since(start) > time.Second {
		t.Error("an interrupted poll did not end")
	}
}
