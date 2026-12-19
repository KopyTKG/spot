//go:build gui

package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
)

// windowShell is a shell that shows the config in a normal window.
func windowShell(t *testing.T, toml string) (*Shell, *scheduler.Job) {
	t.Helper()
	gtk.Init()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "a.toml")
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "child.toml"), []byte("[[items]]\ntype='field'\nid='c'\n[submit]\nstdout='{c}'\n"), 0o600)
	j, err := scheduler.BuildJob(protocol.Request{Op: protocol.OpShow, Config: path, Env: os.Environ(), Dir: dir, Window: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	app := gtk.NewApplication("dev.kopy.spot.test.window", gio.ApplicationNonUnique)
	if err := app.Register(context.Background()); err != nil {
		t.Skip(err)
	}
	sh := NewShell(app, false, &config.DaemonConfig{})
	sh.AsWindow()
	sh.Init()
	t.Cleanup(func() { sh.Sched.DismissAll(); sh.Unmap(); sh.win.Destroy() })
	sh.Sched.Enqueue(j)
	waitFor(t, "the window", func() bool { return sh.shown != nil && sh.win.IsVisible() && sh.win.Width() > 0 })
	return sh, j
}

func answered(j *scheduler.Job) (protocol.Response, bool) {
	select {
	case r := <-j.Reply:
		return r, true
	default:
		return protocol.Response{}, false
	}
}

// A window is no layer surface, has the size the config says to start with, can
// be made smaller than its dialog, and Enter leaves it open when there is
// nothing to submit. Closing it is cancelling.
func TestAWindowStaysOpen(t *testing.T) {
	sh, j := windowShell(t, "width=500\nheight=300\nanchor='top'\nmargin_top=50\n[[items]]\ntype='tiles'\nid='t'\n[[items.tiles]]\nlabel='x'\nvalue='x'\n[[items]]\ntype='list'\nid='l'\noptions=['a']\nheight=600\n")
	if gtk4layershell.IsLayerWindow(&sh.win.Window) {
		t.Error("it is a layer surface")
	}
	if w, h := sh.win.DefaultSize(); w != 500 || h != 300 {
		t.Errorf("it starts as %d by %d", w, h)
	}
	if least, _, _, _ := sh.win.Measure(gtk.OrientationVertical, -1); least > 300 {
		t.Errorf("it cannot be lower than %d", least)
	}
	if sh.shown.root.MarginTop() != 0 {
		t.Error("an overlay's margin")
	}
	sh.shown.onKey(gdk.KEY_Return, 0, nil)
	settleLoop()
	if r, ended := answered(j); ended {
		t.Fatalf("Enter ended it: %+v", r)
	}
	sh.win.Close()
	waitFor(t, "the end", func() bool { r, ended := answered(j); return ended && r.Code == protocol.ExitCancelled })
	if sh.win.IsVisible() {
		t.Error("it is still there")
	}
}

// What it opens shows in the same window; Back returns to it, with its widgets.
func TestAWindowOpensADialogInItself(t *testing.T) {
	sh, j := windowShell(t, "[[items]]\ntype='tiles'\nid='t'\n[[items.tiles]]\nlabel='x'\nvalue='x'\ndialog='child.toml'\n[submit]\nstdout='{t}'\n")
	first := sh.shown
	for range 2 { // and again, once it was back
		first.onKey(gdk.KEY_Return, 0, nil)
		if sh.shown == first {
			first.open("child.toml", func(err error) { t.Error(err) })
		}
		waitFor(t, "the child", func() bool { return sh.shown != first && sh.shown.root.Mapped() })
		sh.shown.onKey(gdk.KEY_Left, gdk.AltMask, nil)
		waitFor(t, "the first again", func() bool { return sh.shown == first && first.root.Mapped() })
	}
	first.cancel()
	waitFor(t, "the end", func() bool { _, ended := answered(j); return ended })
}

// With something to submit, Enter does it and the window closes, as always.
func TestAWindowIsSubmitted(t *testing.T) {
	sh, j := windowShell(t, "[[items]]\ntype='field'\nid='a'\ndefault='yes'\n[submit]\nstdout='{a}'\n")
	sh.shown.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the answer", func() bool { r, ended := answered(j); return ended && r.Code == 0 && r.Stdout == "yes\n" })
}

// What went wrong is said where it shows: under the title, not below the end of
// a window that was as high as its dialog before.
func TestAWindowShowsWhatWentWrong(t *testing.T) {
	for _, toml := range []string{
		"title='T'\n[[items]]\ntype='info'\nid='a'\nlabel='A'\nvalue='x'\n[[items]]\ntype='button'\nid='b'\nlabel='B'\nexec='echo no >&2; exit 1'\n",
		"[[items]]\ntype='button'\nid='b'\nlabel='B'\nexec='echo no >&2; exit 1'\n",
	} {
		sh, _ := windowShell(t, toml)
		widgetByClass(sh.shown.root, "spot-button").(interface{ Activate() bool }).Activate()
		waitFor(t, "the error", func() bool { return errorShown(sh.shown) == "no" })
		line := gtk.BaseWidget(widgetByClass(sh.shown.root, "spot-error"))
		waitFor(t, "its place", func() bool { return line.Height() > 0 })
		if _, y, ok := line.TranslateCoordinates(sh.win, 0, float64(line.Height())); !ok || y > float64(sh.win.Height()) {
			t.Errorf("it ends at %v of %d", y, sh.win.Height())
		}
	}
}
