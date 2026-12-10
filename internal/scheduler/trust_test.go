package scheduler

import (
	"os"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// A dialog that uses mods and that others can change does not open, and none
// of its commands runs first: not its default_run, not a list's lines (S17).
func TestAnUntrustedModDialogRunsNothing(t *testing.T) {
	dir := t.TempDir()
	toml := "[[items]]\ntype='field'\nid='v'\ndefault_run='touch " + dir + "/RAN'\n" +
		"[[items]]\ntype='list'\nid='l'\nlines='touch " + dir + "/LISTED'\n" +
		"[[items]]\ntype='meter'\nid='m'\nfrom='m.v'\n"
	if err := os.WriteFile(dir+"/d.toml", []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir+"/d.toml", 0o666); err != nil {
		t.Fatal(err)
	}
	_, err := BuildJob(protocol.Request{Config: dir + "/d.toml", Env: os.Environ(), Dir: dir}, nil)
	if err == nil || !strings.Contains(err.Error(), "uses mods") {
		t.Fatalf("opened: %v", err)
	}
	for _, f := range []string{"RAN", "LISTED"} {
		if _, err := os.Stat(dir + "/" + f); err == nil {
			t.Errorf("%s: a command ran before the trust check", f)
		}
	}
}
