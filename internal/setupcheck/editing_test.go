package setupcheck

import (
	"os"
	"strings"
	"testing"
	"time"
)

// at holds the check to the time t for the rest of the test.
func at(t *testing.T, when *time.Time) {
	old := Now
	Now = func() time.Time { return *when }
	t.Cleanup(func() { Now = old })
}

// While editing mode is on, what changed of that setup loads and runs; when it
// ends, it does not, for a check made before as for one made after (#58).
func TestEditingModeLetsChangedFilesOfItsSetupThrough(t *testing.T) {
	h, dir := approvedSetup(t)
	now := time.Now()
	at(t, &now)
	menu := dir + "/spot-config/menu.toml"
	h.write("setup/spot-config/menu.toml", "title = 'Changed'\n")
	h.write("setup/spot-config/spot.css", "window { color: red; }\n")
	h.write("setup/setup.toml", "covers = ['spot-config', 'bin']\n# changed\n")
	h.write("setup/bin/hello", "#!/bin/sh\necho changed\n")
	h.write("setup/bin/new", "#!/bin/sh\n")
	env := []string{"PATH=/usr/bin:" + dir + "/bin"}
	if _, err := h.CheckSetup(menu); err == nil {
		t.Fatal("changed files opened before editing mode")
	}

	if _, err := h.StartEditing(dir, now, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	c, err := h.CheckSetup(menu)
	if err != nil {
		t.Fatal(err)
	}
	if until, on := c.Editing(menu); !on || !until.Equal(now.Add(30*time.Minute)) {
		t.Errorf("editing: %v %v", until, on)
	}
	if err := c.File(dir+"/spot-config/spot.css", sumOf(t, dir+"/spot-config/spot.css")); err != nil {
		t.Error(err)
	}
	for _, line := range []string{"hello", "new"} {
		if err := c.Command(line, env, dir); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
	// What is refused whatever was approved stays refused.
	h.write("setup/loose.css", "")
	refusedFor(t, c.File(dir+"/loose.css", Sum(nil)), "loose.css is not in a folder setup.toml covers")
	h.write("evil", "#!/bin/sh\n")
	os.Symlink(h.Home+"/evil", dir+"/bin/evil")
	refusedFor(t, c.Command("evil", env, dir), "bin/evil is a link")

	// Its end is read again before each command: the dialog already open
	// refuses from then on.
	now = now.Add(30 * time.Minute)
	refusedFor(t, c.Command("hello", env, dir), "setup.toml has changed")
	if _, on := c.Editing(menu); on {
		t.Error("still said to be on")
	}
	refusedFor(t, c.File(dir+"/spot-config/spot.css", sumOf(t, dir+"/spot-config/spot.css")), "has changed")
	if _, err := h.CheckSetup(menu); err == nil {
		t.Error("a changed config opened after editing mode")
	}
}

// Stopping it is as good as its end.
func TestStoppedEditingModeRefusesAtOnce(t *testing.T) {
	h, dir := approvedSetup(t)
	h.StartEditing(dir, time.Now(), time.Hour)
	c := h.check(dir + "/spot-config/menu.toml")
	h.write("setup/bin/hello", "#!/bin/sh\necho changed\n")
	if err := c.Command(dir+"/bin/hello", nil, "/"); err != nil {
		t.Fatal(err)
	}
	h.StopEditing(dir)
	refusedFor(t, c.Command(dir+"/bin/hello", nil, "/"), "bin/hello has changed")
}

// Editing mode is of one setup: another is checked as always, from a config
// of the one being edited too, and so is a record others could write.
func TestEditingModeIsOfOneSetup(t *testing.T) {
	h, dir := approvedSetup(t)
	h.write("other/setup.toml", "covers = ['bin']\n")
	h.write("other/bin/x", "#!/bin/sh\n")
	x, err := h.ReadSetup(h.Home + "/other")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.ApproveSetup(x); err != nil {
		t.Fatal(err)
	}
	h.StartEditing(dir, time.Now(), time.Hour)
	h.write("other/bin/x", "#!/bin/sh\nchanged\n")
	c := h.check(dir + "/spot-config/menu.toml")
	refusedFor(t, c.Command(h.Home+"/other/bin/x", nil, "/"), "bin/x has changed")
	if _, on := New(h.Store).Editing(h.Home + "/other/bin/x"); on {
		t.Error("the other setup is said to be edited")
	}

	// Nothing but root's record turns it on (F10, F12).
	h.write("setup/bin/hello", "#!/bin/sh\nchanged\n")
	if err := c.Command(dir+"/bin/hello", nil, "/"); err != nil {
		t.Fatal(err)
	}
	os.Chmod(h.Records+"/setups", 0o777)
	err = c.Command(dir+"/bin/hello", nil, "/")
	if err == nil || !strings.Contains(err.Error(), "bin/hello has changed") {
		t.Errorf("a record others could write was believed: %v", err)
	}
}

// Editing mode is no approval: a setup that was never approved opens nothing.
func TestEditingModeOfAnUnapprovedSetupDoesNothing(t *testing.T) {
	h, dir := newSetup(t)
	h.StartEditing(dir, time.Now(), time.Hour)
	_, err := h.CheckSetup(dir + "/spot-config/menu.toml")
	refusedFor(t, err, "has not been approved")
}

// A dialog that loads a changed file of another setup in editing mode, an
// include, says so too, though it lies elsewhere.
func TestAnIncludeLetThroughByEditingIsSaid(t *testing.T) {
	h, dir := approvedSetup(t)
	h.write("plain/menu.toml", "title = 'x'\n")
	h.write("setup/spot-config/menu.toml", "title = 'Changed'\n")
	until := time.Now().Add(time.Hour)
	h.StartEditing(dir, time.Now(), time.Hour)
	c := h.check(h.Home + "/plain/menu.toml")
	if _, on := c.Editing(h.Home + "/plain/menu.toml"); on {
		t.Fatal("said before anything was let through")
	}
	if err := c.File(dir+"/spot-config/menu.toml", sumOf(t, dir+"/spot-config/menu.toml")); err != nil {
		t.Fatal(err)
	}
	if at, on := c.Editing(h.Home + "/plain/menu.toml"); !on || at.Sub(until) > time.Minute || until.Sub(at) > time.Minute {
		t.Errorf("not said: %v %v", at, on)
	}
}
