package ui

import (
	"errors"
	"log"
	"os"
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
// The lock is on the runtime folder itself, not on a file in it: a file could
// be made by root, be a folder or be moved away, and the lock would be off
// without a word. No mod may be granted that folder (S36). It is the same
// whatever socket this spot uses: a dev build's daemon and the installed one
// share the screen.
func promptLockPath() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return dir
	}
	return "/run/user/" + strconv.Itoa(os.Getuid())
}

// Prompt is the lock a password prompt holds while it can be typed into.
type Prompt struct{ f *os.File }

// HoldPrompt waits until no other password prompt is up, then holds the lock.
// Without a runtime folder it holds nothing, and says so: the prompt is still
// shown.
func HoldPrompt() *Prompt {
	f, err := os.Open(promptLockPath())
	if err == nil {
		if err = flock(f, syscall.LOCK_EX); err != nil {
			f.Close()
		}
	}
	if err != nil {
		log.Printf("other dialogs may take the keyboard from this password prompt: %v", err)
		return &Prompt{}
	}
	return &Prompt{f}
}

// Release lets other dialogs show: the prompt is gone, or runs its command,
// which may itself open one.
func (p *Prompt) Release() {
	if p.f != nil {
		flock(p.f, syscall.LOCK_UN)
	}
}

// tryHold takes the lock again if no other prompt has it.
func (p *Prompt) tryHold() bool {
	return p.f == nil || flock(p.f, syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

// wait takes the lock again once no other prompt has it.
func (p *Prompt) wait() {
	if p.f != nil {
		flock(p.f, syscall.LOCK_EX)
	}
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
