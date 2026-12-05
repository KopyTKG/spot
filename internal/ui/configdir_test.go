package ui

import (
	"os/exec"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// A terminal may not pass its caller's environment on: the folder is set inside.
func TestTerminalGetsTheConfigDir(t *testing.T) {
	cfg := &config.Config{Menu: &config.MenuConfig{Terminal: "env -i PATH=/usr/bin:/bin"}}
	cmd, _ := menuCommand(cfg, "", menuRow{entry: config.Entry{Terminal: `printf %s "$SPOT_CONFIG_DIR"`}},
		[]string{"SPOT_CONFIG_DIR=/a b/it's here"}, nil)
	out, err := exec.Command("sh", "-c", cmd).Output()
	if err != nil || strings.TrimSpace(string(out)) != "/a b/it's here" {
		t.Errorf("%q %v from %s", out, err, cmd)
	}
}

// A terminal entry's line is checked as well as the terminal (#56).
func TestATerminalsLineIsCheckedToo(t *testing.T) {
	if got := inside(config.Entry{Terminal: "bin/x", Hold: true}); len(got) != 1 || got[0] != "bin/x" {
		t.Errorf("%q", got)
	}
	if got := inside(config.Entry{Exec: "bin/x"}); got != nil {
		t.Errorf("exec: %q", got)
	}
}
