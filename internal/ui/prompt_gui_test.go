//go:build gui

package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
)

// A dialog asked for while a password prompt is up waits for it, off the
// screen and away from the keyboard: typed there, the password would go to it.
// It comes back, with the keyboard, when the prompt is gone.
func TestADialogWaitsForAPasswordPrompt(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "a.toml")
	if err := os.WriteFile(path, []byte("[[items]]\ntype='field'\nid='a'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	j, err := scheduler.BuildJob(protocol.Request{Op: protocol.OpShow, Config: path, Env: os.Environ(), Dir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	app := gtk.NewApplication("dev.kopy.spot.test.prompt", gio.ApplicationNonUnique)
	if err := app.Register(context.Background()); err != nil {
		t.Skip(err)
	}
	sh := NewShell(app, false, &config.DaemonConfig{})
	sh.Init()

	// Without layer shell (broadway) there is no keyboard mode to see.
	keyboard := func(want gtk4layershell.KeyboardMode) bool {
		return !gtk4layershell.IsLayerWindow(&sh.win.Window) || gtk4layershell.GetKeyboardMode(&sh.win.Window) == want
	}
	release := HoldPrompt()
	sh.Sched.Enqueue(j)
	waitFor(t, "the dialog to be built", func() bool { return sh.shown != nil })
	if !sh.held || sh.win.IsVisible() || !keyboard(gtk4layershell.LayerShellKeyboardModeNone) {
		t.Fatalf("shown while the prompt is up: held %v visible %v", sh.held, sh.win.IsVisible())
	}
	release()
	waitFor(t, "the dialog back", func() bool {
		return !sh.held && sh.win.IsVisible() && keyboard(gtk4layershell.LayerShellKeyboardModeExclusive)
	})
	sh.Sched.DismissAll()
}

// Two password prompts take turns: the second shows once the first is gone,
// so what is typed is never split between them.
func TestPasswordPromptsTakeTurns(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	first := HoldPrompt()
	got := make(chan func())
	go func() { got <- HoldPrompt() }()
	select {
	case <-got:
		t.Fatal("a second prompt while the first is up")
	case <-time.After(200 * time.Millisecond):
	}
	if !promptUp() {
		t.Error("the prompt is not seen")
	}
	first()
	select {
	case second := <-got:
		second()
	case <-time.After(3 * time.Second):
		t.Fatal("the second prompt never came")
	}
	if promptUp() {
		t.Error("a prompt is seen after both are gone")
	}
}
