package ui

import (
	"errors"
	"os"
	"slices"
	"unicode/utf8"

	"gitlab.com/KopyTKG/spot/internal/launcher"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// detached starts a command left to run on its own; a test puts in a fake.
var detached = launcher.Detached

// openDialog shows the config a menu entry or a tile names. One that has to have
// a process of its own is started as `spot <file>`, with back as the command of
// its Back; the dialog asking is then over (end). Nothing comes into its window
// then, so it lets go of the screen at once. One shown in the same window does
// not end it here: the shell puts the new dialog over it.
//
// A normal window (stays) is not over: it closes only when its user closes it
// or submits it. It stays as it is, and the other has no Back, as the window to
// go back to is still there.
func openDialog(d *dialog, check shell.Check, from, name string, env []string, dir, back string, stays bool, say func(string), end func()) {
	own := func() {
		self, err := os.Executable()
		if err != nil || !utf8.ValidString(self) {
			self = "spot"
		}
		env := slices.Clip(withoutEnv(env, "SPOT_BACK"))
		if back != "" && !stays {
			env = append(env, "SPOT_BACK="+back)
		}
		cmd := shellQuote(self) + " " + shellQuote(scheduler.OpenedPath(from, name, env))
		start, err := detached(check, cmd, env, dir)
		if err != nil {
			say(err.Error())
			return
		}
		if stays {
			say("")
		} else {
			end()
		}
		start()
	}
	if d.open == nil {
		own()
		return
	}
	say("")
	d.open(name, func(err error) {
		if errors.Is(err, scheduler.ErrOwnProcess) {
			own()
			return
		}
		say(err.Error())
	})
}
