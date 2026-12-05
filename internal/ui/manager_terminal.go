package ui

import (
	"fmt"
	"gitlab.com/KopyTKG/spot/internal/sandbox"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// TerminalOpener opens a terminal running `spot manage <args>`: where the root
// writer shows what it read itself, and the password is asked (#61). The
// terminal is the desktop's default, through xdg-terminal-exec: nothing in a
// config chooses it (F14). spot is this very program, not one found on PATH.
func TerminalOpener() func(args ...string) error {
	return func(args ...string) error {
		self, err := os.Executable()
		if err != nil {
			return fmt.Errorf("cannot tell where spot is: %w", err)
		}
		c := exec.Command(filepath.Join(sandbox.SystemPath, "xdg-terminal-exec"), append([]string{self, "manage"}, args...)...)
		// Not from its cache: a file in ~/.cache that holds a whole command
		// line, which anything able to write there could have written; and
		// what it and the terminal find by name only in system folders (#36).
		c.Env = sandbox.SystemEnv(append(os.Environ(), "XTE_CACHE_ENABLED=false"))
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			return fmt.Errorf("opening a terminal (xdg-terminal-exec): %w", err)
		}
		// xdg-terminal-exec that finds no terminal ends at once: say so,
		// rather than that a terminal is open.
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("no terminal opened (xdg-terminal-exec: %v): set one in xdg-terminals.list, or run spot manage %s yourself", err, strings.Join(args, " "))
			}
		case <-time.After(time.Second):
		}
		return nil
	}
}
