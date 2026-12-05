//go:build gui

package ui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// slowGivenUp counts the slow actions that were given up.
var slowStarted, slowGivenUp atomic.Int32

func init() {
	action.Register(action.Spec{Do: "fakeui.slow.wait", Kind: "fakeui", Grant: "slow"},
		func(ctx context.Context, _ action.Checked) (any, error) {
			slowStarted.Add(1)
			select {
			case <-ctx.Done():
				slowGivenUp.Add(1)
				return nil, ctx.Err()
			case <-time.After(20 * time.Second):
				return nil, nil
			}
		})
}

// Esc while a menu entry's action runs gives the action up and closes the
// menu as Esc does: cancelled (#36).
func TestEscWhileAMenuActionRunsGivesItUp(t *testing.T) {
	slowStarted.Store(0)
	slowGivenUp.Store(0)
	m := newOpenMenu(t, "[[page.main.entry]]\nlabel = \"Slow\"\naction = { do = \"fakeui.slow.wait\" }\n", "", nil)
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return slowStarted.Load() == 1 }) {
		t.Fatal("the action did not start")
	}
	start := time.Now()
	m.press(gdk.KEY_Escape)
	if len(m.ended) != 1 || m.ended[0].submitted || m.ended[0].code != 0 {
		t.Fatalf("ended %+v", m.ended)
	}
	if !pump(func() bool { return slowGivenUp.Load() == 1 }) || time.Since(start) > 2*time.Second {
		t.Errorf("the action was not given up: %d, %v", slowGivenUp.Load(), time.Since(start))
	}
	// What it answers after is not said: the menu is gone.
	pump(func() bool { return false })
	if len(m.ended) != 1 {
		t.Errorf("ended %+v", m.ended)
	}
}

// A dialog that ends gives up what its buttons' actions still do.
func TestADialogThatEndsGivesUpItsActions(t *testing.T) {
	slowStarted.Store(0)
	slowGivenUp.Store(0)
	d, ended := modDialog(t, "[[items]]\ntype='button'\nlabel='Slow'\naction={ do='fakeui.slow.wait' }\n", &fakeMods{})
	realize(t, d)
	widgetByClass(d.root, "spot-button").(*gtk.Button).Activate()
	waitFor(t, "the action to start", func() bool { return slowStarted.Load() == 1 })
	d.onKey(gdk.KEY_Escape, 0, nil)
	waitFor(t, "the action given up", func() bool { return slowGivenUp.Load() == 1 && len(*ended) == 1 })
}

// A mod's call cannot be given up: Esc while it runs is ignored, as before,
// and the menu ends as the call answers (#36 review).
func TestEscWhileAModCallRunsWaits(t *testing.T) {
	mods := hostile()
	mods.held = make(chan struct{})
	m := openDyn(t, mods, "do")
	m.waitRows("nas | evil | opt")
	m.press(gdk.KEY_Return)
	pump(func() bool { return false }) // the call is under way
	m.press(gdk.KEY_Escape)
	if len(m.ended) != 0 {
		t.Fatalf("Esc ended the menu while the call ran: %+v", m.ended)
	}
	close(mods.held)
	if !pump(func() bool { return len(m.ended) == 1 }) || !m.ended[0].submitted {
		t.Errorf("ended %+v", m.ended)
	}
}
