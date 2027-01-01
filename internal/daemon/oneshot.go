package daemon

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/client"
	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/disabled"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/scheduler"
	"github.com/KopyTKG/spot/internal/ui"
	"github.com/KopyTKG/spot/internal/widgetrun"
)

// appID builds the per-invocation GApplication ID for a config name. Every
// dot-separated part of a valid ID must start with a letter, so a name such as
// "01-form" cannot be used as is.
func appID(name string, pid int) string {
	return fmt.Sprintf("dev.kopy.spot.c_%s.p%d", config.SanitizeID(name), pid)
}

// windowID is the application ID of a config's windows, which a compositor
// shows as their class or app_id.
func windowID(name string) string { return "dev.kopy.spot.c_" + config.SanitizeID(name) }

// RunOneshot shows the dialog in a window of its own and exits with the answer.
// With req.Window that is a normal window.
func RunOneshot(req protocol.Request) protocol.Response {
	knowWhatModsWrite()
	req.Own = true
	j, err := scheduler.BuildJob(req, client.Mods{})
	if err != nil {
		return protocol.Response{Code: protocol.ExitError, Stderr: fmt.Sprintf("spot: %v\n", err), Fault: true}
	}
	if j.Backend != nil {
		defer j.Backend.Stop()
	}
	var prompt *ui.Prompt
	if j.Cfg.HasPassword() {
		noCoreDump()
		// One prompt at a time, and no other spot window takes the keyboard
		// while it can be typed into: what is typed is the password.
		prompt = ui.HoldPrompt()
		defer prompt.Release()
	}
	// Without a display GTK would end the process itself, with the status that
	// means "cancelled" and no word to anyone.
	if !gtk.InitCheck() {
		return protocol.Response{Code: protocol.ExitError, Stderr: "spot: the dialog could not be shown: no Wayland display\n", Fault: true}
	}
	// Per-invocation app ID so concurrent `spot` calls don't dedupe.
	base := strings.TrimSuffix(filepath.Base(req.Config), filepath.Ext(req.Config))
	id, flags := appID(base, os.Getpid()), gio.ApplicationFlagsNone
	if j.Cfg.Window { // the same each time, for the compositor's window rules
		id, flags = windowID(base), gio.ApplicationNonUnique
	}
	app := gtk.NewApplication(id, flags)
	// daemon.toml as the daemon has it: its layer for a dialog that names
	// none. (grace and chain do not apply: the run ends with its dialog.)
	sh := ui.NewShell(app, true, config.Daemon())
	if j.Cfg.Window {
		sh.AsWindow()
		if j.Cfg.Toggle {
			stop, first := onWindowAsked(req.Config, func() {
				onMain(func() {
					if cur := sh.Sched.Cur; cur != nil && !sh.Busy(cur) {
						sh.Sched.DismissAll()
					}
				})
			})
			defer stop()
			if !first {
				return protocol.Response{Code: protocol.ExitCancelled}
			}
		}
	}
	var placed placement.Place // where the user has put it (#105)
	if j.Cfg.Widget() {
		placed = placement.Of(req.Config)
		placed.Apply(j.Cfg)
	}
	var reload atomic.Bool
	var closeOthers func() // the processes of a widget's other monitors
	if j.Cfg.Widget() {
		if ofMonitor == "" {
			stop, only := onWindowAsked(req.Config, func() {
				// Asked for again: off, whatever it is doing.
				onMain(func() { sh.Sched.DismissAll() })
			})
			defer stop()
			if !only {
				// Another came up at the same moment: this was the second ask,
				// which turns it off. A start at login asks for nothing.
				if startOnly == "" {
					CloseWindow(req.Config)
				}
				return protocol.Response{Code: protocol.ExitSubmitted}
			}
		}
		if disabled.Is(disabled.Widget, req.Config) { // switched off (#100)
			return protocol.Response{Code: protocol.ExitSubmitted}
		}
		if ofMonitor == "" {
			if w, err := widgetrun.Log(req.Config); err == nil {
				defer w.Close()
				log.SetOutput(io.MultiWriter(os.Stderr, w))
				defer log.SetOutput(os.Stderr)
			}
			// What is up says so itself; turned off, nothing is left.
			defer func() {
				if !reload.Load() {
					widgetrun.Forget(req.Config)
				}
			}()
			widgetrun.Say(req.Config, widgetrun.Status{State: widgetrun.Up})
		}
		monitor := j.Cfg.Monitor
		if ofMonitor != "" {
			monitor = ofMonitor
		}
		all := ofMonitor == "" && j.Cfg.Monitor == "all"
		if all {
			monitor = ""
			if names := ui.Monitors(); len(names) > 0 {
				monitor = names[0]
			}
		}
		w := ui.Widget{Config: j.Cfg, Monitor: monitor, Name: base,
			Hidden: func() bool { return widgetrun.IsHidden(req.Config) }}
		if ofMonitor == "" {
			w.Say = func(state, reason string) {
				widgetrun.Say(req.Config, widgetrun.Status{State: state, Reason: reason})
			}
		}
		if all {
			// A process for each other monitor, also for one plugged in later.
			// Each ends with this one, also when this one is killed.
			others := &monitorWidgets{
				own:      monitor,
				monitors: ui.Monitors,
				start: func(name string) (*exec.Cmd, error) {
					return spawnSelf(req.Config, widgetMonitor+"="+name, &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM})
				},
				later: func(d time.Duration, f func()) { time.AfterFunc(d, func() { onMain(f) }) },
			}
			w.Changed = others.update
			closeOthers = others.close
			defer others.close()
		}
		sh.AsWidget(w)
	}
	if j.Cfg.Widget() && ofMonitor == "" { // the others are started anew with it
		var change func()
		change = func() {
			onMain(func() {
				if cur := sh.Sched.Cur; cur != nil && sh.Busy(cur) {
					time.AfterFunc(time.Second, change)
					return
				}
				reload.Store(true)
				sh.Sched.DismissAll()
				app.Quit()
			})
		}
		gone := func() {
			onMain(func() {
				sh.Sched.DismissAll()
				app.Quit()
			})
		}
		defer followFiles(req, j.Cfg, j.CSS, placed.String(), change, gone)()
	}
	app.ConnectActivate(func() {
		sh.Init()
		if j.Cfg.HasPassword() {
			sh.Raise(prompt) // it may be asked for while a dialog of the daemon is up
		}
		sh.Sched.Enqueue(j)
	})
	endBySignal := endOnSignal(sh, app)
	app.Run(nil)
	ui.WaitCommands() // one that was cut short is being stopped
	if j.Backend != nil {
		j.Backend.Stop()
	}
	endBySignal()
	if reload.Load() {
		if closeOthers != nil {
			closeOthers()
		}
		again(widgetStart + "=1")
	}

	select {
	case r := <-j.Reply:
		return r
	default:
		return protocol.Response{Code: protocol.ExitError, Stderr: "spot: the dialog could not be shown\n", Fault: true}
	}
}

// endOnSignal ends the dialog, and with it the command it runs, when the process
// is told to end: the command has a process group of its own, so neither the
// signal nor a terminal's Ctrl-C reaches it. The function it returns then lets
// the signal end the process as it would have, for a calling shell to see; it
// does nothing if none came. A signal that is ignored (nohup) stays so. One
// that comes while an answered dialog is still moving out (#93) only ends that:
// the caller gets the answer.
func endOnSignal(sh *ui.Shell, app *gtk.Application) func() {
	sig := make(chan os.Signal, 1)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) {
			signal.Notify(sig, s)
		}
	}
	var got atomic.Value
	var answered atomic.Bool
	go func() {
		s := <-sig
		got.Store(s)
		onMain(func() {
			answered.Store(sh.Sched.Cur == nil)
			sh.Sched.DismissAll()
			app.Quit()
		})
	}()
	return func() {
		if s, ok := got.Load().(syscall.Signal); ok && !answered.Load() {
			signal.Reset(s)
			syscall.Kill(os.Getpid(), s)
			time.Sleep(time.Second) // it ends us here
		}
	}
}

// noCoreDump keeps a password out of a crash dump on disk. Only the soft limit,
// and only in a process that asks for a password: the daemon starts your
// programs, which would inherit it.
func noCoreDump() {
	var l syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_CORE, &l) == nil {
		l.Cur = 0
		syscall.Setrlimit(syscall.RLIMIT_CORE, &l)
	}
}
