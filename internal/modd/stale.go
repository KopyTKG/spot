package modd

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var scopeName = regexp.MustCompile(`^spot-mod-[a-z0-9_-]+-([0-9]+)-[0-9]+\.scope$`)

// StaleScopes are the scopes, among units, of daemons that are no more: what a
// mod of theirs detached is still running in them.
func StaleScopes(units []string, alive func(pid int) bool) []string {
	var out []string
	for _, u := range units {
		if m := scopeName.FindStringSubmatch(u); m != nil {
			if pid, err := strconv.Atoi(m[1]); err == nil && !alive(pid) {
				out = append(out, u)
			}
		}
	}
	return out
}

// CleanStale stops them.
func CleanStale() {
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", "list-units", "--plain", "--no-legend", "--type=scope", "spot-mod-*").Output()
	if err != nil {
		return
	}
	var units []string
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			units = append(units, f[0])
		}
	}
	for _, u := range StaleScopes(units, daemonAlive) {
		_ = exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", "stop", u).Run()
	}
}

// alive reports whether a process has pid. One that may not be signalled
// (EPERM) is still there: only ESRCH says it is gone, so a daemon of another
// user, or one that changed its ids, never has its mods' scopes stopped.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// daemonAlive reports whether pid is still a daemon like this one: alive, and
// the same program. A pid that another program has taken since is not, so the
// scopes of a daemon that is gone are stopped even then. One that cannot be
// told (its name unreadable for another reason) is kept.
func daemonAlive(pid int) bool {
	if !alive(pid) {
		return false
	}
	them, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	me, err := os.ReadFile("/proc/self/comm")
	if err != nil {
		return true
	}
	return bytes.Equal(them, me)
}
