package scheduler

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/notify"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
	"gitlab.com/KopyTKG/spot/internal/setupcheck"
)

// setupFiles is a setup whose config includes items, has a stylesheet and
// lists what a script of the setup prints.
var setupFiles = map[string]string{
	"setup.toml":            "covers = ['spot-config', 'bin']\n",
	"spot-config/menu.toml": "style = 'look.css'\n[[items]]\ninclude = 'part.toml'\n",
	"spot-config/part.toml": "[[items]]\ntype = 'list'\nid = 'l'\nrun = '\"$SPOT_CONFIG_DIR/../bin/rows\" a'\n",
	"spot-config/look.css":  "window { color: red; }\n",
	"bin/rows":              "#!/bin/sh\necho one\n",
}

// approvedSetup writes setupFiles, approves them in a store of the test's own
// and has BuildJob look there.
func approvedSetup(t *testing.T) (dir string, store approval.Store) {
	t.Setenv(notify.EnvOff, "1")
	root := t.TempDir()
	os.Chmod(root, 0o700)
	root, _ = filepath.EvalSymlinks(root)
	dir = root + "/setup"
	for rel, text := range setupFiles {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o700)
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	store = approval.Store{Records: root + "/approvals", Trust: rootonly.Check{Owner: os.Getuid(), Top: root}}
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
	return dir, store
}

func openMenu(dir string) (*Job, error) {
	return BuildJob(protocol.Request{Config: dir + "/spot-config/menu.toml", Env: os.Environ(), Dir: dir}, nil)
}

func TestAnApprovedSetupOpensAndRuns(t *testing.T) {
	dir, _ := approvedSetup(t)
	j, err := openMenu(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := j.Cfg.Items[0].Options; !slices.Equal(got, []string{"one"}) {
		t.Errorf("rows %q, note %q", got, j.Cfg.Items[0].Note)
	}
	if j.Style != setupFiles["spot-config/look.css"] || j.Cfg.Check == nil {
		t.Errorf("style %q, check %v", j.Style, j.Cfg.Check)
	}
}

// Each file read to open the config is compared with its approval.
func TestAChangedFileKeepsTheConfigShut(t *testing.T) {
	for _, rel := range []string{"spot-config/menu.toml", "spot-config/part.toml", "spot-config/look.css", "setup.toml"} {
		dir, _ := approvedSetup(t)
		f, _ := os.OpenFile(filepath.Join(dir, rel), os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString("\n# changed\n")
		f.Close()
		_, err := openMenu(dir)
		if err == nil || !strings.Contains(err.Error(), rel+" has changed") || !strings.Contains(err.Error(), "spot configs diff /") {
			t.Errorf("%s changed: %v", rel, err)
		}
	}
	// Nothing approved: nothing opens.
	dir, store := approvedSetup(t)
	os.RemoveAll(store.Records)
	if _, err := openMenu(dir); err == nil || !strings.Contains(err.Error(), "has not been approved") {
		t.Errorf("not approved: %v", err)
	}
}

// A changed script is not run; the dialog opens and says so under the item.
func TestAChangedScriptIsNotRun(t *testing.T) {
	dir, _ := approvedSetup(t)
	os.WriteFile(dir+"/bin/rows", []byte("#!/bin/sh\necho two\n"), 0o700)
	j, err := openMenu(dir)
	if err != nil {
		t.Fatal(err)
	}
	if it := j.Cfg.Items[0]; len(it.Options) != 0 || !strings.Contains(it.Note, "bin/rows has changed") {
		t.Errorf("rows %q, note %q", it.Options, it.Note)
	}
	if err := j.Cfg.Check.Command("$SPOT_CONFIG_DIR/../bin/rows", j.Env, j.Dir); err == nil {
		t.Error("the check of the open dialog lets it run")
	}
}

// A dialog = config of the same setup goes through the same check.
func TestADialogOpenedFromAnotherIsChecked(t *testing.T) {
	dir, _ := approvedSetup(t)
	j, err := openMenu(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir+"/spot-config/other.toml", []byte("[[items]]\ntype='field'\nid='f'\n"), 0o600)
	if _, err := Child(ChildRequest(j, "other.toml"), nil); err == nil || !strings.Contains(err.Error(), "other.toml is new") {
		t.Errorf("%v", err)
	}
}

// A refusal is said once, however many lines it comes from: a source's
// query is part of its line.
func TestARefusalIsSaidOnce(t *testing.T) {
	dir, _ := approvedSetup(t)
	j, err := openMenu(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir+"/bin/rows", []byte("#!/bin/sh\necho two\n"), 0o700)
	s := j.Cfg.Check.(*setupCheck)
	for i := range 100 {
		if err := s.Command(`"$SPOT_CONFIG_DIR/../bin/rows" `+strconv.Itoa(i), j.Env, j.Dir); err == nil {
			t.Fatal("ran")
		}
	}
	if len(s.told) != 1 {
		t.Errorf("said %d times", len(s.told))
	}
}

// A config in no setup that runs a covered script is held to that script's
// setup all the same (F13).
func TestAConfigInNoSetupRunsNoChangedScript(t *testing.T) {
	dir, _ := approvedSetup(t)
	other := t.TempDir()
	os.WriteFile(other+"/d.toml", []byte("[[items]]\ntype='list'\nid='l'\nrun='"+dir+"/bin/rows'\n"), 0o600)
	open := func() *Job {
		j, err := BuildJob(protocol.Request{Config: other + "/d.toml", Env: os.Environ(), Dir: other}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	if got := open().Cfg.Items[0].Options; !slices.Equal(got, []string{"one"}) {
		t.Errorf("approved: %q", got)
	}
	os.WriteFile(dir+"/bin/rows", []byte("#!/bin/sh\necho two\n"), 0o700)
	if it := open().Cfg.Items[0]; len(it.Options) != 0 || !strings.Contains(it.Note, "bin/rows has changed") {
		t.Errorf("changed: %q %q", it.Options, it.Note)
	}
}

// While its setup is in editing mode, a changed config opens and its changed
// script runs, and the dialog says so; when it ends, they do not (#58).
func TestADialogOfASetupInEditingModeSaysSo(t *testing.T) {
	dir, store := approvedSetup(t)
	if j, err := openMenu(dir); err != nil || j.Cfg.Editing != "" {
		t.Fatalf("%v, editing %q", err, j.Cfg.Editing)
	}
	os.WriteFile(dir+"/spot-config/look.css", []byte("window { color: blue; }\n"), 0o600)
	os.WriteFile(dir+"/bin/rows", []byte("#!/bin/sh\necho two\n"), 0o700)
	now := time.Now()
	if _, err := store.StartEditing(dir, now, 45*time.Minute); err != nil {
		t.Fatal(err)
	}
	j, err := openMenu(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := j.Cfg.Items[0].Options; !slices.Equal(got, []string{"two"}) {
		t.Errorf("rows %q, note %q", got, j.Cfg.Items[0].Note)
	}
	if want := now.Add(45 * time.Minute).Format("15:04"); !strings.Contains(j.Cfg.Editing, "Editing mode is on until "+want) {
		t.Errorf("says %q", j.Cfg.Editing)
	}
	store.StopEditing(dir)
	if err := j.Cfg.Check.Command(`"$SPOT_CONFIG_DIR/../bin/rows"`, j.Env, j.Dir); err == nil {
		t.Error("the open dialog runs a changed script after editing mode")
	}
	if _, err := openMenu(dir); err == nil {
		t.Error("a changed setup opens after editing mode")
	}
}
