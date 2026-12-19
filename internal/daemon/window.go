package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// A window with toggle = true closes when it is asked for again, as the daemon's
// dialogs do. It is no dialog of the daemon, so the two find each other through
// a socket named after the config file. A byte on it asks the window to close; a
// connection without one only looks whether it is there.

func windowSocket(cfgPath string) string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/run/user/" + strconv.Itoa(os.Getuid())
	}
	if real, err := filepath.EvalSymlinks(cfgPath); err == nil {
		cfgPath = real
	}
	sum := sha256.Sum256([]byte(cfgPath))
	return filepath.Join(dir, "spot-window-"+hex.EncodeToString(sum[:8])+".sock")
}

// CloseWindow asks the window of the config to close, and reports whether there
// was one to ask.
func CloseWindow(cfgPath string) bool {
	c, err := net.Dial("unix", windowSocket(cfgPath))
	if err != nil {
		return false
	}
	defer c.Close()
	_, err = c.Write([]byte{1})
	return err == nil
}

// onWindowAsked calls again each time the window of the config is asked for
// while this one is open, until stop is called. first is false when another
// window of it came up at the same moment, which is then the one to show. Where
// it cannot listen the window shows all the same, and asking again opens another.
func onWindowAsked(cfgPath string, again func()) (stop func(), first bool) {
	path := windowSocket(cfgPath)
	l, err := net.Listen("unix", path)
	if errors.Is(err, syscall.EADDRINUSE) {
		c, dialed := net.Dial("unix", path)
		if dialed == nil { // a key held down, or pressed twice
			c.Close()
			return func() {}, false
		}
		if errors.Is(dialed, syscall.ECONNREFUSED) { // left by one that was killed
			os.Remove(path)
			l, err = net.Listen("unix", path)
		}
	}
	if err != nil {
		log.Printf("toggle: asking for this window again will open another: %v", err)
		return func() {}, true
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetReadDeadline(time.Now().Add(time.Second))
			n, _ := c.Read(make([]byte, 1))
			c.Close()
			if n > 0 {
				again()
			}
		}
	}()
	return func() { l.Close() }, true // closing removes the socket too
}
