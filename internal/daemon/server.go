// Package daemon serves dialogs: on the socket, or once for a single call.
package daemon

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/scheduler"
	"github.com/KopyTKG/spot/internal/ui"
)

// onMain runs f on the GTK main thread.
func onMain(f func()) { coreglib.IdleAdd(f) }

// RunDaemon serves dialogs until told to quit. It returns the process exit status.
func RunDaemon() int {
	if IsRoot() {
		fmt.Fprintln(os.Stderr, "spot: the daemon does not run as root")
		return protocol.ExitError
	}
	knowWhatModsWrite()
	// Not PR_SET_DUMPABLE 0, tempting as it is: the desktop portal then cannot
	// identify the process and refuses GTK the desktop's settings.
	sock := config.SocketPath()
	if err := config.PrepareSocket(sock); err != nil {
		fmt.Fprintf(os.Stderr, "spot: %v\n", err)
		return protocol.ExitError
	}
	lock, err := os.OpenFile(sock+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spot: %v\n", err)
		return protocol.ExitError
	}
	defer lock.Close()
	// Held for the daemon's life: two clients racing to start one end up with one.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		fmt.Fprintln(os.Stderr, "spot: daemon already running")
		return protocol.ExitSubmitted
	}
	trimLog()

	// A leftover from a crash; the lock says nobody is using it. Only a socket:
	// a mistaken socket path must not delete a file.
	if st, err := os.Lstat(sock); err == nil && st.Mode()&os.ModeSocket != 0 {
		os.Remove(sock)
	}
	old := syscall.Umask(0o177) // the socket is never open to others, not even briefly
	ln, err := net.Listen("unix", sock)
	syscall.Umask(old)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spot: %v\n", err)
		return protocol.ExitError
	}
	defer os.Remove(sock)
	defer ln.Close()

	// NonUnique: one daemon per socket is enforced by the lock above. With a
	// unique application ID GTK would hand a second daemon (another SPOT_SOCKET)
	// over to the first and exit, re-activating the first one.
	app := gtk.NewApplication("dev.kopy.spot.daemon", gio.ApplicationNonUnique)
	sh := ui.NewShell(app, false, config.Daemon())
	app.ConnectActivate(func() {
		sh.Init()
		app.Hold() // no window yet is not a reason to exit
		go serve(ln, sh)
		startWidgets(config.Daemon().Widgets)
		go followList(config.Daemon().Widgets)
	})

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		onMain(func() {
			sh.Sched.DismissAll()
			app.Quit()
		})
	}()

	defer closeMods()
	code := app.Run(nil)
	ui.WaitCommands() // those of the dialogs just dismissed are being stopped
	if code > 0 {
		return protocol.ExitError
	}
	return protocol.ExitSubmitted
}

// IsRoot reports whether any of the process's ids is root's.
func IsRoot() bool {
	return os.Getuid() == 0 || os.Geteuid() == 0 || os.Getgid() == 0 || os.Getegid() == 0
}

// reading limits how many requests are held while being read, so that many
// connections at once cannot add up to the daemon's memory.
var reading = make(chan struct{}, 8)

// maxConnections bounds how many callers are served at once. Each costs memory;
// dialogs and watchers are far fewer.
const maxConnections = 256

// dismissWait is how long --dismiss waits for the main loop to say whether a
// dialog was showing (#71).
var dismissWait = 2 * time.Second

var connections = make(chan struct{}, maxConnections)

func serve(ln net.Listener, sh *ui.Shell) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case connections <- struct{}{}:
			go func() {
				defer func() { <-connections }()
				handle(conn, sh)
			}()
		default:
			conn.Close() // too many: the caller sees it closed
		}
	}
}

// A request is a config's path, the caller's environment and its stdin lines.
const (
	maxRequest  = 64 << 20
	requestWait = 10 * time.Second
)

// readRequest reads one request, bounded in size and in the time it may take.
// Afterwards the connection waits without limit: a dialog can stay up for long.
func readRequest(conn net.Conn) (req protocol.Request, err error) {
	conn.SetReadDeadline(time.Now().Add(requestWait))
	defer conn.SetReadDeadline(time.Time{})
	err = json.NewDecoder(io.LimitReader(conn, maxRequest)).Decode(&req)
	return req, err
}

func handle(conn net.Conn, sh *ui.Shell) {
	defer conn.Close()
	if err := protocol.CheckPeer(conn); err != nil {
		fmt.Fprintf(os.Stderr, "spot: refused a connection: %v\n", err)
		return
	}
	send := func(r protocol.Response) error {
		r.Version = protocol.Version
		return json.NewEncoder(conn).Encode(r)
	}
	reply := func(r protocol.Response) { _ = send(r) }

	reading <- struct{}{}
	req, err := readRequest(conn)
	<-reading
	if err != nil {
		return
	}

	if pid, err := protocol.PeerPID(conn); err == nil && fromAMod(pid) {
		fmt.Fprintf(os.Stderr, "spot: refused a connection from a mod (pid %d)\n", pid)
		return
	}

	switch req.Op {
	case protocol.OpGet, protocol.OpCall, protocol.OpWatch, protocol.OpReload, protocol.OpMods, protocol.OpParse:
		if req.Version != protocol.Version {
			reply(protocol.Response{Stale: true})
			return
		}
		if req.Op == protocol.OpWatch {
			watch(conn, req, send)
			return
		}
		reply(modRequest(req))
	case protocol.OpPing:
		reply(protocol.Response{})
	case protocol.OpQuit:
		onMain(sh.Sched.Quit)
		reply(protocol.Response{})
	case protocol.OpDismiss:
		// Whether anything was showing or waiting: a key can close a dialog
		// if there is one, else do what it does otherwise (#71).
		// A main loop that does not run it (the daemon is quitting) is
		// not waited on past dismissWait: neither answer would be true.
		dismissed := make(chan bool, 1)
		onMain(func() { dismissed <- sh.Sched.DismissAll() })
		select {
		case d := <-dismissed:
			if d {
				reply(protocol.Response{})
			} else {
				reply(protocol.Response{Code: protocol.ExitCancelled})
			}
		case <-time.After(dismissWait):
			reply(protocol.Response{Code: protocol.ExitError, Stderr: "the daemon did not answer"})
		}
	case protocol.OpShow:
		show(conn, sh, req, reply)
	default:
		reply(protocol.Response{Code: protocol.ExitUsage, Stderr: fmt.Sprintf("spot: unknown operation %q\n", req.Op)})
	}
}

// sayAccepted tells a client that asks that its dialog was taken. One that
// does not ask (a build of the same version from before) would read it as the
// dialog's answer.
func sayAccepted(req protocol.Request, reply func(protocol.Response)) {
	if req.Accept {
		reply(protocol.Response{Accepted: true})
	}
}

func show(conn net.Conn, sh *ui.Shell, req protocol.Request, reply func(protocol.Response)) {
	// A daemon left over from before an upgrade would run old code on new configs.
	if req.Version != protocol.Version {
		reply(protocol.Response{Stale: true})
		return
	}
	j, err := scheduler.BuildJob(req, dialogMods{})
	if err != nil {
		reply(protocol.Response{Code: protocol.ExitError, Stderr: fmt.Sprintf("spot: %v\n", err), Fault: true})
		return
	}

	// The client shows these itself. Refused here too, for a caller that does not
	// and for a config changed between its reading and ours.
	if j.Cfg.HasPassword() {
		reply(protocol.Response{Code: protocol.ExitError, Stderr: "spot: a dialog with a password is not shown by the daemon; run spot itself\n", Fault: true})
		return
	}

	// If the caller goes away (Ctrl-C, killed script) its dialog goes with it.
	gone := make(chan struct{})
	go func() {
		io.Copy(io.Discard, conn)
		close(gone)
	}()

	// Said before anything of the dialog runs: a client that loses the
	// daemon after this must not show the dialog again (#36).
	sayAccepted(req, reply)
	onMain(func() { sh.Sched.Enqueue(j) })
	select {
	case r := <-j.Reply:
		reply(r)
	case <-gone:
		onMain(func() {
			sh.Sched.Complete(j, protocol.Response{Code: protocol.ExitCancelled, Version: protocol.Version})
		})
	}
}

// maxLog is how large the log a client opened for this daemon may grow from
// one daemon to the next; past it, the daemon that won the lock starts it
// anew. (A client opens it to append: one that lost the race must not empty
// the log of the one running.)
const maxLog = 1 << 20

func trimLog() {
	if st, err := os.Stdout.Stat(); err == nil && st.Mode().IsRegular() && st.Size() > maxLog {
		os.Stdout.Truncate(0)
	}
}
