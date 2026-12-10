//go:build gui

package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
)

// A run that fails is shown and the dialog stays; what it printed is not the
// answer of the run that then succeeds.
func TestAFailedRunsOutputIsNotTheAnswer(t *testing.T) {
	once := filepath.Join(t.TempDir(), "once")
	cmd := "if [ -e " + once + " ]; then echo good; else touch " + once + "; echo junk; echo bad >&2; exit 3; fi"
	d, ended := checkedDialog(t, "[[items]]\ntype='field'\nid='f'\n[submit]\nexec='''"+cmd+"'''\n", nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the failure", func() bool { return strings.Contains(errorShown(d), "bad") })
	if len(*ended) != 0 {
		t.Fatalf("ended on a failure: %v", *ended)
	}
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the answer", func() bool { return len(*ended) != 0 })
	if got := d.out.String(); got != "good\n" {
		t.Errorf("the answer is %q", got)
	}
}
