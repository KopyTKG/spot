//go:build gui

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"gitlab.com/KopyTKG/spot/internal/backend"
	"gitlab.com/KopyTKG/spot/internal/config"
)

// A dialog stays open when its backend ends, and says why; F5 starts it again,
// and the dialog goes on. What the backend publishes shows as it comes, and a
// control asks it.
func TestADialogOutlivesItsBackend(t *testing.T) {
	end := filepath.Join(t.TempDir(), "end")
	own := backend.Start(config.Backend{Name: "b", Run: `echo '{"protocol": 1}'; echo '{"publish": "on", "data": false}'; echo '{"publish": "text", "data": "first"}'
while read -r line; do
  [ -e '` + end + `' ] && { echo "the disk is gone" >&2; exit 1; }
  echo '{"publish": "on", "data": true}'; echo '{"publish": "text", "data": "second"}'; echo '{"reply": 1}'
done`}, nil, []string{"PATH=/usr/bin:/bin"}, "/")
	defer own.Stop()
	d, ended := jobDialog(t, `[[items]]
type='info'
id='i'
label='I'
from='b.text'
[[items]]
type='button'
id='go'
label='Go'
call='b.go'
`, backend.Source{Backend: own})
	present(t, d)
	shows := func(text string) func() bool {
		return func() bool {
			for _, w := range allByClass(d.root, "spot-info-value") {
				if l, ok := w.(interface{ Text() string }); ok && l.Text() == text {
					return true
				}
			}
			return false
		}
	}
	waitFor(t, "the first value", shows("first"))
	press := func() { widgetByClass(d.root, "spot-button").(interface{ Activate() bool }).Activate() }
	press()
	waitFor(t, "the second value", shows("second"))

	if err := os.WriteFile(end, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	press()
	waitFor(t, "why it ended", func() bool { return strings.Contains(errorShown(d), "the disk is gone") })
	if d.done || len(*ended) > 0 {
		t.Fatal("the dialog ended with its backend")
	}
	os.Remove(end)
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "it works again", func() bool { return shows("first")() && errorShown(d) == "" })
}
