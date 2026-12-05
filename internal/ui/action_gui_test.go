//go:build gui

package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/config"
)

// A fake kind: the real ones register from packages of their own.
var fakeDone struct {
	sync.Mutex
	log  []string
	fail bool
}

func init() {
	action.Register(action.Spec{Do: "fakeui.look.gaps", Kind: "fakeui", Grant: "look", Params: []action.Param{
		{Name: "toggle", Type: action.Int, Min: 0, Max: 50, Len: 2, Toggle: true},
	}}, func(_ context.Context, c action.Checked) (any, error) {
		fakeDone.Lock()
		defer fakeDone.Unlock()
		if fakeDone.fail {
			return nil, errors.New("hyprland is not running")
		}
		fakeDone.log = append(fakeDone.log, fmt.Sprint(c.Values["toggle"], c.Asker.Config))
		return nil, nil
	})
}

func fakeLog(fail bool) func() string {
	fakeDone.Lock()
	fakeDone.log, fakeDone.fail = nil, fail
	fakeDone.Unlock()
	return func() string {
		fakeDone.Lock()
		defer fakeDone.Unlock()
		return strings.Join(fakeDone.log, " ")
	}
}

const gapsMenu = `
[[page.main.entry]]
label = "Gaps"
action = { do = "fakeui.look.gaps", toggle = [[5, 10], [0, 0]] }
`

// Enter on an entry with an action does it, as a config, and the menu closes.
func TestAMenuEntryDoesItsAction(t *testing.T) {
	done := fakeLog(false)
	m := newOpenMenu(t, gapsMenu, "", nil)
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return len(m.ended) == 1 }) || done() != "[[5 10] [0 0]] true" {
		t.Errorf("ended %v, done %q", m.ended, done())
	}
}

// What fails is said in the menu, which stays; what no longer passes the
// check when it is done is not done (Do checks again).
func TestAMenuEntryWhoseActionFailsSaysSo(t *testing.T) {
	done := fakeLog(true)
	m := newOpenMenu(t, gapsMenu, "", nil)
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return strings.Contains(m.problem(), "hyprland is not running") }) || len(m.ended) != 0 {
		t.Errorf("ended %v, said %q", m.ended, m.problem())
	}

	done = fakeLog(false)
	cfg, err := config.ParseConfig([]byte(gapsMenu), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Pages["main"].Entry[0].Action["toggle"] = []any{[]any{int64(5), int64(99)}, []any{int64(0), int64(0)}}
	m = &openMenu{t: t}
	m.d = newMenu(cfg, "/tmp/menu.toml", "", os.Environ(), t.TempDir(), nil, nil)
	m.d.finish = func(r result) { m.ended = append(m.ended, r) }
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return strings.Contains(m.problem(), "must be from 0 to 50") }) || len(m.ended) != 0 || done() != "" {
		t.Errorf("ended %v, said %q, done %q", m.ended, m.problem(), done())
	}
}

// A button does its action as a command is run: what fails is reported, and
// with close the dialog ends when it is done.
func TestAButtonDoesItsAction(t *testing.T) {
	done := fakeLog(false)
	d, ended := modDialog(t, "[[items]]\ntype='button'\nlabel='Gaps'\nclose=true\naction={ do='fakeui.look.gaps', toggle=[[1, 1], [2, 2]] }\n", &fakeMods{})
	b := widgetByClass(d.root, "spot-button")
	realize(t, d)
	b.(*gtk.Button).Activate()
	waitFor(t, "the action, then the dialog closing", func() bool { return done() == "[[1 1] [2 2]] true" && len(*ended) == 1 })

	fakeLog(true)
	d, ended = modDialog(t, "[[items]]\ntype='button'\nlabel='Gaps'\nclose=true\naction={ do='fakeui.look.gaps', toggle=[[1, 1], [2, 2]] }\n", &fakeMods{})
	b = widgetByClass(d.root, "spot-button")
	realize(t, d)
	b.(*gtk.Button).Activate()
	waitFor(t, "the failure said", func() bool { return strings.Contains(errorShown(d), "hyprland is not running") })
	if len(*ended) != 0 {
		t.Errorf("it closed: %v", *ended)
	}
}
