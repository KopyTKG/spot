package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
)

// A password prompt is shown by a process of its own, never by the daemon, on
// the overlay layer. Whatever spot window takes the keyboard last gets what is
// typed, so while a prompt is up no other may: the daemon's would be drawn
// under the prompt and be given the password, and a second prompt would take
// the rest of it. A prompt holds this lock while it is up; the others look at
// it before they take the keyboard.
//
// The lock lies in the runtime folder, beside the daemon's usual socket, which
// no mod may be granted (S36), whatever socket this spot uses: a dev build's
// daemon and the installed one share the screen.
func promptLockPath() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/run/user/" + strconv.Itoa(os.Getuid())
	}
	return filepath.Join(dir, "spot-prompt.lock")
}

// HoldPrompt waits until no other password prompt is up, then holds the lock
// until release is called. Without a lock file (no runtime folder) it holds
// nothing: the prompt is still shown.
func HoldPrompt() (release func()) {
	f, err := os.OpenFile(promptLockPath(), os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		return func() {}
	}
	if flock(f, syscall.LOCK_EX) != nil {
		f.Close()
		return func() {}
	}
	return func() { f.Close() }
}

// promptUp reports whether a password prompt holds the lock.
func promptUp() bool {
	f, err := os.Open(promptLockPath())
	if err != nil {
		return false
	}
	defer f.Close() // and with it the lock, if this got it
	return errors.Is(flock(f, syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// afterPrompt calls fn on the main loop once no password prompt holds the
// lock.
func afterPrompt(fn func()) {
	go func() {
		if f, err := os.Open(promptLockPath()); err == nil {
			flock(f, syscall.LOCK_SH)
			f.Close()
		}
		coreglib.IdleAdd(fn)
	}()
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
