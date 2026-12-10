package notify

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// useFake makes the notify-send in dir the one run, for the test.
func useFake(t *testing.T, dir string) {
	t.Helper()
	was := notifySend
	notifySend = filepath.Join(dir, "notify-send")
	t.Cleanup(func() { notifySend = was })
}

// Not one found on PATH: what is first there is not what runs.
func TestNotifySendIsNotFoundOnPath(t *testing.T) {
	if notifySend != "/usr/bin/notify-send" {
		t.Errorf("runs %s", notifySend)
	}
}

// fake puts a notify-send that records its arguments where it is run from.
func fake(t *testing.T) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	script := "#!/bin/sh\nfor a in \"$@\"; do echo \"$a\"; done >> " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "notify-send"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	useFake(t, dir)
	return log
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func TestDefaultIsNotifySendWithEscapedBody(t *testing.T) {
	log := fake(t)
	send(Command{}, "spot: x.toml did not open", "-bad <value> & more")
	want := "--app-name=spot\n--urgency=critical\n--\nspot: x.toml did not open\n-bad &lt;value&gt; &amp; more\n"
	if got := read(log); got != want {
		t.Errorf("notify-send got %q, want %q", got, want)
	}
}

func TestOwnCommandGetsTheTextInTheEnvironment(t *testing.T) {
	log := fake(t)
	out := filepath.Join(t.TempDir(), "out")
	cmd := `printf '%s|%s' "$SPOT_NOTIFY_TITLE" "$SPOT_NOTIFY_BODY" > ` + out
	send(Command{Line: &cmd}, "T $(false)", "<b> `x`")
	if got := read(out); got != "T $(false)|<b> `x`" {
		t.Errorf("got %q", got)
	}
	if read(log) != "" {
		t.Error("notify-send ran as well")
	}
}

func TestEmptyCommandAndEnvTurnItOff(t *testing.T) {
	log := fake(t)
	off := " "
	send(Command{Line: &off}, "t", "b")
	t.Setenv(EnvOff, "1")
	Failure(Command{}, "t", "b")
	if read(log) != "" {
		t.Errorf("notified: %q", read(log))
	}
}

// The fake: were the command refused, the real notify-send would show a
// notification on the desktop the tests run on.
func TestAHangingCommandDoesNotHoldSpot(t *testing.T) {
	log := fake(t)
	cmd := "sleep 30"
	start := time.Now()
	send(Command{Line: &cmd}, "t", "b")
	if d := time.Since(start); d > limit+2*time.Second {
		t.Errorf("took %v", d)
	}
	if read(log) != "" {
		t.Errorf("the command was not run; notify-send was: %q", read(log))
	}
}

// A notification asked for as an action goes to notify-send, the body
// escaped, never to daemon.toml's command.
func TestActionIsNotifySend(t *testing.T) {
	log := fake(t)
	if err := Action(context.Background(), "-m: t", "<b>\\n"); err != nil {
		t.Fatal(err)
	}
	if got, want := read(log), "--app-name=spot\n--\n-m: t\n&lt;b&gt;\\\\n\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPlainFileIsNotATerminal(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	null, _ := os.Open(os.DevNull)
	defer null.Close()
	if IsTerminal(f) || IsTerminal(null) {
		t.Error("a file or /dev/null taken for a terminal")
	}
}

// notify-send turns backslash codes in a body into what they name.
func TestBackslashesArriveAsWritten(t *testing.T) {
	if got := escape(`a "x\n b" <i>`); got != `a "x\\n b" &lt;i&gt;` {
		t.Errorf("%s", got)
	}
}
