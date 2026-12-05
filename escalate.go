package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"

	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// The one way anything of spot's gets root: a script of yours (F15), and what
// it is asked to run. Variables for the tests alone: nothing in a file, a
// variable or a flag changes them (F20).
var (
	escalator   = "/etc/spot/escalate"
	writer      = "/usr/lib/spot/spot-approve"
	escalatedBy rootonly.Check // zero: root's, all the way up
)

const exampleEscalator = "/usr/share/spot/escalate.example"

// canEscalate reports why nothing can be run as root.
func canEscalate() error {
	err := escalatedBy.Program(escalator)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf(`approving needs %s, a script of yours that asks for your password and runs one command as root.
Read the example, then install it yourself:
  less %s
  sudo install -D -m 755 -o root -g root %s %s`, escalator, exampleEscalator, exampleEscalator, escalator)
	case err != nil:
		return fmt.Errorf("%s is not used: %w", escalator, err)
	}
	if err := escalatedBy.Program(writer); err != nil {
		return fmt.Errorf("the writer of approvals is not usable, it comes with spot's package: %w", err)
	}
	return nil
}

// escalate runs the writer of approvals through the escalator, as separate
// arguments and never as a shell line.
func escalate(reason, verb, name string, more ...string) error {
	if err := canEscalate(); err != nil {
		return err
	}
	c := exec.Command(escalator, append([]string{"spot", reason, "--", writer, verb, name}, more...)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}
