package modsconf

import (
	"os"
	"strings"
	"testing"
)

func TestModsDirCannotWriteLines(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/mods.toml", []byte("mods_dir = \"x\\nFingerprint: 0\"\n"), 0o600)
	m, err := Read(d)
	if err == nil || strings.Contains(err.Error(), "\n") || strings.Contains(m.Dir, "\n") {
		t.Errorf("%q %v", m.Dir, err)
	}
}
