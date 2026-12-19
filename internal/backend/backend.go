// Package backend runs the program a dialog names in [backend] for as long as
// the dialog is open, and is to the dialog what a mod is: values it publishes
// (from) and requests it answers (call). They talk in JSON, one message a line,
// over the program's stdin and stdout. It touches no GTK.
package backend

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/modhost/channel"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// Protocol is the version of what is said here, which the backend states in its
// first message. It is raised only when what there is changes its meaning: new
// messages and fields are not a reason, as both sides pass over what they do
// not know.
const Protocol = 1

// ProtocolVar tells the backend the newest version this spot speaks.
const ProtocolVar = "SPOT_BACKEND"

const maxValues = 1000

// Variables, so that tests need not wait.
var (
	firstWait  = 5 * time.Second        // for a value to be published, from the start
	replyWait  = 30 * time.Second       // for the answer to a request
	writeWait  = 5 * time.Second        // for the backend to read
	endWait    = 500 * time.Millisecond // between asking it to end, telling it, and making it
	outputWait = 300 * time.Millisecond // for what it said last, once it ended
)

var valueName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// message is a line of the backend. Exactly one of Protocol, Publish and Reply
// says what it is.
type message struct {
	Protocol *int            `json:"protocol"`
	Publish  *string         `json:"publish"` // a value's name
	Reply    *int64          `json:"reply"`   // the request's number
	Data     json.RawMessage `json:"data"`
	Error    string          `json:"error"`
}

// request is a line to the backend.
type request struct {
	Request int64    `json:"request"`
	Name    string   `json:"name"`
	Args    []string `json:"args"`
}

type value struct {
	data json.RawMessage
	err  string // it is not known now; data is then nil
}

type answer struct {
	data json.RawMessage
	err  error
}

// Backend is one backend, running or not.
type Backend struct {
	name, line string
	check      shell.Check
	env        []string
	dir        string

	mu       sync.Mutex
	run      *run   // nil while none runs
	ended    string // why none runs
	closed   bool   // Stop was called
	started  time.Time
	values   map[string]value
	fresh    map[string]bool // published since the last start
	changed  chan struct{}   // closed, and made anew, at each change of the above
	watchers map[*watcher]bool
	requests map[int64]chan answer
	last     int64
}

type watcher struct {
	item string
	out  chan config.ModUpdate
}

// run is one life of the program.
type run struct {
	cmd     *exec.Cmd
	in, out *os.File
	write   sync.Mutex
	hello   bool
	why     string // why spot ended it
	exited  chan struct{}
	done    chan struct{} // and everyone was told
}

// Start runs the backend of a dialog. One that cannot run is a backend that
// ended: the dialog opens, and its items say why.
func Start(conf config.Backend, check shell.Check, env []string, dir string) *Backend {
	b := &Backend{name: conf.Name, line: conf.Run, check: check, dir: dir,
		env:    append(append([]string(nil), env...), fmt.Sprintf("%s=%d", ProtocolVar, Protocol)),
		values: map[string]value{}, changed: make(chan struct{}), watchers: map[*watcher]bool{}, requests: map[int64]chan answer{}}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.start()
	return b
}

// start starts the program. b.mu is held.
func (b *Backend) start() {
	b.started, b.ended, b.fresh = time.Now(), "", map[string]bool{}
	fail := func(err error) { b.ended = fmt.Sprintf("the backend %s did not start: %v", b.name, err) }
	c, err := shell.Command(nil, b.check, b.line, b.env, b.dir)
	if err != nil {
		fail(err)
		return
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		fail(err)
		return
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		fail(err)
		return
	}
	said := &lastLine{}
	c.Stdin, c.Stdout, c.Stderr = inR, outW, said
	// A group of its own: what it starts ends with it.
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.WaitDelay = outputWait
	err = c.Start()
	inR.Close()
	outW.Close()
	if err != nil {
		inW.Close()
		outR.Close()
		fail(err)
		return
	}
	r := &run{cmd: c, in: inW, out: outR, exited: make(chan struct{}), done: make(chan struct{})}
	b.run = r
	read := make(chan struct{})
	go func() {
		defer close(read)
		b.read(r)
	}()
	go func() {
		err := c.Wait()
		close(r.exited)
		select { // what it said last still counts
		case <-read:
		case <-time.After(outputWait):
		}
		outR.Close()
		inW.Close()
		syscall.Kill(-c.Process.Pid, syscall.SIGKILL) // what it left behind
		b.over(r, err, said.text())
	}()
}

// lastLine passes on what the backend says on stderr, and keeps its last line:
// that is most often why it ended.
type lastLine struct {
	mu   sync.Mutex
	line []byte
	part []byte
}

func (l *lastLine) Write(p []byte) (int, error) {
	os.Stderr.Write(p)
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range p {
		if c != '\n' {
			if len(l.part) < 500 {
				l.part = append(l.part, c)
			}
			continue
		}
		if len(bytes.TrimSpace(l.part)) > 0 {
			l.line = append(l.line[:0], l.part...)
		}
		l.part = l.part[:0]
	}
	return len(p), nil
}

func (l *lastLine) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(bytes.TrimSpace(l.part)) > 0 {
		return string(bytes.TrimSpace(l.part))
	}
	return string(bytes.TrimSpace(l.line))
}

// over records that a run ended, and tells everyone who waits for it.
func (b *Backend) over(r *run, err error, said string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer close(r.done)
	why := r.why
	if why == "" {
		why = "ended"
		var st *exec.ExitError
		if errors.As(err, &st) {
			why += " (" + st.Error() + ")"
		}
		if said != "" {
			why += ": " + said
		}
	}
	b.run, b.ended = nil, fmt.Sprintf("the backend %s %s", b.name, why)
	if !b.closed {
		log.Print(b.ended)
	}
	for id, ch := range b.requests {
		ch <- answer{err: errors.New(b.ended)}
		delete(b.requests, id)
	}
	for w := range b.watchers {
		w.offer(b.update(w.item))
	}
	b.signal()
}

// signal wakes who waits for a change. b.mu is held.
func (b *Backend) signal() {
	close(b.changed)
	b.changed = make(chan struct{})
}

// update is what is known of a value. b.mu is held.
func (b *Backend) update(item string) config.ModUpdate {
	v, ok := b.values[item]
	switch {
	case b.ended != "" && ok && v.err == "":
		return config.ModUpdate{Result: v.data, Warning: b.ended}
	case b.ended != "":
		return config.ModUpdate{Err: b.ended}
	case v.err != "":
		return config.ModUpdate{Err: v.err}
	case !ok:
		return config.ModUpdate{Err: fmt.Sprintf("the backend %s has not published %s", b.name, item)}
	}
	return config.ModUpdate{Result: v.data}
}

func (w *watcher) offer(u config.ModUpdate) {
	select { // one not read yet is replaced
	case <-w.out:
	default:
	}
	w.out <- u
}

// give ends a run that cannot be gone on with, and says why.
func (b *Backend) give(r *run, why string) {
	b.mu.Lock()
	if r.why == "" {
		r.why = why
	}
	b.mu.Unlock()
	select {
	case <-r.exited: // its number may be another's by now
	default:
		syscall.Kill(-r.cmd.Process.Pid, syscall.SIGKILL)
	}
}

// read takes in what the backend says until it ends. A line that cannot be read
// ends it: passed over, a half broken backend would look as if it works.
func (b *Backend) read(r *run) {
	in := bufio.NewReader(r.out)
	for {
		line, err := channel.ReadLine(in)
		if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
			select {
			case <-r.exited:
			case <-time.After(2 * outputWait): // it runs on, and nobody hears it
				b.give(r, "closed its output")
			}
			return
		}
		if err != nil {
			b.give(r, "was stopped: "+err.Error())
			return
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			b.give(r, fmt.Sprintf("was stopped: it wrote a line that is not a message: %.80q", bytes.TrimSpace(line)))
			return
		}
		if !r.hello {
			switch {
			case m.Protocol == nil:
				b.give(r, `was stopped: its first line must be {"protocol": 1}`)
				return
			case *m.Protocol != Protocol:
				b.give(r, fmt.Sprintf("speaks protocol %d, and this spot speaks %d", *m.Protocol, Protocol))
				return
			}
			r.hello = true
			continue
		}
		b.take(m)
	}
}

// take does what a message says. One of a kind not known here is passed over.
func (b *Backend) take(m message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case m.Publish != nil:
		name := *m.Publish
		_, known := b.values[name]
		if !valueName.MatchString(name) || !known && len(b.values) >= maxValues {
			log.Printf("backend %s: a value named %.80q is not taken", b.name, name)
			return
		}
		v := value{data: m.Data, err: m.Error}
		if v.err != "" {
			v.data = nil
		} else if v.data == nil {
			v.data = json.RawMessage("null")
		}
		old := b.values[name]
		b.values[name] = v
		if b.fresh[name] && old.err == v.err && bytes.Equal(old.data, v.data) {
			return
		}
		b.fresh[name] = true
		for w := range b.watchers {
			if w.item == name {
				w.offer(b.update(name))
			}
		}
		b.signal()
	case m.Reply != nil:
		ch := b.requests[*m.Reply]
		if ch == nil {
			log.Printf("backend %s: an answer to %d, which nobody waits for", b.name, *m.Reply)
			return
		}
		delete(b.requests, *m.Reply)
		a := answer{data: m.Data}
		if m.Error != "" {
			a.err = errors.New(m.Error)
		}
		ch <- a
	}
}

// Get is the value as it was last published. Soon after the start it waits for
// it: the dialog may ask before the backend could say anything.
func (b *Backend) Get(item string) (json.RawMessage, string, error) {
	b.mu.Lock()
	for b.ended == "" && !b.fresh[item] {
		left := time.Until(b.started.Add(firstWait))
		if left <= 0 {
			break
		}
		changed := b.changed
		b.mu.Unlock()
		select {
		case <-changed:
		case <-time.After(left):
		}
		b.mu.Lock()
	}
	u := b.update(item)
	b.mu.Unlock()
	if u.Err != "" {
		return nil, "", errors.New(u.Err)
	}
	return u.Result, u.Warning, nil
}

// Ask makes a request and waits for its answer. Several may be under way.
func (b *Backend) Ask(name string, args []string) (json.RawMessage, error) {
	b.mu.Lock()
	if b.ended != "" {
		defer b.mu.Unlock()
		return nil, errors.New(b.ended)
	}
	r := b.run
	b.last++
	id, ch := b.last, make(chan answer, 1)
	b.requests[id] = ch
	b.mu.Unlock()

	if args == nil {
		args = []string{}
	}
	line, err := json.Marshal(request{id, name, args})
	if err != nil {
		b.forget(id)
		return nil, err
	}
	r.write.Lock()
	r.in.SetWriteDeadline(time.Now().Add(writeWait))
	_, err = r.in.Write(append(line, '\n'))
	r.write.Unlock()
	if errors.Is(err, os.ErrDeadlineExceeded) { // and what it would read next is half a line
		b.give(r, "was stopped: it does not read what it is asked")
	}
	// Any other error is its end, which is said to all who wait.
	select {
	case a := <-ch:
		return a.data, a.err
	case <-time.After(replyWait):
		b.forget(id)
		return nil, fmt.Errorf("the backend %s did not answer %s in %s", b.name, name, replyWait)
	}
}

func (b *Backend) forget(id int64) {
	b.mu.Lock()
	delete(b.requests, id)
	b.mu.Unlock()
}

// Watch tells of a value now, if it is known, and at each change.
func (b *Backend) Watch(item string) (<-chan config.ModUpdate, func()) {
	w := &watcher{item: item, out: make(chan config.ModUpdate, 1)}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.watchers[w] = true
	if _, ok := b.values[item]; ok || b.ended != "" {
		w.offer(b.update(item))
	}
	return w.out, func() {
		b.mu.Lock()
		delete(b.watchers, w)
		b.mu.Unlock()
	}
}

// Again starts a backend that ended, and reports whether it did. One that runs
// is left alone.
func (b *Backend) Again() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended == "" || b.closed {
		return false
	}
	b.start()
	return true
}

// Stop ends the backend with its dialog: its input ends, which is all a program
// that reads to the end needs; one that does not is told, and then made to.
func (b *Backend) Stop() {
	b.mu.Lock()
	b.closed = true
	r := b.run
	b.mu.Unlock()
	if r == nil {
		return
	}
	r.in.Close() // not waited for: a write under way ends with it
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		select {
		case <-r.done:
			return
		case <-time.After(endWait):
			syscall.Kill(-r.cmd.Process.Pid, sig)
		}
	}
	<-r.done
}
