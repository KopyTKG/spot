package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"

	"github.com/KopyTKG/spot/internal/modsconf"
)

// DaemonConfig is ~/.config/spot/daemon.toml. Every key is optional. The
// daemon reads it once, at start; clients read it on every call, because they
// need the socket and log paths too.
type DaemonConfig struct {
	Socket string  `toml:"socket"`                // listen here (SPOT_SOCKET wins)
	Log    string  `toml:"log"`                   // stdout/stderr of a daemon a client starts
	Grace  *int    `toml:"grace"`                 // ms the surface waits for a follow-up dialog (default graceMs)
	Chain  *int    `toml:"chain"`                 // ms an answered --chain dialog stays up (default chainMs)
	Notify *string `toml:"notify" spot:"command"` // command reporting a failure nobody would see; "" = off (default notify-send)
	Layer  string  `toml:"layer"`                 // layer of dialogs that name none: "top" (default) or "overlay"
	// Run each time the theme is switched (#102), so that the rest of the
	// desktop can follow.
	ThemeHook string `toml:"theme_hook" spot:"command"`
	// keyboard_release of dialogs that say nothing of it (#90).
	Release bool `toml:"keyboard_release"`
	// Configs of desktop widgets the daemon puts up when it starts (#91).
	Widgets []string `toml:"widgets"`
	// [animation] of dialogs that say nothing of it (#93).
	Animation *Animation `toml:"animation"`

	// Where it was read, and the SHA-256 of what was: its notify command runs
	// only if that file is as approved, where it lies in a setup (#56).
	File string `toml:"-"`
	Sum  string `toml:"-"`
}

// fileSum is the digest of what was read of a file, as a setup's record keeps it.
func fileSum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// daemonConfigPath is where daemon.toml is looked for.
func daemonConfigPath() string {
	dir := configDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "daemon.toml")
}

// parseDaemonConfig decodes daemon.toml. Unknown keys are errors: with six
// keys a typo is far more likely than a key from a newer version. Relative
// paths resolve against base, the file's directory.
func parseDaemonConfig(data []byte, base string) (*DaemonConfig, error) {
	var c DaemonConfig
	d := toml.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		var strict *toml.StrictMissingError
		if errors.As(err, &strict) && len(strict.Errors) > 0 {
			return nil, fmt.Errorf("unknown key %q", strings.Join(strict.Errors[0].Key(), "."))
		}
		return nil, err
	}
	for name, ms := range map[string]*int{"grace": c.Grace, "chain": c.Chain} {
		if ms != nil && (*ms < 0 || *ms > 60000) {
			return nil, fmt.Errorf("%s = %d: must be 0-60000 (ms)", name, *ms)
		}
	}
	if !ValidLayer(c.Layer) {
		return nil, fmt.Errorf("layer = %q: want \"top\" or \"overlay\"", c.Layer)
	}
	if err := c.Animation.check(); err != nil {
		return nil, err
	}
	c.Socket = expandPath(c.Socket, base)
	c.Log = expandPath(c.Log, base)
	return &c, nil
}

// expandPath expands $VARS and a leading ~/ and makes p absolute against base.
func expandPath(p, base string) string {
	if p == "" {
		return ""
	}
	p = os.ExpandEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return p
}

var Daemon = sync.OnceValue(loadDaemonConfig)

// DaemonWidgets is the widgets list as daemon.toml has it now; Daemon keeps what
// it had at the start.
func DaemonWidgets() ([]string, error) {
	path := daemonConfigPath()
	data, err := ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := parseDaemonConfig(data, filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c.Widgets, nil
}

// loadDaemonConfig reads daemon.toml. A missing file means defaults; a broken
// one is reported and also means defaults, so a typo there never stops a
// dialog from showing.
func loadDaemonConfig() *DaemonConfig {
	path := daemonConfigPath()
	if path == "" {
		return &DaemonConfig{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "spot: %v (using daemon defaults)\n", err)
		}
		return &DaemonConfig{}
	}
	c, err := parseDaemonConfig(data, filepath.Dir(path))
	if err != nil {
		fmt.Fprintf(os.Stderr, "spot: %s: %v (using daemon defaults)\n", path, err)
		return &DaemonConfig{}
	}
	c.File, c.Sum = path, fileSum(data)
	return c
}

// graceMs and chainMs with daemon.toml applied.
func (c *DaemonConfig) GraceMillis() int { return orDefault(c.Grace, DefaultGraceMs) }

func (c *DaemonConfig) ChainMillis() int { return orDefault(c.Chain, DefaultChainMs) }

func orDefault(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// SocketPath is where the daemon listens: SPOT_SOCKET (tests, or a second
// daemon), then daemon.toml, then the runtime directory.
func SocketPath() string {
	if p := os.Getenv("SPOT_SOCKET"); p != "" {
		return p
	}
	if p := Daemon().Socket; p != "" {
		return p
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "spot.sock")
	}
	return filepath.Join(sharedSocketDir(), "spot.sock")
}

// SocketPaths are all the places a spot daemon of this user may listen: this
// one, and the usual ones, where another may be running beside it. No mod may be
// granted any of them.
func SocketPaths() []string {
	paths := []string{SocketPath()}
	if p := Daemon().Socket; p != "" {
		paths = append(paths, p)
	}
	for _, dir := range []string{os.Getenv("XDG_RUNTIME_DIR"), "/run/user/" + strconv.Itoa(os.Getuid()), sharedSocketDir()} {
		if dir != "" {
			paths = append(paths, filepath.Join(dir, "spot.sock"))
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// LogPath is where a daemon started by a client writes its output, or "" for
// nowhere. A daemon started by systemd logs to the journal instead.
func LogPath() string {
	if p := Daemon().Log; p != "" {
		return p
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "spot", "daemon.log")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "state", "spot", "daemon.log")
	}
	return ""
}

// The daemon owns one window and shows one dialog in it at a time. The
// scheduler decides which: it knows nothing about GTK, so it can be tested
// without a display. A presenter does the drawing.
//
//	cur    the dialog on screen
//	stack  dialogs under cur, opened with --sub; the top one returns when cur closes
//	queue  dialogs waiting their turn (plain requests that arrived while cur was up)
//
// Whenever the next dialog is known the window's content is swapped in place:
// the layer surface stays mapped, so nothing re-maps and no fade restarts.
// When nothing is known yet the window lingers briefly, in case the caller is
// a shell script about to ask for the next menu (see idle).

const (
	// Defaults; daemon.toml can change both (grace, chain).
	//
	// graceMs: after a dialog closes the surface stays mapped, with the dialog
	// hidden, this long. A follow-up request inside it takes over the surface;
	// otherwise the surface is released.
	DefaultGraceMs = 120
	// chainMs: with --chain the closed dialog stays visible instead, for up to
	// this long, so a menu hands over to the next without a gap.
	DefaultChainMs = 1500
)

// ModsFile is mods.toml as it is read, for the schema.
func ModsFile() any { return modsconf.File() }

// Mods is what mods.toml says. It is a file of its own, so that a spot without
// mods, which refuses keys of daemon.toml it does not know, is not disturbed.
type Mods struct {
	Dir      string
	Enabled  []string
	Settings map[string]map[string]any
	Notify   *string // daemon.toml's notify command; nil is notify-send, "" off

	NotifyFile, NotifySum string // daemon.toml, and the digest of what was read
}

// ModsConfig reads mods.toml from the spot configuration in dir, and from no
// environment variable.
func ModsConfig(dir string) (Mods, error) {
	m := Mods{}
	// Only the notify command is taken from daemon.toml; what else is wrong
	// there is for the daemon to say.
	if data, err := os.ReadFile(filepath.Join(dir, "daemon.toml")); err == nil {
		if c, err := parseDaemonConfig(data, dir); err == nil {
			m.Notify, m.NotifyFile, m.NotifySum = c.Notify, filepath.Join(dir, "daemon.toml"), fileSum(data)
		}
	}
	f, err := modsconf.Read(dir)
	m.Dir, m.Enabled, m.Settings = f.Dir, f.Enabled, f.Settings
	return m, err
}
