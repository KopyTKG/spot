package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/daemon"
	"gitlab.com/KopyTKG/spot/internal/disabled"
	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/manage"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/ui"
)

const manageUsage = `usage: spot manage                            a window of every widget, mod and setup
       spot manage open mod|setup|widget <name>   the same, on that one

In the window A approves what is shown, R takes an approval back, E disables or
enables a widget or mod, S shows or hides a widget. Approving asks for your
password or security key, through /etc/spot/escalate, every time.
`

// manageCommand is `spot manage`: a window of its own, in a process of its
// own. The daemon is left as it is: its window is an overlay with a config's
// stylesheet on its display, and it runs what dialogs and mods ask for. This
// one loads no config's look.
func manageCommand(args []string) int {
	if daemon.IsRoot() {
		return modsError("spot manage shows your own widgets, mods and setups: run it as yourself")
	}
	var choose []string
	switch {
	case len(args) == 3 && args[0] == "open" && (args[1] == "mod" || args[1] == "setup" || args[1] == "widget"):
		choose = args[1:]
	case len(args) != 0:
		fmt.Fprint(os.Stderr, manageUsage)
		return protocol.ExitUsage
	}
	s, err := modStore()
	if err != nil {
		return modsError("%v", err)
	}
	load := func() ui.Overview {
		mods, err := manage.Mods(s, modStates())
		widgets, werr := manage.Widgets(s)
		if werr != nil {
			fmt.Fprintf(os.Stderr, "spot: %v\n", werr)
		}
		off := map[string]bool{}
		for _, m := range mods {
			off[m.Name] = disabled.Is(disabled.Mod, m.Name)
		}
		return ui.Overview{Store: s, Mods: mods, ModsErr: err, Setups: manage.Setups(s), Widgets: widgets, ModOff: off}
	}
	if code := ui.RunManager(load, managerActions(s), choose); code != 0 {
		return modsError("spot manage needs a desktop to open its window on")
	}
	return 0
}

// managerActions are what the window can have done.
func managerActions(s approval.Store) ui.ManagerActions {
	return ui.ManagerActions{
		Approve: func(items []approval.Listed) (ui.Run, error) {
			var names []string
			for _, i := range items {
				names = append(names, i.Kind+" "+i.Name)
			}
			return writerRun("approve "+strings.Join(names, ", "), func() {
				for _, i := range items {
					if i.Kind == "mod" {
						reloadMods(i.Name)
					}
				}
			}, append([]string{"listed"}, approval.Args(items)...)...)
		},
		Revoke: func(kind, name string) (ui.Run, error) {
			verb := "revoke"
			if kind == "setup" {
				verb = "revoke-setup"
			}
			return writerRun("revoke the "+kind+" "+name, func() {
				if kind == "mod" {
					reloadMods(name) // stops it now
				}
			}, verb, name)
		},
		Widget: switchWidget,
		Mod: func(name string, off bool) error {
			if err := disabled.Set(disabled.Mod, name, off); err != nil {
				return err
			}
			reloadMods(name)
			return nil
		},
	}
}

// writerRun starts root's writer through the escalator with no terminal: the
// escalator then asks in spot's popup, or waits for a security key. after is
// called once it has succeeded.
func writerRun(reason string, after func(), args ...string) (ui.Run, error) {
	if err := canEscalate(); err != nil {
		return ui.Run{}, err
	}
	c, err := escalate.Command("approving", "spot", approval.Oneline(reason), append([]string{writer}, args...)...)
	if err != nil {
		return ui.Run{}, err
	}
	var said tail
	c.Stdin, c.Stdout, c.Stderr = nil, &said, &said // stdin is /dev/null: no terminal
	// A group of its own, so that cancelling ends the popup with it.
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.WaitDelay = 2 * time.Second
	if err := c.Start(); err != nil {
		return ui.Run{}, err
	}
	var cancelled atomic.Bool
	return ui.Run{
		Wait: func() error {
			err := c.Wait()
			switch {
			case cancelled.Load():
				return errors.New("cancelled")
			case err != nil:
				return fmt.Errorf("not done: %s", said.last(err))
			}
			after()
			return nil
		},
		Cancel: func() {
			cancelled.Store(true)
			syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
		},
	}, nil
}

// tail keeps the end of what the writer and the escalator said.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	return len(p), nil
}

// last is the last lines said, or err when nothing was.
func (t *tail) last(err error) string {
	lines := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	if said := strings.TrimSpace(strings.Join(lines[max(len(lines)-2, 0):], " ")); said != "" {
		return approval.Visible(said)
	}
	return err.Error()
}
