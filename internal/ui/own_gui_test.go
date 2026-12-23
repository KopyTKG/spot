//go:build gui

package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// ownRun is a real shell and scheduler showing main.toml from a folder of
// configs, with the start of a process of its own faked: what would have been
// started is in started, its environment in envs.
type ownRun struct {
	sh      *Shell
	j       *scheduler.Job
	started []string
	envs    [][]string
}

const (
	// ownBackend has to have a process of its own.
	ownBackend = "[backend]\nname='b'\nrun='cat'\n[[items]]\ntype='info'\nid='i'\nlabel='x'\nvalue='y'\n"
	ownMenu    = "[[page.main.entry]]\nlabel='Go'\npage='sub'\n[page.sub]\ntitle='Sub'\n[[page.sub.entry]]\nlabel='Phone'\ndialog='c.toml'\n"
	ownTiles   = "[[items]]\ntype='tiles'\nid='t'\ntiles=[{label='go',value='g',dialog='c.toml'}]\n"
)

func startOwn(t *testing.T, main, child string, window bool) *ownRun {
	t.Helper()
	gtk.Init()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := t.TempDir()
	for name, s := range map[string]string{"main.toml": main, "c.toml": child} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := &ownRun{}
	old := detached
	detached = func(_ shell.Check, cmd string, env []string, _ string, _ ...string) (func(), error) {
		r.started, r.envs = append(r.started, cmd), append(r.envs, env)
		return func() {}, nil
	}
	t.Cleanup(func() { detached = old })
	j, err := scheduler.BuildJob(protocol.Request{Op: protocol.OpShow, Config: filepath.Join(dir, "main.toml"), Env: os.Environ(), Dir: dir, Window: window}, nil)
	if err != nil {
		t.Fatal(err)
	}
	app := gtk.NewApplication("dev.kopy.spot.test.own", gio.ApplicationNonUnique)
	if err := app.Register(context.Background()); err != nil {
		t.Skip(err)
	}
	r.sh, r.j = NewShell(app, false, &config.DaemonConfig{}), j
	if window {
		r.sh.AsWindow()
	}
	r.sh.Init()
	t.Cleanup(func() { r.sh.Sched.DismissAll(); r.sh.Unmap(); r.sh.win.Destroy() })
	r.sh.Sched.Enqueue(j)
	waitFor(t, "the window", func() bool { return r.sh.shown != nil && r.sh.win.IsVisible() })
	return r
}

// pick picks Phone in the menu, going to its page first, or the tile.
func (r *ownRun) pick() {
	if widgetByClass(r.sh.shown.root, "spot-tile") != nil {
		r.again()
		return
	}
	r.sh.shown.onKey(gdk.KEY_Return, 0, nil) // to page sub
	settleLoop()
	r.again()
}

// again picks Phone, or the tile, once more where it is.
func (r *ownRun) again() {
	if widgetByClass(r.sh.shown.root, "spot-tile") != nil {
		var kids []*gtk.FlowBoxChild
		find[*gtk.FlowBoxChild](r.sh.shown.root, &kids)
		kids[0].Activate()
		return
	}
	r.sh.shown.onKey(gdk.KEY_Return, 0, nil)
}

// gone is how long the window took to go, or -1 when it was still there after limit.
func (r *ownRun) gone(limit time.Duration) time.Duration {
	start, ctx := time.Now(), glib.MainContextDefault()
	for time.Since(start) < limit {
		for ctx.Iteration(false) {
		}
		if !r.sh.mapped && !r.sh.win.IsVisible() {
			return time.Since(start)
		}
		time.Sleep(2 * time.Millisecond)
	}
	return -1
}

func (r *ownRun) back() (string, bool) {
	for _, kv := range r.envs[0] {
		if v, ok := strings.CutPrefix(kv, "SPOT_BACK="); ok {
			return v, true
		}
	}
	return "", false
}

// An overlay lets go of the screen at once when what a menu entry or a tile
// opens goes to a process of its own, not after the chain's 1.5 s (#87); the
// entry's dialog gets a Back to the page it was on.
func TestAnOverlayLetsGoForAProcessOfItsOwn(t *testing.T) {
	for _, c := range []struct{ name, main, child string }{
		{"entry, backend", ownMenu, ownBackend},
		{"entry, password", ownMenu, "[[items]]\ntype='password'\nid='p'\n"},
		{"entry, window", ownMenu, "window=true\n[[items]]\ntype='field'\nid='f'\n"},
		{"tile, backend", ownTiles, ownBackend},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := startOwn(t, c.main, c.child, false)
			r.pick()
			if took := r.gone(1200 * time.Millisecond); took < 0 {
				t.Error("the window was still there after 1.2 s")
			} else if took > 400*time.Millisecond {
				t.Errorf("the window went after %v", took)
			}
			if res, ok := answered(r.j); !ok || res.Code != protocol.ExitSubmitted {
				t.Errorf("answered %v %+v", ok, res)
			}
			if len(r.started) != 1 || !strings.HasSuffix(r.started[0], "c.toml'") {
				t.Fatalf("started %q", r.started)
			}
			back, ok := r.back()
			if c.main == ownMenu && (!strings.Contains(back, "--page 'sub' ") || !strings.HasSuffix(back, "main.toml'")) {
				t.Errorf("its Back is %q", back)
			}
			if c.main == ownTiles && ok {
				t.Errorf("a tile's has a Back: %q", back)
			}
		})
	}
}

// A normal window stays open when what it opens goes to a process of its own:
// it closes only when its user closes or submits it. The other has no Back, as
// the window is still there.
func TestAWindowStaysForAProcessOfItsOwn(t *testing.T) {
	for _, c := range []struct{ name, main, child string }{
		{"entry, backend", ownMenu, ownBackend},
		{"entry, password", ownMenu, "[[items]]\ntype='password'\nid='p'\n"},
		{"tile, backend", ownTiles, ownBackend},
		{"tile, password", ownTiles, "[[items]]\ntype='password'\nid='p'\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := startOwn(t, c.main, c.child, true)
			shown := r.sh.shown
			r.pick()
			if took := r.gone(300 * time.Millisecond); took >= 0 {
				t.Errorf("the window went after %v", took)
			}
			if res, ok := answered(r.j); ok {
				t.Errorf("it ended: %+v", res)
			}
			if r.sh.shown != shown || shown.done {
				t.Fatal("the dialog is not the one it was")
			}
			if len(r.started) != 1 {
				t.Fatalf("started %q", r.started)
			}
			if back, ok := r.back(); ok {
				t.Errorf("it has a Back: %q", back)
			}
			r.again()
			if len(r.started) != 2 {
				t.Errorf("started %q", r.started)
			}
		})
	}
}
