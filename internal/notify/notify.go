// Package notify tells the user that spot failed when nobody would otherwise
// see it: a dialog started from a keybind, a bar or a menu has its stderr thrown
// away, and a broken config just looks like nothing happened. No GTK: the
// desktop's notification daemon does the showing.
package notify

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/sandbox"
	"github.com/KopyTKG/spot/internal/setupcheck"
	"github.com/KopyTKG/spot/internal/shell"
)

// EnvOff turns notifications off for one call, whatever daemon.toml says.
const EnvOff = "SPOT_NO_NOTIFY"

// IsTerminal reports whether f is a terminal, where an error message is seen.
func IsTerminal(f *os.File) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&t)))
	return errno == 0
}

// Command is the `notify` key of daemon.toml: nil for notify-send, "" for
// off, otherwise a shell command that finds the text in $SPOT_NOTIFY_TITLE and
// $SPOT_NOTIFY_BODY. File and Sum are daemon.toml and the digest of what was
// read of it: where it lies in a setup, the command runs only if the file and
// the program it names are as approved (#56), else notify-send does.
type Command struct {
	Line      *string
	File, Sum string
}

// Daemon is daemon.toml's.
func Daemon() Command {
	d := config.Daemon()
	return Command{Line: d.Notify, File: d.File, Sum: d.Sum}
}

// Failure sends a notification unless stderr is a terminal. Not being able to
// notify is not an error: the message is on stderr already.
func Failure(command Command, title, body string) {
	if os.Getenv(EnvOff) != "" || IsTerminal(os.Stderr) {
		return
	}
	send(command, title, body)
}

// Send notifies whatever stderr is: for the daemon, whose failures nobody is
// looking at.
func Send(command Command, title, body string) {
	if os.Getenv(EnvOff) != "" {
		return
	}
	send(command, title, body)
}

// notifySend is the program, in /usr/bin: never one found on PATH, where the
// text of a mod or an error would go to whatever is first there.
var notifySend = filepath.Join(sandbox.SystemPath, "notify-send")

// A notification daemon that does not answer must not keep spot from exiting.
const limit = 3 * time.Second

// Review notifies of what waits to be read and approved: a mod or setup that
// changed, or was never approved (#61). It never asks for a password: with
// notify-send it offers to open spot manage, where the user reads it and
// approves at a terminal of their own choosing; with a notify command of
// daemon.toml, it says so in the text. It waits while the notification is
// shown: call it on a goroutine of its own.
func Review(command Command, title, body string, on ...string) {
	if os.Getenv(EnvOff) != "" {
		return
	}
	if command.Line != nil {
		send(command, title, body+"\n\nspot manage shows what changed.")
		return
	}
	// One offer at a time: each waits while it is shown, and critical ones
	// are shown until dismissed. The others are said as any notification is.
	if !pending.CompareAndSwap(false, true) {
		send(command, title, body+"\n\nspot manage shows what changed.")
		return
	}
	defer pending.Store(false)
	switch chosen, err := offer(title, body); {
	case chosen:
		openManager(on...)
	case err != nil:
		// A notify-send without --action: the notification still matters.
		log.Printf("notify: no notification with an action (%v)", err)
		send(command, title, body+"\n\nspot manage shows what changed.")
	}
}

// pending is whether a notification offering the manager is shown.
var pending atomic.Bool

// offered is how long a notification with its action is waited on.
const offered = time.Hour

// offer shows the notification with an action to open the manager, and
// reports whether that was chosen; err when it could not be shown so.
var offer = func(title, body string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), offered)
	defer cancel()
	c := exec.CommandContext(ctx, notifySend, "--app-name=spot", "--urgency=critical",
		"--action=manage=Open spot manage", "--", title, escape(body))
	c.WaitDelay = time.Second
	out, err := c.Output()
	if err != nil && ctx.Err() != nil {
		return false, nil // shown, and left there for an hour
	}
	return err == nil && strings.TrimSpace(string(out)) == "manage", err
}

// openManager starts spot manage: this very program, not one found on PATH.
var openManager = func(on ...string) {
	self, err := os.Executable()
	if err != nil {
		log.Printf("notify: cannot open spot manage: %v", err)
		return
	}
	args := []string{"manage"}
	if len(on) == 2 { // the kind and name of what it is about
		args = append(args, "open", on[0], on[1])
	}
	c := exec.Command(self, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		log.Printf("notify: cannot open spot manage: %v", err)
		return
	}
	go c.Wait()
}

func send(command Command, title, body string) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	var c *exec.Cmd
	if line := command.Line; line != nil {
		if strings.TrimSpace(*line) == "" {
			return
		}
		var err error
		if c, err = own(ctx, command, title, body); err != nil {
			// What says a command was refused must not be one: notify-send
			// says it instead.
			log.Printf("notify: daemon.toml's notify command is not used: %v", err)
			c = nil
		}
	}
	if c == nil {
		// "--": a title or message may start with a dash.
		c = exec.CommandContext(ctx, notifySend, "--app-name=spot", "--urgency=critical", "--",
			title, escape(body))
	}
	c.WaitDelay = time.Second
	_ = c.Run()
}

// Action shows a notification a mod or a menu entry asked for (#36): always
// with notify-send, at normal urgency, the body escaped as any other. Not
// daemon.toml's command: that is a shell line, and this text is a mod's. The
// caller puts who asks in the title.
func Action(ctx context.Context, title, body string) error {
	if os.Getenv(EnvOff) != "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c := exec.CommandContext(ctx, notifySend, "--app-name=spot", "--", title, escape(body))
	c.WaitDelay = time.Second
	if err := c.Run(); err != nil {
		return fmt.Errorf("notify-send: %w", err)
	}
	return nil
}

// own is daemon.toml's notify command, when daemon.toml and the program the
// command names are as approved, where they lie in a setup.
func own(ctx context.Context, command Command, title, body string) (*exec.Cmd, error) {
	check := setupcheck.New(setupcheck.Store())
	if command.File != "" {
		if err := check.File(command.File, command.Sum); err != nil {
			return nil, err
		}
	}
	return shell.Command(ctx, check, *command.Line, append(os.Environ(), "SPOT_NOTIFY_TITLE="+title, "SPOT_NOTIFY_BODY="+body), "")
}

// escape keeps the text as it is on its way to the screen: error messages quote
// config and mod text, which may contain anything. A notification daemon reads
// markup, and notify-send reads backslash codes in the body, so that a literal
// "\n" would arrive as a new line.
var escape = strings.NewReplacer(`\`, `\\`, "&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
