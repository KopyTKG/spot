//go:build gui

package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
)

// groupOf waits for the command to write its shell's pid, which is its
// process group.
func groupOf(t *testing.T, file string) int {
	t.Helper()
	var pid int
	waitFor(t, "the command to start", func() bool {
		b, _ := os.ReadFile(file)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return pid > 0
	})
	return pid
}

func groupGone(pid int) bool {
	return errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH)
}

// Esc while submit.exec runs stops it, all of it, and cancels the dialog: the
// caller is told "cancelled" of a command that was stopped, not of one that
// goes on. Ending the dialog otherwise (--dismiss, a replace, the caller gone)
// stops it as well.
func TestARunningCommandIsStopped(t *testing.T) {
	for _, how := range []string{"Esc", "the dialog ending"} {
		pidf := filepath.Join(t.TempDir(), "pid")
		d, ended := checkedDialog(t, "[[items]]\ntype='field'\nid='f'\n[submit]\nexec='''echo $$ > "+pidf+"; sleep 31.3; echo late'''\n", nil)
		d.onKey(gdk.KEY_Return, 0, nil)
		pid := groupOf(t, pidf)
		if !d.busy {
			t.Fatalf("%s: not busy", how)
		}
		if how == "Esc" {
			if !d.onKey(gdk.KEY_Escape, 0, nil) {
				t.Errorf("%s: the key was not taken", how)
			}
		} else {
			d.cancel()
		}
		waitFor(t, how+": the end", func() bool { return len(*ended) != 0 && !d.busy })
		if r := (*ended)[0]; r.submitted || r.code != 0 || d.out.String() != "" {
			t.Errorf("%s: ended %+v, out %q", how, r, d.out.String())
		}
		waitFor(t, how+": the command gone", func() bool { return groupGone(pid) })
	}
}

// A command that fails leaves the dialog up, and the shell is told so (a
// replace that waited for it may go); one that succeeds ends the dialog.
func TestTheShellHearsACommandIsOver(t *testing.T) {
	for _, status := range []int{3, 0} {
		d, ended := checkedDialog(t, "[[items]]\ntype='field'\nid='f'\n[submit]\nexec='exit "+strconv.Itoa(status)+"'\n", nil)
		idle := 0
		d.idle = func() { idle++ }
		d.onKey(gdk.KEY_Return, 0, nil)
		waitFor(t, "the run", func() bool { return !d.busy && (len(*ended) != 0 || errorShown(d) != "") })
		time.Sleep(50 * time.Millisecond)
		if want := map[int]int{3: 1, 0: 0}[status]; idle != want {
			t.Errorf("exit %d: told %d times", status, idle)
		}
	}
}

// What a command leaves running with its output open does not hold the dialog
// for as long as it lives.
func TestABackgroundProgramDoesNotHoldTheDialog(t *testing.T) {
	old := commandWaitDelay
	commandWaitDelay = 200 * time.Millisecond
	defer func() { commandWaitDelay = old }()
	pidf := filepath.Join(t.TempDir(), "pid")
	d, ended := checkedDialog(t, "[[items]]\ntype='field'\nid='f'\n[submit]\nexec='''sleep 31.4 & echo $! > "+pidf+"; echo started'''\n", nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	pid := groupOf(t, pidf)
	defer syscall.Kill(pid, syscall.SIGKILL)
	waitFor(t, "the answer", func() bool { return len(*ended) != 0 })
	if d.out.String() != "started\n" {
		t.Errorf("out %q", d.out.String())
	}
}
