package daemon

import (
	"os/exec"
	"testing"
	"time"
)

func TestMonitorWidgetsStartAgain(t *testing.T) {
	posted := make(chan func(), 16)
	started := map[string]int{}
	m := &monitorWidgets{
		own: "A",
		start: func(name string) (*exec.Cmd, error) {
			started[name]++
			c := exec.Command("true") // ends at once
			return c, c.Start()
		},
		later:    func(_ time.Duration, f func()) { posted <- f },
		monitors: func() []string { return []string{"A", "B", ""} },
	}
	run := func() { // the main loop, until nothing more is posted
		for {
			select {
			case f := <-posted:
				f()
			case <-time.After(500 * time.Millisecond):
				return
			}
		}
	}
	m.update()
	run()
	if started["B"] != 1+restartsMost || len(started) != 1 {
		t.Errorf("started %v, want B %d times", started, 1+restartsMost)
	}
	m.update() // a replug does not start one that was given up on at once
	if started["B"] != 1+restartsMost {
		t.Errorf("started again: %v", started)
	}
}

func TestMonitorWidgetsClose(t *testing.T) {
	m := &monitorWidgets{
		start: func(string) (*exec.Cmd, error) {
			c := exec.Command("sleep", "30")
			return c, c.Start()
		},
		later:    func(time.Duration, func()) {},
		monitors: func() []string { return []string{"B"} },
	}
	m.update()
	w := m.running["B"]
	m.close()
	if w.cmd.ProcessState == nil {
		t.Error("not waited for")
	}
}
