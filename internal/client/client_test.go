package client

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func TestLogIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.log")
	for _, earlier := range []bool{false, true} {
		if earlier { // left behind by a release that created it 0644
			if err := os.Chmod(path, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		f, err := openLog(path)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		st, err := os.Stat(path)
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("earlier=%v: mode %v, %v", earlier, st.Mode().Perm(), err)
		}
	}
}

// fakeDaemon listens where the client looks for the daemon and answers each
// request with serve, as the daemon does: Accepted only to a client that asks.
func fakeDaemon(t *testing.T, serve func(c net.Conn, req protocol.Request)) {
	t.Helper()
	dir, err := os.MkdirTemp("", "spc") // short: a socket path is at most 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "spot.sock")
	t.Setenv("SPOT_SOCKET", sock)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var req protocol.Request
				if json.NewDecoder(c).Decode(&req) == nil {
					serve(c, req)
				}
			}()
		}
	}()
}

// A daemon that stops after it took a dialog leaves an error, never the
// dialog shown a second time: what it was doing may have happened (#36).
func TestADaemonThatStopsMidDialogIsNotFallenBackFrom(t *testing.T) {
	fakeDaemon(t, func(c net.Conn, req protocol.Request) {
		if !req.Accept {
			t.Error("the client did not ask to be told the dialog was taken")
			return
		}
		json.NewEncoder(c).Encode(protocol.Response{Accepted: true})
		// and the daemon is gone: the connection closes
	})
	resp, ok := ViaDaemon(protocol.Request{Op: protocol.OpShow, Version: protocol.Version, Config: "/x/menu.toml"})
	if !ok {
		t.Fatal("fell back to showing the dialog again")
	}
	if resp.Code != protocol.ExitError || !resp.DaemonStopped || !strings.Contains(resp.Stderr, "the daemon stopped while menu.toml was up") ||
		!strings.Contains(resp.Stderr, "may have happened") {
		t.Errorf("%+v", resp)
	}
}

// One that closes before it took the dialog is fallen back from.
func TestADaemonThatNeverTookTheDialog(t *testing.T) {
	fakeDaemon(t, func(net.Conn, protocol.Request) {})
	if _, ok := ViaDaemon(protocol.Request{Op: protocol.OpShow, Version: protocol.Version}); ok {
		t.Error("no fallback")
	}
}

// One that answers is used, its Accepted passed over.
func TestADaemonThatAnswers(t *testing.T) {
	fakeDaemon(t, func(c net.Conn, req protocol.Request) {
		e := json.NewEncoder(c)
		if req.Accept {
			e.Encode(protocol.Response{Accepted: true})
		}
		e.Encode(protocol.Response{Stdout: "picked\n"})
	})
	resp, ok := ViaDaemon(protocol.Request{Op: protocol.OpShow, Version: protocol.Version})
	if !ok || resp.Code != 0 || resp.Stdout != "picked\n" || resp.Accepted {
		t.Errorf("%+v %v", resp, ok)
	}
}

// The daemon stopping mid-dialog is said as what it is, not as a dialog that
// did not open.
func TestTheDaemonStoppingIsSaidAsSuch(t *testing.T) {
	fakeDaemon(t, func(c net.Conn, req protocol.Request) {
		json.NewEncoder(c).Encode(protocol.Response{Accepted: true})
	})
	resp, _ := ViaDaemon(protocol.Request{Op: protocol.OpShow, Version: protocol.Version, Config: "/x/menu.toml"})
	if !resp.DaemonStopped || resp.Fault {
		t.Errorf("%+v", resp)
	}
}

// --dismiss exits 0 when the daemon dismissed something, 1 when nothing
// was there or no daemon runs, 3 when the daemon could not say (#71).
func TestDismissExitStatus(t *testing.T) {
	t.Setenv("SPOT_SOCKET", filepath.Join(t.TempDir(), "none.sock"))
	if got := Control(protocol.OpDismiss); got != protocol.ExitCancelled {
		t.Errorf("no daemon: %d", got)
	}
	for code, want := range map[int]int{0: 0, protocol.ExitCancelled: 1, protocol.ExitError: 3} {
		fakeDaemon(t, func(c net.Conn, req protocol.Request) {
			if req.Op != protocol.OpDismiss {
				t.Errorf("op %q", req.Op)
			}
			json.NewEncoder(c).Encode(protocol.Response{Code: code, Stderr: "x"})
		})
		if got := Control(protocol.OpDismiss); got != want {
			t.Errorf("daemon said %d: exit %d, want %d", code, got, want)
		}
	}
}

// A daemon this client started that exits is reaped, not left a zombie of a
// long-lived client (spot watch under waybar kept thousands); and starting
// one leaves this process's stdin open (a wrapper of fd 0 closed it once
// collected, and the daemon connection that took fd 0 after).
func TestASpawnedDaemonIsReaped(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake-spot")
	pids := filepath.Join(dir, "pids")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho $$ >> "+pids+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldExe, oldLog := daemonExe, logPath
	t.Cleanup(func() { daemonExe, logPath = oldExe, oldLog })
	daemonExe = func() (string, error) { return exe, nil }
	log := filepath.Join(dir, "daemon.log")
	os.WriteFile(log, []byte("the running daemon's\n"), 0o600)
	logPath = func() string { return log }
	var before syscall.Stat_t
	if err := syscall.Fstat(0, &before); err != nil {
		t.Skip("no stdin to keep")
	}
	for range 3 {
		if err := spawnDaemon(); err != nil {
			t.Fatal(err)
		}
	}
	runtime.GC()
	runtime.GC()
	time.Sleep(50 * time.Millisecond) // finalizers run
	var after syscall.Stat_t
	if err := syscall.Fstat(0, &after); err != nil || after.Ino != before.Ino || after.Dev != before.Dev {
		t.Errorf("stdin was closed or replaced: %v", err)
	}
	if b, _ := os.ReadFile(log); !strings.HasPrefix(string(b), "the running daemon's\n") {
		t.Errorf("a spawn emptied the log: %q", b)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, _ := os.ReadFile(pids)
		left := 0
		for _, pid := range strings.Fields(string(b)) {
			if _, err := os.Stat("/proc/" + pid); err == nil {
				left++
			}
		}
		if len(strings.Fields(string(b))) == 3 && left == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("pids %q: %d not reaped", b, left)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A stale answer stops the daemon, unless this client is the outdated one:
// an old watch and a new daemon stopped each other without end after an
// upgrade.
func TestAnOutdatedClientLeavesTheDaemon(t *testing.T) {
	for _, old := range []bool{false, true} {
		quits := make(chan struct{}, 8)
		fakeDaemon(t, func(c net.Conn, req protocol.Request) {
			if req.Op == protocol.OpQuit {
				quits <- struct{}{}
				json.NewEncoder(c).Encode(protocol.Response{})
				return
			}
			json.NewEncoder(c).Encode(protocol.Response{Stale: true})
		})
		was := outdated
		outdated = func() bool { return old }
		stale, err := Watch(protocol.Request{Op: protocol.OpWatch, Version: protocol.Version}, func(protocol.Response) error { return nil })
		outdated = was
		if !stale || err != nil {
			t.Errorf("old=%v: stale %v, %v", old, stale, err)
		}
		if got := len(quits) > 0; got == old {
			t.Errorf("old=%v: stopped the daemon: %v", old, got)
		}
	}
}

// A window follows a mod's value through the daemon: each new one, why there is
// none, the daemon ending, and it running again. Stopping ends the connection.
func TestAWindowFollowsAMod(t *testing.T) {
	old := watchAgain
	watchAgain = 10 * time.Millisecond
	t.Cleanup(func() { watchAgain = old })
	conns, gone := make(chan net.Conn), make(chan bool, 1)
	fakeDaemon(t, func(c net.Conn, req protocol.Request) {
		if req.Op != protocol.OpWatch || req.Name != "bat.level" {
			t.Errorf("asked %+v", req)
		}
		conns <- c
		c.Read(make([]byte, 1)) // until either side ends it
		gone <- true
	})
	updates, stop, err := Mods{}.Watch("bat.level")
	if err != nil {
		t.Fatal(err)
	}
	next := func() string {
		t.Helper()
		select {
		case u := <-updates:
			return string(u.Result) + "|" + u.Warning + "|" + u.Err
		case <-time.After(5 * time.Second):
			t.Fatal("nothing came")
			return ""
		}
	}
	daemon := <-conns
	for _, c := range []struct {
		r    protocol.Response
		want string
	}{
		{protocol.Response{Result: json.RawMessage("80")}, "80||"},
		{protocol.Response{Result: json.RawMessage("79"), Stderr: "spot: an old one\n"}, "79|an old one|"},
		{protocol.Response{Code: protocol.ExitError, Stderr: "spot: no battery\n"}, "||no battery"},
	} {
		json.NewEncoder(daemon).Encode(c.r)
		if got := next(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	daemon.Close()
	<-gone
	if got := next(); !strings.Contains(got, "not running") {
		t.Errorf("the daemon ended: %q", got)
	}
	json.NewEncoder(<-conns).Encode(protocol.Response{Result: json.RawMessage("78")})
	if got := next(); got != "78||" {
		t.Errorf("it runs again: %q", got)
	}
	stop()
	stop()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Error("the connection stays")
	}
}
