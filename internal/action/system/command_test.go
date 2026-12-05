package system

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A program that outlives its action's time, and one that leaves a child
// holding its output, do not stretch the action: at its end the whole group
// is killed, and the output is not waited on for long (#36).
func TestACommandEndsWithItsTime(t *testing.T) {
	dir := t.TempDir()
	old := binDir
	binDir = dir
	t.Cleanup(func() { binDir = old })
	pidFile := filepath.Join(dir, "child")
	// The child keeps stdout; the program waits too.
	script := "#!/bin/sh\nsleep 30 &\necho $! > " + pidFile + "\nsleep 30\n"
	if err := os.WriteFile(filepath.Join(dir, systemctl), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var out bounded
	out.max = 1 << 10
	c := command(ctx, systemctl)
	c.Stdout = &out
	start := time.Now()
	if err := c.Run(); err == nil {
		t.Error("no error")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	gone := false
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		// Killed, it is a zombie of init's at most, or gone.
		st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil || strings.Contains(string(st), ") Z ") {
			gone = true
			break
		}
	}
	if !gone {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Error("the child it started still runs")
	}

	// A program that exits but leaves a child holding its output is not
	// waited on past waitDelay.
	script = "#!/bin/sh\nsleep 30 &\necho $! > " + pidFile + "\nexit 0\n"
	os.WriteFile(filepath.Join(dir, systemctl), []byte(script), 0o755)
	c = command(context.Background(), systemctl)
	c.Stdout = &out
	start = time.Now()
	c.Run()
	if took := time.Since(start); took > waitDelay+time.Second {
		t.Errorf("waited %v on what the program left", took)
	}
	if b, err := os.ReadFile(pidFile); err == nil {
		pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		syscall.Kill(pid, syscall.SIGKILL)
	}
}
