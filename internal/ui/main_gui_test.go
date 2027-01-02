//go:build gui

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// These tests open real windows. They must never do so on somebody's desktop,
// whatever the shell that runs them says: they get a display of their own, one
// without a screen, and where that cannot be had the run fails (exit 1) rather
// than passing with nothing tested.
func TestMain(m *testing.M) {
	for _, name := range []string{"WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY", "HYPRLAND_INSTANCE_SIGNATURE", "SWAYSOCK"} {
		os.Unsetenv(name)
	}
	number := 100 + os.Getpid()%800
	server := exec.Command("gtk4-broadwayd", "--address", "127.0.0.1", ":"+strconv.Itoa(number))
	if err := server.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "gui tests need gtk4-broadwayd, and never use your desktop:", err)
		os.Exit(1)
	}
	done := make(chan struct{})
	go func() { server.Wait(); close(done) }()
	select {
	case <-done:
		fmt.Fprintln(os.Stderr, "gui tests: gtk4-broadwayd did not stay up")
		os.Exit(1)
	case <-time.After(700 * time.Millisecond):
	}
	os.Setenv("GDK_BACKEND", "broadway")
	os.Setenv("BROADWAY_DISPLAY", ":"+strconv.Itoa(number))
	os.Setenv("SPOT_NO_NOTIFY", "1")
	state, err := os.MkdirTemp("", "spot-state") // what dialogs remember is not the user's
	if err != nil {
		fmt.Fprintln(os.Stderr, "gui tests:", err)
		os.Exit(1)
	}
	os.Setenv("XDG_STATE_HOME", state)
	code := m.Run()
	os.RemoveAll(state)
	server.Process.Kill()
	<-done
	os.Exit(code)
}

func TestNeverOnADesktop(t *testing.T) {
	gtk.Init()
	d := gdk.DisplayGetDefault()
	if d == nil || !strings.EqualFold(d.Name(), "broadway") {
		name := "none"
		if d != nil {
			name = d.Name()
		}
		t.Fatalf("the tests would draw on display %q", name)
	}
}
