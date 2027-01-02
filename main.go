package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/KopyTKG/spot/internal/action/all" // every kind of built-in action (#36)
	"github.com/KopyTKG/spot/internal/askpass"
	"github.com/KopyTKG/spot/internal/client"
	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/daemon"
	"github.com/KopyTKG/spot/internal/disabled"
	"github.com/KopyTKG/spot/internal/notify"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/ui"
)

// version is set at build time: -ldflags "-X main.version=0.2.0".
var version = "dev"

const usage = `usage: spot [flags] <config>
       spot daemon
       spot manage
       spot widgets [list|enable|disable|show|hide|log|place] [name]
       spot theme [name|none] [--json]
       spot configs [allow|diff|revoke|edit] [setup]
       spot --dismiss | --quit | --status

spot renders a TOML-described dialog as a Wayland layer-shell overlay.
<config> is a path to a .toml file, or a bare name looked up as
$XDG_CONFIG_HOME/spot/<name>.toml (default ~/.config/spot).

Dialogs are shown by a background daemon (started on first use, or with
"spot daemon"), so consecutive dialogs reuse one window instead of opening a
new one each time. Without a usable daemon spot shows the dialog itself.

spot manage opens a window of every widget, mod and setup: to read them, their
files and what changed since you approved them, to approve or revoke them with
your password or security key, and to switch widgets and mods off and on.
spot widgets does the last of these for scripts and menus (--json).
spot theme switches the look of everything spot shows, live.
spot configs approves a setup: the folders of configs and scripts its
setup.toml names, checked before spot runs them.

The daemon reads $XDG_CONFIG_HOME/spot/daemon.toml (socket, log, timing)
when it starts; run it from a systemd user service to have it up at login.

flags:
  -h, --help       show this help
  -v, --version    print the version
  --chain          another dialog follows this one: keep the window up for it
  --last           nothing follows: release the window immediately
  --page <name>    open a menu on this page
  --back           show a Back control (SPOT_BACK=<cmd> does too, and runs <cmd>);
                   Back ends the dialog with status 4
  --sub            open on top of the dialog that is showing; it returns when
                   this one closes (without it, the request waits its turn)
  --replace        take the place of the dialog that is showing (and those under
                   it), which are cancelled; for keybinds that switch menus
  --window         show it as a normal window, which can be moved, tiled and left
                   open (also: window = true in the config)
                   A config with layer = "bottom" is a desktop widget:
                   it stays up, and asking for it again turns it off.
  --oneshot        do not use the daemon (also: SPOT_NO_DAEMON=1)
  --dismiss        cancel every dialog the daemon is showing or holding, and
                   release the window; exit 0 if there was one, 1 if not
  --quit           stop the daemon once it is idle
  --status         report whether the daemon is running

exit status:
  0  submitted
  1  cancelled (Esc, click outside, --dismiss)
  2  usage error
  3  config or runtime error
     (with on_error = "exit", the failed command's own status)
  4  Back (the Back control, Backspace on an empty search, or Alt+Left)

config reference: https://github.com/KopyTKG/spot/blob/main/docs/toml.md
daemon and service: https://github.com/KopyTKG/spot/blob/main/docs/daemon.md
`

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "spot: "+format+"\n", args...)
	os.Exit(protocol.ExitError)
}

// failDialog is fatal for a dialog that will not open: it says so on stderr,
// and, when stderr is no terminal (a keybind, a bar), in a notification.
func failDialog(cfgPath, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(os.Stderr, "spot: %s\n", msg)
	report(cfgPath, msg)
	os.Exit(protocol.ExitError)
}

// report notifies of a dialog that did not open, only where stderr is not
// seen: at a terminal, what is on stderr already says it.
func report(cfgPath, msg string) {
	reportAs("spot: "+filepath.Base(cfgPath)+" did not open", msg)
}

// reportAs notifies with this title, only where stderr is not seen.
func reportAs(title, msg string) {
	if stderrSeen() {
		return
	}
	notifyFailure(notify.Daemon(), title, strings.TrimPrefix(strings.TrimSpace(msg), "spot: "))
}

// stderrSeen and notifyFailure are replaced by a test.
var (
	stderrSeen    = func() bool { return notify.IsTerminal(os.Stderr) }
	notifyFailure = notify.Failure
)

func usageError(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "spot: "+format+"\n\n%s", append(args, usage)...)
	os.Exit(protocol.ExitUsage)
}

func main() {
	protocol.Version = version

	// Run by sudo -A from the escalator, by the name it is linked as: the
	// password popup of a root command (#37).
	if filepath.Base(os.Args[0]) == askpass.Name {
		// spot's own look, which no stylesheet or theme of the user's
		// changes: one a mod wrote could hide what runs as root. Only
		// root's stylesheet goes over it.
		os.Unsetenv("GTK_THEME")
		ui.Guard(askpass.Style(os.Stderr))
		askpass.Show = daemon.RunOneshot
		os.Exit(askpass.Run(os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && (os.Args[1] == "get" || os.Args[1] == "call" || os.Args[1] == "watch") {
		os.Exit(askMod(os.Args[1], os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "parse" {
		os.Exit(parseCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mods" {
		os.Exit(modsCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "widgets" {
		os.Exit(widgetsCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "theme" {
		os.Exit(themeCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "manage" {
		os.Exit(manageCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "configs" {
		os.Exit(configsCommand(os.Args[2:]))
	}

	var (
		arg                                              string
		chain, last, sub, back, oneshot, replace, window bool
		page                                             string
		wantPage                                         bool
		isDaemon, dismiss, quit, stat                    bool
	)
	for _, a := range os.Args[1:] {
		switch {
		case wantPage:
			page, wantPage = a, false
		case a == "--page":
			wantPage = true
		case strings.HasPrefix(a, "--page="):
			page = strings.TrimPrefix(a, "--page=")
		case a == "-h" || a == "--help":
			fmt.Print(usage)
			return
		case a == "-v" || a == "--version":
			fmt.Println("spot", protocol.Version)
			return
		case a == "--chain":
			chain = true
		case a == "--last":
			last = true
		case a == "--sub":
			sub = true
		case a == "--replace":
			replace = true
		case a == "--window":
			window = true
		case a == "--back":
			back = true
		case a == "--oneshot":
			oneshot = true
		case a == "--dismiss":
			dismiss = true
		case a == "--quit":
			quit = true
		case a == "--status":
			stat = true
		case a == "daemon" && arg == "":
			isDaemon = true
		case strings.HasPrefix(a, "-") && a != "-":
			usageError("unknown flag %q", a)
		case arg != "" || isDaemon:
			usageError("only one config file is accepted")
		default:
			arg = a
		}
	}
	if wantPage {
		usageError("--page wants a page name")
	}
	if chain && last {
		usageError("--chain and --last contradict each other")
	}
	if sub && replace {
		usageError("--sub and --replace contradict each other")
	}
	if window && (sub || replace) {
		usageError("--window goes without --sub and --replace: a window is beside the overlay, not in it")
	}

	switch {
	case isDaemon:
		os.Exit(daemon.RunDaemon())
	case dismiss:
		os.Exit(client.Control(protocol.OpDismiss))
	case quit:
		os.Exit(client.Control(protocol.OpQuit))
	case stat:
		os.Exit(client.Control(protocol.OpPing))
	case arg == "":
		fmt.Fprint(os.Stderr, usage)
		os.Exit(protocol.ExitUsage)
	}

	cfgPath, err := filepath.Abs(config.ResolveConfigPath(arg))
	if err != nil {
		fatal("%v", err)
	}
	req := protocol.Request{
		Op: protocol.OpShow, Version: protocol.Version, Config: cfgPath, Env: os.Environ(),
		Chain: chain, Last: last, Sub: sub, Replace: replace, Back: back, Page: page,
	}
	req.Dir, _ = os.Getwd()

	// Parse here too: errors should surface before any window or daemon, and
	// we need to know whether the dialog wants stdin.
	// A widget that is up is turned off also when its file no longer opens (#98).
	failOrOff := func(format string, args ...any) {
		if daemon.ToggleWidget(cfgPath) {
			fmt.Fprintf(os.Stderr, "spot: the widget is turned off; "+format+"\n", args...)
			os.Exit(protocol.ExitSubmitted)
		}
		daemon.WidgetFailed(cfgPath, fmt.Sprintf(format, args...), false)
		failDialog(cfgPath, format, args...)
	}
	data, err := config.ReadFile(cfgPath)
	if err != nil {
		failOrOff("%v", err)
	}
	cfg, err := config.ParseConfigAt(cfgPath, data, os.LookupEnv)
	if err != nil {
		failOrOff("%s: %v", cfgPath, err)
	}
	for _, w := range config.UnknownKeys(data) {
		fmt.Fprintf(os.Stderr, "spot: %s: warning: %s\n", cfgPath, w)
	}
	for _, f := range cfg.Files { // a misspelling is as likely in an included file
		part, err := config.ReadFile(f)
		if err != nil {
			continue
		}
		for _, w := range config.UnknownKeys(part) {
			fmt.Fprintf(os.Stderr, "spot: %s: warning: %s\n", f, w)
		}
	}
	if page != "" && cfg.Pages[page] == nil {
		failDialog(cfgPath, "%s has no page %q", cfgPath, page)
	}
	req.Window = (window || cfg.Window) && cfg.Browsing() == nil // a browser is always an overlay
	if req.Window && cfg.HasPassword() {
		failDialog(cfgPath, "%v", config.ErrPasswordWindow)
	}
	if req.Window && cfg.Toggle && daemon.CloseWindow(cfgPath) {
		os.Exit(protocol.ExitCancelled)
	}
	if cfg.Widget() && window {
		failDialog(cfgPath, "a widget (layer = %q) is no window", cfg.Layer)
	}
	// Not only for a widget: its file may say something else by now.
	if daemon.ToggleWidget(cfgPath) {
		os.Exit(protocol.ExitSubmitted)
	}
	if cfg.Widget() && disabled.Is(disabled.Widget, cfgPath) {
		// A start of the daemon's passes it by; asked for, it says why not.
		if daemon.StartsOnly() {
			os.Exit(protocol.ExitSubmitted)
		}
		failDialog(cfgPath, "the widget is disabled: spot widgets enable %s", strings.TrimSuffix(filepath.Base(cfgPath), ".toml"))
	}
	for _, it := range cfg.Items {
		if it.Type == "list" && it.Stdin {
			var b strings.Builder
			sc := bufio.NewScanner(os.Stdin)
			sc.Buffer(make([]byte, 1024*1024), 1024*1024)
			for sc.Scan() {
				b.WriteString(sc.Text())
				b.WriteByte('\n')
				if b.Len() > protocol.MaxStdin {
					failDialog(cfgPath, "more than %d MB on stdin", protocol.MaxStdin>>20)
				}
			}
			req.Stdin = b.String()
			break
		}
	}

	var resp protocol.Response
	// A password never goes through the daemon, and root gets no daemon: one
	// running with its rights would take requests for as long as it lives.
	// A window that stays open would keep the daemon's other dialogs waiting,
	// and a backend ends with the process that shows its dialog.
	if req.Window || cfg.Widget() || oneshot || cfg.Backend != nil || cfg.HasPassword() || daemon.IsRoot() || os.Getenv("SPOT_NO_DAEMON") != "" || os.Getenv("WAYLAND_DISPLAY") == "" {
		resp = daemon.RunOneshot(req)
	} else if r, ok := client.ViaDaemon(req); ok {
		resp = r
	} else {
		resp = daemon.RunOneshot(req)
	}

	if resp.Fault && cfg.Widget() {
		daemon.WidgetFailed(cfgPath, resp.Stderr, true)
	}

	os.Stdout.WriteString(resp.Stdout)
	os.Stderr.WriteString(resp.Stderr)
	reportResponse(cfgPath, resp)
	os.Exit(resp.Code)
}

// reportResponse notifies of a dialog spot could not show, or whose daemon
// stopped while it was open, each said as what it is.
func reportResponse(cfgPath string, resp protocol.Response) {
	switch {
	case resp.DaemonStopped:
		reportAs("spot: the daemon stopped while "+filepath.Base(cfgPath)+" was open", resp.Stderr)
	case resp.Fault:
		report(cfgPath, resp.Stderr)
	}
}
