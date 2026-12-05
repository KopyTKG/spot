// Package modhost is the daemon's side of a mod host: it starts one in a scope
// of its own with memory and task limits, talks to it and stops it with
// everything it started. It touches no GTK.
package modhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modhost/channel"
	"gitlab.com/KopyTKG/spot/internal/sandbox"
)

const (
	DefaultMemory = 256 << 20 // of the whole mod, no swap
	DefaultTasks  = 128       // threads count

	startWait = 10 * time.Second
)

// Config says what to start.
type Config struct {
	Name      string // the mod's
	Policy    sandbox.Policy
	Protected sandbox.Protected
	Memory    int64     // bytes; 0 is DefaultMemory
	Tasks     int       // 0 is DefaultTasks
	Stderr    io.Writer // where the host complains
	NoScope   bool      // as without a systemd user session; for tests

	// Asker is who the mod is when its host asks for a built-in action: the
	// daemon's, from the mod's approval, never anything the host says (F1). A
	// parser's host has Parser set (F7); the zero Asker may do nothing.
	Asker action.Asker
	// Audit is told of every action the host asks for: done, failed or
	// refused (F9). It holds names, targets and numbers, never text.
	Audit func(channel.Event)
}

// Host is a running mod host.
type Host struct {
	// Limited is false without a systemd user session: no memory or task limit,
	// and a program that detaches itself is not stopped with the mod.
	Limited bool

	cmd    *exec.Cmd
	conn   net.Conn
	in     *bufio.Reader
	cgroup string // of the scope; "" when not Limited

	abandoned bool

	asker action.Asker
	audit func(channel.Event)

	talking  sync.Mutex // one question and its answer at a time
	stopping sync.Mutex
}

var (
	modName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	count   atomic.Int64
)

func userSystemd() bool {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "systemd/private"))
	return err == nil
}

// Start runs a host and returns once it is restricted and ready.
func Start(c Config) (*Host, error) {
	if !modName.MatchString(c.Name) {
		return nil, fmt.Errorf("mod name %q: want [a-z][a-z0-9_-]*", c.Name)
	}
	if err := c.Policy.Check(c.Protected); err != nil {
		return nil, fmt.Errorf("mod %s: %w", c.Name, err)
	}
	if c.Memory == 0 {
		c.Memory = DefaultMemory
	}
	if c.Tasks == 0 {
		c.Tasks = DefaultTasks
	}

	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("socketpair: %w", err)
	}
	ours, theirs := os.NewFile(uintptr(fds[0]), "mod"), os.NewFile(uintptr(fds[1]), "daemon")
	defer theirs.Close()
	conn, err := net.FileConn(ours) // a copy, with deadlines
	ours.Close()
	if err != nil {
		return nil, err
	}

	h := &Host{conn: conn, in: bufio.NewReader(conn), Limited: userSystemd() && !c.NoScope}
	unit := fmt.Sprintf("spot-mod-%s-%d-%d.scope", c.Name, os.Getpid(), count.Add(1))
	argv := []string{c.Policy.Self}
	if h.Limited {
		argv = append([]string{filepath.Join(sandbox.SystemPath, "systemd-run"), "--user", "--scope", "--quiet", "--collect",
			"--unit=" + unit,
			"-p", "MemoryMax=" + strconv.FormatInt(c.Memory, 10),
			"-p", "MemorySwapMax=0", // without it a memory limit is none where there is swap
			"-p", "TasksMax=" + strconv.Itoa(c.Tasks),
			"--"}, argv...)
	} else {
		// Nothing else would stop what detaches itself.
		argv = append(argv, "supervise")
	}
	h.cmd = exec.Command(argv[0], argv[1:]...)
	h.cmd.Dir = "/"
	h.cmd.Stderr = c.Stderr
	h.cmd.WaitDelay = time.Second         // something it left behind may hold the pipe
	h.cmd.ExtraFiles = []*os.File{theirs} // becomes fd 3
	h.cmd.Env = []string{"PATH=" + sandbox.SystemPath}
	// The last two are for systemd-run; the host drops them.
	for _, k := range []string{"HOME", "LANG", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v, ok := os.LookupEnv(k); ok {
			h.cmd.Env = append(h.cmd.Env, k+"="+v)
		}
	}
	if err := h.cmd.Start(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("mod %s: starting the host: %w", c.Name, err)
	}
	theirs.Close() // so that the host's end closing is seen

	_, err = h.exchange(channel.Hello{Protocol: channel.Protocol, Policy: c.Policy, Memory: c.Memory}, startWait)
	if err == nil && h.Limited {
		h.cgroup, err = cgroupOf(h.cmd.Process.Pid, unit)
	}
	if err != nil {
		h.Stop()
		return nil, fmt.Errorf("mod %s: %w", c.Name, err)
	}
	// Only from now: before it is ready, the host may ask for nothing.
	h.asker, h.audit = c.Asker, c.Audit
	return h, nil
}

// exchange sends v and waits for an answer from a host that is still fine,
// answering every action it asks for on the way. Asking takes from wait.
func (h *Host) exchange(v any, wait time.Duration) (channel.Reply, error) {
	var r channel.Reply
	h.talking.Lock()
	defer h.talking.Unlock()
	deadline := time.Now().Add(wait)
	h.conn.SetDeadline(deadline)
	defer h.conn.SetDeadline(time.Time{})
	enc := json.NewEncoder(h.conn)
	if err := enc.Encode(v); err != nil {
		return r, fmt.Errorf("the host does not take messages: %w", err)
	}
	for asks := 1; ; asks++ {
		r = channel.Reply{}
		line, err := channel.ReadLine(h.in)
		if err != nil {
			return r, fmt.Errorf("the host did not answer: %w", err)
		}
		if err := json.Unmarshal(line, &r); err != nil {
			return r, fmt.Errorf("the host answered nonsense: %w", err)
		}
		if r.Ask == nil {
			break
		}
		if asks > channel.MaxAsks {
			// Past the bound the host is breaking its contract: one line
			// says so, and it is stopped, rather than refusals filling the
			// audit log over what it did (#36 review).
			h.event("refused", fmt.Sprintf("action %s: more than %d actions while answering one message: the host is stopped", shown(r.Ask.Do), channel.MaxAsks))
			return channel.Reply{}, fmt.Errorf("the host asked for more than %d actions while answering one message", channel.MaxAsks)
		}
		a := h.act(*r.Ask, asks, deadline)
		if err := enc.Encode(channel.Message{Op: channel.OpAnswer, Answer: &a}); err != nil {
			return channel.Reply{}, fmt.Errorf("the host does not take messages: %w", err)
		}
	}
	if !r.Ready {
		return r, errors.New(r.Error)
	}
	return r, nil
}

// askTime is the most one action may take; the message's own time bounds it
// too.
const askTime = 5 * time.Second

// askMargin is left of a message's time to send an action's answer.
const askMargin = 250 * time.Millisecond

// act does one action the host asked for, as the Asker the daemon gave it:
// checked at each request (F1), a parser's refused (F7), each one audited
// (F9). Nothing the host sends here stops it: what is wrong is refused.
func (h *Host) act(a channel.Ask, n int, deadline time.Time) channel.Answer {
	out := channel.Answer{ID: a.ID}
	name := shown(a.Do)
	refuse := func(err error) channel.Answer {
		h.event("refused", "action "+name+": "+err.Error())
		out.Error = err.Error()
		return out
	}
	req := action.Request{Do: a.Do}
	if len(a.Args) > 0 && string(a.Args) != "null" {
		if err := json.Unmarshal(a.Args, &req.Args); err != nil {
			return refuse(errors.New("its arguments are not a table of named values"))
		}
	}
	c, err := action.Check(req, h.asker)
	if err != nil {
		return refuse(err)
	}
	// Done a little before the message's end, so that the answer still
	// reaches a host that waited for it.
	ctx, cancel := context.WithDeadline(context.Background(), deadline.Add(-askMargin))
	defer cancel()
	ctx, cancelAsk := context.WithTimeout(ctx, askTime)
	defer cancelAsk()
	result, err := do(ctx, req, h.asker) // checked again, as it is done
	if err != nil {
		h.event("failed", "action "+name+details(c))
		out.Error = err.Error()
		return out
	}
	h.event("action", "action "+name+details(c))
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil || len(b) > channel.MaxMessage-1<<20 {
			out.Error = c.Spec.Do + ": its result cannot be passed on"
			return out
		}
		out.Result = b
	}
	return out
}

// do is action.Do, where an action that panics fails its request rather than
// taking the daemon with it.
func do(ctx context.Context, req action.Request, from action.Asker) (result any, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("action %s: %v\n%s", req.Do, p, debug.Stack())
			result, err = nil, fmt.Errorf("%s: failed", req.Do)
		}
	}()
	return action.Do(ctx, req, from)
}

func (h *Host) event(kind, what string) {
	if h.audit != nil {
		h.audit(channel.Event{Kind: kind, What: what})
	}
}

// shown is an action's name as the host sent it, short enough for a log.
func shown(do string) string {
	if len(do) > 64 {
		do = do[:64] + "..."
	}
	return do
}

// details are what of a checked action the audit log may hold: its target,
// and numbers, switches and choices. Never text, nor another name: a
// notification's words, a window's title are the user's (F9).
func details(c action.Checked) string {
	var b strings.Builder
	for _, p := range c.Spec.Params {
		v, ok := c.Values[p.Name]
		if !ok {
			continue
		}
		switch {
		case p.Name == c.Spec.Target, p.Type == action.Int, p.Type == action.Number, p.Type == action.Bool, p.Type == action.Choice:
			fmt.Fprintf(&b, " %s=%v", p.Name, v)
		}
	}
	return b.String()
}

// Ping reports whether the host answers in time.
func (h *Host) Ping(wait time.Duration) error {
	_, err := h.exchange(channel.Message{Op: channel.OpPing}, wait)
	return err
}

// ModError is a fault of the mod, or input it refused: the host is fine and
// stays. Broken says the mod broke its contract.
type ModError struct {
	Message string
	Broken  bool
}

func (e *ModError) Error() string { return e.Message }

// grace is what a host gets beyond the time allowed inside Lua before it is
// killed: a slow string pattern cannot be interrupted any other way.
const grace = 2 * time.Second

// Parse runs one parser call in the host, allowing it limit. The result is the
// parser's records as a JSON array. An error that is not a ModError means the
// host is gone: it did not answer, ran out of memory or talked nonsense.
func (h *Host) Parse(p channel.Parse, limit time.Duration) (json.RawMessage, []string, error) {
	p.Millis = int(limit / time.Millisecond)
	r, err := h.exchange(channel.Message{Op: channel.OpParse, Parse: &p}, limit+grace)
	if err != nil {
		h.Stop()
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return nil, nil, fmt.Errorf("parser %s: took too long, its host was killed", p.Name)
		}
		return nil, nil, fmt.Errorf("parser %s: its host died (out of memory?): %w", p.Name, err)
	}
	if r.Error != "" {
		return nil, r.Log, &ModError{r.Error, r.Broken}
	}
	return r.Result, r.Log, nil
}

// functionTime is how long one function of a mod may take.
const functionTime = 5 * time.Second

// ask sends a message to the mod in the host. An error that is not a ModError
// means the host is gone.
func (h *Host) ask(m channel.Message, limit time.Duration) (channel.Reply, error) {
	r, err := h.exchange(m, limit+grace)
	if err != nil {
		h.Stop()
		return r, fmt.Errorf("its host is gone (stuck, or out of memory?): %w", err)
	}
	if r.Error != "" {
		return r, &ModError{r.Error, r.Broken}
	}
	return r, nil
}

// Load gives the host its provider. A host holds one, once.
func (h *Host) Load(l channel.Load) (channel.Reply, error) {
	return h.ask(channel.Message{Op: channel.OpLoad, Load: &l}, functionTime)
}

// Get is a value of the provider.
func (h *Host) Get(name string) (channel.Reply, error) {
	return h.ask(channel.Message{Op: channel.OpGet, Name: name}, functionTime)
}

// Call runs a request of the provider.
func (h *Host) Call(name string, args []string) (channel.Reply, error) {
	return h.ask(channel.Message{Op: channel.OpCall, Name: name, Args: args}, functionTime)
}

// Tick runs the provider's timers that are due.
func (h *Host) Tick() (channel.Reply, error) {
	return h.ask(channel.Message{Op: channel.OpTick}, functionTime)
}

// HostPath is the host binary beside spot's own, never one found in PATH (S17).
func HostPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	path, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(exe), "spot-mod-host"))
	if err != nil {
		return "", fmt.Errorf("spot-mod-host is not beside spot: %w", err)
	}
	return path, nil
}

// PID is the host's process.
func (h *Host) PID() int {
	if h.Limited {
		return h.cmd.Process.Pid
	}
	// Without a scope what was started is the supervisor; the host is its first
	// child. What it adopts later comes after.
	dir := "/proc/" + strconv.Itoa(h.cmd.Process.Pid) + "/task/"
	tasks, _ := os.ReadDir(dir)
	for _, t := range tasks {
		b, err := os.ReadFile(dir + t.Name() + "/children")
		if f := strings.Fields(string(b)); err == nil && len(f) > 0 {
			if pid, err := strconv.Atoi(f[0]); err == nil {
				return pid
			}
		}
	}
	return h.cmd.Process.Pid
}

// Cgroup is the folder of the host's scope, "" when not Limited.
func (h *Host) Cgroup() string { return h.cgroup }

// cgroupOf is the folder of pid's scope, which must be the one we made: it is
// later written to in order to kill everything in it.
func cgroupOf(pid int, unit string) (string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return "", err
	}
	path, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "0::")
	if !ok || filepath.Base(path) != unit {
		return "", fmt.Errorf("the host is not in its scope %s but in %q", unit, path)
	}
	return filepath.Join("/sys/fs/cgroup", path), nil
}

// Stop kills the host and everything in its scope. It is safe to call twice,
// and while a call is waiting.
func (h *Host) Stop() {
	h.stopping.Lock()
	defer h.stopping.Unlock()
	if h.abandoned {
		return
	}
	if h.cgroup != "" {
		// The scope is gone already when its last process left.
		_ = os.WriteFile(filepath.Join(h.cgroup, "cgroup.kill"), []byte("1"), 0)
		h.cgroup = ""
	}
	h.conn.Close()
	if h.cmd.ProcessState != nil {
		return
	}
	// A moment to kill the programs it is waiting for, which without a scope
	// nothing else would; then it is killed itself.
	done := make(chan struct{})
	go func() {
		_ = h.cmd.Wait()
		close(done)
	}()
	grace := 300 * time.Millisecond
	if !h.Limited {
		// The supervisor kills what is left once the host has gone. Ask it, and
		// give it time, before taking it down too.
		grace = 3 * time.Second
		select {
		case <-done:
			return
		case <-time.After(300 * time.Millisecond):
			_ = h.cmd.Process.Signal(syscall.SIGTERM)
		}
	}
	select {
	case <-done:
	case <-time.After(grace):
		_ = h.cmd.Process.Kill()
		<-done
	}
}

// Abandon drops the channel and from then on stops nothing: what a host is
// left with when its daemon dies. For tests.
func (h *Host) Abandon() {
	h.abandoned = true
	h.conn.Close()
}
