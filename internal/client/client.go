// Package client is the command line's side of the daemon: start it, ask it for a
// dialog, control it. No GTK.
package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/notify"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// ViaDaemon shows req through the daemon, starting one if none is running.
// ok is false when that is not possible and the caller should run the dialog
// itself. Once the daemon has taken the dialog, ok stays true: a daemon that
// then stops leaves an error response, never a second dialog, since what the
// first was doing may have happened (#36).
func ViaDaemon(req protocol.Request) (resp protocol.Response, ok bool) {
	conn, err := dialDaemon(true)
	if err != nil {
		return resp, false
	}
	resp, accepted, err := protocol.Show(conn, req)
	conn.Close()
	if err != nil {
		if accepted {
			return stopped(req, err), true
		}
		fmt.Fprintf(os.Stderr, "spot: daemon: %v (showing the dialog directly)\n", err)
		return resp, false
	}

	if resp.Stale {
		// Built from a different version than us: replace it and ask again,
		// unless we are the old one.
		if outdated() {
			return resp, false
		}
		stopDaemon()
		if conn, err = dialDaemon(true); err != nil {
			return resp, false
		}
		defer conn.Close()
		resp, accepted, err = protocol.Show(conn, req)
		if err != nil && accepted {
			return stopped(req, err), true
		}
		if err != nil || resp.Stale {
			return resp, false
		}
	}
	return resp, true
}

// stopped is the response of a dialog whose daemon went away while it was up.
func stopped(req protocol.Request, err error) protocol.Response {
	return protocol.Response{
		Code: protocol.ExitError,
		Stderr: fmt.Sprintf("spot: the daemon stopped while %s was up (%v): what it was doing may have happened; "+
			"it is not shown again\n", filepath.Base(req.Config), err),
		DaemonStopped: true,
	}
}

// dialDaemon connects to the running daemon. With start set it launches one
// first if needed.
func dialDaemon(start bool) (net.Conn, error) {
	sock := config.SocketPath()
	if err := config.PrepareSocket(sock); err != nil {
		return nil, untrusted(err)
	}
	conn, err := dialOwn(sock)
	if err == nil || !start || errors.Is(err, protocol.ErrForeignPeer) {
		if errors.Is(err, protocol.ErrForeignPeer) {
			err = untrusted(err)
		}
		return conn, err
	}
	// The installed spot starts its daemon as spot.service where there is
	// one: in its own cgroup, not the caller's (a bar's watch, whose service
	// stopping would kill the daemon with it). Without the unit, or when it
	// does not bring a daemon up, this process starts one.
	if startUnit() {
		if conn, err = waitDaemon(sock); err == nil {
			return conn, nil
		}
	}
	if err := spawnDaemon(); err != nil {
		return nil, err
	}
	return waitDaemon(sock)
}

// waitDaemon dials the socket until a starting daemon answers. The first
// start has to bring up GTK; give it a moment.
func waitDaemon(sock string) (net.Conn, error) {
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := dialOwn(sock)
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// dialOwn connects to the socket and makes sure a process of ours answers,
// before anything is sent to it.
func dialOwn(sock string) (net.Conn, error) {
	conn, err := net.Dial("unix", sock)
	if err != nil {
		return nil, err
	}
	if err := protocol.CheckPeer(conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// untrusted reports a socket that must not be used: someone else's doing, so it
// is said where it will be seen. The dialog is then shown without the daemon.
func untrusted(err error) error {
	msg := fmt.Sprintf("not using the daemon socket: %v", err)
	fmt.Fprintf(os.Stderr, "spot: %s\n", msg)
	notify.Failure(notify.Daemon(), "spot: the daemon socket cannot be trusted", msg)
	return err
}

// openLog opens the daemon's log, readable by its owner only: it can quote
// commands and configs. A log from an earlier release is tightened too.
func openLog(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	// Only a plain file: log = "/dev/null" must not have its mode changed.
	if st, err := f.Stat(); err == nil && st.Mode().IsRegular() {
		_ = f.Chmod(0o600)
	}
	return f, nil
}

// installed is where the packages put spot, and its unit runs.
const installed = "/usr/bin/spot"

// startUnit starts spot.service when this is the installed spot (the unit
// runs that one: a build elsewhere would get another version's daemon), and
// says whether systemd took the job. A test swaps it.
var startUnit = func() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil || exe != installed {
		return false
	}
	c := exec.Command("/usr/bin/systemctl", "--user", "--quiet", "--no-ask-password", "start", "spot.service")
	c.Stdout, c.Stderr = nil, nil
	return c.Run() == nil
}

// daemonExe is the program spawnDaemon starts: this one. A test swaps it.
var daemonExe = os.Executable

// logPath is where a spawned daemon writes. A test swaps it.
var logPath = config.LogPath

// Outdated is whether this process runs a spot that was replaced on disk
// since it started (an upgrade): the daemon of the new one is not stale, this
// is. Such a client never stops the daemon, else old and new would stop
// each other's without end (a waybar watch did, thousands of times).
func Outdated() bool {
	exe, err := os.Readlink("/proc/self/exe")
	return err == nil && strings.HasSuffix(exe, " (deleted)")
}

// outdated is Outdated; a test swaps it.
var outdated = Outdated

// spawnDaemon starts `spot daemon` detached from this process and terminal.
// It is waited on, not released: a long-lived client (spot watch, which
// waybar keeps running) would otherwise keep every daemon it started that
// exited, one that lost the race for the socket among them, as a zombie.
func spawnDaemon() error {
	exe, err := daemonExe()
	if err != nil {
		return err
	}
	c := exec.Command(exe, "daemon")
	// With no log, os/exec gives it /dev/null. (Never os.NewFile(0, …): that
	// is this process's stdin, closed when the wrapper is collected, and fd 0
	// is then whatever this process opens next, a daemon connection.)
	if path := logPath(); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
			if f, err := openLog(path); err == nil {
				defer f.Close()
				c.Stdout, c.Stderr = f, f
			}
		}
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	go func() {
		c.Wait()
		daemonExited(c.Process.Pid)
	}()
	return nil
}

// daemonExited is told of a spawned daemon reaped. A test swaps it.
var daemonExited = func(int) {}

// stopDaemon asks the daemon to exit once idle and waits until its socket is gone.
func stopDaemon() {
	if conn, err := dialDaemon(false); err == nil {
		protocol.RoundTrip(conn, protocol.Request{Op: protocol.OpQuit, Version: protocol.Version})
		conn.Close()
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.Dial("unix", config.SocketPath())
		if err != nil {
			return
		}
		conn.Close()
		time.Sleep(25 * time.Millisecond)
	}
}

// Control sends a one-off command to a running daemon (never starts one).
// It returns the exit status for `spot`.
func Control(op string) int {
	conn, err := dialDaemon(false)
	if err != nil {
		switch op {
		case protocol.OpPing:
			fmt.Println("spot daemon: not running")
			return protocol.ExitCancelled
		case protocol.OpDismiss:
			return protocol.ExitCancelled // nothing was showing
		}
		return protocol.ExitSubmitted // nothing to stop
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	resp, err := protocol.RoundTrip(conn, protocol.Request{Op: op, Version: protocol.Version})
	if err != nil {
		fmt.Fprintf(os.Stderr, "spot: %v\n", err)
		return protocol.ExitError
	}
	if resp.Code == protocol.ExitError {
		fmt.Fprintf(os.Stderr, "spot: %s\n", resp.Stderr)
		return protocol.ExitError
	}
	if op == protocol.OpPing {
		fmt.Printf("spot daemon: running (%s), client %s\n", resp.Version, protocol.Version)
	}
	if op == protocol.OpDismiss && resp.Code == protocol.ExitCancelled {
		return protocol.ExitCancelled
	}
	return protocol.ExitSubmitted
}

// IfRunning asks a daemon that is already there; it starts none.
func IfRunning(req protocol.Request) (protocol.Response, bool) {
	conn, err := dialDaemon(false)
	if err != nil {
		return protocol.Response{}, false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	resp, err := protocol.RoundTrip(conn, req)
	return resp, err == nil && !resp.Stale
}

// Watch sends req and passes on every answer until the connection ends or each
// fails. It starts a daemon if none runs. It reports whether the daemon asked to
// be replaced, having been built differently.
func Watch(req protocol.Request, each func(protocol.Response) error) (stale bool, err error) {
	return watch(req, true, nil, each)
}

// watch is Watch until quit is closed; start says whether it may start a daemon.
func watch(req protocol.Request, start bool, quit <-chan struct{}, each func(protocol.Response) error) (stale bool, err error) {
	conn, err := dialDaemon(start)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	over := make(chan struct{})
	defer close(over)
	go func() {
		select {
		case <-quit:
			conn.Close() // and with it the read below
		case <-over:
		}
	}()
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return false, err
	}
	in := json.NewDecoder(conn)
	for {
		var r protocol.Response
		if err := in.Decode(&r); err != nil {
			return false, err
		}
		if r.Stale {
			conn.Close()
			if !outdated() {
				stopDaemon()
			}
			return true, nil
		}
		if err := each(r); err != nil {
			return false, err
		}
	}
}
