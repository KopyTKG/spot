package ui

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

// commandStopDelay is how long a stopped command has to end by itself before it
// is killed.
var commandStopDelay = 2 * time.Second

// commands counts the submit commands that run.
var commands sync.WaitGroup

// WaitCommands returns once no submit command runs. A process calls it before
// it exits: a dialog that ends stops its command, which takes a moment.
func WaitCommands() { commands.Wait() }

// runCommand runs cmd to completion and returns what it wrote to stdout and
// stderr and its exit status (0 on success). It is complete when nothing holds
// its output open any more: a program it leaves running (`prog &`) is waited
// for too, as its next write would otherwise kill it. refused is a command the
// check of its setup did not let start; the rest is then empty.
//
// Cancelling ctx (Esc, the dialog ending) stops it and all that is still in its
// process group (stopGroup). stopped is whether that cut the command itself
// short; one that had exited before has its result.
func runCommand(ctx context.Context, check shell.Check, cmd string, env []string, dir string) (stdout, stderr string, status int, stopped bool, refused error) {
	c, err := shell.Command(nil, check, cmd, env, dir) // ctx is acted on here
	if err != nil {
		return "", "", 0, false, err
	}
	failed := func(err error) (string, string, int, bool, error) {
		return "", err.Error() + "\n", 127, false, nil
	}
	// Pipes of our own: exec's cannot be let go of once the command has exited.
	outR, outW, err := os.Pipe()
	if err != nil {
		return failed(err)
	}
	defer outR.Close()
	errR, errW, err := os.Pipe()
	if err != nil {
		outW.Close()
		return failed(err)
	}
	defer errR.Close()
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Stdout, c.Stderr = outW, errW
	err = c.Start()
	outW.Close()
	errW.Close()
	if err != nil {
		return failed(err)
	}

	var so, se capture.Buffer
	var reading sync.WaitGroup
	reading.Go(func() { io.Copy(&so, outR) })
	reading.Go(func() { io.Copy(&se, errR) })
	exited, over := make(chan struct{}), make(chan struct{})
	go func() {
		err = c.Wait()
		close(exited)
		reading.Wait()
		close(over)
	}()
	select {
	case <-over:
	case <-ctx.Done():
		select {
		case <-exited:
		default:
			stopped = true
		}
		stopGroup(c.Process.Pid)
		c.Process.Kill() // nothing, once it has been waited for
		// What left the group may still hold the output: let go of it.
		select {
		case <-over:
		case <-time.After(100 * time.Millisecond):
			outR.Close()
			errR.Close()
			<-over
		}
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return so.String(), se.String(), 0, stopped, nil
	case errors.As(err, &ee):
		return so.String(), se.String(), ee.ExitCode(), stopped, nil
	default:
		return so.String(), err.Error() + "\n", 127, stopped, nil
	}
}

// stopGroup ends every process of a command's group: SIGTERM, and SIGKILL for
// what is still there after commandStopDelay.
func stopGroup(group int) {
	syscall.Kill(-group, syscall.SIGTERM)
	for end := time.Now().Add(commandStopDelay); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
			return
		}
	}
	syscall.Kill(-group, syscall.SIGKILL)
}
