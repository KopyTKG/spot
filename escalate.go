package main

import (
	"fmt"
	"os"

	"gitlab.com/KopyTKG/spot/internal/escalate"
)

// writer is what the escalator is asked to run to approve: root's writer of
// approvals. A variable for the tests alone (F20).
var writer = "/usr/lib/spot/spot-approve"

// canEscalate reports why nothing can be run as root.
func canEscalate() error {
	if err := escalate.Usable("approving"); err != nil {
		return err
	}
	if err := escalate.By.Program(writer); err != nil {
		return fmt.Errorf("the writer of approvals is not usable, it comes with spot's package: %w", err)
	}
	return nil
}

// escalateWriter runs the writer of approvals through the escalator, as
// separate arguments and never as a shell line, at the terminal it was asked
// from.
func escalateWriter(reason, verb, name string, more ...string) error {
	if err := canEscalate(); err != nil {
		return err
	}
	c, err := escalate.Command("approving", "spot", reason, append([]string{writer, verb, name}, more...)...)
	if err != nil {
		return err
	}
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}
