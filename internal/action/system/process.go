package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// process: whether a process of a listed name runs, and a signal to every one
// that does. Only the user's own processes, never spot itself. A name is a
// process's comm or the file name of its program; the trap, said at
// approval, is that it is any process of that name.
func init() {
	name := action.Param{Name: "name", Type: action.Name, About: "the process's name, as listed in [permissions.process]"}
	action.Register(action.Spec{
		Do: "process.running", Kind: "process", Target: "name", Params: []action.Param{name}, Read: true,
		About: "whether a process of this name runs, of yours",
	}, func(_ context.Context, c action.Checked) (any, error) {
		pids, err := processes(c.Values["name"].(string))
		return len(pids) > 0, err
	})
	action.Register(action.Spec{
		Do: "process.signal", Kind: "process", Target: "name", Params: []action.Param{name,
			{Name: "signal", Type: action.Choice, Choices: signalNames, About: "TERM, HUP, USR1, USR2 or INT"}},
		About: "send a signal to every process of yours of this name; how many were sent it",
	}, func(_ context.Context, c action.Checked) (any, error) {
		return signal(c.Values["name"].(string), signals[c.Values["signal"].(string)])
	})
}

// The signals a mod may send: none that cannot be handled (KILL, STOP).
var (
	signals     = map[string]unix.Signal{"TERM": unix.SIGTERM, "HUP": unix.SIGHUP, "USR1": unix.SIGUSR1, "USR2": unix.SIGUSR2, "INT": unix.SIGINT}
	signalNames = []string{"TERM", "HUP", "USR1", "USR2", "INT"}
)

// proc is where processes are read: tests have no other.
const proc = "/proc"

// processes are the user's processes of that name, but spot.
func processes(name string) ([]int, error) {
	entries, err := os.ReadDir(proc)
	if err != nil {
		return nil, err
	}
	var out []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if isIt(pid, name) {
			out = append(out, pid)
		}
	}
	return out, nil
}

// spots is whether name is spot's, or a program of spot's: spot, spot-mod-host,
// spot-approve. Never matched: a mod must not stop spot, nor another mod.
func spots(name string) bool {
	return name == "spot" || strings.HasPrefix(name, "spot-") || strings.HasPrefix(name, "spot_")
}

// isIt is whether pid is a process of the user's, of that name, and not
// spot's: not spot itself (whatever its file is called), nor a program of
// spot's name.
func isIt(pid int, name string) bool {
	if pid == os.Getpid() || spots(name) || !ours(pid) {
		return false
	}
	dir := filepath.Join(proc, strconv.Itoa(pid))
	exe, _ := os.Readlink(filepath.Join(dir, "exe"))
	exe = strings.TrimSuffix(exe, " (deleted)")
	if self, err := os.Executable(); err == nil && exe == self || spots(filepath.Base(exe)) {
		return false
	}
	comm, _ := os.ReadFile(filepath.Join(dir, "comm"))
	return strings.TrimSuffix(string(comm), "\n") == name || exe != "" && filepath.Base(exe) == name
}

// ours is whether every uid of pid (real, effective, saved, file system) is
// the user's: a setuid program is not.
func ours(pid int) bool {
	b, err := os.ReadFile(filepath.Join(proc, strconv.Itoa(pid), "status"))
	if err != nil {
		return false
	}
	me := strconv.Itoa(os.Getuid())
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(rest)
			if len(f) != 4 {
				return false
			}
			for _, u := range f {
				if u != me {
					return false
				}
			}
			return true
		}
	}
	return false
}

// pidfdOpen is unix.PidfdOpen; a test makes it fail.
var pidfdOpen = unix.PidfdOpen

// signal sends sig to each process of that name. Each is held by a pidfd
// and looked at again before it is signalled, so that a pid used anew in
// between is not.
func signal(name string, sig unix.Signal) (int64, error) {
	pids, err := processes(name)
	if err != nil {
		return 0, err
	}
	var n int64
	var errs []error
	for _, pid := range pids {
		fd, err := pidfdOpen(pid, 0)
		if errors.Is(err, unix.ESRCH) {
			continue // gone
		}
		if err != nil { // there, but not held: said, not skipped
			errs = append(errs, fmt.Errorf("process %d: %w", pid, err))
			continue
		}
		if isIt(pid, name) {
			if err := unix.PidfdSendSignal(fd, sig, nil, 0); err == nil {
				n++
			} else if !errors.Is(err, unix.ESRCH) {
				errs = append(errs, fmt.Errorf("process %d: %w", pid, err))
			}
		}
		unix.Close(fd)
	}
	return n, errors.Join(errs...)
}
