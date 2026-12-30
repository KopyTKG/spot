package ui

import (
	"context"
	"fmt"
	"log"
	"strings"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/launcher"
)

// submitter returns what Enter does once the key is not wanted by an item:
// validate, run what the config asks for, and end the dialog.
func (b *builder) submitter(root *gtk.Box, execErr *gtk.Label, end func(result)) func() {
	d := b.d
	// An insensitive widget loses the keyboard and does not get it back by
	// itself: what had it is given it again.
	var focused gtk.Widgetter
	setBusy := func(busy bool) {
		d.busy = busy
		if r := root.Root(); busy && r != nil {
			focused = r.Focus()
		}
		root.SetSensitive(!busy)
		if !busy && focused != nil {
			if t, ok := focused.(*gtk.Text); ok {
				t.GrabFocusWithoutSelecting()
			} else {
				gtk.BaseWidget(focused).GrabFocus()
			}
		}
		if busy && d.running != nil {
			d.running()
		}
	}
	// stays tells the shell that what ran is over and the dialog is still up
	// (it failed, or was refused): a replace that waited for it may go now.
	stays := func() {
		if !d.done && d.idle != nil {
			d.idle()
		}
	}

	submit := func() {
		if d.done || d.busy {
			return
		}
		if b.flipApp != nil { // the app center stays open
			b.flipApp()
			return
		}
		// A window is there to be left open: Enter does not close one that has
		// nothing to submit.
		if (b.cfg.Window || b.cfg.Widget()) && !b.cfg.Submits() && b.appsRes == nil {
			return
		}
		vals := make(map[string]string, len(b.values))
		for id, get := range b.values {
			vals[id] = get()
		}

		// Invalid items block submission; the first one takes focus.
		var firstBad *check
		for _, ck := range b.checks {
			ok := ck.item.Valid(vals[ck.item.ID])
			ck.mark(!ok)
			if !ok && firstBad == nil {
				firstBad = ck
			}
		}
		if firstBad != nil {
			b.reveal(firstBad.widget)
			firstBad.widget.GrabFocus()
			return
		}
		execErr.SetVisible(false)

		// An apps list with no [submit] of its own launches the selected app.
		if b.appsRes != nil && b.cfg.Submit.Exec == "" && b.cfg.Submit.Stdout == "" && b.cfg.Submit.Format == "" &&
			b.cfg.Submit.Call == "" && b.cfg.Submit.Copy == "" {
			if b.appsRes.Src != nil { // source rows: run the activate command
				rows := b.appsRes.Chosen()
				if len(rows) == 0 {
					return
				}
				src := b.appsRes.Src
				cmd, values, labels := launcher.ExpandChosen(src.Activate, rows, b.appsRes.SrcQuery)
				if src.Activate == "" {
					fmt.Fprintln(&d.out, values)
				} else {
					senv := append(append([]string(nil), b.env...), "SPOT_VALUE="+values, "SPOT_LABEL="+labels, "SPOT_QUERY="+b.appsRes.SrcQuery)
					if err := launcher.SpawnDetached(b.cfg.Check, cmd, senv, b.dir); err != nil {
						execErr.SetText(err.Error())
						execErr.SetVisible(true)
						return
					}
				}
				end(result{submitted: true})
				return
			}
			if e := b.appsRes.EntryByID(vals[b.appsID]); e != nil {
				if err := b.appsRes.Launch(b.cfg.Check, e, b.env, b.dir); err != nil {
					execErr.SetText(err.Error())
					execErr.SetVisible(true)
					return
				}
				end(result{submitted: true})
			}
			return
		}

		// What happens once any exec command has succeeded.
		finish := func() {
			if t := b.cfg.Submit.Copy; t != "" {
				if err := copyText(config.Expand(t, b.activeID, vals), b.env, b.dir); err != nil {
					execErr.SetText("copy: " + err.Error())
					execErr.SetVisible(true)
					return
				}
			}
			if b.cfg.Submit.Stdout != "" {
				fmt.Fprintln(&d.out, config.Expand(b.cfg.Submit.Stdout, b.activeID, vals))
			}
			if b.cfg.Submit.Format == "json" {
				multi := map[string][]string{}
				for id, get := range b.multiValues {
					multi[id] = get()
				}
				js, err := config.BuildJSON(b.cfg.AllItems(), vals, multi, b.activeID)
				if err != nil {
					log.Printf("json: %v", err)
				} else {
					fmt.Fprintln(&d.out, js)
				}
			}
			end(result{submitted: true})
		}

		if call := b.cfg.Submit.Call; call != "" {
			if err := b.cfg.LeadingDash(vals); err != nil {
				execErr.SetText(err.Error())
				execErr.SetVisible(true)
				return
			}
			args := make([]string, len(b.cfg.Submit.Args))
			for i, t := range b.cfg.Submit.Args {
				args[i] = config.Expand(t, b.activeID, vals)
			}
			setBusy(true)
			b.call(call, args, func(_, stderr string, status int) {
				setBusy(false)
				defer stays()
				switch {
				case status == 0:
					finish()
				case b.cfg.Submit.OnError == "exit":
					d.errOut.WriteString(stderr)
					end(result{code: status})
				default:
					execErr.SetText(strings.TrimSpace(stderr))
					execErr.SetVisible(true)
				}
			})
			return
		}
		if b.cfg.Submit.Exec == "" {
			finish()
			return
		}
		if err := b.cfg.LeadingDash(vals); err != nil {
			execErr.SetText(err.Error())
			execErr.SetVisible(true)
			return
		}
		cmd := config.Expand(b.cfg.Submit.Exec, b.activeID, vals)
		env, err := config.SubmitEnv(b.env, b.activeID, vals)
		if err != nil {
			execErr.SetText(err.Error())
			execErr.SetVisible(true)
			return
		}
		if b.cfg.Submit.Spawn {
			if err := spawn(b.cfg.Check, cmd, env, b.dir); err != nil {
				execErr.SetText(err.Error())
				execErr.SetVisible(true)
				return
			}
			finish()
			return
		}
		// Run off the main loop. The daemon serves other dialogs meanwhile, and
		// a command that itself calls `spot` (a sub-dialog) would otherwise
		// wait on a loop that is waiting on it.
		// Esc stops it, and the dialog ends with it (the dialog ending
		// otherwise stops it too, through actionContext): what the caller is
		// told, "cancelled", is then what happened. A command that was over,
		// with only what it left running stopped, keeps its result.
		ctx, stop := context.WithCancel(d.actionContext())
		d.stopRun = stop
		setBusy(true)
		commands.Add(1)
		go func() {
			stdout, stderr, status, stopped, refused := runCommand(ctx, b.cfg.Check, cmd, env, b.dir)
			commands.Done()
			coreglib.IdleAdd(func() {
				stop()
				d.stopRun = nil
				setBusy(false)
				if d.done {
					return
				}
				if stopped {
					end(result{})
					return
				}
				defer stays()
				if refused != nil { // whatever on_error says: nothing ran
					execErr.SetText(refused.Error())
					execErr.SetVisible(true)
					return
				}
				// The output of a run that failed is the caller's only if the
				// dialog ends with it: shown, the dialog stays, and a run that
				// then succeeds answers alone.
				if status != 0 {
					if b.cfg.Submit.OnError == "exit" {
						d.out.WriteString(stdout)
						d.errOut.WriteString(stderr)
						end(result{code: status})
						return
					}
					msg := strings.TrimSpace(stderr)
					if msg == "" {
						msg = fmt.Sprintf("command failed (exit status %d)", status)
					}
					execErr.SetText(msg)
					execErr.SetVisible(true)
					return
				}
				d.out.WriteString(stdout)
				finish()
			})
		}()
	}
	return submit
}

// check ties an item's required / pattern rules to its widget.
type check struct {
	item   config.Item
	widget *gtk.Widget
	msg    *gtk.Label // optional error text under the item
}

func (c *check) mark(invalid bool) {
	if invalid {
		c.widget.AddCSSClass("spot-invalid")
	} else {
		c.widget.RemoveCSSClass("spot-invalid")
	}
	if c.msg != nil {
		c.msg.SetVisible(invalid)
	}
}

func (c *check) clear() { c.mark(false) }
