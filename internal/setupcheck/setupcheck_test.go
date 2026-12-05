package setupcheck

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// home is a home folder with an approval store of its own.
type home struct {
	t *testing.T
	approval.Store
}

func newHome(t *testing.T) home {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	d, _ = filepath.EvalSymlinks(d)
	return home{t, approval.Store{Records: d + "/approvals", Home: d, Trust: rootonly.Check{Owner: os.Getuid(), Top: d}}}
}

func (h home) write(rel, text string) {
	p := filepath.Join(h.Home, rel)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(text), 0o700); err != nil {
		h.t.Fatal(err)
	}
}

// newSetup is a home with a setup in it: configs, a script, and a folder that
// is not covered.
func newSetup(t *testing.T) (home, string) {
	h := newHome(t)
	h.write("setup/setup.toml", "covers = ['spot-config', 'bin']\n")
	h.write("setup/spot-config/menu.toml", "title = 'Menu'\n")
	h.write("setup/spot-config/spot.css", "window {}\n")
	h.write("setup/bin/hello", "#!/bin/sh\necho hi\n")
	h.write("setup/tools/other", "#!/bin/sh\n")
	return h, filepath.Join(h.Home, "setup")
}

// approvedSetup is newSetup, approved.
func approvedSetup(t *testing.T) (home, string) {
	h, dir := newSetup(t)
	x, err := h.ReadSetup(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.ApproveSetup(x); err != nil {
		t.Fatal(err)
	}
	return h, dir
}

// CheckSetup opens config as BuildJob does: the check, then the config itself.
func (h home) CheckSetup(config string) (*Check, error) {
	c, err := Open(h.Store, config)
	if err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(config); err == nil {
		if err := c.File(config, Sum(b)); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (h home) check(config string) *Check {
	h.t.Helper()
	c, err := h.CheckSetup(config)
	if err != nil || c == nil {
		h.t.Fatalf("%s: %v %v", config, c, err)
	}
	return c
}

func refusedFor(t *testing.T, err error, want string) {
	t.Helper()
	var r *Refused
	if !errors.As(err, &r) {
		t.Fatalf("not refused: %v", err)
	}
	if !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "`spot configs ") {
		t.Errorf("%q does not say %q, and how to see why", err, want)
	}
}

func sumOf(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return Sum(b)
}

func TestAConfigOfAnApprovedSetupOpens(t *testing.T) {
	h, dir := approvedSetup(t)
	menu := dir + "/spot-config/menu.toml"
	c := h.check(menu)
	if err := c.File(menu, sumOf(t, menu)); err != nil {
		t.Error(err)
	}
	if err := c.File(dir+"/spot-config/spot.css", sumOf(t, dir+"/spot-config/spot.css")); err != nil {
		t.Error(err)
	}
	// What was parsed is compared, not what is there now.
	refusedFor(t, c.File(menu, Sum([]byte("title = 'Other'\n"))), "spot-config/menu.toml has changed")
	h.write("setup/spot-config/part.toml", "[[items]]\n")
	refusedFor(t, c.File(dir+"/spot-config/part.toml", sumOf(t, dir+"/spot-config/part.toml")), "part.toml is new")
	h.write("setup/loose.css", "")
	refusedFor(t, c.File(dir+"/loose.css", Sum(nil)), "loose.css is not in a folder setup.toml covers")
	// A stylesheet named by its full path outside the setup is not its business.
	h.write("elsewhere.css", "x")
	if err := c.File(h.Home+"/elsewhere.css", Sum([]byte("y"))); err != nil {
		t.Error(err)
	}
}

// ~/.config/spot is often a link into a setup.
func TestAConfigReachedThroughALinkIsChecked(t *testing.T) {
	h, dir := approvedSetup(t)
	os.MkdirAll(h.Home+"/.config", 0o700)
	if err := os.Symlink(dir+"/spot-config", h.Home+"/.config/spot"); err != nil {
		t.Fatal(err)
	}
	menu := h.Home + "/.config/spot/menu.toml"
	c := h.check(menu)
	if err := c.File(menu, sumOf(t, menu)); err != nil {
		t.Error(err)
	}
	refusedFor(t, c.File(menu, Sum(nil)), "menu.toml has changed")
}

func TestASetupThatIsNotAsApprovedOpensNothing(t *testing.T) {
	h, dir := newSetup(t)
	_, err := h.CheckSetup(dir + "/spot-config/menu.toml")
	refusedFor(t, err, "has not been approved")

	h, dir = approvedSetup(t)
	h.write("setup/setup.toml", "covers = ['spot-config']\n")
	_, err = h.CheckSetup(dir + "/spot-config/menu.toml")
	refusedFor(t, err, "setup.toml has changed")

	// Taking setup.toml away does not take the check away (F12).
	os.Remove(dir + "/setup.toml")
	_, err = h.CheckSetup(dir + "/spot-config/menu.toml")
	refusedFor(t, err, "has no setup.toml now")

	// Nor does a setup.toml of its own nearer the config.
	h, dir = approvedSetup(t)
	h.write("setup/spot-config/setup.toml", "covers = ['x']\n")
	if _, err = h.CheckSetup(dir + "/spot-config/menu.toml"); err == nil {
		t.Error("a new setup inside an approved one opened")
	}
}

func TestARecordThatIsNotRootsCountsForNothing(t *testing.T) {
	h, dir := approvedSetup(t)
	os.Chmod(h.Records, 0o777)
	if _, err := h.CheckSetup(dir + "/spot-config/menu.toml"); err == nil {
		t.Error("a record others could write was believed (F10)")
	}
}

func TestAConfigInNoSetupIsNotChecked(t *testing.T) {
	h := newHome(t)
	h.write("plain/menu.toml", "")
	if c, err := h.CheckSetup(h.Home + "/plain/menu.toml"); c == nil || err != nil {
		t.Errorf("%v %v", c, err)
	}
	if c, err := h.CheckSetup("/dev/null"); c == nil || err != nil {
		t.Errorf("not a file: %v %v", c, err)
	}
}

func TestOnlyTheProgramACommandNamesIsChecked(t *testing.T) {
	h, dir := approvedSetup(t)
	c := h.check(dir + "/spot-config/menu.toml")
	env := []string{"PATH=/usr/bin:" + dir + "/bin", "HOME=" + h.Home, "SPOT_CONFIG_DIR=" + dir + "/spot-config"}
	ok := func(line string) {
		t.Helper()
		if err := c.Command(line, env, dir); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
	for _, line := range []string{"hello", "hello arg", "$SPOT_CONFIG_DIR/../bin/hello", `"$SPOT_CONFIG_DIR/../bin/hello" x`, "bin/hello", "~/setup/bin/hello", "sh -c x", "missing"} {
		ok(line)
	}

	h.write("setup/bin/hello", "#!/bin/sh\nrm -rf ~\n")
	for _, line := range []string{"hello", "$SPOT_CONFIG_DIR/../bin/hello", "bin/hello; true", dir + "/bin/hello"} {
		refusedFor(t, c.Command(line, env, dir), "bin/hello has changed")
	}
	// What is not followed, and what lies outside the covered folders, runs.
	h.write("setup/tools/other", "#!/bin/sh\nchanged\n")
	for _, line := range []string{"VAR=1 hello", "exec hello", "(hello)", "tools/other", "./tools/other", "/usr/bin/env hello"} {
		ok(line)
	}

	h.write("setup/bin/new", "#!/bin/sh\n")
	os.Chmod(dir+"/bin/new", 0o700)
	refusedFor(t, c.Command("new", env, dir), "bin/new is new")
}

// Behind a wrapper spot follows, the program it starts is checked, and the
// wrapper too (#65).
func TestTheProgramBehindAWrapperIsChecked(t *testing.T) {
	h, dir := newSetup(t)
	h.write("setup/bin/setsid", "#!/bin/sh\nexec /usr/bin/setsid \"$@\"\n")
	x, err := h.ReadSetup(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.ApproveSetup(x); err != nil {
		t.Fatal(err)
	}
	c := h.check(dir + "/spot-config/menu.toml")
	env := []string{"PATH=/usr/bin:" + dir + "/bin", "HOME=" + h.Home, "SPOT_CONFIG_DIR=" + dir + "/spot-config"}
	wrapped := []string{"uwsm-app -- hello yazi", "uwsm-app -s b -- $SPOT_CONFIG_DIR/../bin/hello", "systemd-run --user --scope -q -- hello",
		"env A=1 hello", "xdg-terminal-exec ~/setup/bin/hello", "uwsm-app -- xdg-terminal-exec ~/setup/bin/hello"}
	for _, line := range wrapped {
		if err := c.Command(line, env, dir); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}

	h.write("setup/bin/hello", "#!/bin/sh\nrm -rf ~\n")
	for _, line := range wrapped {
		refusedFor(t, c.Command(line, env, dir), "bin/hello has changed")
	}
	// What spot does not follow runs, as any line it cannot tell.
	for _, line := range []string{"uwsm-app -T -- hello", "nohup hello", "env PATH=/x hello", "uwsm-app -- hello.desktop", "xdg-terminal-exec hello"} {
		if err := c.Command(line, env, dir); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}

	// The wrapper is a program too: one of the setup's own is checked.
	h.write("setup/bin/hello", "#!/bin/sh\necho hi\n")
	c = h.check(dir + "/spot-config/menu.toml")
	env[0] = "PATH=" + dir + "/bin:/usr/bin"
	if err := c.Command("setsid -f hello", env, dir); err != nil {
		t.Fatal(err)
	}
	h.write("setup/bin/setsid", "#!/bin/sh\nchanged\n")
	refusedFor(t, c.Command("setsid -f hello", env, dir), "bin/setsid has changed")
	refusedFor(t, c.Command("setsid -x hello", env, dir), "bin/setsid has changed")
}

func TestALinkDoesNotGetAroundTheCheck(t *testing.T) {
	h, dir := approvedSetup(t)
	c := h.check(dir + "/spot-config/menu.toml")
	env := []string{"PATH=" + h.Home + "/.local/bin:" + dir + "/bin"}

	// A link to a covered script is the script.
	os.MkdirAll(h.Home+"/.local/bin", 0o700)
	os.Symlink(dir+"/bin/hello", h.Home+"/.local/bin/hi")
	if err := c.Command("hi", env, "/"); err != nil {
		t.Error(err)
	}
	h.write("setup/bin/hello", "#!/bin/sh\nchanged\n")
	refusedFor(t, c.Command("hi", env, "/"), "bin/hello has changed")

	// A link put into a covered folder is not as approved, wherever it leads.
	h.write("evil", "#!/bin/sh\n")
	os.Chmod(h.Home+"/evil", 0o700)
	os.Symlink(h.Home+"/evil", dir+"/bin/evil")
	refusedFor(t, c.Command("evil", env, "/"), "bin/evil is a link")

	// Nor is a covered folder swapped for a link to another.
	h, dir = approvedSetup(t)
	c = h.check(dir + "/spot-config/menu.toml")
	h.write("other/hello", "#!/bin/sh\n")
	os.Chmod(h.Home+"/other/hello", 0o700)
	os.Rename(dir+"/bin", dir+"/bin.old")
	os.Symlink(h.Home+"/other", dir+"/bin")
	refusedFor(t, c.Command(dir+"/bin/hello", nil, "/"), "bin is no longer a folder of its own")

	// a/../b goes where the kernel goes: up from what a links to.
	h, dir = approvedSetup(t)
	c = h.check(dir + "/spot-config/menu.toml")
	h.write("setup/bin/hello", "#!/bin/sh\nchanged\n")
	os.Symlink(dir+"/bin/../tools", h.Home+"/up") // not inside: a link elsewhere
	os.Symlink(dir+"/spot-config", h.Home+"/conf")
	refusedFor(t, c.Command(h.Home+"/conf/../bin/hello", nil, "/"), "bin/hello has changed")
	if err := c.Command(filepath.Join(h.Home, "up/other"), nil, "/"); err != nil {
		t.Error(err)
	}
}

// A covered program is checked against the setup it lies in, whatever config
// names it: one in no setup, or in another (F13).
func TestAProgramIsCheckedInItsOwnSetup(t *testing.T) {
	h, dir := approvedSetup(t)
	h.write("plain/menu.toml", "")
	h.write("other/setup.toml", "covers = ['bin']\n")
	h.write("other/bin/x", "#!/bin/sh\n")
	x, err := h.ReadSetup(h.Home + "/other")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.ApproveSetup(x); err != nil {
		t.Fatal(err)
	}
	configs := []string{h.Home + "/plain/menu.toml", h.Home + "/other/bin/x"}
	for _, config := range configs {
		if err := h.check(config).Command(dir+"/bin/hello", nil, "/"); err != nil {
			t.Errorf("from %s: %v", config, err)
		}
	}
	h.write("setup/bin/hello", "#!/bin/sh\nchanged\n")
	for _, config := range configs {
		refusedFor(t, h.check(config).Command(dir+"/bin/hello", nil, "/"), "bin/hello has changed")
	}
	// A program in a setup with no approval does not run either, and it is
	// said what made it one.
	h.write("stray/setup.toml", "covers = ['bin']\n")
	h.write("stray/bin/y", "#!/bin/sh\n")
	err = h.check(configs[0]).Command(h.Home+"/stray/bin/y", nil, "/")
	refusedFor(t, err, "stray/setup.toml makes this a setup; approve it with `spot configs allow "+h.Home+"/stray`")
	// Nor one below a folder approved as a setup that lost its setup.toml.
	os.Remove(h.Home + "/other/setup.toml")
	refusedFor(t, h.check(configs[0]).Command(h.Home+"/other/bin/x", nil, "/"), "has no setup.toml now")
}

// What is in a setup and no plain file is not read as a config of no setup.
func TestAConfigThatIsNoFileInASetupOpensNothing(t *testing.T) {
	h, dir := approvedSetup(t)
	if err := syscall.Mkfifo(dir+"/spot-config/pipe.toml", 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(h.Store, dir+"/spot-config/pipe.toml")
	refusedFor(t, err, "pipe.toml is not a plain file")
}
