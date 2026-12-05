package ui

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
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
		c := exec.Command("xdg-terminal-exec", append([]string{self, "manage"}, args...)...)
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			return fmt.Errorf("opening a terminal (xdg-terminal-exec): %w", err)
		}
		go c.Wait()
		return nil
	}
}
