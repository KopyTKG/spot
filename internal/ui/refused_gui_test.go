//go:build gui

package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// refuseMarked refuses every line that says "marked", as the check of a setup
// refuses one whose script changed.
type refuseMarked struct{}

func (refuseMarked) Command(line string, env []string, dir string) error {
	if strings.Contains(line, "marked") {
		return errors.New("setup /s: bin/marked has changed since it was approved")
	}
	return nil
}

func checkedDialog(t *testing.T, toml string, back *config.BackSpec) (*dialog, *[]result) {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Check = refuseMarked{}
	d := newDialog(cfg, os.Environ(), t.TempDir(), back, nil)
	var ended []result
	d.finish = func(r result) { ended = append(ended, r) }
	return d, &ended
}

// A refused command runs nothing, and the dialog stays open and says why,
// whatever would have closed it.
func TestARefusedCommandLeavesTheDialogOpen(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	for name, toml := range map[string]string{
		"submit exec, on_error exit": "[[items]]\ntype='field'\nid='f'\n[submit]\non_error='exit'\nexec='marked; touch " + ran + "'\n",
		"submit spawn":               "[[items]]\ntype='field'\nid='f'\n[submit]\nspawn=true\nexec='marked; touch " + ran + "'\n",
	} {
		d, ended := checkedDialog(t, toml, nil)
		d.onKey(gdk.KEY_Return, 0, nil)
		waitFor(t, name+": the reason", func() bool { return strings.Contains(errorShown(d), "bin/marked has changed") })
		settleLoop()
		if len(*ended) != 0 {
			t.Errorf("%s: the dialog ended: %v", name, *ended)
		}
	}

	d, ended := checkedDialog(t, "[[items]]\ntype='button'\nid='b'\nlabel='Go'\nclose=true\nexec='marked; touch "+ran+"'\n", nil)
	realize(t, d)
	d.onKey(gdk.KEY_Return, 0, widgetByClass(d.root, "spot-button"))
	waitFor(t, "the button's reason", func() bool { return strings.Contains(errorShown(d), "bin/marked") })
	if len(*ended) != 0 {
		t.Errorf("a closing button closed: %v", *ended)
	}

	d, ended = checkedDialog(t, listCfg, &config.BackSpec{Label: "Back", Cmd: "marked; touch " + ran})
	d.onKey(gdk.KEY_Left, gdk.AltMask, nil)
	if len(*ended) != 0 || !strings.Contains(errorShown(d), "bin/marked") {
		t.Errorf("Back went back: %v %q", *ended, errorShown(d))
	}

	settleLoop()
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("a refused command ran")
	}

	// What it does not refuse runs as before.
	d, ended = checkedDialog(t, "[[items]]\ntype='field'\nid='f'\n[submit]\nexec='touch "+ran+"'\n", nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the dialog to end", func() bool { return len(*ended) == 1 })
	if _, err := os.Stat(ran); err != nil {
		t.Error("the command that was let through did not run")
	}
}
