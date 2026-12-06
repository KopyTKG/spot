package client

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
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
// long-lived client (spot watch under waybar kept thousands).
func TestASpawnedDaemonIsReaped(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake-spot")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir) // no log path of the real config
	oldExe, oldExited := daemonExe, daemonExited
	t.Cleanup(func() { daemonExe, daemonExited = oldExe, oldExited })
	daemonExe = func() (string, error) { return exe, nil }
	reaped := make(chan int, 4)
	daemonExited = func(pid int) { reaped <- pid }
	for range 3 {
		if err := spawnDaemon(); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		select {
		case pid := <-reaped:
			if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); err == nil {
				t.Errorf("pid %d is still there", pid)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a spawned daemon that exited was not reaped")
		}
	}
}
