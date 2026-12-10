package ui

import (
	"context"
	"errors"
	"log"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/capture"
	"gitlab.com/KopyTKG/spot/internal/sandbox"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// wlCopy is the program that copies: the system's, never one found on PATH.
var wlCopy = filepath.Join(sandbox.SystemPath, "wl-copy")

// copyText puts text on the clipboard. wl-copy gets it as it is, on its input,
// with no shell between; it stays to serve it after we are gone, which a dialog
// shown by its own process could not do itself.
func copyText(text string, env []string, dir string) error {
	c := exec.Command(wlCopy)
	c.Env, c.Dir = env, dir
	c.Stdin = strings.NewReader(text)
	err := c.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("wl-copy is not installed (package wl-clipboard)")
	}
	return err
}

// spawn starts cmd and does not wait for it to finish. An error is a command
// the check of its setup refused (#56): nothing started.
func spawn(check shell.Check, cmd string, env []string, dir string) error {
	c, err := shell.Command(nil, check, cmd, env, dir)
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		log.Printf("spawn: %v", err)
		return nil
	}
	go c.Wait() // reap it: the daemon outlives its children
	return nil
}

// commandWaitDelay is how long a stopped command's group, or what a command
// left running, may keep its output open.
var commandWaitDelay = 2 * time.Second

// runCommand runs cmd to completion and returns what it wrote to stdout and
// stderr and its exit status (0 on success). refused is a command the check of
// its setup did not let start; the rest is then empty.
//
// Cancelling ctx (Esc, the dialog ending) stops it: SIGTERM to its process
// group, so what the shell started goes too. What it leaves running with its
// output (`prog &`) is given commandWaitDelay, then no longer waited for.
func runCommand(ctx context.Context, check shell.Check, cmd string, env []string, dir string) (stdout, stderr string, status int, refused error) {
	var so, se capture.Buffer
	c, err := shell.Command(ctx, check, cmd, env, dir)
	if err != nil {
		return "", "", 0, err
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }
	c.WaitDelay = commandWaitDelay
	c.Stdout, c.Stderr = &so, &se
	err = c.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // it succeeded; what it left running kept its output open
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return so.String(), se.String(), 0, nil
	case errors.As(err, &ee):
		return so.String(), se.String(), ee.ExitCode(), nil
	default:
		return so.String(), err.Error() + "\n", 127, nil
	}
}
