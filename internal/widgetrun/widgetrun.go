// Package widgetrun is what a running widget and those asking about it share
// (#100): the socket by which it is found and turned off, what it says of
// itself, the mark that hides it, and its log. No GTK.
package widgetrun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// What a widget is.
const (
	Off    = "off"
	Up     = "up"
	Hidden = "hidden"
	Failed = "failed"
)

// Status is what a widget's process last said of it.
type Status struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

func runtimeDir() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return dir
	}
	return "/run/user/" + strconv.Itoa(os.Getuid())
}

// key names a config's files here: the same however it was reached.
func key(cfgPath string) string {
	if real, err := filepath.EvalSymlinks(cfgPath); err == nil {
		cfgPath = real
	}
	sum := sha256.Sum256([]byte(cfgPath))
	return hex.EncodeToString(sum[:8])
}

// Socket is where the window of the config listens.
func Socket(cfgPath string) string {
	return filepath.Join(runtimeDir(), "spot-window-"+key(cfgPath)+".sock")
}

func statusPath(cfgPath string) string {
	return filepath.Join(runtimeDir(), "spot-widget-"+key(cfgPath)+".json")
}

func hiddenPath(cfgPath string) string {
	return filepath.Join(runtimeDir(), "spot-widget-"+key(cfgPath)+".hidden")
}

// Close asks the window of the config to close, and reports whether there was
// one to ask.
func Close(cfgPath string) bool {
	c, err := net.Dial("unix", Socket(cfgPath))
	if err != nil {
		return false
	}
	defer c.Close()
	_, err = c.Write([]byte{1})
	return err == nil
}

// Running reports whether the window of the config is there, asking nothing of it.
func Running(cfgPath string) bool {
	c, err := net.DialTimeout("unix", Socket(cfgPath), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Say records what the widget of the config is now.
func Say(cfgPath string, s Status) {
	data, err := json.Marshal(s)
	if err != nil {
		return
	}
	path := statusPath(cfgPath)
	tmp := path + "." + strconv.Itoa(os.Getpid())
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, path)
	}
}

// Forget removes what was said, and the mark that hides it: it was turned off.
func Forget(cfgPath string) {
	os.Remove(statusPath(cfgPath))
	os.Remove(hiddenPath(cfgPath))
}

// Now is what the widget of the config is.
func Now(cfgPath string) Status {
	var said Status
	if data, err := os.ReadFile(statusPath(cfgPath)); err == nil {
		json.Unmarshal(data, &said)
	}
	if Running(cfgPath) {
		if said.State != Hidden {
			return Status{State: Up}
		}
		return said
	}
	if said.State == Failed {
		return said
	}
	return Status{State: Off}
}

// SetHidden marks the widget as hidden by the user, or takes the mark away. Each
// of its processes looks for it.
func SetHidden(cfgPath string, hidden bool) error {
	if !hidden {
		if err := os.Remove(hiddenPath(cfgPath)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return os.WriteFile(hiddenPath(cfgPath), nil, 0o600)
}

// IsHidden reports whether the user has hidden the widget.
func IsHidden(cfgPath string) bool {
	_, err := os.Stat(hiddenPath(cfgPath))
	return err == nil
}

// mostLog is the size past which a widget's log is started anew.
const mostLog = 1 << 20

// LogPath is $XDG_STATE_HOME/spot/widgets/<name>-<key>.log.
func LogPath(cfgPath string) string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "state")
	}
	name := strings.TrimSuffix(filepath.Base(cfgPath), filepath.Ext(cfgPath))
	return filepath.Join(dir, "spot", "widgets", name+"-"+key(cfgPath)[:8]+".log")
}

// Log opens the widget's log to add to.
func Log(cfgPath string) (io.WriteCloser, error) {
	path := LogPath(cfgPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > mostLog {
		flags |= os.O_TRUNC
	}
	return os.OpenFile(path, flags, 0o600)
}
