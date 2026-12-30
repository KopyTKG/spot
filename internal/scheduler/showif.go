package scheduler

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// showIfLimit is how long the dialog waits for its show_if commands, all of them.
const showIfLimit = 2 * time.Second

// showIf asks every show_if command of cfg, all at once, and leaves out what
// they say no to.
func showIf(cfg *config.Config, env []string, dir string) {
	cmds := cfg.ShowIfs()
	if len(cmds) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), showIfLimit)
	defer cancel()
	// Told to end meanwhile, spot stops what it asked first: each command has a
	// process group of its own, which the signal does not reach.
	sig := make(chan os.Signal, 1)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) {
			signal.Notify(sig, s)
		}
	}
	done := make(chan struct{})
	var got os.Signal
	go func() {
		defer close(done)
		if s, ok := <-sig; ok {
			got = s
			cancel()
		}
	}()

	no := make([]bool, len(cmds))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 32)
	for i, cmd := range cmds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				no[i] = saysNo(ctx, cfg.Check, cmd, env, dir)
			case <-ctx.Done():
				log.Printf("show_if: %s: no time left to ask (shown)", cmd)
			}
		}()
	}
	wg.Wait()
	signal.Stop(sig)
	close(sig)
	<-done
	if s, ok := got.(syscall.Signal); ok { // end as it was told to
		syscall.Kill(os.Getpid(), s)
		time.Sleep(time.Second)
	}
	hidden := map[string]bool{}
	for i, cmd := range cmds {
		hidden[cmd] = no[i]
	}
	cfg.Hide(func(cmd string) bool { return hidden[cmd] })
}

// saysNo reports whether cmd ran and said no. A command that could not be run
// or took too long has said nothing: what it is on is shown, so that a mistake
// never hides something silently, and the log says why.
func saysNo(ctx context.Context, check shell.Check, cmd string, env []string, dir string) bool {
	c, err := shell.Command(ctx, check, cmd, env, dir)
	if err == nil {
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
		c.WaitDelay = 300 * time.Millisecond
		err = c.Run()
	}
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		err = errors.New("took too long")
	case err == nil || errors.Is(err, exec.ErrWaitDelay):
		return false
	case errors.As(err, &exit):
		// 126 and 127 are the shell's: not executable, not found.
		if code := exit.ExitCode(); code > 0 && code != 126 && code != 127 {
			return true
		}
	}
	log.Printf("show_if: %s: %v (shown)", cmd, err)
	return false
}
