package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/daemon"
	"github.com/KopyTKG/spot/internal/disabled"
	"github.com/KopyTKG/spot/internal/escalate"
	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/theme"
	"github.com/KopyTKG/spot/internal/themeswitch"
	"github.com/KopyTKG/spot/internal/ui"
)

const manageUsage = `usage: spot manage                            a window of every widget, mod and setup
       spot manage open mod|setup|widget|theme <name>
                                           the same, on that one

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
	case len(args) == 3 && args[0] == "open" && (args[1] == "mod" || args[1] == "setup" || args[1] == "widget" || args[1] == "theme"):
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
		return ui.Overview{Themes: manage.Themes(s), Theme: theme.Applied(), Store: s, Mods: mods, ModsErr: err, Setups: manage.Setups(s), Widgets: widgets, ModOff: off}
	}
	if choose != nil {
		if choose[1], err = chosenName(load(), choose[0], choose[1]); err != nil {
			return modsError("%v", err)
		}
	}
	if code := ui.RunManager(load, managerActions(s), choose); code != 0 {
		return modsError("spot manage needs a desktop to open its window on")
	}
	return 0
}

// chosenName is the name the window knows the asked for row by: a mod's name, a
// widget's path or a setup's folder.
func chosenName(o ui.Overview, kind, name string) (string, error) {
	switch kind {
	case "mod":
		if slices.ContainsFunc(o.Mods, func(m manage.Mod) bool { return m.Name == name }) {
			return name, nil
		}
	case "theme":
		if slices.ContainsFunc(o.Themes, func(x manage.Theme) bool { return x.Name == name }) {
			return name, nil
		}
	case "widget":
		w, err := oneWidget(o.Widgets, name)
		return w.Path, err
	case "setup":
		full, _ := filepath.Abs(name)
		for _, x := range o.Setups {
			if x.Folder == name || x.Folder == full {
				return x.Folder, nil
			}
		}
	}
	return "", fmt.Errorf("there is no %s %s", kind, approval.Line(name))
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
					switch {
					case i.Kind == "mod":
						reloadMods(i.Name)
					case i.Kind == "theme" && i.Name == theme.Current():
						themeswitch.Start(i.Name) // its colours may be others now
					}
				}
			}, append([]string{"listed"}, approval.Args(items)...)...)
		},
		Revoke: func(kind, name string) (ui.Run, error) {
			verb, said := "revoke", "revoke the "+kind+" "+name
			switch kind {
			case "setup":
				verb = "revoke-setup"
			case "theme":
				verb, said = "theme-remove", "remove the theme "+name
			}
			return writerRun(said, func() {
				switch kind {
				case "mod":
					reloadMods(name) // stops it now
				case "theme":
					dropTheme(name, themeswitch.Start)
				}
			}, verb, name)
		},
		Widget: switchWidget,
		Place: func(w manage.Widget, change placement.Place) error {
			if change.None() {
				return placement.Reset(w.Path)
			}
			return placement.Set(w.Path, change)
		},
		Theme: themeswitch.Start,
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
	over, err := endWithUs(c.Process.Pid)
	if err != nil {
		syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
		c.Wait()
		return ui.Run{}, err
	}
	var cancelled atomic.Bool
	return ui.Run{
		Wait: func() error {
			err := c.Wait()
			over()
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

// endWithArg has spot be the one that ends the asking for a password, should
// spot manage not live to (see endWithUs).
const endWithArg = "--end-group-with-caller"

// Before anything else is done, so that it is nothing but that.
func init() {
	if len(os.Args) == 3 && os.Args[1] == endWithArg {
		endWithCaller(os.Args[2])
		os.Exit(0)
	}
}

// endWithCaller ends the process group unless a word comes first: a pipe that
// closes without one is a caller that is gone.
func endWithCaller(group string) {
	n, err := strconv.Atoi(group)
	if err != nil || n <= 1 { // never everyone's
		return
	}
	if said, _ := os.Stdin.Read(make([]byte, 1)); said == 0 {
		syscall.Kill(-n, syscall.SIGTERM)
	}
}

// endWithUs ends the process group when this process ends first, also when it
// is killed: a second spot waits on a pipe that only this one writes to, and
// finds it closed. The function it returns, for when the group is done, has it
// leave the group alone.
func endWithUs(group int) (over func(), err error) {
	w := exec.Command("/proc/self/exe", endWithArg, strconv.Itoa(group))
	w.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := w.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := w.Start(); err != nil {
		return nil, err
	}
	return func() {
		io.WriteString(in, "over\n")
		in.Close()
		w.Wait()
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
