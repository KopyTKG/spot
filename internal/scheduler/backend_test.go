package scheduler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/setupcheck"
)

// A dialog's backend feeds its items before it is drawn, and may not have the
// name of an installed mod.
func TestABackendFeedsItsDialog(t *testing.T) {
	dir := t.TempDir()
	store := approval.Store{Mods: filepath.Join(dir, "config", "mods"), Config: filepath.Join(dir, "config"), Home: dir, Dir: filepath.Join(dir, "state"), Records: filepath.Join(dir, "records")}
	old := setupcheck.Store
	setupcheck.Store = func() approval.Store { return store }
	t.Cleanup(func() { setupcheck.Store = old })
	path := filepath.Join(dir, "a.toml")
	toml := `[backend]
name = "b"
run = '''echo '{"protocol": 1}'; echo '{"publish": "rows", "data": ["one", "two"]}'; cat >/dev/null'''
[[items]]
type = "list"
id = "l"
from = "b.rows"
`
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	req := protocol.Request{Op: protocol.OpShow, Config: path, Env: []string{"PATH=/usr/bin:/bin", "HOME=" + dir}, Dir: dir, Own: true}
	j, err := BuildJob(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Backend.Stop()
	if it := j.Cfg.Items[0]; len(it.Rows) != 2 || it.Note != "" {
		t.Errorf("%+v %q", it.Rows, it.Note)
	}
	if _, ok := j.Mods.(config.ModWatcher); !ok {
		t.Error("its values are not followed")
	}
	if err := os.MkdirAll(filepath.Join(store.Mods, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildJob(req, nil); err == nil || !strings.Contains(err.Error(), "b is an installed mod") {
		t.Errorf("the name of a mod: %v", err)
	}
}
