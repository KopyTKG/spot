// Package shell is the one place spot starts a command line of a config: as
// `sh -c line`, and only once the check of the config's setup has let it
// (#56, F13). A test makes sure no other package starts a shell.
package shell

import (
	"context"
	"errors"
	"os/exec"
)

// Check says whether line may start, with env and in dir as it would. nil lets
// every line start: a config in no setup, or a command that is spot's own.
type Check interface {
	Command(line string, env []string, dir string) error
}

// Refused is a line the check did not let start.
type Refused struct {
	Line string
	Err  error
}

func (e *Refused) Error() string { return "not run: " + e.Err.Error() }
func (e *Refused) Unwrap() error { return e.Err }

// IsRefused tells a line that was refused from one that failed.
func IsRefused(err error) bool {
	var r *Refused
	return errors.As(err, &r)
}

// Command is `sh -c line` with env and dir, once check has let it start. ctx
// may be nil for a command with no end set. The check is made here, when the
// command is made, and not when it is started: callers start it at once.
//
// inside are the lines of a config that line wraps and runs in turn, such as
// a terminal's `sh -c '…'` or an app's Exec in a launch template: each is
// checked as well, as the program they name is not line's first word.
func Command(ctx context.Context, check Check, line string, env []string, dir string, inside ...string) (*exec.Cmd, error) {
	if check != nil {
		for _, l := range append([]string{line}, inside...) {
			if err := check.Command(l, env, dir); err != nil {
				return nil, &Refused{Line: l, Err: err}
			}
		}
	}
	var c *exec.Cmd
	if ctx == nil {
		c = exec.Command("/usr/bin/sh", "-c", line)
	} else {
		c = exec.CommandContext(ctx, "/usr/bin/sh", "-c", line)
	}
	c.Env, c.Dir = env, dir
	return c, nil
}
