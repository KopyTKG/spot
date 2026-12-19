//go:build gui

package daemon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// TestOneshotHelper is the spot that TestASignalStopsTheCommand starts: it shows
// the dialog as --oneshot does and picks its first tile.
func TestOneshotHelper(t *testing.T) {
	path := os.Getenv("SPOT_TEST_ONESHOT")
	if path == "" {
		t.Skip("run by TestASignalStopsTheCommand")
	}
	runtime.LockOSThread()
	coreglib.TimeoutAdd(50, func() bool {
		for _, w := range gtk.WindowListToplevels() {
			if pick(gtk.BaseWidget(w)) {
				return false
			}
		}
		return true
	})
	r := RunOneshot(protocol.Request{Op: protocol.OpShow, Config: path, Env: os.Environ(), Dir: "/"})
	fmt.Printf("returned %+v\n", r)
	os.Exit(r.Code)
}

// pick activates the first tile under w.
func pick(w *gtk.Widget) bool {
	if w.Mapped() && w.Type().Name() == "GtkFlowBoxChild" {
		return w.Activate()
	}
	for c := w.FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		if pick(gtk.BaseWidget(c)) {
			return true
		}
	}
	return false
}

// A signal that ends a spot showing its own dialog ends the command the dialog
// runs too, which has a process group of its own, and the caller sees the
// signal. It draws on a display without a screen, never on a desktop.
func TestASignalStopsTheCommand(t *testing.T) {
	run, number := screenless(t)

	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		for _, with := range []string{"", "[[items]]\ntype='password'\nid='p'\n"} {
			dir := t.TempDir()
			path, pidf := filepath.Join(dir, "a.toml"), filepath.Join(dir, "pid")
			toml := "[[items]]\ntype='tiles'\nid='a'\n[[items.tiles]]\nlabel='x'\nvalue='x'\n" + with + "[submit]\nexec='''echo $$ > " + pidf + ".new; mv " + pidf + ".new " + pidf + "; sleep 33.3'''\n"
			if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
				t.Fatal(err)
			}
			c := exec.Command(os.Args[0], "-test.run=^TestOneshotHelper$")
			c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_RUNTIME_DIR=" + run, "GDK_BACKEND=broadway",
				"BROADWAY_DISPLAY=" + number, "SPOT_NO_NOTIFY=1", "SPOT_TEST_ONESHOT=" + path}
			var out strings.Builder
			c.Stdout, c.Stderr = &out, &out
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			pid := 0
			for end := time.Now().Add(5 * time.Second); pid == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				b, _ := os.ReadFile(pidf)
				pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			}
			if pid == 0 {
				c.Process.Kill()
				c.Wait()
				t.Fatalf("%v %q: the command did not start: %s", sig, with, out.String())
			}
			c.Process.Signal(sig)
			c.Wait()
			if ws := c.ProcessState.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != sig {
				t.Errorf("%v %q: ended with %v: %s", sig, with, c.ProcessState, out.String())
			}
			time.Sleep(50 * time.Millisecond) // init reaps the rest
			if !errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH) {
				t.Errorf("%v %q: the command goes on", sig, with)
				syscall.Kill(-pid, syscall.SIGKILL)
			}
		}
	}
}

// screenless starts a display without a screen: its runtime directory and its
// name.
func screenless(t *testing.T) (run, number string) {
	t.Helper()
	number = ":" + strconv.Itoa(100+os.Getpid()%800)
	server := exec.Command("gtk4-broadwayd", "--address", "127.0.0.1", number)
	run, err := os.MkdirTemp("", "spot") // short: the path of a socket is
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(run) })
	server.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+run)
	if err := server.Start(); err != nil {
		t.Fatalf("gui tests need gtk4-broadwayd: %v", err)
	}
	t.Cleanup(func() { server.Process.Kill(); server.Wait() })
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if made, _ := os.ReadDir(run); len(made) > 0 {
			break // its socket
		}
	}
	return run, number
}

// A window stays when its tile is picked and there is nothing to submit, and
// ends as cancelled when it is asked for again (toggle), and its backend with it.
func TestAWindowOfItsOwnProcess(t *testing.T) {
	run, number := screenless(t)
	dir := t.TempDir()
	path, pidf := filepath.Join(dir, "a.toml"), filepath.Join(dir, "pid")
	if err := os.WriteFile(path, []byte("window=true\ntoggle=true\n[[items]]\ntype='tiles'\nid='a'\n[[items.tiles]]\nlabel='x'\nvalue='x'\n[backend]\nname='b'\nrun='''echo $$ > "+pidf+"; echo '{\"protocol\": 1}'; cat >/dev/null'''\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(os.Args[0], "-test.run=^TestOneshotHelper$")
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_RUNTIME_DIR=" + run, "GDK_BACKEND=broadway",
		"BROADWAY_DISPLAY=" + number, "SPOT_NO_NOTIFY=1", "SPOT_TEST_ONESHOT=" + path}
	var out strings.Builder
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	over := make(chan struct{})
	go func() { c.Wait(); close(over) }()
	select {
	case <-over:
		t.Fatalf("it did not stay: %s", out.String())
	case <-time.After(1500 * time.Millisecond):
	}
	t.Setenv("XDG_RUNTIME_DIR", run)
	if !CloseWindow(path) {
		t.Error("it is not found")
	}
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		c.Process.Kill()
		t.Fatal("it did not close")
	}
	if code := c.ProcessState.ExitCode(); code != protocol.ExitCancelled {
		t.Errorf("status %d: %s", code, out.String())
	}
	b, _ := os.ReadFile(pidf)
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("the backend did not run: %s", out.String())
	}
	if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		t.Error("the backend goes on")
		syscall.Kill(pid, syscall.SIGKILL)
	}
}
