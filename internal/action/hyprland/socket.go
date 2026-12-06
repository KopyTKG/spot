package hyprland

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// The sockets of a Hyprland instance, in $XDG_RUNTIME_DIR/hypr/<signature>/.
const (
	requestSocket = ".socket.sock"     // Hyprland's request socket, what hyprctl talks to
	sunsetSocket  = ".hyprsunset.sock" // hyprsunset's, what `hyprctl hyprsunset` talks to
)

// replyMax bounds what is read back: j/monitors of a few outputs is a few KiB.
const replyMax = 4 << 20

// errNotAnswering is a Hyprland (or hyprsunset) that took the action's whole
// time: hung, or too busy. An error like any, that a mod can catch.
var errNotAnswering = errors.New("hyprland: not answering")

// stopped is why an action ended with its context: its time was up, or its
// caller gave up on it.
func stopped(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("hyprland: cancelled")
	}
	return errNotAnswering
}

// socketDir is the directory of the instance's sockets. A test points it at
// a fake.
var socketDir = func() (string, error) {
	rt, sig := os.Getenv("XDG_RUNTIME_DIR"), os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")
	if !filepath.IsAbs(rt) || !signature(sig) {
		return "", errors.New("hyprland: not in a Hyprland session")
	}
	return filepath.Join(rt, "hypr", sig), nil
}

// signature is what an instance signature is made of: a commit hash and
// numbers joined by _. Nothing that leaves the directory.
func signature(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// Requests to Hyprland are made only of these beginnings and a tail spot
// built. send refuses anything else: the last guard before the socket.
var prefixes = []string{
	"j/monitors all", "j/activewindow", "j/activeworkspace", "j/workspaces", "j/clients", "j/devices", "j/binds",
	"j/getoption ", "/getprop address:",
	"/dispatch hl.dsp.window.", "/dispatch hl.dsp.dpms(", "/dispatch hl.dsp.focus({ ",
	"/eval hl.config(", "/eval hl.monitor(", "/eval hl.device(", "/eval hl.workspace_rule(",
	"/switchxkblayout ", "/reload",
}

var sunsetPrefixes = []string{"temperature", "identity"}

// wellFormed is what may be written to a socket at all: one line of plain
// ASCII, with nothing that would end a Lua string or start a second request
// (no quote but those of spot's templates, which wellFormed cannot tell, so
// the templates themselves are tested), no ';' (a batch), no '\' (an escape),
// no newline.
func wellFormed(msg string, allowed []string) error {
	if len(msg) > 1024 {
		return errors.New("hyprland: request too long")
	}
	for i := 0; i < len(msg); i++ {
		if c := msg[i]; c < 0x20 || c > 0x7e || c == ';' || c == '\\' || c == '`' || c == '[' || c == ']' {
			return fmt.Errorf("hyprland: refused to send a request with %q", c)
		}
	}
	for _, p := range allowed {
		if strings.HasPrefix(msg, p) {
			return nil
		}
	}
	return errors.New("hyprland: refused to send a request spot does not make")
}

// request sends one request to Hyprland and returns its reply.
func request(ctx context.Context, msg string) (string, error) {
	if err := wellFormed(msg, prefixes); err != nil {
		return "", err
	}
	return roundTrip(ctx, requestSocket, msg, false)
}

// sunset sends one request to hyprsunset.
func sunset(ctx context.Context, msg string) (string, error) {
	if err := wellFormed(msg, sunsetPrefixes); err != nil {
		return "", err
	}
	// hyprsunset answers and keeps the connection open: its reply is what
	// comes, not what comes until it closes.
	reply, err := roundTrip(ctx, sunsetSocket, msg, true)
	// A hyprsunset that was killed leaves its socket behind: no one listens.
	if errors.Is(err, errNoSocket) || errors.Is(err, syscall.ECONNREFUSED) {
		return "", errNoSunset
	}
	return reply, err
}

var errNoSocket = errors.New("hyprland: no socket")

// errNoSunset is a hyprsunset that is not running: no socket to talk to.
var errNoSunset = errors.New("hyprland: hyprsunset is not running (start it, e.g. with service.start hyprsunset.service)")

// replyRest is how long the rest of a reply is waited for, from a socket
// that does not close once it has answered.
const replyRest = 50 * time.Millisecond

// roundTrip sends msg and reads the reply: until the socket closes, or with
// open, until nothing more comes for replyRest after the first of it.
func roundTrip(ctx context.Context, name, msg string, open bool) (string, error) {
	dir, err := socketDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	// The socket must be ours: another user's socket in our runtime
	// directory is not Hyprland.
	fi, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s", errNoSocket, name)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if fi.Mode().Type() != os.ModeSocket || !ok || int(st.Uid) != os.Getuid() {
		return "", fmt.Errorf("hyprland: %s is not a socket of yours", name)
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	failed := func(err error) error {
		if ctx.Err() != nil || os.IsTimeout(err) {
			return stopped(ctx)
		}
		return fmt.Errorf("hyprland: %w", err)
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return "", failed(err)
	}
	defer c.Close()
	dl, _ := ctx.Deadline()
	_ = c.SetDeadline(dl)
	// A caller that gives up ends the request at once.
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if _, err := io.WriteString(c, msg); err != nil {
		return "", failed(err)
	}
	var b []byte
	if open {
		b, err = readOpen(c, dl)
	} else {
		b, err = io.ReadAll(io.LimitReader(c, replyMax+1))
	}
	if err != nil {
		return "", failed(err)
	}
	if len(b) > replyMax {
		return "", errors.New("hyprland: reply too long")
	}
	return string(b), nil
}

// done is a reply that must be "ok", as Hyprland answers a request that worked.
func done(reply string, err error) error {
	if err != nil {
		return err
	}
	if r := strings.TrimSpace(reply); r != "ok" {
		return fmt.Errorf("hyprland: %s", shown(luaWhere.ReplaceAllString(r, "")))
	}
	return nil
}

// luaWhere is where in Lua an error of Hyprland's arose ("=[C]:-1: ",
// `[string "..."]:1: `, "hyprland.lua:12: "): nothing the user can act on.
var luaWhere = regexp.MustCompile(`(=\[C\]|\[string "[^"]*"\]|=?[A-Za-z0-9_./-]+\.lua):-?[0-9]+: `)

// shown is a reply made fit for an error message.
func shown(s string) string {
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// readOpen reads a reply from a connection that stays open: the first of it
// within the deadline, the rest while it keeps coming.
func readOpen(c net.Conn, deadline time.Time) ([]byte, error) {
	var b []byte
	buf := make([]byte, 4096)
	for len(b) <= replyMax {
		n, err := c.Read(buf)
		b = append(b, buf[:n]...)
		if err != nil {
			if errors.Is(err, io.EOF) || (len(b) > 0 && os.IsTimeout(err)) {
				return b, nil
			}
			return nil, err
		}
		rest := time.Now().Add(replyRest)
		if rest.After(deadline) {
			rest = deadline
		}
		_ = c.SetReadDeadline(rest)
	}
	return b, nil
}
