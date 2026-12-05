package ui

import (
	"context"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/config"
)

// A config that names a built-in action (#36) is checked when it opens, with
// what is registered here: the kinds the binary links (internal/action/all).
func init() {
	config.CheckAction = func(do string, args map[string]any) error {
		_, err := action.Check(action.Request{Do: do, Args: args}, action.Asker{Config: true})
		return err
	}
}

// actionTimeout is how long an action of a menu entry or button may take.
const actionTimeout = 10 * time.Second

// doAction does the action a config names, as a config: no grant is needed,
// and it is checked again, by action.Do. It blocks: call it off the main loop.
// It ends with ctx: the dialog's actionContext, which ends with the dialog.
func doAction(ctx context.Context, a config.ActionCall) error {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	_, err := action.Do(ctx, action.Request{Do: a.Do(), Args: a.Args()}, action.Asker{Config: true})
	return err
}

// actionContext is what the dialog's actions run in: cancelled when it ends
// (Esc, closing, --dismiss), so that what an action waits on is given up and
// what it started is stopped. Main loop only.
func (d *dialog) actionContext() context.Context {
	if d.actions == nil {
		d.actions, d.stopActions = context.WithCancel(context.Background())
	}
	return d.actions
}

// endActions cancels what the dialog's actions still do.
func (d *dialog) endActions() {
	if d.stopActions != nil {
		d.stopActions()
	}
}

// act does a button's action off the main loop, answering like a command:
// what refuses or fails is reported as a failed command is.
func (b *builder) act(a config.ActionCall, done func(stdout, stderr string, status int)) {
	ctx := b.d.actionContext()
	go func() {
		err := doAction(ctx, a)
		coreglib.IdleAdd(func() {
			if b.d.done {
				return
			}
			if err != nil {
				done("", err.Error()+"\n", 1)
				return
			}
			done("", "", 0)
		})
	}()
}
