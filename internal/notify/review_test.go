package notify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What waits for review offers the manager, and opens it only when that is
// chosen; it never asks for anything else (#61).
func TestAReviewOffersTheManager(t *testing.T) {
	// notify-send prints the action chosen, as libnotify's does.
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do echo \"$a\"; done > " + args + "\necho manage\n"
	if err := os.WriteFile(filepath.Join(dir, "notify-send"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	opened := 0
	was := openManager
	openManager = func() { opened++ }
	t.Cleanup(func() { openManager = was })

	Review(Command{}, "spot: mod x changed", "<read it>")
	if opened != 1 {
		t.Errorf("opened %d times", opened)
	}
	if got := read(args); !strings.Contains(got, "--action=manage=Open spot manage\n--\nspot: mod x changed\n&lt;read it&gt;\n") {
		t.Errorf("notify-send got %q", got)
	}

	// Dismissed: nothing opens.
	os.WriteFile(filepath.Join(dir, "notify-send"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	Review(Command{}, "t", "b")
	if opened != 1 {
		t.Error("opened without being asked")
	}

	// A command of daemon.toml's gets the hint in its text instead.
	out := filepath.Join(t.TempDir(), "out")
	cmd := `printf '%s' "$SPOT_NOTIFY_BODY" > ` + out
	Review(Command{Line: &cmd}, "t", "b")
	if got := read(out); got != "b\n\nspot manage shows what changed." || opened != 1 {
		t.Errorf("own command got %q", got)
	}

	// Off is off.
	t.Setenv(EnvOff, "1")
	os.WriteFile(filepath.Join(dir, "notify-send"), []byte(script), 0o755)
	Review(Command{}, "t", "b")
	if opened != 1 {
		t.Error("opened with notifications off")
	}
}

// A notify-send without --action still shows the notification, plainly.
func TestAReviewWithoutActionsIsStillShown(t *testing.T) {
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	script := "#!/bin/sh\ncase \"$*\" in *--action*) echo 'unknown option --action' >&2; exit 1;; esac\nfor a in \"$@\"; do echo \"$a\"; done > " + args + "\n"
	os.WriteFile(filepath.Join(dir, "notify-send"), []byte(script), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	Review(Command{}, "spot: a command was not run", "why")
	if got := read(args); !strings.Contains(got, "spot: a command was not run\nwhy\n\nspot manage shows what changed.\n") {
		t.Errorf("notify-send got %q", got)
	}
}

// One offer of the manager is shown at a time; the others are said plainly.
func TestOneOfferAtATime(t *testing.T) {
	plain := fake(t)
	was := offer
	t.Cleanup(func() { offer = was })
	release, started := make(chan struct{}), make(chan struct{})
	offers := 0
	offer = func(title, body string) (bool, error) {
		offers++
		close(started)
		<-release
		return false, nil
	}
	go Review(Command{}, "first", "a")
	<-started
	Review(Command{}, "second", "b")
	close(release)
	if offers != 1 || !strings.Contains(read(plain), "second\nb\n\nspot manage shows what changed.") {
		t.Errorf("offers %d, plain %q", offers, read(plain))
	}
}
