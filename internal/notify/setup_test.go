package notify

import (
	"os"
	"path/filepath"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
	"gitlab.com/KopyTKG/spot/internal/setupcheck"
)

// A notify command of a daemon.toml in a setup runs only as approved: else
// notify-send says it (#56).
func TestTheNotifyCommandOfASetupRunsOnlyAsApproved(t *testing.T) {
	for _, change := range []string{"", "daemon.toml", "bin/say"} {
		log := fake(t)
		root := t.TempDir()
		os.Chmod(root, 0o700)
		root, _ = filepath.EvalSymlinks(root)
		dir, out := root+"/setup", root+"/out"
		line := `"$HOME/bin/say"`
		files := map[string]string{
			"setup.toml":              "covers = ['spot-config', 'bin']\n",
			"spot-config/daemon.toml": "notify = '" + line + "'\n",
			"bin/say":                 "#!/bin/sh\necho \"$SPOT_NOTIFY_TITLE\" > " + out + "\n",
		}
		for rel, text := range files {
			os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o700)
			os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o700)
		}
		store := approval.Store{Records: root + "/approvals", Trust: rootonly.Check{Owner: os.Getuid(), Top: root}}
		x, err := store.ReadSetup(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.ApproveSetup(x); err != nil {
			t.Fatal(err)
		}
		old := setupcheck.Store
		setupcheck.Store = func() approval.Store { return store }
		t.Cleanup(func() { setupcheck.Store = old })
		t.Setenv("HOME", dir)

		sum := setupcheck.Sum([]byte(files["spot-config/daemon.toml"]))
		switch change {
		case "daemon.toml":
			sum = setupcheck.Sum([]byte("notify = 'other'\n"))
		case "bin/say":
			os.WriteFile(dir+"/bin/say", []byte("#!/bin/sh\necho changed > "+out+"\n"), 0o700)
		}
		send(Command{Line: &line, File: dir + "/spot-config/daemon.toml", Sum: sum}, "T", "b")
		switch ran, sent := read(out), read(log); {
		case change == "" && (ran != "T\n" || sent != ""):
			t.Errorf("approved: ran %q, notify-send %q", ran, sent)
		case change != "" && (ran != "" || sent == ""):
			t.Errorf("%s changed: ran %q, notify-send %q", change, ran, sent)
		}
	}
}
