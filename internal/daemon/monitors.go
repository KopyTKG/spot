package daemon

import (
	"log"
	"os/exec"
	"syscall"
	"time"
)

const (
	// A widget's process for a monitor that ends is started again, a moment
	// later, but not for ever: one that cannot stay up is given up on.
	restartAfter   = time.Second
	restartsMost   = 3
	restartsWithin = time.Minute
)

// monitorWidgets are the processes of a monitor = "all" widget for the monitors
// its first process is not on. Everything in it happens on the main loop.
type monitorWidgets struct {
	start func(monitor string) (*exec.Cmd, error)
	// later runs f on the main loop after a while.
	later    func(time.Duration, func())
	monitors func() []string
	own      string // the first process's monitor

	running map[string]*monitorWidget
	ended   map[string][]time.Time
	closed  bool
}

type monitorWidget struct {
	cmd  *exec.Cmd
	done chan struct{} // closed once it ended and was waited for
}

// update starts a process for each monitor that has none.
func (m *monitorWidgets) update() {
	if m.closed {
		return
	}
	for _, name := range m.monitors() {
		if name == "" || name == m.own || m.running[name] != nil || m.givenUp(name) {
			continue
		}
		c, err := m.start(name)
		if err != nil {
			log.Printf("widget on %s: %v", name, err)
			continue
		}
		w := &monitorWidget{cmd: c, done: make(chan struct{})}
		if m.running == nil {
			m.running = map[string]*monitorWidget{}
		}
		m.running[name] = w
		go func() {
			err := c.Wait()
			close(w.done)
			m.later(0, func() { m.over(name, w, err) })
		}()
	}
}

// over is told that the process of a monitor ended.
func (m *monitorWidgets) over(name string, w *monitorWidget, err error) {
	if m.closed || m.running[name] != w {
		return
	}
	delete(m.running, name)
	if m.ended == nil {
		m.ended = map[string][]time.Time{}
	}
	m.ended[name] = append(m.ended[name], time.Now())
	if m.givenUp(name) {
		log.Printf("widget on %s: ended again (%v): not started for a while", name, err)
		return
	}
	log.Printf("widget on %s: ended (%v): starting it again", name, err)
	m.later(restartAfter, m.update)
}

// givenUp reports whether the process of a monitor ended too often lately.
func (m *monitorWidgets) givenUp(name string) bool {
	var recent []time.Time
	for _, t := range m.ended[name] {
		if time.Since(t) < restartsWithin {
			recent = append(recent, t)
		}
	}
	if m.ended != nil {
		m.ended[name] = recent
	}
	return len(recent) > restartsMost
}

// close ends every process and waits for it.
func (m *monitorWidgets) close() {
	m.closed = true
	for _, w := range m.running {
		w.cmd.Process.Signal(syscall.SIGTERM)
		<-w.done
	}
}
