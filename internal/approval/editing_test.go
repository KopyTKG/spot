package approval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

func TestEditingModeIsOnUntilItEnds(t *testing.T) {
	h, dir := newSetup(t)
	x := h.approveSetup(dir)
	now := time.Now()
	if _, on := h.Editing(x.Folder, now); on {
		t.Fatal("on with no record")
	}
	r, err := h.StartEditing(x.Folder, now, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if until, on := h.Editing(x.Folder, now.Add(time.Minute)); !on || !until.Equal(r.Until) {
		t.Errorf("%v %v, want on until %v", until, on, r.Until)
	}
	if _, on := h.Editing(x.Folder, now.Add(30*time.Minute)); on {
		t.Error("on at its end")
	}
	if _, on := h.Editing(x.Folder, now.Add(-time.Minute)); on {
		t.Error("on before it began")
	}
	// Kept beside the setup's approval, as it is.
	path := h.editPath(x.Folder)
	if filepath.Dir(path) != filepath.Dir(h.setupRecordPath(x.Folder)) || path == h.setupRecordPath(x.Folder) {
		t.Errorf("kept at %s", path)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o640 {
		t.Errorf("%v %v", st, err)
	}
	if had, err := h.StopEditing(x.Folder); !had || err != nil {
		t.Errorf("stop: %v %v", had, err)
	}
	if _, on := h.Editing(x.Folder, now); on || h.EditingRecorded(x.Folder) {
		t.Error("on after it was stopped")
	}
}

func TestEditingModeIsAtMostTwoHours(t *testing.T) {
	h, dir := newSetup(t)
	x := h.approveSetup(dir)
	for _, long := range []time.Duration{0, -time.Minute, MaxEditing + time.Minute} {
		if _, err := h.StartEditing(x.Folder, time.Now(), long); err == nil {
			t.Errorf("%v was recorded", long)
		}
	}
	if _, err := h.StartEditing(x.Folder, time.Now(), MaxEditing); err != nil {
		t.Error(err)
	}
	// Nor is a record that says longer believed, whoever wrote it.
	now := time.Now()
	write := func(r EditRecord) {
		b, _ := json.Marshal(r)
		if err := h.Store.write(h.editPath(x.Folder), b); err != nil {
			t.Fatal(err)
		}
	}
	write(EditRecord{Folder: x.Folder, Start: now.Add(-time.Minute), Until: now.Add(MaxEditing)})
	if _, on := h.Editing(x.Folder, now); on {
		t.Error("a record of more than two hours was believed")
	}
	write(EditRecord{Folder: x.Folder, Start: now, Until: now.Add(-time.Minute)})
	if _, on := h.Editing(x.Folder, now); on {
		t.Error("a record that ends before it starts was believed")
	}
	// One moved to stand for another setup is not.
	write(EditRecord{Folder: x.Folder + "-other", Start: now, Until: now.Add(time.Hour)})
	if _, on := h.Editing(x.Folder, now.Add(time.Minute)); on {
		t.Error("a record of another folder was believed")
	}
	os.WriteFile(h.editPath(x.Folder), []byte("{"+strings.Repeat(" ", maxEditRecord)+"}"), 0o640)
	if _, on := h.Editing(x.Folder, now); on {
		t.Error("a damaged record was believed")
	}
}

// Editing mode counts only as root's, like an approval (F10, F19).
func TestEditingModeOthersCouldWriteIsOff(t *testing.T) {
	h, dir := newSetup(t)
	x := h.approveSetup(dir)
	now := time.Now()
	if _, err := h.StartEditing(x.Folder, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	os.Chmod(h.editPath(x.Folder), 0o666)
	if _, on := h.Editing(x.Folder, now); on {
		t.Error("a record others can write was believed")
	}
	os.Chmod(h.editPath(x.Folder), 0o640)
	os.Chmod(filepath.Dir(h.editPath(x.Folder)), 0o777)
	if _, on := h.Editing(x.Folder, now); on {
		t.Error("a record in a folder others can write was believed")
	}
	os.Chmod(filepath.Dir(h.editPath(x.Folder)), 0o750)
	if os.Getuid() != 0 {
		h.Store.Trust = rootonly.Check{} // as released: root's, which this is not
		if _, on := h.Editing(x.Folder, now); on {
			t.Error("a record of yours was believed")
		}
	}
}

func TestRevokingASetupEndsItsEditingMode(t *testing.T) {
	h, dir := newSetup(t)
	x := h.approveSetup(dir)
	h.StartEditing(x.Folder, time.Now(), time.Hour)
	if had, err := h.RevokeSetup(x.Folder); !had || err != nil {
		t.Fatal(had, err)
	}
	if h.EditingRecorded(x.Folder) {
		t.Error("editing mode outlived the approval")
	}
}

func TestTurningEditingOnSaysItsLimit(t *testing.T) {
	text := EditingText("/home/u/setup", 45*time.Minute, time.Date(2026, 12, 5, 14, 0, 0, 0, time.Local))
	for _, want := range []string{"/home/u/setup", "45 minutes", "14:45", "anything running as you can change these files\nunnoticed until the next approval, where it appears in the differences", "spot configs allow"} {
		if !strings.Contains(text, want) {
			t.Errorf("does not say %q:\n%s", want, text)
		}
	}
}

// A mod is approved on its own, editing mode or not.
func TestEditingModeLeavesModsAlone(t *testing.T) {
	h, dir := newSetup(t)
	x := h.approveSetup(dir)
	h.approve("m")
	h.StartEditing(x.Folder, time.Now(), time.Hour)
	h.write("mods/m/lib.lua", "return 2\n")
	if h.state("m") != Changed {
		t.Error("a changed mod counts as approved while a setup is edited")
	}
}
