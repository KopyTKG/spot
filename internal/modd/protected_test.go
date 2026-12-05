package modd

import (
	"path/filepath"
	"slices"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/approval"
)

// spot's own folders are protected as the approvals place them (under
// HOME) and as the daemon's environment does: it reads its configuration
// from $XDG_CONFIG_HOME/spot (#36 review).
func TestTheDaemonsOwnFoldersAreProtected(t *testing.T) {
	d := t.TempDir()
	elsewhere := filepath.Join(d, "elsewhere")
	t.Setenv("XDG_CONFIG_HOME", elsewhere)
	m := &Manager{store: approval.Store{Home: d}}
	p := m.protected()
	for _, want := range []string{filepath.Join(d, ".config/spot"), filepath.Join(elsewhere, "spot")} {
		if !slices.Contains(p.NoWrite, want) {
			t.Errorf("%s is not protected: %q", want, p.NoWrite)
		}
	}
}
